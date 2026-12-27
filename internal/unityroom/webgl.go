package unityroom

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/KOU050223/ur-uploader/internal/auth"
)

// uploadProps はアップロード画面の data-props の内容。
type uploadProps struct {
	Targets    []Target `json:"targets"`
	UploadPath string   `json:"uploadPath"`
	CsrfToken  string   `json:"csrfToken"`
}

var dataPropsRe = regexp.MustCompile(`data-props="([^"]*)"`)

// uploadPageMarker はアップロード画面が正しく描画されたことを示す body クラス。
//
// エンジン未選択の場合、アップローダのコンポーネント自体が描画されず
// data-props が1つも現れない。仕様変更と区別するために構造側の目印を使う。
// 文言は変わりやすいが、Rails の body クラスは比較的安定している。
const uploadPageMarker = "pg_games-settings-webgl_uploads"

// errSpecChanged は想定した画面構造でないことを表す。
var errSpecChanged = errors.New(
	"アップロード情報が見つかりません。unityroom側の仕様変更の可能性があります")

func (c *Client) uploadPageURL(permalink string) string {
	return c.settingsURL(permalink, "webgl_upload")
}

// parseUploadProps はアップロード画面からアップローダの props を取り出す。
func parseUploadProps(body []byte) (*uploadProps, error) {
	// data-props は他の React コンポーネントにも付いているため、
	// アップローダのものを内容で見分ける必要がある。
	matches := dataPropsRe.FindAllSubmatch(body, -1)
	if len(matches) == 0 {
		// アップロード画面自体は正しく返っているのに data-props が無い場合、
		// エンジン未選択でアップローダが描画されていない状態が最も多い。
		if strings.Contains(string(body), uploadPageMarker) {
			return nil, ErrEngineNotSelected
		}
		return nil, errSpecChanged
	}

	found := false // アップローダらしき data-props が1つでもあったか
	for _, m := range matches {
		var props uploadProps
		if err := json.Unmarshal([]byte(html.UnescapeString(string(m[1]))), &props); err != nil {
			continue // 別コンポーネントの props なので読み飛ばす
		}
		if props.CsrfToken == "" && props.UploadPath == "" {
			continue
		}
		found = true
		if len(props.Targets) > 0 && props.CsrfToken != "" {
			return &props, nil
		}
	}

	if found {
		// アップロード画面ではあるが、対象が無い状態。
		return nil, fmt.Errorf("アップロード対象がありません。" +
			"unityroom側でエンジン（Godot/Unity）が設定されているか確認してください")
	}
	return nil, errSpecChanged
}

// fetchProps は①を行い、署名付きURLとCSRFトークンを取得する。
// 併せて、後続で使う Jar（更新されたセッションを含む）を返す。
func (c *Client) fetchProps(ctx context.Context, pageURL string) (*uploadProps, *auth.Jar, error) {
	p, err := c.getPage(ctx, pageURL)
	if err != nil {
		return nil, nil, err
	}
	props, err := parseUploadProps(p.body)
	if err != nil {
		return nil, nil, err
	}
	return props, p.jar, nil
}

// エンジンの種類。unityroom 側の設定とローカルのビルド成果物の両方に使う。
const (
	EngineGodot = "godot"
	EngineUnity = "unity"
)

// engineOfKeys はアップロード対象のキーからエンジンを推定する。
// Godot は "pck" のみ、Unity は "loader" などの複数ファイルを要求する。
func engineOfKeys(keys []string) string {
	for _, k := range keys {
		switch k {
		case "pck":
			return EngineGodot
		case "loader", "wasmcode", "wasmframework", "data":
			return EngineUnity
		}
	}
	return ""
}

// GameInfo はアップロード画面から読み取った情報。
type GameInfo struct {
	// Engine は unityroom 側で設定されているエンジン（godot / unity）。不明なら空。
	Engine string
	// Targets は要求されているファイル。
	Targets []Target
}

// Inspect はアップロード画面を取得し、要求されているファイルを返す。
// 何もアップロードしないため、ビルド前の事前確認に使える。
func (c *Client) Inspect(ctx context.Context, permalink string) (*GameInfo, error) {
	props, _, err := c.fetchProps(ctx, c.uploadPageURL(permalink))
	if err != nil {
		return nil, c.friendly(err, permalink)
	}
	keys := make([]string, len(props.Targets))
	for i, t := range props.Targets {
		keys[i] = t.Key
	}
	return &GameInfo{Engine: engineOfKeys(keys), Targets: props.Targets}, nil
}

// CheckEngine はローカルのエンジンと unityroom 側の設定が一致しているかを確認する。
func (g *GameInfo) CheckEngine(local string, permalink string) error {
	if g.Engine == "" || local == "" || g.Engine == local {
		return nil
	}
	return fmt.Errorf(
		"unityroom 側のエンジン設定（%s）とプロジェクト（%s）が一致しません。\n"+
			"  %s/games/%s/settings/webgl_info で設定を確認してください",
		g.Engine, local, BaseURL, permalink)
}

// ProgressFunc はアップロード進捗の通知を受ける。
// done と total は全ファイルを合わせたバイト数。
type ProgressFunc func(key string, done, total int64)

// refreshMargin は署名付きURLの期限がこれより近ければ取り直す余裕。
// ストレージ側の期限判定はリクエスト受付時に行われるため、
// 送り始める時点で期限内であれば大きなファイルでも送りきれる。
const refreshMargin = 2 * time.Minute

// now はテストで差し替えるための現在時刻。
var now = time.Now

// Upload はビルド成果物を unityroom にアップロードする。
// files は Target.Key に対応するローカルファイルのパス。
func (c *Client) Upload(ctx context.Context, permalink string, files map[string]string, onProgress ProgressFunc) error {
	if err := c.upload(ctx, c.uploadPageURL(permalink), permalink, files, onProgress); err != nil {
		return c.friendly(err, permalink)
	}
	return nil
}

func (c *Client) upload(ctx context.Context, pageURL, permalink string, files map[string]string, onProgress ProgressFunc) error {
	props, jar, err := c.fetchProps(ctx, pageURL)
	if err != nil {
		return err
	}

	// 途中まで送って中断する事態を避けるため、
	// 必要なファイルが揃っているかを先に確認する。
	if err := checkFiles(props.Targets, files, permalink); err != nil {
		return err
	}

	sizes := map[string]int64{}
	var total int64
	for _, t := range props.Targets {
		st, err := os.Stat(files[t.Key])
		if err != nil {
			return fmt.Errorf("ファイル情報を取得できません (%s): %w", files[t.Key], err)
		}
		if !st.Mode().IsRegular() {
			return fmt.Errorf("ファイルではありません: %s", files[t.Key])
		}
		sizes[t.Key] = st.Size()
		total += st.Size()
	}

	// refresh は署名付きURLとCSRFトークンを取り直す。
	// 新しいセッションとトークンは対なので、③にも新しいものを使う。
	refresh := func() error {
		p, j, err := c.fetchProps(ctx, pageURL)
		if err != nil {
			return fmt.Errorf("署名付きURLの再取得に失敗しました: %w", err)
		}
		props, jar = p, j
		return nil
	}

	// ② 各ターゲットをオブジェクトストレージへ直接 PUT する。
	var done int64
	keys := make([]string, len(props.Targets))
	for i, t := range props.Targets {
		keys[i] = t.Key
	}
	for _, key := range keys {
		t, ok := findTarget(props.Targets, key)
		if !ok {
			return errSpecChanged
		}
		if exp := urlExpiry(t.UploadURL); !exp.IsZero() && exp.Sub(now()) < refreshMargin {
			if err := refresh(); err != nil {
				return err
			}
			if t, ok = findTarget(props.Targets, key); !ok {
				return errSpecChanged
			}
		}

		progress := func(sent int64) {
			if onProgress != nil {
				onProgress(key, done+sent, total)
			}
		}
		status, err := c.putFile(ctx, t, files[key], progress)
		if err == nil && (status == http.StatusUnauthorized || status == http.StatusForbidden) {
			// 時計のずれなどで期限切れと判定された可能性があるため、1度だけ取り直す。
			if err := refresh(); err != nil {
				return err
			}
			if t, ok = findTarget(props.Targets, key); !ok {
				return errSpecChanged
			}
			status, err = c.putFile(ctx, t, files[key], progress)
		}
		if err != nil {
			return err
		}
		if status < 200 || status >= 300 {
			if status == http.StatusUnauthorized || status == http.StatusForbidden {
				return fmt.Errorf(
					"アップロードが拒否されました (%s, status=%d)。"+
						"PCの時計が大きくずれていないか確認してください", key, status)
			}
			return fmt.Errorf("アップロードに失敗しました (%s, status=%d)", key, status)
		}
		done += sizes[key]
	}

	// ③ 完了を通知する。
	return c.notify(ctx, pageURL, props.CsrfToken, jar)
}

// checkFiles は要求されたファイルが揃っているかを確認する。
// エンジン設定の食い違いが原因であれば、それを伝える。
func checkFiles(targets []Target, files map[string]string, permalink string) error {
	var missing, remoteKeys []string
	for _, t := range targets {
		remoteKeys = append(remoteKeys, t.Key)
		if _, ok := files[t.Key]; !ok {
			missing = append(missing, t.Key+" ("+t.FileExtension+")")
		}
	}
	if len(missing) == 0 {
		return nil
	}

	localKeys := make([]string, 0, len(files))
	for k := range files {
		localKeys = append(localKeys, k)
	}
	sort.Strings(localKeys)
	info := &GameInfo{Engine: engineOfKeys(remoteKeys)}
	if err := info.CheckEngine(engineOfKeys(localKeys), permalink); err != nil {
		return err
	}
	return fmt.Errorf("アップロードするファイルがありません: %s", strings.Join(missing, ", "))
}

func findTarget(targets []Target, key string) (Target, bool) {
	for _, t := range targets {
		if t.Key == key {
			return t, true
		}
	}
	return Target{}, false
}

// urlExpiry は署名付きURLの有効期限を返す。読み取れなければゼロ値。
//
// 現在は S3 互換（Cloudflare R2）の X-Amz-Date + X-Amz-Expires 形式。
// 以前の OpenStack Swift（temp_url_expires）形式にも対応しておく。
func urlExpiry(raw string) time.Time {
	u, err := neturl.Parse(raw)
	if err != nil {
		return time.Time{}
	}
	q := u.Query()
	if d, e := q.Get("X-Amz-Date"), q.Get("X-Amz-Expires"); d != "" && e != "" {
		start, err1 := time.Parse("20060102T150405Z", d)
		sec, err2 := strconv.Atoi(e)
		if err1 == nil && err2 == nil {
			return start.Add(time.Duration(sec) * time.Second)
		}
	}
	if e := q.Get("temp_url_expires"); e != "" {
		if sec, err := strconv.ParseInt(e, 10, 64); err == nil {
			return time.Unix(sec, 0)
		}
	}
	return time.Time{}
}

// putFile は②を行い、ストレージの応答ステータスを返す。
func (c *Client) putFile(ctx context.Context, t Target, path string, progress func(int64)) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, fmt.Errorf("ファイルを開けません (%s): %w", path, err)
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		return 0, fmt.Errorf("ファイル情報を取得できません (%s): %w", path, err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, t.UploadURL,
		&progressReader{r: f, fn: progress})
	if err != nil {
		return 0, err
	}
	req.ContentLength = st.Size()
	if st.Size() == 0 {
		// 本文があって ContentLength が 0 だと「長さ不明」とみなされ、分割送信になってしまう。
		req.Body = http.NoBody
	}
	// 署名には Content-Type（と Content-Encoding）が含まれているため、
	// data-props で指定された値をそのまま送る必要がある。
	if t.ContentType != "" {
		req.Header.Set("Content-Type", t.ContentType)
	}
	if t.ContentEncoding != "" {
		req.Header.Set("Content-Encoding", t.ContentEncoding)
	}

	resp, err := c.storage.Do(req)
	if err != nil {
		return 0, fmt.Errorf("アップロードに失敗しました (%s): %w", t.Key, err)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	return resp.StatusCode, nil
}

// notify は③を行う。成功時は 302 が返る。
func (c *Client) notify(ctx context.Context, pageURL, csrfToken string, jar *auth.Jar) error {
	req, err := c.newRequest(ctx, http.MethodPatch, pageURL, nil, jar)
	if err != nil {
		return err
	}
	// CSRFトークンはセッションと対で検証される。
	// ここで使うのは data-props の csrfToken で、
	// ページ内の input[name=authenticity_token] では 422 になる。
	req.Header.Set("X-CSRF-Token", csrfToken)
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	req.Header.Set("Origin", c.base)
	req.Header.Set("Referer", pageURL)

	resp, err := c.page.Do(req)
	if err != nil {
		return fmt.Errorf("完了通知に失敗しました: %w", err)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)

	// 2xx と 3xx（リダイレクト）が成功。
	if resp.StatusCode >= 200 && resp.StatusCode < 400 {
		return nil
	}
	if resp.StatusCode == http.StatusUnprocessableEntity {
		return fmt.Errorf("完了通知が拒否されました (422)。" +
			"セッションが切れている可能性があります。`ur-uploader login` を実行してください")
	}
	return fmt.Errorf("完了通知に失敗しました (status=%d)", resp.StatusCode)
}

// purgeFormRe は「サーバーのキャッシュをクリア」の button_to フォーム。
func purgeFormRe(actionSuffix string) *regexp.Regexp {
	return regexp.MustCompile(`(?s)<form[^>]*action="([^"]*` + regexp.QuoteMeta(actionSuffix) +
		`)"[^>]*>.*?name="authenticity_token" value="([^"]+)"`)
}

// purge は画面上のキャッシュクリアフォームを送信する。
func (c *Client) purge(ctx context.Context, pageURL, actionSuffix string) error {
	p, err := c.getPage(ctx, pageURL)
	if err != nil {
		return err
	}
	m := purgeFormRe(actionSuffix).FindSubmatch(p.body)
	if m == nil {
		return fmt.Errorf("キャッシュクリアのボタンが見つかりません。unityroom側の仕様変更の可能性があります")
	}
	return c.postForm(ctx, html.UnescapeString(string(m[1])), html.UnescapeString(string(m[2])), pageURL, p.jar)
}

// PurgeCache は Web ビルドについてサーバーのキャッシュをクリアする。
// 画面の「サーバーのキャッシュをクリア」ボタンと同じ操作。
func (c *Client) PurgeCache(ctx context.Context, permalink string) error {
	if err := c.purge(ctx, c.uploadPageURL(permalink), "/webgl_upload/cache_purge"); err != nil {
		return c.friendly(err, permalink)
	}
	return nil
}

// progressReader は読み取り量を通知する Reader。
type progressReader struct {
	r    io.Reader
	sent int64
	fn   func(int64)
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 {
		p.sent += int64(n)
		if p.fn != nil {
			p.fn(p.sent)
		}
	}
	return n, err
}

package unityroom

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"path"
	"regexp"
	"strings"

	"github.com/KOU050223/ur-uploader/internal/auth"
)

// GDExtension と StreamingAssets は、Web ビルドとは別の画面・別の手順でアップロードする。
// 2つの画面は同じ部品で作られていて、通信の手順も同じ。
//
//	① GET  /games/<id>/settings/<page>       制限値と CSRF トークン（meta）を取得
//	② POST .../<page>/upload_url             ファイルごとに署名付きURLを発行
//	③ PUT  <put_path>                        ストレージへ直接アップロード
//	④ POST .../<page>/upload_complete        完了を通知
//
// ④は ② の応答に content_type があればファイルごとに path 付きで、
// 無ければ全ファイルの送信後に1回だけ本文なしで送る（Web UI と同じ挙動）。

// fileStore はアップロード先の画面。
type fileStore struct {
	page string // 設定画面の名前
	// dataRe は制限値が入った属性を探す。data-props と違い、単一引用符で囲まれている。
	dataRe  *regexp.Regexp
	missing error // 画面にアップローダが無いときのエラー
}

func newFileStore(page, elementID string, missing error) fileStore {
	return fileStore{
		page:    page,
		dataRe:  regexp.MustCompile(`id="` + elementID + `"[^>]*?\sdata=(?:'([^']*)'|"([^"]*)")`),
		missing: missing,
	}
}

var (
	csrfMetaRe = regexp.MustCompile(`<meta name="csrf-token" content="([^"]+)"`)
	// storePathRe は Web UI と同じパスの制約。
	storePathRe = regexp.MustCompile(`^[a-zA-Z0-9()_./-]+$`)
)

// storeLimits は画面の data 属性に入っている制限値。0 は制限なし。
type storeLimits struct {
	MaxPathLength int   `json:"max_path_length"`
	MaxFileSize   int64 `json:"max_file_size"`
	MaxFileCount  int   `json:"max_file_count"`
}

// StoredFile は unityroom に保存されているファイル。
type StoredFile struct {
	Path         string `json:"path"`
	Size         int64  `json:"size"`
	LastModified string `json:"last_modified"`
}

// LocalFile はアップロードするファイル。
type LocalFile struct {
	Path  string // unityroom 上のパス（区切りは /）
	Local string // ローカルのパス
}

// storeSession は ① の結果。
type storeSession struct {
	limits storeLimits
	csrf   string
	jar    *auth.Jar
}

func (c *Client) openStore(ctx context.Context, permalink string, st fileStore) (*storeSession, error) {
	p, err := c.getPage(ctx, c.settingsURL(permalink, st.page))
	if err != nil {
		return nil, err
	}
	m := st.dataRe.FindSubmatch(p.body)
	if m == nil {
		return nil, st.missing
	}
	raw := m[1]
	if len(raw) == 0 {
		raw = m[2]
	}
	var limits storeLimits
	if err := json.Unmarshal([]byte(html.UnescapeString(string(raw))), &limits); err != nil {
		return nil, errSpecChanged
	}
	tm := csrfMetaRe.FindSubmatch(p.body)
	if tm == nil {
		return nil, errSpecChanged
	}
	return &storeSession{limits: limits, csrf: html.UnescapeString(string(tm[1])), jar: p.jar}, nil
}

// validate はローカルのファイルを Web UI と同じ規則で検証し、合計サイズを返す。
// 送信を始めてから弾かれるのを避けるため、すべて事前に確認する。
func (l storeLimits) validate(files []LocalFile) (total int64, err error) {
	if l.MaxFileCount > 0 && len(files) > l.MaxFileCount {
		return 0, fmt.Errorf("ファイル数 (%d件) が上限（%d件）を超えています", len(files), l.MaxFileCount)
	}
	seen := map[string]string{}
	for _, f := range files {
		if !storePathRe.MatchString(f.Path) {
			return 0, fmt.Errorf("ファイル名に使用できない文字が含まれています: %s\n"+
				"  使用できるのは英数字と ( ) _ . / - です", f.Path)
		}
		if l.MaxPathLength > 0 && len(f.Path) > l.MaxPathLength {
			return 0, fmt.Errorf("パスの長さが上限（%d文字）を超えています: %s", l.MaxPathLength, f.Path)
		}
		if prev, ok := seen[f.Path]; ok {
			return 0, fmt.Errorf("同じファイル名が重複しています: %s と %s", prev, f.Local)
		}
		seen[f.Path] = f.Local

		st, err := os.Stat(f.Local)
		if err != nil {
			return 0, fmt.Errorf("ファイルが見つかりません: %s", f.Local)
		}
		if !st.Mode().IsRegular() {
			return 0, fmt.Errorf("ファイルではありません: %s", f.Local)
		}
		if st.Size() == 0 {
			return 0, fmt.Errorf("空のファイルは unityroom にアップロードできません: %s", f.Local)
		}
		if l.MaxFileSize > 0 && st.Size() > l.MaxFileSize {
			return 0, fmt.Errorf("ファイルサイズが上限（%dMB）を超えています: %s",
				l.MaxFileSize/1024/1024, f.Local)
		}
		total += st.Size()
	}
	return total, nil
}

// checkStore はアップロードせずに、ファイルが unityroom の制約を満たすかを確かめる。
func (c *Client) checkStore(ctx context.Context, permalink string, st fileStore, files []LocalFile) error {
	s, err := c.openStore(ctx, permalink, st)
	if err != nil {
		return c.friendly(err, permalink)
	}
	_, err = s.limits.validate(files)
	return err
}

// uploadStore は ①〜④ を行う。
func (c *Client) uploadStore(ctx context.Context, permalink string, st fileStore, files []LocalFile, onProgress ProgressFunc) error {
	s, err := c.openStore(ctx, permalink, st)
	if err != nil {
		return c.friendly(err, permalink)
	}
	total, err := s.limits.validate(files)
	if err != nil {
		return err
	}
	if err := c.sendToStore(ctx, c.settingsURL(permalink, st.page), s, files, total, onProgress); err != nil {
		return c.friendly(err, permalink)
	}
	return nil
}

func (c *Client) sendToStore(ctx context.Context, base string, s *storeSession, files []LocalFile, total int64, onProgress ProgressFunc) error {
	needBatchConfirm := false
	var done int64
	for _, f := range files {
		st, err := os.Stat(f.Local)
		if err != nil {
			return err
		}

		// ② 署名付きURLを発行してもらう。
		var issued struct {
			PutPath     string `json:"put_path"`
			ContentType string `json:"content_type"`
		}
		if err := c.postJSON(ctx, base+"/upload_url", s,
			map[string]any{"path": f.Path, "file_size": st.Size()}, &issued); err != nil {
			return fmt.Errorf("アップロード先を取得できません (%s): %w", f.Path, err)
		}
		if issued.PutPath == "" {
			return errSpecChanged
		}
		putURL, err := c.resolve(issued.PutPath)
		if err != nil {
			return err
		}

		// ③ ストレージへ直接送る。
		t := Target{Key: f.Path, UploadURL: putURL, ContentType: issued.ContentType}
		status, err := c.putFile(ctx, t, f.Local, func(sent int64) {
			if onProgress != nil {
				onProgress(f.Path, done+sent, total)
			}
		})
		if err != nil {
			return err
		}
		if status < 200 || status >= 300 {
			return fmt.Errorf("アップロードに失敗しました (%s, status=%d)", f.Path, status)
		}
		done += st.Size()

		// ④ content_type があるときはファイルごとに完了を通知する。
		if issued.ContentType != "" {
			if err := c.postJSON(ctx, base+"/upload_complete", s, map[string]string{"path": f.Path}, nil); err != nil {
				return fmt.Errorf("アップロードを確認できません (%s): %w", f.Path, err)
			}
		} else {
			needBatchConfirm = true
		}
	}

	if needBatchConfirm {
		if err := c.postJSON(ctx, base+"/upload_complete", s, nil, nil); err != nil {
			return fmt.Errorf("アップロードを確認できません: %w", err)
		}
	}
	return nil
}

// postJSON は CSRF トークン付きで JSON を POST する。body が nil なら本文なし。
func (c *Client) postJSON(ctx context.Context, url string, s *storeSession, body any, out any) error {
	var r io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(data)
	}
	req, err := c.newRequest(ctx, http.MethodPost, url, r, s.jar)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-CSRF-Token", s.csrf)
	req.Header.Set("Origin", c.base)
	// 画面のURLを Referer にする。
	req.Header.Set("Referer", strings.TrimSuffix(url, "/"+path.Base(url)))

	resp, err := c.page.Do(req)
	if err != nil {
		return fmt.Errorf("unityroom に接続できません: %w", err)
	}
	defer resp.Body.Close()
	s.jar.Absorb(resp)
	data, _ := io.ReadAll(resp.Body)

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp.StatusCode == http.StatusUnprocessableEntity && !bytes.Contains(data, []byte(`"error"`)) {
			return errSessionRejected
		}
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(data, &e) == nil && e.Error != "" {
			return fmt.Errorf("%s (status=%d)", e.Error, resp.StatusCode)
		}
		return fmt.Errorf("リクエストに失敗しました (status=%d)", resp.StatusCode)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return errSpecChanged
		}
	}
	return nil
}

// resolve は put_path を絶対URLにする（相対パスで返る場合に備える）。
func (c *Client) resolve(ref string) (string, error) {
	base, err := neturl.Parse(c.base + "/")
	if err != nil {
		return "", err
	}
	u, err := base.Parse(ref)
	if err != nil {
		return "", fmt.Errorf("アップロード先のURLが不正です: %w", err)
	}
	return u.String(), nil
}

// listStore は unityroom に保存されているファイルを返す。
func (c *Client) listStore(ctx context.Context, permalink string, st fileStore) ([]StoredFile, error) {
	jar := auth.NewJar(c.creds)
	req, err := c.newRequest(ctx, http.MethodGet, c.settingsURL(permalink, st.page)+"/files.json", nil, jar)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.page.Do(req)
	if err != nil {
		return nil, fmt.Errorf("unityroom に接続できません: %w", err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusFound:
		return nil, auth.ErrSessionExpired
	case http.StatusNotFound:
		return nil, c.friendly(errGameNotFound, permalink)
	default:
		return nil, fmt.Errorf("一覧の取得に失敗しました (status=%d)", resp.StatusCode)
	}
	var out struct {
		Files []StoredFile `json:"files"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, errSpecChanged
	}
	return out.Files, nil
}

// purgeStore はサーバーのキャッシュをクリアする。
// 上書きアップロードした場合は必ず実行するよう unityroom の画面に書かれている。
func (c *Client) purgeStore(ctx context.Context, permalink string, st fileStore) error {
	if err := c.purge(ctx, c.settingsURL(permalink, st.page), "/"+st.page+"/purge_cache"); err != nil {
		return c.friendly(err, permalink)
	}
	return nil
}

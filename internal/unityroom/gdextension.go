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
	"path/filepath"
	"regexp"
	"strings"

	"github.com/KOU050223/ur-uploader/internal/auth"
)

// GDExtension のアップロードは Web ビルドとは別の画面・別の手順で行う。
//
//	① GET  /games/<id>/settings/gdextensions       制限値と CSRF トークン（meta）を取得
//	② POST .../gdextensions/upload_url             ファイルごとに署名付きURLを発行
//	③ PUT  <put_path>                              ストレージへ直接アップロード
//	④ POST .../gdextensions/upload_complete        完了を通知
//
// ④は ② の応答に content_type があればファイルごとに path 付きで、
// 無ければ全ファイルの送信後に1回だけ本文なしで送る（Web UI と同じ挙動）。

// gdextensionLimits は画面の data 属性に入っている制限値。
type gdextensionLimits struct {
	Permalink    string `json:"permalink"`
	MaxFileSize  int64  `json:"max_file_size"`
	MaxFileCount int    `json:"max_file_count"`
}

var (
	// data 属性は data-props と違い、単一引用符で囲まれている。
	gdextensionDataRe = regexp.MustCompile(`id="gdextensions-uploader"[^>]*?\sdata=(?:'([^']*)'|"([^"]*)")`)
	csrfMetaRe        = regexp.MustCompile(`<meta name="csrf-token" content="([^"]+)"`)
	// gdextensionPathRe は Web UI と同じパスの制約。
	gdextensionPathRe = regexp.MustCompile(`^[a-zA-Z0-9()_./-]+$`)
)

// GDExtensionFile は unityroom に保存されている GDExtension のファイル。
type GDExtensionFile struct {
	Path         string `json:"path"`
	Size         int64  `json:"size"`
	LastModified string `json:"last_modified"`
}

func (c *Client) gdextensionBase(permalink string) string {
	return c.settingsURL(permalink, "gdextensions")
}

// gdextensionSession は ① の結果。
type gdextensionSession struct {
	limits gdextensionLimits
	csrf   string
	jar    *auth.Jar
}

func (c *Client) openGDExtension(ctx context.Context, permalink string) (*gdextensionSession, error) {
	p, err := c.getPage(ctx, c.gdextensionBase(permalink))
	if err != nil {
		return nil, err
	}
	m := gdextensionDataRe.FindSubmatch(p.body)
	if m == nil {
		// Unity のゲームではこの画面にアップローダが表示されない。
		return nil, fmt.Errorf("GDExtension のアップロード画面が見つかりません。\n" +
			"  unityroom 側のエンジン設定が Godot になっているか確認してください")
	}
	raw := m[1]
	if len(raw) == 0 {
		raw = m[2]
	}
	var limits gdextensionLimits
	if err := json.Unmarshal([]byte(html.UnescapeString(string(raw))), &limits); err != nil {
		return nil, errSpecChanged
	}
	tm := csrfMetaRe.FindSubmatch(p.body)
	if tm == nil {
		return nil, errSpecChanged
	}
	return &gdextensionSession{limits: limits, csrf: html.UnescapeString(string(tm[1])), jar: p.jar}, nil
}

// validateGDExtension はローカルのファイルを Web UI と同じ規則で検証する。
// 送信を始めてから弾かれるのを避けるため、すべて事前に確認する。
func validateGDExtension(files []string, limits gdextensionLimits) error {
	if len(files) == 0 {
		return fmt.Errorf("アップロードする .so / .wasm ファイルを指定してください")
	}
	if limits.MaxFileCount > 0 && len(files) > limits.MaxFileCount {
		return fmt.Errorf("ファイル数が上限（%d件）を超えています", limits.MaxFileCount)
	}
	seen := map[string]string{}
	for _, f := range files {
		name := filepath.Base(f)
		if !strings.HasSuffix(name, ".so") && !strings.HasSuffix(name, ".wasm") {
			return fmt.Errorf(".so または .wasm ファイルのみアップロードできます: %s", f)
		}
		if !gdextensionPathRe.MatchString(name) {
			return fmt.Errorf("ファイル名に使用できない文字が含まれています: %s\n"+
				"  使用できるのは英数字と ( ) _ . / - です", name)
		}
		if prev, ok := seen[name]; ok {
			return fmt.Errorf("同じファイル名が重複しています: %s と %s", prev, f)
		}
		seen[name] = f

		st, err := os.Stat(f)
		if err != nil {
			return fmt.Errorf("ファイルが見つかりません: %s", f)
		}
		if !st.Mode().IsRegular() {
			return fmt.Errorf("ファイルではありません: %s", f)
		}
		if limits.MaxFileSize > 0 && st.Size() > limits.MaxFileSize {
			return fmt.Errorf("ファイルサイズが上限（%dMB）を超えています: %s",
				limits.MaxFileSize/1024/1024, f)
		}
	}
	return nil
}

// postJSON は CSRF トークン付きで JSON を POST する。body が nil なら本文なし。
func (c *Client) postJSON(ctx context.Context, url string, s *gdextensionSession, body any, out any) error {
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
	// 画面のURL（.../gdextensions）を Referer にする。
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

// CheckGDExtensions はアップロードせずに、ファイルが unityroom の制約を満たすかを確かめる。
// 他の成果物を送る前に呼び、途中で失敗して一部だけ更新される事態を避けるために使う。
func (c *Client) CheckGDExtensions(ctx context.Context, permalink string, files []string) error {
	s, err := c.openGDExtension(ctx, permalink)
	if err != nil {
		return c.friendly(err, permalink)
	}
	return validateGDExtension(files, s.limits)
}

// UploadGDExtensions は GDExtension の .so / .wasm ファイルをアップロードする。
// unityroom 上のパスはファイル名（フォルダなし）になる。
func (c *Client) UploadGDExtensions(ctx context.Context, permalink string, files []string, onProgress ProgressFunc) error {
	if err := c.uploadGDExtensions(ctx, permalink, files, onProgress); err != nil {
		return c.friendly(err, permalink)
	}
	return nil
}

func (c *Client) uploadGDExtensions(ctx context.Context, permalink string, files []string, onProgress ProgressFunc) error {
	s, err := c.openGDExtension(ctx, permalink)
	if err != nil {
		return err
	}
	if err := validateGDExtension(files, s.limits); err != nil {
		return err
	}

	var total int64
	sizes := make([]int64, len(files))
	for i, f := range files {
		st, err := os.Stat(f)
		if err != nil {
			return err
		}
		sizes[i] = st.Size()
		total += st.Size()
	}

	base := c.gdextensionBase(permalink)
	needBatchConfirm := false
	var done int64
	for i, f := range files {
		name := filepath.Base(f)

		// ② 署名付きURLを発行してもらう。
		var issued struct {
			PutPath     string `json:"put_path"`
			ContentType string `json:"content_type"`
		}
		if err := c.postJSON(ctx, base+"/upload_url", s,
			map[string]any{"path": name, "file_size": sizes[i]}, &issued); err != nil {
			return fmt.Errorf("アップロード先を取得できません (%s): %w", name, err)
		}
		if issued.PutPath == "" {
			return errSpecChanged
		}
		putURL, err := c.resolve(issued.PutPath)
		if err != nil {
			return err
		}

		// ③ ストレージへ直接送る。
		t := Target{Key: name, UploadURL: putURL, ContentType: issued.ContentType}
		status, err := c.putFile(ctx, t, f, func(sent int64) {
			if onProgress != nil {
				onProgress(name, done+sent, total)
			}
		})
		if err != nil {
			return err
		}
		if status < 200 || status >= 300 {
			return fmt.Errorf("アップロードに失敗しました (%s, status=%d)", name, status)
		}
		done += sizes[i]

		// ④ content_type があるときはファイルごとに完了を通知する。
		if issued.ContentType != "" {
			if err := c.postJSON(ctx, base+"/upload_complete", s, map[string]string{"path": name}, nil); err != nil {
				return fmt.Errorf("アップロードを確認できません (%s): %w", name, err)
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

// ListGDExtensions は unityroom に保存されている GDExtension のファイルを返す。
func (c *Client) ListGDExtensions(ctx context.Context, permalink string) ([]GDExtensionFile, error) {
	jar := auth.NewJar(c.creds)
	req, err := c.newRequest(ctx, http.MethodGet, c.gdextensionBase(permalink)+"/files.json", nil, jar)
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
		Files []GDExtensionFile `json:"files"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, errSpecChanged
	}
	return out.Files, nil
}

// PurgeGDExtensionCache は GDExtension についてサーバーのキャッシュをクリアする。
// 上書きアップロードした場合は必ず実行するよう unityroom の画面に書かれている。
func (c *Client) PurgeGDExtensionCache(ctx context.Context, permalink string) error {
	if err := c.purge(ctx, c.gdextensionBase(permalink), "/gdextensions/purge_cache"); err != nil {
		return c.friendly(err, permalink)
	}
	return nil
}

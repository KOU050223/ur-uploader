// Package unityroom は unityroom への Web ビルドアップロードを行う。
//
// 公式APIではなく、Web UI が内部で使っているエンドポイントを利用する非公式実装。
// アップロードは以下の3ステップで行われる:
//
//	① GET   アップロード画面から署名付きURLとCSRFトークンを取得
//	② PUT   オブジェクトストレージへ直接アップロード（unityroomを経由しない）
//	③ PATCH unityroom へ完了を通知
package unityroom

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"regexp"
	"strings"
	"time"

	"github.com/KOU050223/ur-uploader/internal/auth"
)

// BaseURL は unityroom のベースURL。
const BaseURL = "https://unityroom.com"

// Client は unityroom への操作を行う。
type Client struct {
	// page は unityroom 本体へのリクエストに使う。応答は速いので短めに打ち切る。
	page *http.Client
	// storage はオブジェクトストレージへの PUT に使う。
	// 大きなファイルは時間がかかるため全体のタイムアウトは設けず、ctx で中断する。
	storage *http.Client

	creds     *auth.Credentials
	base      string
	userAgent string
}

// noRedirect はリダイレクトを追わない。
// PATCH の成功応答は 302 であり、追ってはいけない。
// また未ログイン時の 302 をログイン画面の 200 と取り違えないためでもある。
func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// New は Client を作る。
func New(creds *auth.Credentials) *Client {
	return &Client{
		page:      &http.Client{Timeout: 60 * time.Second, CheckRedirect: noRedirect},
		storage:   &http.Client{CheckRedirect: noRedirect},
		creds:     creds,
		base:      BaseURL,
		userAgent: "ur-uploader",
	}
}

// SetUserAgent はリクエストに付ける User-Agent を設定する。
func (c *Client) SetUserAgent(ua string) {
	if ua != "" {
		c.userAgent = ua
	}
}

// Target はアップロード対象のファイル1件。
type Target struct {
	Key             string `json:"key"`
	FileExtension   string `json:"fileExtension"`
	UploadURL       string `json:"uploadUrl"`
	ContentType     string `json:"contentType"`
	ContentEncoding string `json:"contentEncoding"`
}

// errGameNotFound は 404 を表す内部エラー。
var errGameNotFound = errors.New("game not found")

// ErrEngineNotSelected は unityroom 側でエンジンのバージョンが未選択であることを表す。
var ErrEngineNotSelected = errors.New("エンジンのバージョンが選択されていません")

// friendly は内部エラーを利用者向けの案内に変換する。
func (c *Client) friendly(err error, permalink string) error {
	switch {
	case errors.Is(err, errGameNotFound):
		return fmt.Errorf("ゲームが見つかりません: %s\n"+
			"  ゲームURLの末尾（%s/games/<ここ>）を指定しているか確認してください", permalink, c.base)
	case errors.Is(err, ErrEngineNotSelected):
		return fmt.Errorf(
			"unityroom側で%w。\n"+
				"  プロジェクトのディレクトリで `ur-uploader configure %s` を実行するか、\n"+
				"  %s で Godot / Unity のバージョンを選択して保存してください",
			err, permalink, c.settingsURL(permalink, "webgl_info"))
	}
	return err
}

func (c *Client) settingsURL(permalink, page string) string {
	return fmt.Sprintf("%s/games/%s/settings/%s", c.base, permalink, page)
}

// newRequest は unityroom 本体向けのリクエストを作る。
func (c *Client) newRequest(ctx context.Context, method, url string, body io.Reader, jar *auth.Jar) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Cookie", jar.Header())
	req.Header.Set("User-Agent", c.userAgent)
	return req, nil
}

// fetchedPage は GET した画面の内容と、更新後のセッションを持つ Jar。
type fetchedPage struct {
	body []byte
	jar  *auth.Jar
}

// getPage は認証付きで画面を取得する。
//
// 応答の Set-Cookie は必ず Jar に取り込む。CSRF トークンはセッションと対で
// 検証されるため、ここで更新されたセッションを後続のリクエストに引き継ぐ必要がある。
func (c *Client) getPage(ctx context.Context, url string) (*fetchedPage, error) {
	jar := auth.NewJar(c.creds)
	req, err := c.newRequest(ctx, http.MethodGet, url, nil, jar)
	if err != nil {
		return nil, err
	}

	resp, err := c.page.Do(req)
	if err != nil {
		return nil, fmt.Errorf("unityroom に接続できません: %w", err)
	}
	defer resp.Body.Close()
	jar.Absorb(resp)

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusFound, http.StatusSeeOther:
		// 認証情報は送っているので、受け付けられなかった＝期限切れか無効。
		return nil, auth.ErrSessionExpired
	case http.StatusNotFound:
		return nil, errGameNotFound
	case http.StatusForbidden:
		return nil, fmt.Errorf("アクセスが拒否されました (status=403)。" +
			"自分のゲームを指定しているか確認してください")
	default:
		return nil, fmt.Errorf("画面の取得に失敗しました (status=%d)", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("応答を読み取れません: %w", err)
	}
	return &fetchedPage{body: body, jar: jar}, nil
}

// postForm は Rails の button_to フォームを送信する。成功時は 302 が返る。
func (c *Client) postForm(ctx context.Context, action, token, referer string, jar *auth.Jar) error {
	form := "authenticity_token=" + neturl.QueryEscape(token)
	req, err := c.newRequest(ctx, http.MethodPost, c.base+action, strings.NewReader(form), jar)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", c.base)
	req.Header.Set("Referer", referer)

	resp, err := c.page.Do(req)
	if err != nil {
		return fmt.Errorf("送信に失敗しました: %w", err)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	jar.Absorb(resp)

	if resp.StatusCode >= 200 && resp.StatusCode < 400 {
		return nil
	}
	if resp.StatusCode == http.StatusUnprocessableEntity {
		return errSessionRejected
	}
	return fmt.Errorf("送信に失敗しました (status=%d)", resp.StatusCode)
}

var errSessionRejected = errors.New("リクエストが拒否されました (422)。" +
	"セッションが切れている可能性があります。`ur-uploader login` を実行してください")

// logoutFormRe はログイン中にだけ現れるログアウトフォーム。
// リンクの有無（a[href="/login"]）は OAuth 遷移中に消えるため、肯定的な目印を使う。
var logoutFormRe = regexp.MustCompile(`action="/logout"`)

// CheckLogin は保存済みの認証情報で unityroom にログインできているかを確認する。
func (c *Client) CheckLogin(ctx context.Context) error {
	p, err := c.getPage(ctx, c.base+"/")
	if err != nil {
		return err
	}
	if !logoutFormRe.Match(p.body) {
		return auth.ErrSessionExpired
	}
	return nil
}

var myGameRe = regexp.MustCompile(`/games/([A-Za-z0-9_-]+)/settings/`)

// ListGames はログイン中のユーザーが管理しているゲームの game-id を返す。
func (c *Client) ListGames(ctx context.Context) ([]string, error) {
	p, err := c.getPage(ctx, c.base+"/settings/games")
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var games []string
	for _, m := range myGameRe.FindAllSubmatch(p.body, -1) {
		id := string(m[1])
		if !seen[id] {
			seen[id] = true
			games = append(games, id)
		}
	}
	return games, nil
}

// GameURL は公開ページのURLを返す。
func GameURL(permalink string) string {
	return fmt.Sprintf("%s/games/%s", BaseURL, permalink)
}

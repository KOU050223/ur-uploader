package unityroom

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	neturl "net/url"
	"regexp"
	"strings"

	"golang.org/x/net/html"

	"github.com/KOU050223/ur-uploader/internal/auth"
)

var (
	errNewGameChanged = errors.New(
		"新規登録のフォームを読み取れません。unityroom側の仕様変更の可能性があります")
	errPublishChanged = errors.New(
		"公開設定のフォームを読み取れません。unityroom側の仕様変更の可能性があります")
)

// NewGame は登録するゲームの情報。
type NewGame struct {
	Permalink    string // ゲーム固有ID（game-id）
	Title        string
	Introduction string // 紹介文。空でもよい
	Playtime     string // 想定プレイ時間（分）。Playtimes のいずれか。空なら未設定
}

// Playtimes は想定プレイ時間の選択肢（分）。120 は「2時間以上」。
var Playtimes = []string{"3", "10", "30", "60", "120"}

var permalinkRe = regexp.MustCompile(`^[0-9a-z_-]+$`)

// CreateGame はゲームを新規登録する。ビルドのアップロードや公開はしない。
func (c *Client) CreateGame(ctx context.Context, g NewGame) error {
	// unityroom の画面では大文字が小文字に直されるが、
	// 思っていたものと違う URL にならないよう、直さずに伝える。
	if !permalinkRe.MatchString(g.Permalink) {
		return fmt.Errorf("game-id に使えるのは半角の英小文字・数字・ハイフン・アンダーバーだけです: %q", g.Permalink)
	}
	if strings.TrimSpace(g.Title) == "" {
		return errors.New("タイトルを指定してください")
	}

	pageURL := c.base + "/games/new"
	page, err := c.getPage(ctx, pageURL)
	if err != nil {
		return err
	}
	form := findForm(page.body, func(action string) bool { return action == "/games" })
	if form == nil {
		return errNewGameChanged
	}
	values := formValues(form, nil)
	for name, v := range map[string]string{
		"game[title]":              g.Title,
		"game[permalink]":          g.Permalink,
		"game[introduction]":       strings.ReplaceAll(strings.ReplaceAll(g.Introduction, "\r\n", "\n"), "\n", "\r\n"),
		"game[estimated_playtime]": g.Playtime,
	} {
		if !values.Has(name) {
			return errNewGameChanged
		}
		values.Set(name, v)
	}
	if values.Get("authenticity_token") == "" {
		return errNewGameChanged
	}

	resp, err := c.submitForm(ctx, "/games", values, pageURL, page.jar)
	if err != nil {
		return fmt.Errorf("登録の送信に失敗しました: %w\n"+
			"  登録されている場合があります。`ur-uploader games` で確認してください", err)
	}
	switch {
	case strings.HasSuffix(resp.location, "/login"):
		return auth.ErrSessionExpired
	case resp.status >= 300 && resp.status < 400:
		return nil
	}
	// 入力エラーでは 200 で登録画面が返り、項目ごとに理由が表示される。
	if reasons := invalidFeedback(resp.body); len(reasons) > 0 {
		return fmt.Errorf("ゲームを登録できませんでした:\n  - %s", strings.Join(reasons, "\n  - "))
	}
	return fmt.Errorf("ゲームを登録できませんでした (status=%d)。\n"+
		"  %s から登録してください", resp.status, pageURL)
}

// PublishLevel は公開設定。
type PublishLevel string

const (
	PublishPrivate PublishLevel = "non_published"  // 非公開
	PublishLimited PublishLevel = "semi_published" // 限定公開
	PublishPublic  PublishLevel = "published"      // 一般公開
)

const fieldPublishLevel = "game[publish_level]"

// publishForm は公開設定フォームの現在の内容。
type publishForm struct {
	node   *html.Node
	values neturl.Values
	// selectable は選択できる公開設定。一般公開は必要な設定が済むまで選べない。
	selectable map[PublishLevel]bool
}

func (c *Client) fetchPublish(ctx context.Context, permalink string) (*fetchedPage, *publishForm, error) {
	page, err := c.getPage(ctx, c.settingsURL(permalink, "publish"))
	if err != nil {
		return nil, nil, c.friendly(err, permalink)
	}
	node := findSettingsForm(page.body, "publish")
	if node == nil {
		return nil, nil, errPublishChanged
	}
	form := &publishForm{node: node, values: formValues(node, nil), selectable: map[PublishLevel]bool{}}
	for n := range node.Descendants() {
		if n.Type == html.ElementNode && attr(n, "name") == fieldPublishLevel {
			form.selectable[PublishLevel(attr(n, "value"))] = !hasAttr(n, "disabled")
		}
	}
	for _, l := range []PublishLevel{PublishPrivate, PublishLimited, PublishPublic} {
		if _, ok := form.selectable[l]; !ok {
			return nil, nil, errPublishChanged
		}
	}
	if form.values.Get("authenticity_token") == "" || form.values.Get(fieldPublishLevel) == "" {
		return nil, nil, errPublishChanged
	}
	return page, form, nil
}

// PublishLevel は現在の公開設定を返す。
func (c *Client) PublishLevel(ctx context.Context, permalink string) (PublishLevel, error) {
	_, form, err := c.fetchPublish(ctx, permalink)
	if err != nil {
		return "", err
	}
	return PublishLevel(form.values.Get(fieldPublishLevel)), nil
}

// SetPublishLevel は公開設定を変更する。
func (c *Client) SetPublishLevel(ctx context.Context, permalink string, level PublishLevel) error {
	page, form, err := c.fetchPublish(ctx, permalink)
	if err != nil {
		return err
	}
	if PublishLevel(form.values.Get(fieldPublishLevel)) == level {
		return nil
	}
	pageURL := c.settingsURL(permalink, "publish")
	if !form.selectable[level] {
		msg := "この公開設定はまだ選べません。先に必要な設定を済ませてください。"
		for _, r := range listItems(form.node) {
			msg += "\n  - " + r
		}
		return fmt.Errorf("%s\n  %s で確認できます", msg, pageURL)
	}

	form.values.Set(fieldPublishLevel, string(level))
	resp, err := c.submitForm(ctx, attr(form.node, "action"), form.values, pageURL, page.jar)
	if err != nil {
		return fmt.Errorf("公開設定の送信に失敗しました: %w", err)
	}
	if resp.status < 200 || resp.status >= 400 {
		return fmt.Errorf("公開設定を変更できませんでした (status=%d)", resp.status)
	}
	// 公開範囲を誤って伝えないよう、保存された値を読み直して確かめる。
	saved, err := c.PublishLevel(ctx, permalink)
	if err != nil {
		return err
	}
	if saved != level {
		return fmt.Errorf("公開設定が保存されませんでした。\n  %s を開いて確認してください", pageURL)
	}
	return nil
}

// formResponse はフォーム送信への応答。
type formResponse struct {
	status   int
	location string
	body     []byte
}

// submitForm はフォームの値を送信する。
func (c *Client) submitForm(ctx context.Context, action string, values neturl.Values, referer string, jar *auth.Jar) (*formResponse, error) {
	req, err := c.newRequest(ctx, http.MethodPost, c.base+action, strings.NewReader(values.Encode()), jar)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", c.base)
	req.Header.Set("Referer", referer)
	resp, err := c.page.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var body bytes.Buffer
	if _, err := body.ReadFrom(resp.Body); err != nil {
		return nil, err
	}
	return &formResponse{status: resp.StatusCode, location: resp.Header.Get("Location"), body: body.Bytes()}, nil
}

// invalidFeedback は入力エラーの画面から、項目ごとの理由を集める。
func invalidFeedback(body []byte) []string {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil
	}
	var reasons []string
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode || attr(n, "class") != "invalid-feedback" {
			continue
		}
		for d := range n.ChildNodes() {
			if s := strings.TrimSpace(textOf(d)); s != "" {
				reasons = append(reasons, s)
			}
		}
	}
	return reasons
}

// listItems は箇条書きの各項目の文章を返す。
func listItems(n *html.Node) []string {
	var items []string
	for d := range n.Descendants() {
		if d.Type == html.ElementNode && d.Data == "li" {
			items = append(items, strings.Join(strings.Fields(textOf(d)), ""))
		}
	}
	return items
}

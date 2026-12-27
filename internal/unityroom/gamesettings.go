package unityroom

import (
	"context"
	"errors"
	"fmt"
	neturl "net/url"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

const (
	fieldWidth     = "webgl_binary[width]"
	fieldHeight    = "webgl_binary[height]"
	fieldWindowFit = "webgl_binary[window_fit]"
	fieldHowTo     = "webgl_binary[howto]"
	fieldMemory    = "webgl_binary[memory_size]"
	fieldPixelated = "webgl_binary[render_pixelated]"
	fieldMobile    = "webgl_binary[works_on_mobile]"

	fieldPolicy     = "game[gameplay_policy]"
	fieldPolicyText = "game[gameplay_policy_customtext]"
)

var errGameplayChanged = errors.New(
	"実況ポリシーのフォームを読み取れません。unityroom側の仕様変更の可能性があります")

// WindowFit はフルスクリーン表示の動作。
type WindowFit string

const (
	FitFixed   WindowFit = "none"    // 固定サイズ
	FitContain WindowFit = "contain" // 縦横比を維持して大きく表示
	FitFill    WindowFit = "fill"    // 画面全体に表示
)

// DisplaySettings は「Webビルド設定」のうち、エンジン以外の設定。
type DisplaySettings struct {
	Width, Height int // 表示サイズ。0 は未設定
	Fit           WindowFit
	HowTo         string // 操作方法
	MemoryMB      int    // 割り当てメモリサイズ
	Pixelated     bool   // ドット絵をはっきり表示する
	Mobile        bool   // モバイルブラウザで遊べる
}

// DisplaySettings は現在の表示設定を返す。
func (c *Client) DisplaySettings(ctx context.Context, permalink string) (DisplaySettings, error) {
	_, form, err := c.fetchSettings(ctx, permalink)
	if err != nil {
		return DisplaySettings{}, c.friendly(err, permalink)
	}
	return readDisplay(form.values)
}

// UpdateDisplaySettings は現在の表示設定を edit で書き換えて保存し、保存後の設定を返す。
// エンジンの設定は変更しない。
func (c *Client) UpdateDisplaySettings(ctx context.Context, permalink string, edit func(*DisplaySettings)) (DisplaySettings, error) {
	page, form, err := c.fetchSettings(ctx, permalink)
	if err != nil {
		return DisplaySettings{}, c.friendly(err, permalink)
	}
	cur, err := readDisplay(form.values)
	if err != nil {
		return DisplaySettings{}, err
	}
	want := cur
	edit(&want)
	if want == cur {
		return cur, nil
	}
	if want.MemoryMB != cur.MemoryMB {
		if err := checkMemory(page.body, want.MemoryMB); err != nil {
			return DisplaySettings{}, err
		}
	}
	writeDisplay(form.values, cur, want)
	form.values.Set(fieldEngineVersion, form.current.Version)

	pageURL := c.settingsURL(permalink, "webgl_info")
	if err := c.saveForm(ctx, form.action, form.values, pageURL, page); err != nil {
		return DisplaySettings{}, err
	}
	// 入力エラーでも 200 で画面が返ることがあるため、保存されたことを読み直して確かめる。
	_, saved, err := c.fetchSettings(ctx, permalink)
	if err != nil {
		return DisplaySettings{}, c.friendly(err, permalink)
	}
	got, err := readDisplay(saved.values)
	if err != nil {
		return DisplaySettings{}, err
	}
	if got != want || saved.current != form.current {
		return DisplaySettings{}, fmt.Errorf("設定が指定どおりに保存されませんでした。\n  %s を開いて確認してください", pageURL)
	}
	return got, nil
}

func readDisplay(v neturl.Values) (DisplaySettings, error) {
	for _, name := range []string{fieldWidth, fieldHeight, fieldWindowFit, fieldHowTo, fieldMemory, fieldPixelated, fieldMobile} {
		if !v.Has(name) {
			return DisplaySettings{}, errSettingsChanged
		}
	}
	size := func(name string) (int, error) {
		s := strings.TrimSpace(v.Get(name))
		if s == "" {
			return 0, nil
		}
		return strconv.Atoi(s)
	}
	width, err1 := size(fieldWidth)
	height, err2 := size(fieldHeight)
	memory, err3 := strconv.Atoi(v.Get(fieldMemory))
	if err1 != nil || err2 != nil || err3 != nil {
		return DisplaySettings{}, errSettingsChanged
	}
	return DisplaySettings{
		Width: width, Height: height,
		Fit:      WindowFit(v.Get(fieldWindowFit)),
		HowTo:    unixLines(v.Get(fieldHowTo)),
		MemoryMB: memory >> 20,
		// チェックボックスは、同じ名前の hidden (0) に続けて 1 が送られるとオンになる。
		Pixelated: slices.Contains(v[fieldPixelated], "1"),
		Mobile:    slices.Contains(v[fieldMobile], "1"),
	}, nil
}

// writeDisplay は変わった項目だけを書き換える。
func writeDisplay(v neturl.Values, cur, want DisplaySettings) {
	size := func(n int) string {
		if n == 0 {
			return ""
		}
		return strconv.Itoa(n)
	}
	check := func(on bool) []string {
		if on {
			return []string{"0", "1"}
		}
		return []string{"0"}
	}
	if want.Width != cur.Width {
		v.Set(fieldWidth, size(want.Width))
	}
	if want.Height != cur.Height {
		v.Set(fieldHeight, size(want.Height))
	}
	if want.Fit != cur.Fit {
		v.Set(fieldWindowFit, string(want.Fit))
	}
	v.Set(fieldHowTo, formLines(want.HowTo))
	if want.MemoryMB != cur.MemoryMB {
		v.Set(fieldMemory, strconv.Itoa(want.MemoryMB<<20))
	}
	v[fieldPixelated] = check(want.Pixelated)
	v[fieldMobile] = check(want.Mobile)
}

// checkMemory は unityroom で選べるメモリサイズかを確かめる。
func checkMemory(body []byte, mb int) error {
	var sizes []string
	for n := range findSettingsForm(body, "webgl_info").Descendants() {
		if n.Type != html.ElementNode || n.Data != "select" || attr(n, "name") != fieldMemory {
			continue
		}
		values, _ := readSelect(n)
		for _, v := range values {
			b, err := strconv.Atoi(v)
			if err != nil {
				continue
			}
			if b>>20 == mb {
				return nil
			}
			sizes = append(sizes, strconv.Itoa(b>>20))
		}
	}
	return fmt.Errorf("メモリサイズ %dMB は選べません。選べる値 (MB): %s", mb, strings.Join(sizes, " / "))
}

// GameplayPolicy は実況ポリシー。
type GameplayPolicy struct {
	Kind string // PolicyOK など。空なら未設定
	Text string // カスタムポリシーの内容
}

const (
	PolicyOK     = "ok"
	PolicyNG     = "ng"
	PolicyCustom = "custom"
)

func (c *Client) fetchGameplay(ctx context.Context, permalink string) (*fetchedPage, *html.Node, neturl.Values, error) {
	page, err := c.getPage(ctx, c.settingsURL(permalink, "gameplay"))
	if err != nil {
		return nil, nil, nil, c.friendly(err, permalink)
	}
	node := findSettingsForm(page.body, "gameplay")
	if node == nil {
		return nil, nil, nil, errGameplayChanged
	}
	values := formValues(node, nil)
	if values.Get("authenticity_token") == "" || !values.Has(fieldPolicyText) {
		return nil, nil, nil, errGameplayChanged
	}
	return page, node, values, nil
}

func readPolicy(v neturl.Values) GameplayPolicy {
	return GameplayPolicy{Kind: v.Get(fieldPolicy), Text: unixLines(v.Get(fieldPolicyText))}
}

// GameplayPolicy は現在の実況ポリシーを返す。
func (c *Client) GameplayPolicy(ctx context.Context, permalink string) (GameplayPolicy, error) {
	_, _, values, err := c.fetchGameplay(ctx, permalink)
	if err != nil {
		return GameplayPolicy{}, err
	}
	return readPolicy(values), nil
}

// SetGameplayPolicy は実況ポリシーを設定する。
// カスタム以外では Text を使わず、unityroom に保存されている内容をそのまま残す。
func (c *Client) SetGameplayPolicy(ctx context.Context, permalink string, p GameplayPolicy) error {
	page, node, values, err := c.fetchGameplay(ctx, permalink)
	if err != nil {
		return err
	}
	cur := readPolicy(values)
	if p.Kind != PolicyCustom {
		p.Text = cur.Text
	} else if strings.TrimSpace(p.Text) == "" {
		return errors.New("カスタムポリシーの内容を指定してください")
	}
	p.Text = unixLines(p.Text)
	if p == cur {
		return nil
	}
	values.Set(fieldPolicy, p.Kind)
	values.Set(fieldPolicyText, formLines(p.Text))
	pageURL := c.settingsURL(permalink, "gameplay")
	if err := c.saveForm(ctx, attr(node, "action"), values, pageURL, page); err != nil {
		return err
	}
	saved, err := c.GameplayPolicy(ctx, permalink)
	if err != nil {
		return err
	}
	if saved != p {
		return fmt.Errorf("実況ポリシーが指定どおりに保存されませんでした。\n  %s を開いて確認してください", pageURL)
	}
	return nil
}

// saveForm は設定フォームを送信する。入力エラーが表示されたら、その理由を返す。
func (c *Client) saveForm(ctx context.Context, action string, values neturl.Values, pageURL string, page *fetchedPage) error {
	resp, err := c.submitForm(ctx, action, values, pageURL, page.jar)
	if err != nil {
		return fmt.Errorf("設定の送信に失敗しました: %w", err)
	}
	if reasons := invalidFeedback(resp.body); len(reasons) > 0 {
		return fmt.Errorf("設定を保存できませんでした:\n  - %s", strings.Join(reasons, "\n  - "))
	}
	if resp.status < 200 || resp.status >= 400 {
		return fmt.Errorf("設定を保存できませんでした (status=%d)。\n  %s を開いて設定してください", resp.status, pageURL)
	}
	return nil
}

// formLines はブラウザと同じく、フォームで送る文章の改行を CRLF にする。
func formLines(s string) string { return strings.ReplaceAll(unixLines(s), "\n", "\r\n") }

func unixLines(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }

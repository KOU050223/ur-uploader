package unityroom

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

// 「Webビルド設定」フォームの項目名。
const (
	fieldEngine        = "webgl_binary[engine]"
	fieldEngineVersion = "webgl_binary[engine_version]"
)

// errSettingsChanged は設定画面が想定した構造でないことを表す。
var errSettingsChanged = errors.New(
	"Webビルド設定のフォームを読み取れません。unityroom側の仕様変更の可能性があります")

// EngineSetting は unityroom 側のエンジン設定。Version が空なら未選択。
type EngineSetting struct {
	Engine  string
	Version string
}

// settingsForm は「Webビルド設定」フォームの現在の内容。
type settingsForm struct {
	action string
	// values はブラウザで「更新」を押したときに送られる値。エンジンのバージョンは含まない。
	values neturl.Values
	// versions はエンジンごとに選択できるバージョン。
	versions map[string][]string
	current  EngineSetting
}

// EngineSetting は現在のエンジン設定を返す。
func (c *Client) EngineSetting(ctx context.Context, permalink string) (EngineSetting, error) {
	_, form, err := c.fetchSettings(ctx, permalink)
	if err != nil {
		return EngineSetting{}, c.friendly(err, permalink)
	}
	return form.current, nil
}

// SetEngine は unityroom 側のエンジンとバージョンを設定し、選ばれたバージョンを返す。
//
// version はエンジンのバージョン（例: 6000.7.1f1、4.7.1）で、unityroom の選択肢に読み替える。
// フォームには表示サイズや操作方法なども含まれるため、それらは現在の値のまま送る。
func (c *Client) SetEngine(ctx context.Context, permalink, engine, version string) (string, error) {
	page, form, err := c.fetchSettings(ctx, permalink)
	if err != nil {
		return "", c.friendly(err, permalink)
	}
	choice, err := matchVersion(engine, version, form.versions[engine])
	if err != nil {
		return "", err
	}
	want := EngineSetting{Engine: engine, Version: choice}
	if form.current == want {
		return choice, nil
	}

	form.values.Set(fieldEngine, engine)
	form.values.Set(fieldEngineVersion, choice)
	pageURL := c.settingsURL(permalink, "webgl_info")
	req, err := c.newRequest(ctx, http.MethodPost, c.base+form.action, strings.NewReader(form.values.Encode()), page.jar)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", c.base)
	req.Header.Set("Referer", pageURL)
	resp, err := c.page.Do(req)
	if err != nil {
		return "", fmt.Errorf("エンジン設定の送信に失敗しました: %w", err)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return "", fmt.Errorf("エンジンを設定できませんでした (status=%d)。\n"+
			"  %s を開いて設定してください", resp.StatusCode, pageURL)
	}

	// 入力エラーでも 200 で画面が返ることがあるため、保存されたことを読み直して確かめる。
	_, saved, err := c.fetchSettings(ctx, permalink)
	if err != nil {
		return "", c.friendly(err, permalink)
	}
	if saved.current != want {
		return "", fmt.Errorf("エンジンの設定が保存されませんでした。\n"+
			"  %s を開いて設定してください", pageURL)
	}
	return choice, nil
}

func (c *Client) fetchSettings(ctx context.Context, permalink string) (*fetchedPage, *settingsForm, error) {
	p, err := c.getPage(ctx, c.settingsURL(permalink, "webgl_info"))
	if err != nil {
		return nil, nil, err
	}
	form, err := parseSettingsForm(p.body)
	if err != nil {
		return nil, nil, err
	}
	return p, form, nil
}

// parseSettingsForm は「Webビルド設定」フォームを読み取る。
func parseSettingsForm(body []byte) (*settingsForm, error) {
	node := findSettingsForm(body, "webgl_info")
	if node == nil {
		return nil, errSettingsChanged
	}
	form := &settingsForm{action: attr(node, "action"), versions: map[string][]string{}}
	selected := map[string]string{}
	form.values = formValues(node, func(sel *html.Node, name string) bool {
		if name != fieldEngineVersion {
			return false
		}
		// バージョンの選択欄はエンジンごとに同じ名前で並んでいる。
		engine := engineOnly(sel)
		form.versions[engine], selected[engine] = readSelect(sel)
		return true
	})

	engine := form.values.Get(fieldEngine)
	if form.values.Get("authenticity_token") == "" || engine == "" ||
		len(form.versions[EngineUnity]) == 0 || len(form.versions[EngineGodot]) == 0 {
		return nil, errSettingsChanged
	}
	form.current = EngineSetting{Engine: engine, Version: selected[engine]}
	return form, nil
}

// findSettingsForm は設定画面 page のフォームを探す。無ければ nil。
func findSettingsForm(body []byte, page string) *html.Node {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil
	}
	for n := range doc.Descendants() {
		// 送信先はログイン情報を送る相手なので、unityroom 内のパスに限る。
		if action := attr(n, "action"); n.Type == html.ElementNode && n.Data == "form" &&
			strings.HasPrefix(action, "/games/") && strings.HasSuffix(action, "/settings/"+page) {
			return n
		}
	}
	return nil
}

// formValues はフォームの現在の値を集める。
//
// 送り漏らした項目は既定値に戻ってしまうおそれがあるため、項目を決め打ちせず、
// ブラウザがフォームを送信するときと同じ規則ですべて集める。ファイルは含まない。
// skipSelect が真を返した選択欄は含めない（nil ならすべて含める）。
func formValues(form *html.Node, skipSelect func(sel *html.Node, name string) bool) neturl.Values {
	values := neturl.Values{}
	for n := range form.Descendants() {
		name := attr(n, "name")
		if n.Type != html.ElementNode || name == "" || hasAttr(n, "disabled") {
			continue
		}
		switch n.Data {
		case "input":
			switch attr(n, "type") {
			case "submit", "button", "image", "reset", "file":
				continue
			case "radio", "checkbox":
				if !hasAttr(n, "checked") {
					continue
				}
			}
			values.Add(name, attr(n, "value"))
		case "textarea":
			// ブラウザは改行を CRLF にして送る。
			text := strings.ReplaceAll(textOf(n), "\r\n", "\n")
			values.Add(name, strings.ReplaceAll(text, "\n", "\r\n"))
		case "select":
			if skipSelect != nil && skipSelect(n, name) {
				continue
			}
			_, value := readSelect(n)
			values.Add(name, value)
		}
	}
	return values
}

// readSelect は選択肢（「未選択」を除く）と、選択中の値を返す。
func readSelect(sel *html.Node) (options []string, value string) {
	first := true
	for n := range sel.Descendants() {
		if n.Type != html.ElementNode || n.Data != "option" {
			continue
		}
		v := attr(n, "value")
		if v != "" {
			options = append(options, v)
		}
		// 選択中のものが無ければ、ブラウザは先頭の選択肢を送る。
		if first || hasAttr(n, "selected") {
			value = v
		}
		first = false
	}
	return options, value
}

// engineOnly は、その項目がどのエンジン専用かを返す。
func engineOnly(n *html.Node) string {
	for p := range n.Ancestors() {
		if v := attr(p, "data-engine-only"); v != "" {
			return v
		}
	}
	return ""
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func hasAttr(n *html.Node, key string) bool {
	return slices.ContainsFunc(n.Attr, func(a html.Attribute) bool { return a.Key == key })
}

func textOf(n *html.Node) string {
	var b strings.Builder
	for d := range n.Descendants() {
		if d.Type == html.TextNode {
			b.WriteString(d.Data)
		}
	}
	return b.String()
}

var versionRe = regexp.MustCompile(`^(\d+)\.(\d+)(?:\.(\d+|x))?`)

// matchVersion はエンジンのバージョンに対応する unityroom の選択肢を返す。
// 近いバージョンで代用すると動かないことがあるため、対応するものが無ければエラーにする。
func matchVersion(engine, version string, options []string) (string, error) {
	m := versionRe.FindStringSubmatch(version)
	if m == nil {
		return "", fmt.Errorf("エンジンのバージョンを読み取れません: %q", version)
	}
	want := m[1] + "." + m[2]
	if engine == EngineUnity {
		want += ".x" // 6000.7.1f1 → 6000.7.x
	} else if m[3] != "" {
		want += "." + m[3]
	} else {
		want += ".0" // Godot の x.y.0 は「4.7」と表記される
	}
	if !slices.Contains(options, want) {
		return "", fmt.Errorf("unityroom は %s %s に対応していません。\n  選択できるバージョン: %s",
			engine, version, strings.Join(options, ", "))
	}
	return want, nil
}

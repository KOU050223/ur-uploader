package unityroom

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	neturl "net/url"
	"strings"
	"testing"
)

// settingsPage は実際の設定画面を簡略化したもの。
func settingsPage(engine, version string) string {
	mark := func(on bool, s string) string {
		if on {
			return s
		}
		return ""
	}
	options := func(e string, versions ...string) string {
		var b strings.Builder
		b.WriteString(`<option value="">未選択</option>`)
		for _, v := range versions {
			fmt.Fprintf(&b, `<option %s value="%s">%s</option>`, mark(e == engine && v == version, `selected="selected"`), v, v)
		}
		return b.String()
	}
	return `<form action="/logout" method="post"><input type="hidden" name="authenticity_token" value="WRONG"></form>
<form action="/games/x/settings/webgl_info" method="post">
<input type="hidden" name="_method" value="patch"><input type="hidden" name="authenticity_token" value="T&amp;1">
<input type="radio" value="unity" ` + mark(engine == "unity", "checked") + ` name="webgl_binary[engine]">
<input type="radio" value="godot" ` + mark(engine == "godot", "checked") + ` name="webgl_binary[engine]">
<div data-engine-only="godot"><select name="webgl_binary[engine_version]">` + options("godot", "4.7.1", "4.7.0") + `</select></div>
<div data-engine-only="unity"><select name="webgl_binary[engine_version]">` + options("unity", "6000.7.x", "6000.3.x") + `</select></div>
<input type="text" name="webgl_binary[width]" value="1280">
<textarea name="webgl_binary[howto]">
移動: WASD
決定: A&amp;B</textarea>
<select name="webgl_binary[memory_size]"><option value="16">16</option><option selected value="256">256</option></select>
<input name="webgl_binary[render_pixelated]" type="hidden" value="0"><input type="checkbox" value="1" checked name="webgl_binary[render_pixelated]">
<input name="webgl_binary[works_on_mobile]" type="hidden" value="0"><input type="checkbox" value="1" name="webgl_binary[works_on_mobile]">
<input type="submit" name="commit" value="更新"></form>`
}

// settingsServer は保存できる設定画面を模す。posts に送信内容を記録する。
func settingsServer(t *testing.T, cur *EngineSetting, save bool, posts *[]neturl.Values) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			if c, err := r.Cookie("_session"); err != nil || c.Value != "new" {
				t.Errorf("画面取得時のセッションを引き継いでいない: %v", err)
			}
			r.ParseForm()
			*posts = append(*posts, r.PostForm)
			if save {
				*cur = EngineSetting{r.PostForm.Get(fieldEngine), r.PostForm.Get(fieldEngineVersion)}
			}
			w.Header().Set("Location", "/")
			w.WriteHeader(http.StatusFound)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "_session", Value: "new"})
		w.Write([]byte(settingsPage(cur.Engine, cur.Version)))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestSetEngine_ほかの設定を保ったまま送る(t *testing.T) {
	cur := EngineSetting{Engine: EngineGodot, Version: "4.7.0"}
	var posts []neturl.Values
	c := newTestClient(settingsServer(t, &cur, true, &posts).URL)

	got, err := c.SetEngine(t.Context(), "x", EngineUnity, "6000.7.1f1")
	if err != nil || got != "6000.7.x" {
		t.Fatalf("got %q, err %v", got, err)
	}
	want := neturl.Values{
		"_method":                        {"patch"},
		"authenticity_token":             {"T&1"},
		fieldEngine:                      {"unity"},
		fieldEngineVersion:               {"6000.7.x"},
		"webgl_binary[width]":            {"1280"},
		"webgl_binary[howto]":            {"移動: WASD\r\n決定: A&B"},
		"webgl_binary[memory_size]":      {"256"},
		"webgl_binary[render_pixelated]": {"0", "1"},
		"webgl_binary[works_on_mobile]":  {"0"},
	}
	if len(posts) != 1 || posts[0].Encode() != want.Encode() {
		t.Errorf("送信内容:\n got %v\nwant %v", posts, want)
	}

	// 同じ設定なら送信しない。
	if _, err := c.SetEngine(t.Context(), "x", EngineUnity, "6000.7.9f1"); err != nil || len(posts) != 1 {
		t.Errorf("設定済みなのに送信した: %d件, err %v", len(posts), err)
	}
}

func TestSetEngine_保存されなければ失敗にする(t *testing.T) {
	cur := EngineSetting{Engine: EngineUnity}
	var posts []neturl.Values
	c := newTestClient(settingsServer(t, &cur, false, &posts).URL)
	if _, err := c.SetEngine(t.Context(), "x", EngineUnity, "6000.7.1f1"); err == nil || !strings.Contains(err.Error(), "保存されません") {
		t.Errorf("err = %v", err)
	}
}

func TestSetEngine_非対応のバージョンは送信しない(t *testing.T) {
	cur := EngineSetting{Engine: EngineUnity}
	var posts []neturl.Values
	c := newTestClient(settingsServer(t, &cur, true, &posts).URL)
	if _, err := c.SetEngine(t.Context(), "x", EngineUnity, "6000.9.0f1"); err == nil || !strings.Contains(err.Error(), "6000.7.x") {
		t.Errorf("選択肢の案内を期待したが: %v", err)
	}
	if len(posts) != 0 {
		t.Error("非対応なのに送信した")
	}
}

func TestParseSettingsForm_想定外の画面を拒否する(t *testing.T) {
	for _, body := range []string{
		`<p>別の画面</p>`,
		`<form action="/games/x/settings/webgl_info"></form>`,
		strings.Replace(settingsPage("unity", ""), `"/games/x/`, `"https://example.com/games/x/`, 1),
	} {
		if _, err := parseSettingsForm([]byte(body)); err != errSettingsChanged {
			t.Errorf("err = %v", err)
		}
	}
}

func TestMatchVersion(t *testing.T) {
	godot := []string{"4.7.1", "4.7.0"}
	for in, want := range map[string]string{"4.7.1": "4.7.1", "4.7": "4.7.0"} {
		if got, err := matchVersion(EngineGodot, in, godot); err != nil || got != want {
			t.Errorf("%s: got %q, err %v", in, got, err)
		}
	}
	if got, err := matchVersion(EngineGodot, "4.7.2", godot); err == nil {
		t.Errorf("近いバージョンで代用した: %q", got)
	}
}

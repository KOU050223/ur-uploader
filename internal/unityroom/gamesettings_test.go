package unityroom

import (
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	neturl "net/url"
	"slices"
	"strings"
	"testing"
)

// formServer は、送られた値を保存して次の表示に反映する設定画面を模す。
type formServer struct {
	v     neturl.Values // 保存されている値
	posts []neturl.Values
	drop  bool   // 真なら保存しない
	fail  string // 空でなければ、この理由の入力エラーを 200 で返す
}

func (s *formServer) start(t *testing.T) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			r.ParseForm()
			s.posts = append(s.posts, r.PostForm)
			if s.fail != "" {
				fmt.Fprintf(w, `<small class="invalid-feedback"><div>%s</div></small>`, s.fail)
				return
			}
			if !s.drop {
				s.v = r.PostForm
			}
			w.WriteHeader(http.StatusFound)
			return
		}
		on := func(name, value, mark string) string {
			if slices.Contains(s.v[name], value) {
				return mark
			}
			return ""
		}
		page := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		fmt.Fprintf(w, `<form action="%s" method="post"><input type="hidden" name="_method" value="patch"><input type="hidden" name="authenticity_token" value="T">`, r.URL.Path)
		if page == "gameplay" {
			for _, k := range []string{PolicyOK, PolicyNG, PolicyCustom} {
				fmt.Fprintf(w, `<input type="radio" name="%s" value="%s" %s>`, fieldPolicy, k, on(fieldPolicy, k, "checked"))
			}
			fmt.Fprintf(w, "<textarea name=\"%s\">\n%s</textarea></form>", fieldPolicyText, html.EscapeString(s.v.Get(fieldPolicyText)))
			return
		}
		for _, e := range []string{"unity", "godot"} {
			fmt.Fprintf(w, `<input type="radio" name="%s" value="%s" %s>`, fieldEngine, e, on(fieldEngine, e, "checked"))
		}
		fmt.Fprintf(w, `<div data-engine-only="godot"><select name="%[1]s"><option value="">-</option><option value="4.7.1">4.7.1</option></select></div>
<div data-engine-only="unity"><select name="%[1]s"><option value="">-</option><option value="6000.7.x" %[2]s>6000.7.x</option></select></div>`,
			fieldEngineVersion, on(fieldEngineVersion, "6000.7.x", "selected"))
		for _, n := range []string{fieldWidth, fieldHeight} {
			fmt.Fprintf(w, `<input type="text" name="%s" value="%s">`, n, s.v.Get(n))
		}
		for _, f := range []string{"none", "contain", "fill"} {
			fmt.Fprintf(w, `<input type="radio" name="%s" value="%s" %s>`, fieldWindowFit, f, on(fieldWindowFit, f, "checked"))
		}
		fmt.Fprintf(w, "<textarea name=\"%s\">\n%s</textarea><select name=\"%s\">", fieldHowTo, html.EscapeString(s.v.Get(fieldHowTo)), fieldMemory)
		for _, m := range []string{"268435456", "536870912"} {
			fmt.Fprintf(w, `<option value="%s" %s>x</option>`, m, on(fieldMemory, m, "selected"))
		}
		fmt.Fprint(w, `</select>`)
		for _, n := range []string{fieldPixelated, fieldMobile} {
			fmt.Fprintf(w, `<input type="hidden" name="%[1]s" value="0"><input type="checkbox" name="%[1]s" value="1" %[2]s>`, n, on(n, "1", "checked"))
		}
		fmt.Fprint(w, `</form>`)
	}))
	t.Cleanup(srv.Close)
	return newTestClient(srv.URL)
}

func initialDisplay() neturl.Values {
	return neturl.Values{
		fieldEngine: {"unity"}, fieldEngineVersion: {"6000.7.x"}, fieldWidth: {""}, fieldHeight: {"700"},
		fieldWindowFit: {"contain"}, fieldHowTo: {"移動: WASD\r\n決定: A&B"}, fieldMemory: {"268435456"},
		fieldPixelated: {"0", "1"}, fieldMobile: {"0"},
	}
}

func TestUpdateDisplaySettings_指定した項目だけを変える(t *testing.T) {
	s := &formServer{v: initialDisplay()}
	c := s.start(t)

	if _, err := c.UpdateDisplaySettings(t.Context(), "x", func(d *DisplaySettings) {}); err != nil || len(s.posts) != 0 {
		t.Fatalf("変更が無いのに送信した: %v, err %v", s.posts, err)
	}
	if _, err := c.UpdateDisplaySettings(t.Context(), "x", func(d *DisplaySettings) { d.Width = 960 }); err != nil {
		t.Fatal(err)
	}
	want := initialDisplay()
	want.Set(fieldWidth, "960")
	want.Set("_method", "patch")
	want.Set("authenticity_token", "T")
	if s.posts[0].Encode() != want.Encode() {
		t.Errorf("送信内容:\n got %v\nwant %v", s.posts[0], want)
	}

	all := DisplaySettings{Width: 0, Height: 540, Fit: FitFill, HowTo: "1行目\n<2行目>", MemoryMB: 512, Mobile: true}
	got, err := c.UpdateDisplaySettings(t.Context(), "x", func(d *DisplaySettings) { *d = all })
	if err != nil || got != all {
		t.Errorf("got %+v, err %v", got, err)
	}
	if s.v.Get(fieldEngineVersion) != "6000.7.x" {
		t.Errorf("エンジンの設定が変わった: %v", s.v)
	}
}

func TestUpdateDisplaySettings_失敗を成功と取り違えない(t *testing.T) {
	edit := func(d *DisplaySettings) { d.Width = 1 }
	s := &formServer{v: initialDisplay(), drop: true}
	if _, err := s.start(t).UpdateDisplaySettings(t.Context(), "x", edit); err == nil {
		t.Error("保存されていないのに成功にした")
	}
	s = &formServer{v: initialDisplay(), fail: "小さすぎます"}
	if _, err := s.start(t).UpdateDisplaySettings(t.Context(), "x", edit); err == nil || !strings.Contains(err.Error(), "小さすぎます") {
		t.Errorf("err = %v", err)
	}
	s = &formServer{v: initialDisplay()}
	_, err := s.start(t).UpdateDisplaySettings(t.Context(), "x", func(d *DisplaySettings) { d.MemoryMB = 300 })
	if err == nil || !strings.Contains(err.Error(), "256 / 512") || len(s.posts) != 0 {
		t.Errorf("選べないメモリサイズ: err = %v, 送信 = %v", err, s.posts)
	}
}

func TestSetGameplayPolicy(t *testing.T) {
	s := &formServer{v: neturl.Values{fieldPolicyText: {""}}}
	c := s.start(t)
	custom := GameplayPolicy{Kind: PolicyCustom, Text: "収益化は禁止\nネタバレ注意"}
	for _, p := range []GameplayPolicy{{Kind: PolicyOK}, custom, {Kind: PolicyNG}} {
		if err := c.SetGameplayPolicy(t.Context(), "x", p); err != nil {
			t.Fatal(err)
		}
		if s.v.Get(fieldPolicy) != p.Kind {
			t.Errorf("保存された値 = %v, want %s", s.v, p.Kind)
		}
	}
	// カスタムの文章は、別のポリシーに変えても消さない。
	if got, _ := c.GameplayPolicy(t.Context(), "x"); got.Text != custom.Text {
		t.Errorf("text = %q", got.Text)
	}
	n := len(s.posts)
	if err := c.SetGameplayPolicy(t.Context(), "x", GameplayPolicy{Kind: PolicyCustom, Text: " "}); err == nil {
		t.Error("内容の無いカスタムポリシーを受理した")
	}
	if err := c.SetGameplayPolicy(t.Context(), "x", GameplayPolicy{Kind: PolicyNG}); err != nil || len(s.posts) != n {
		t.Errorf("同じ設定なのに送信した: err %v", err)
	}
}

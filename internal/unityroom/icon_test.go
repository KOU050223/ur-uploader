package unityroom

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	neturl "net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// iconSamples は対応する全形式の画像を作る。GIF はアニメーション。
func iconSamples(t *testing.T) map[string][]byte {
	t.Helper()
	img := image.NewPaletted(image.Rect(0, 0, 4, 4), color.Palette{color.Black, color.White})
	var j, g, p bytes.Buffer
	for _, err := range []error{
		jpeg.Encode(&j, img, nil),
		gif.EncodeAll(&g, &gif.GIF{Image: []*image.Paletted{img, img}, Delay: []int{10, 10}}),
		png.Encode(&p, img),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	return map[string][]byte{"image/jpeg": j.Bytes(), "image/gif": g.Bytes(), "image/png": p.Bytes()}
}

func TestLoadIcon(t *testing.T) {
	dir := t.TempDir()
	samples := iconSamples(t)
	// 大文字の拡張子や、中身と違う拡張子でも、中身の形式として扱う。
	for name, want := range map[string]string{
		"a.jpg": "image/jpeg", "a.jpeg": "image/jpeg", "A.JPG": "image/jpeg",
		"b.gif": "image/gif", "c.PNG": "image/png", "gif-named.png": "image/gif", "noext": "image/png",
	} {
		sub := filepath.Join(dir, want[len("image/"):])
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		icon, err := LoadIcon(writeFile(t, sub, name, string(samples[want])))
		if err != nil || icon.ContentType != want || !bytes.Equal(icon.data, samples[want]) {
			t.Errorf("%s: %+v, err %v", name, icon, err)
		}
	}

	pad := func(n int) string {
		return string(samples["image/png"]) + strings.Repeat("x", n-len(samples["image/png"]))
	}
	if _, err := LoadIcon(writeFile(t, dir, "max.png", pad(maxIconSize))); err != nil {
		t.Errorf("512KB ちょうどを拒否した: %v", err)
	}
	for name, tc := range map[string]struct{ content, want string }{
		"big.png":  {pad(maxIconSize + 1), "513KB"},
		"a.webp":   {"RIFF\x00\x00\x00\x00WEBPVP8 ", "対応していない形式"},
		"fake.png": {"テキスト", "対応していない形式"},
		"zero.png": {"", "対応していない形式"},
	} {
		if _, err := LoadIcon(writeFile(t, dir, name, tc.content)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if _, err := LoadIcon(dir); err == nil {
		t.Error("ディレクトリを受理した")
	}
}

// infoServer は基本情報の設定画面を模す。save が偽なら保存に失敗する。
func infoServer(t *testing.T, save bool, onPost func(*http.Request)) *httptest.Server {
	t.Helper()
	icon := "/assets/no_image_square-abc.jpg"
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			if c, err := r.Cookie("_session"); err != nil || c.Value != "new" {
				t.Errorf("画面取得時のセッションを引き継いでいない: %v", err)
			}
			onPost(r)
			if save {
				n++
				icon = fmt.Sprintf("https://example.com/icon/1/icon.png?h=%d", n)
			}
			w.Header().Set("Location", "/")
			w.WriteHeader(http.StatusFound)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "_session", Value: "new"})
		fmt.Fprintf(w, `<img alt="作者" src="https://example.com/icon/9/user.png">
<img alt="A &amp; B" loading="lazy" src="%s">
<form action="/games/x/settings/info" enctype="multipart/form-data" method="post">
<input type="hidden" name="_method" value="patch"><input type="hidden" name="authenticity_token" value="T">
<input type="file" name="game[filename]">
<input type="text" name="game[title]" value="A &amp; B">
<textarea name="game[introduction]">
1行目
2行目</textarea>
<select name="game[estimated_playtime]"><option value="">-</option><option selected value="10">10</option></select>
<input type="submit" name="commit" value="更新"></form>`, icon)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestSetIcon_全形式を元のデータのまま送る(t *testing.T) {
	var got []byte
	var gotType, gotName string
	var fields neturl.Values
	c := newTestClient(infoServer(t, true, func(r *http.Request) {
		f, h, err := r.FormFile("game[filename]")
		if err != nil {
			t.Error(err)
			return
		}
		defer f.Close()
		got, _ = io.ReadAll(f)
		gotType, gotName, fields = h.Header.Get("Content-Type"), h.Filename, r.MultipartForm.Value
	}).URL)

	wantFields := neturl.Values{
		"_method":                  {"patch"},
		"authenticity_token":       {"T"},
		"game[title]":              {"A & B"},
		"game[introduction]":       {"1行目\r\n2行目"},
		"game[estimated_playtime]": {"10"},
	}
	// 2件目以降は、設定済みのアイコンの置き換えになる。
	for contentType, data := range iconSamples(t) {
		icon, err := LoadIcon(writeFile(t, t.TempDir(), "手元の名前", string(data)))
		if err != nil {
			t.Fatal(err)
		}
		if err := c.SetIcon(t.Context(), "x", icon); err != nil {
			t.Fatalf("%s: %v", contentType, err)
		}
		if !bytes.Equal(got, data) || gotType != contentType || gotName != "icon"+iconExtensions[contentType] {
			t.Errorf("%s: type=%s name=%s 同一=%v", contentType, gotType, gotName, bytes.Equal(got, data))
		}
		if fields.Encode() != wantFields.Encode() {
			t.Errorf("%s: ほかの項目:\n got %v\nwant %v", contentType, fields, wantFields)
		}
	}
}

func TestSetIcon_保存されなければ失敗にする(t *testing.T) {
	c := newTestClient(infoServer(t, false, func(*http.Request) {}).URL)
	icon := &Icon{ContentType: "image/png", data: iconSamples(t)["image/png"]}
	if err := c.SetIcon(t.Context(), "x", icon); err == nil || !strings.Contains(err.Error(), "確認できません") {
		t.Errorf("err = %v", err)
	}
}

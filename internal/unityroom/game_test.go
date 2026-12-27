package unityroom

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	neturl "net/url"
	"strings"
	"testing"

	"github.com/KOU050223/ur-uploader/internal/auth"
)

const newGameForm = `<form action="/games" method="post"><input type="hidden" name="authenticity_token" value="T">
<input type="text" name="game[title]"><input type="text" name="game[permalink]">
<textarea name="game[introduction]"></textarea>
<select name="game[estimated_playtime]"><option value="">-</option><option value="10">10</option></select>
<input type="submit" name="commit" value="登録"></form>`

func TestCreateGame(t *testing.T) {
	var posts []neturl.Values
	respond := func(w http.ResponseWriter) {
		w.Header().Set("Location", "/games/my-game/settings")
		w.WriteHeader(http.StatusFound)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			http.SetCookie(w, &http.Cookie{Name: "_session", Value: "new"})
			w.Write([]byte(newGameForm))
			return
		}
		if c, err := r.Cookie("_session"); err != nil || c.Value != "new" || r.URL.Path != "/games" {
			t.Errorf("送信先かセッションが違う: %s %v", r.URL.Path, err)
		}
		r.ParseForm()
		posts = append(posts, r.PostForm)
		respond(w)
	}))
	defer srv.Close()
	c := newTestClient(srv.URL)
	game := NewGame{Permalink: "my-game_1", Title: "A & B", Introduction: "1\n2", Playtime: "10"}

	if err := c.CreateGame(t.Context(), game); err != nil {
		t.Fatal(err)
	}
	want := neturl.Values{
		"authenticity_token": {"T"}, "game[title]": {"A & B"}, "game[permalink]": {"my-game_1"},
		"game[introduction]": {"1\r\n2"}, "game[estimated_playtime]": {"10"},
	}
	if len(posts) != 1 || posts[0].Encode() != want.Encode() {
		t.Errorf("送信内容:\n got %v\nwant %v", posts, want)
	}

	// 入力エラーは 200 で返る。成功と取り違えず、理由を伝える。
	respond = func(w http.ResponseWriter) {
		w.Write([]byte(`<small class="invalid-feedback"><div>ゲーム固有IDはすでに存在します</div></small>` + newGameForm))
	}
	if err := c.CreateGame(t.Context(), game); err == nil || !strings.Contains(err.Error(), "すでに存在します") {
		t.Errorf("err = %v", err)
	}

	respond = func(w http.ResponseWriter) {
		w.Header().Set("Location", "https://unityroom.com/login")
		w.WriteHeader(http.StatusFound)
	}
	if err := c.CreateGame(t.Context(), game); err != auth.ErrSessionExpired {
		t.Errorf("未ログインを成功と取り違えた: %v", err)
	}

	posts = nil
	for _, g := range []NewGame{
		{Permalink: "My-Game", Title: "x"}, {Permalink: "a/b", Title: "x"}, {Permalink: "", Title: "x"},
		{Permalink: "ok", Title: " "},
	} {
		if err := c.CreateGame(t.Context(), g); err == nil {
			t.Errorf("受理した: %+v", g)
		}
	}
	if len(posts) != 0 {
		t.Error("不正な入力を送信した")
	}
}

// publishServer は公開設定の画面を模す。
func publishServer(t *testing.T, cur *PublishLevel, publicOK, save bool, posts *int) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			r.ParseForm()
			*posts++
			if r.PostForm.Get("_method") != "patch" || r.PostForm.Get("authenticity_token") != "T" {
				t.Errorf("送信内容: %v", r.PostForm)
			}
			if save {
				*cur = PublishLevel(r.PostForm.Get(fieldPublishLevel))
			}
			w.WriteHeader(http.StatusFound)
			return
		}
		fmt.Fprint(w, `<form action="/games/x/settings/publish" method="post"><input type="hidden" name="_method" value="patch"><input type="hidden" name="authenticity_token" value="T">`)
		for _, l := range []PublishLevel{PublishPrivate, PublishLimited, PublishPublic} {
			state := ""
			if l == *cur {
				state = "checked"
			}
			if l == PublishPublic && !publicOK {
				state += " disabled"
			}
			fmt.Fprintf(w, `<input type="radio" name="game[publish_level]" value="%s" %s>`, l, state)
		}
		if !publicOK {
			fmt.Fprint(w, `<ul><li>
<a href="/x">こちら</a>
から実況ポリシーを設定してください。</li></ul>`)
		}
		fmt.Fprint(w, `</form>`)
	}))
	t.Cleanup(srv.Close)
	return newTestClient(srv.URL)
}

func TestSetPublishLevel(t *testing.T) {
	cur, posts := PublishPrivate, 0
	c := publishServer(t, &cur, true, true, &posts)
	for _, l := range []PublishLevel{PublishLimited, PublishPublic, PublishPrivate} {
		if err := c.SetPublishLevel(t.Context(), "x", l); err != nil || cur != l {
			t.Errorf("%s: cur=%s err=%v", l, cur, err)
		}
	}
	if err := c.SetPublishLevel(t.Context(), "x", PublishPrivate); err != nil || posts != 3 {
		t.Errorf("同じ設定なのに送信した: %d回, err %v", posts, err)
	}
}

func TestSetPublishLevel_一般公開できなければ理由を伝えて送信しない(t *testing.T) {
	cur, posts := PublishLimited, 0
	c := publishServer(t, &cur, false, true, &posts)
	err := c.SetPublishLevel(t.Context(), "x", PublishPublic)
	if err == nil || !strings.Contains(err.Error(), "こちらから実況ポリシーを設定してください。") {
		t.Errorf("err = %v", err)
	}
	if posts != 0 || cur != PublishLimited {
		t.Error("選べない設定を送信した")
	}
}

func TestSetPublishLevel_保存されなければ失敗にする(t *testing.T) {
	cur, posts := PublishPublic, 0
	c := publishServer(t, &cur, true, false, &posts)
	if err := c.SetPublishLevel(t.Context(), "x", PublishPrivate); err == nil {
		t.Error("公開されたままなのに成功と伝えた")
	}
}

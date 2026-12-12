package unityroom

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KOU050223/ur-uploader/internal/auth"
)

func testCreds() *auth.Credentials {
	return &auth.Credentials{Cookies: []auth.Cookie{{Name: "remember_token", Value: "x"}}}
}

// newTestClient は base を httptest サーバーに向けた Client を作る。
func newTestClient(base string) *Client {
	c := New(testCreds())
	c.base = base
	return c
}

// escapeProps は JSON を data-props 属性として埋め込める形にする。
func escapeProps(v any) string {
	data, _ := json.Marshal(v)
	return `data-props="` + strings.ReplaceAll(string(data), `"`, "&quot;") + `"`
}

func godotTargets(uploadURL string) []Target {
	return []Target{{Key: "pck", FileExtension: ".pck", UploadURL: uploadURL, ContentType: "application/octet-stream"}}
}

func unityTargets(base string) []Target {
	return []Target{
		{Key: "loader", FileExtension: ".loader.js", UploadURL: base + "/up/loader", ContentType: "application/javascript"},
		{Key: "wasmframework", FileExtension: ".framework.js.gz", UploadURL: base + "/up/framework", ContentType: "application/javascript", ContentEncoding: "gzip"},
		{Key: "data", FileExtension: ".data.gz", UploadURL: base + "/up/data", ContentType: "application/octet-stream", ContentEncoding: "gzip"},
		{Key: "wasmcode", FileExtension: ".wasm.gz", UploadURL: base + "/up/wasm", ContentType: "application/wasm", ContentEncoding: "gzip"},
	}
}

// uploaderDiv はアップローダの要素を組み立てる。
func uploaderDiv(targets []Target, token string) string {
	return `<div ` + escapeProps(map[string]any{
		"targets":    targets,
		"uploadPath": "/games/x/settings/webgl_upload",
		"csrfToken":  token,
	}) + `></div>`
}

// 別コンポーネントの data-props。アップローダより先に現れる想定。
const otherProps = `data-props="{&quot;items&quot;:[],&quot;label&quot;:&quot;nav&quot;}"`

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestParseUploadProps_他のdata_propsを読み飛ばす(t *testing.T) {
	body := `<div ` + otherProps + `></div>` + uploaderDiv(godotTargets("https://example.com/up"), "TOKEN123")
	props, err := parseUploadProps([]byte(body))
	if err != nil {
		t.Fatalf("エラー: %v", err)
	}
	if props.CsrfToken != "TOKEN123" {
		t.Errorf("csrfToken = %q, want TOKEN123", props.CsrfToken)
	}
	if len(props.Targets) != 1 || props.Targets[0].Key != "pck" {
		t.Errorf("targets = %+v", props.Targets)
	}
}

func TestParseUploadProps_対象が無ければ設定を促す(t *testing.T) {
	_, err := parseUploadProps([]byte(uploaderDiv([]Target{}, "T")))
	if err == nil || !strings.Contains(err.Error(), "エンジン") {
		t.Errorf("エンジン設定を促すエラーを期待したが: %v", err)
	}
}

func TestParseUploadProps_エンジン未選択を仕様変更と誤認しない(t *testing.T) {
	// エンジン未選択のとき、アップローダは描画されず data-props が1つも無い。
	body := `<body class="pg_games-settings-webgl_uploads pg_games-settings-webgl_uploads_show">` +
		`<div class="el_alert el_alert__warning">先に Webビルド設定 にて選択してください。</div></body>`
	if _, err := parseUploadProps([]byte(body)); err != errEngineNotSelected {
		t.Errorf("errEngineNotSelected を期待したが: %v", err)
	}
}

func TestParseUploadProps_アップロード画面でなければ仕様変更を疑う(t *testing.T) {
	_, err := parseUploadProps([]byte(`<body class="pg_top"><div>まったく別の画面</div></body>`))
	if err == nil || !strings.Contains(err.Error(), "仕様変更") {
		t.Errorf("仕様変更を疑うエラーを期待したが: %v", err)
	}
}

func TestGetPage_未ログインを検出する(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusFound} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", "/login")
			w.WriteHeader(status)
		}))
		c := newTestClient(srv.URL)
		if _, err := c.Inspect(context.Background(), "x"); !errors.Is(err, auth.ErrNotLoggedIn) || err != auth.ErrSessionExpired {
			t.Errorf("status=%d: ErrNotLoggedIn を期待したが: %v", status, err)
		}
		srv.Close()
	}
}

func TestInspect_エンジンを判定する(t *testing.T) {
	var targets []Target
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(uploaderDiv(targets, "T")))
	}))
	defer srv.Close()
	c := newTestClient(srv.URL)

	for _, tc := range []struct {
		targets []Target
		want    string
	}{
		{godotTargets(srv.URL + "/up"), EngineGodot},
		{unityTargets(srv.URL), EngineUnity},
	} {
		targets = tc.targets
		info, err := c.Inspect(context.Background(), "x")
		if err != nil {
			t.Fatal(err)
		}
		if info.Engine != tc.want {
			t.Errorf("Engine = %q, want %q", info.Engine, tc.want)
		}
	}
}

func TestInspect_ゲームが無ければ分かりやすく伝える(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	_, err := newTestClient(srv.URL).Inspect(context.Background(), "nope")
	if err == nil || !strings.Contains(err.Error(), "ゲームが見つかりません: nope") {
		t.Errorf("err = %v", err)
	}
}

func TestUpload_ファイル不足なら送信前に中断する(t *testing.T) {
	var putCalled bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			putCalled = true
		}
		w.Write([]byte(uploaderDiv(godotTargets("http://"+r.Host+"/up"), "T")))
	}))
	defer srv.Close()

	err := newTestClient(srv.URL).Upload(context.Background(), "x", map[string]string{}, nil)
	if err == nil || !strings.Contains(err.Error(), "アップロードするファイルがありません") {
		t.Errorf("不足エラーを期待したが: %v", err)
	}
	if putCalled {
		t.Error("ファイル不足なのに PUT が実行された")
	}
}

func TestUpload_エンジン設定の食い違いを伝える(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// unityroom 側は Unity に設定されている。
		w.Write([]byte(uploaderDiv(unityTargets("http://"+r.Host), "T")))
	}))
	defer srv.Close()

	pck := writeFile(t, t.TempDir(), "Build.pck", "x")
	err := newTestClient(srv.URL).Upload(context.Background(), "x", map[string]string{"pck": pck}, nil)
	if err == nil || !strings.Contains(err.Error(), "エンジン設定（unity）とプロジェクト（godot）が一致しません") {
		t.Errorf("食い違いのエラーを期待したが: %v", err)
	}
}

func TestUpload_3ステップが正しい順で実行される(t *testing.T) {
	var steps []string
	var gotToken, gotType string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			steps = append(steps, "GET")
			http.SetCookie(w, &http.Cookie{Name: "_unity-room_session", Value: "updated"})
			w.Write([]byte(uploaderDiv(godotTargets("http://"+r.Host+"/up"), "TOKEN123")))
		case http.MethodPut:
			steps = append(steps, "PUT")
			gotType = r.Header.Get("Content-Type")
			w.WriteHeader(http.StatusCreated)
		case http.MethodPatch:
			steps = append(steps, "PATCH")
			gotToken = r.Header.Get("X-CSRF-Token")
			// セッションが引き継がれているかを確認する。
			if ck, err := r.Cookie("_unity-room_session"); err != nil || ck.Value != "updated" {
				t.Errorf("更新後のセッションが引き継がれていない: %v", err)
			}
			w.Header().Set("Location", "/done")
			w.WriteHeader(http.StatusFound) // 成功は 302
		}
	}))
	defer srv.Close()

	pck := writeFile(t, t.TempDir(), "Build.pck", "dummy")
	var lastDone, lastTotal int64
	err := newTestClient(srv.URL).Upload(context.Background(), "x", map[string]string{"pck": pck},
		func(_ string, done, total int64) { lastDone, lastTotal = done, total })
	if err != nil {
		t.Fatalf("エラー: %v", err)
	}

	if got := strings.Join(steps, ","); got != "GET,PUT,PATCH" {
		t.Errorf("順序 = %q, want GET,PUT,PATCH", got)
	}
	if gotToken != "TOKEN123" {
		t.Errorf("CSRFトークン = %q, want TOKEN123", gotToken)
	}
	if gotType != "application/octet-stream" {
		t.Errorf("Content-Type = %q", gotType)
	}
	if lastDone != 5 || lastTotal != 5 {
		t.Errorf("進捗 = %d/%d, want 5/5", lastDone, lastTotal)
	}
}

func TestUpload_Unityの4ファイルをヘッダ付きで送る(t *testing.T) {
	var mu sync.Mutex
	got := map[string][2]string{} // path -> {Content-Type, Content-Encoding}
	var patched bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			w.Write([]byte(uploaderDiv(unityTargets("http://"+r.Host), "T")))
		case http.MethodPut:
			io.Copy(io.Discard, r.Body)
			mu.Lock()
			got[r.URL.Path] = [2]string{r.Header.Get("Content-Type"), r.Header.Get("Content-Encoding")}
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		case http.MethodPatch:
			patched = true
			w.WriteHeader(http.StatusFound)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	files := map[string]string{
		"loader":        writeFile(t, dir, "b.loader.js", "l"),
		"wasmframework": writeFile(t, dir, "b.framework.js.gz", "f"),
		"data":          writeFile(t, dir, "b.data.gz", "d"),
		"wasmcode":      writeFile(t, dir, "b.wasm.gz", "w"),
	}
	if err := newTestClient(srv.URL).Upload(context.Background(), "x", files, nil); err != nil {
		t.Fatal(err)
	}
	want := map[string][2]string{
		"/up/loader":    {"application/javascript", ""},
		"/up/framework": {"application/javascript", "gzip"},
		"/up/data":      {"application/octet-stream", "gzip"},
		"/up/wasm":      {"application/wasm", "gzip"},
	}
	for p, w := range want {
		if got[p] != w {
			t.Errorf("%s: headers = %v, want %v", p, got[p], w)
		}
	}
	if !patched {
		t.Error("完了通知が送られていない")
	}
}

// presigned は指定時刻に発行された S3 形式の署名付きURLを作る。
func presigned(base string, issued time.Time) string {
	return base + "/up?X-Amz-Date=" + issued.UTC().Format("20060102T150405Z") + "&X-Amz-Expires=1800&X-Amz-Signature=s"
}

func TestUrlExpiry(t *testing.T) {
	issued := time.Date(2026, 12, 12, 10, 5, 51, 0, time.UTC)
	if got := urlExpiry(presigned("https://r2", issued)); !got.Equal(issued.Add(30 * time.Minute)) {
		t.Errorf("S3形式: %v", got)
	}
	if got := urlExpiry("https://s/up?temp_url_sig=a&temp_url_expires=1700000000"); got.Unix() != 1700000000 {
		t.Errorf("Swift形式: %v", got)
	}
	if got := urlExpiry("https://s/up"); !got.IsZero() {
		t.Errorf("期限なし: %v", got)
	}
}

func TestUpload_期限が近い署名付きURLは取り直す(t *testing.T) {
	base := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	clock := base
	now = func() time.Time { return clock }
	defer func() { now = time.Now }()

	var gets int
	var tokens []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			gets++
			// 呼ばれた時点の時刻で発行し、トークンも毎回変える。
			targets := unityTargets("http://" + r.Host)
			for i := range targets {
				targets[i].UploadURL = presigned("http://"+r.Host, clock)
			}
			w.Write([]byte(uploaderDiv(targets, "T"+string(rune('0'+gets)))))
		case http.MethodPut:
			io.Copy(io.Discard, r.Body)
			// 1ファイルの送信に29分かかったことにする。
			clock = clock.Add(29 * time.Minute)
			w.WriteHeader(http.StatusOK)
		case http.MethodPatch:
			tokens = append(tokens, r.Header.Get("X-CSRF-Token"))
			w.WriteHeader(http.StatusFound)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	files := map[string]string{
		"loader":        writeFile(t, dir, "b.loader.js", "l"),
		"wasmframework": writeFile(t, dir, "b.framework.js.gz", "f"),
		"data":          writeFile(t, dir, "b.data.gz", "d"),
		"wasmcode":      writeFile(t, dir, "b.wasm.gz", "w"),
	}
	if err := newTestClient(srv.URL).Upload(context.Background(), "x", files, nil); err != nil {
		t.Fatal(err)
	}
	// 初回 + 2ファイル目以降の毎回で取り直す。
	if gets != 4 {
		t.Errorf("GET 回数 = %d, want 4", gets)
	}
	// 完了通知には最後に取得したトークンを使う。
	if len(tokens) != 1 || tokens[0] != "T4" {
		t.Errorf("PATCH のトークン = %v, want [T4]", tokens)
	}
}

func TestUpload_403なら1度だけ取り直して再送する(t *testing.T) {
	var puts, gets int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			gets++
			w.Write([]byte(uploaderDiv(godotTargets("http://"+r.Host+"/up"), "T")))
		case http.MethodPut:
			io.Copy(io.Discard, r.Body)
			puts++
			if puts == 1 {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.WriteHeader(http.StatusOK)
		case http.MethodPatch:
			w.WriteHeader(http.StatusFound)
		}
	}))
	defer srv.Close()

	pck := writeFile(t, t.TempDir(), "Build.pck", "x")
	if err := newTestClient(srv.URL).Upload(context.Background(), "x", map[string]string{"pck": pck}, nil); err != nil {
		t.Fatal(err)
	}
	if puts != 2 || gets != 2 {
		t.Errorf("PUT=%d GET=%d, want 2,2", puts, gets)
	}
}

func TestPurgeCache_フォームのトークンとセッションで送信する(t *testing.T) {
	var posted bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet:
			http.SetCookie(w, &http.Cookie{Name: "_unity-room_session", Value: "s2"})
			w.Write([]byte(uploaderDiv(godotTargets("http://x/up"), "PROPS_TOKEN") +
				`<form class="button_to" method="post" action="/games/x/settings/webgl_upload/cache_purge">` +
				`<button type="submit">クリア</button>` +
				`<input type="hidden" name="authenticity_token" value="FORM+TOKEN" autocomplete="off" /></form>`))
		case r.Method == http.MethodPost && r.URL.Path == "/games/x/settings/webgl_upload/cache_purge":
			posted = true
			r.ParseForm()
			if got := r.PostForm.Get("authenticity_token"); got != "FORM+TOKEN" {
				t.Errorf("token = %q", got)
			}
			if ck, err := r.Cookie("_unity-room_session"); err != nil || ck.Value != "s2" {
				t.Errorf("セッションが引き継がれていない: %v", err)
			}
			w.WriteHeader(http.StatusFound)
		default:
			t.Errorf("想定外のリクエスト: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer srv.Close()

	if err := newTestClient(srv.URL).PurgeCache(context.Background(), "x"); err != nil {
		t.Fatal(err)
	}
	if !posted {
		t.Error("キャッシュクリアが送信されていない")
	}
}

func TestCheckLogin(t *testing.T) {
	loggedIn := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if loggedIn {
			w.Write([]byte(`<form class="button_to" method="post" action="/logout"></form>`))
			return
		}
		w.Write([]byte(`<a href="/login">ログイン</a>`))
	}))
	defer srv.Close()
	c := newTestClient(srv.URL)
	if err := c.CheckLogin(context.Background()); err != nil {
		t.Errorf("ログイン中なのに: %v", err)
	}
	loggedIn = false
	if err := c.CheckLogin(context.Background()); !errors.Is(err, auth.ErrNotLoggedIn) {
		t.Errorf("ErrNotLoggedIn を期待したが: %v", err)
	}
}

func TestListGames_重複を除いて順序を保つ(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<a href="/games/b/settings/info"></a><a href="/games/b/settings/pv"></a>` +
			`<a href="/games/a/settings/info"></a><a href="/games/other"></a>`))
	}))
	defer srv.Close()
	games, err := newTestClient(srv.URL).ListGames(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(games, ",") != "b,a" {
		t.Errorf("games = %v", games)
	}
}

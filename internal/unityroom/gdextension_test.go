package unityroom

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const gdextensionPage = `<meta name="csrf-token" content="META_TOKEN" />` +
	`<div id="gdextensions-uploader" data='{"permalink":"x","max_file_size":100,"max_file_count":3}'></div>`

// gdextensionServer は GDExtension の手順を再現するテスト用サーバー。
// withContentType が真なら upload_url の応答に content_type を含める。
func gdextensionServer(t *testing.T, withContentType bool, log *[]string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := "/games/x/settings/gdextensions"
		switch {
		case r.Method == http.MethodGet && r.URL.Path == base:
			http.SetCookie(w, &http.Cookie{Name: "_unity-room_session", Value: "s2"})
			w.Write([]byte(gdextensionPage))

		case r.Method == http.MethodPost && r.URL.Path == base+"/upload_url":
			if r.Header.Get("X-CSRF-Token") != "META_TOKEN" {
				t.Errorf("CSRF = %q", r.Header.Get("X-CSRF-Token"))
			}
			if ck, err := r.Cookie("_unity-room_session"); err != nil || ck.Value != "s2" {
				t.Errorf("セッションが引き継がれていない: %v", err)
			}
			var req struct {
				Path     string `json:"path"`
				FileSize int64  `json:"file_size"`
			}
			json.NewDecoder(r.Body).Decode(&req)
			*log = append(*log, "url:"+req.Path)
			resp := map[string]string{"put_path": "/storage/" + req.Path}
			if withContentType {
				resp["content_type"] = "application/wasm"
			}
			json.NewEncoder(w).Encode(resp)

		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/storage/"):
			io.Copy(io.Discard, r.Body)
			*log = append(*log, "put:"+strings.TrimPrefix(r.URL.Path, "/storage/")+":"+r.Header.Get("Content-Type"))
			w.WriteHeader(http.StatusOK)

		case r.Method == http.MethodPost && r.URL.Path == base+"/upload_complete":
			body, _ := io.ReadAll(r.Body)
			*log = append(*log, "complete:"+string(body))
			w.WriteHeader(http.StatusOK)

		default:
			t.Errorf("想定外のリクエスト: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusTeapot)
		}
	}))
}

func TestUploadGDExtensions_ファイルごとに完了を通知する(t *testing.T) {
	var log []string
	srv := gdextensionServer(t, true, &log)
	defer srv.Close()

	dir := t.TempDir()
	files := []string{writeFile(t, dir, "a.wasm", "aa"), writeFile(t, dir, "b.so", "b")}
	if err := newTestClient(srv.URL).UploadGDExtensions(context.Background(), "x", files, nil); err != nil {
		t.Fatal(err)
	}
	want := `url:a.wasm,put:a.wasm:application/wasm,complete:{"path":"a.wasm"},` +
		`url:b.so,put:b.so:application/wasm,complete:{"path":"b.so"}`
	if got := strings.Join(log, ","); got != want {
		t.Errorf("手順 =\n %s\nwant\n %s", got, want)
	}
}

func TestUploadGDExtensions_content_typeが無ければ最後にまとめて通知する(t *testing.T) {
	var log []string
	srv := gdextensionServer(t, false, &log)
	defer srv.Close()

	dir := t.TempDir()
	files := []string{writeFile(t, dir, "a.wasm", "aa"), writeFile(t, dir, "b.wasm", "b")}
	if err := newTestClient(srv.URL).UploadGDExtensions(context.Background(), "x", files, nil); err != nil {
		t.Fatal(err)
	}
	want := `url:a.wasm,put:a.wasm:,url:b.wasm,put:b.wasm:,complete:`
	if got := strings.Join(log, ","); got != want {
		t.Errorf("手順 = %s, want %s", got, want)
	}
}

func TestUploadGDExtensions_送信前に検証する(t *testing.T) {
	dir := t.TempDir()
	big := writeFile(t, dir, "big.wasm", strings.Repeat("x", 101))
	cases := map[string][]string{
		"拡張子":    {writeFile(t, dir, "a.dll", "x")},
		"使えない文字": {writeFile(t, dir, "あ.wasm", "x")},
		"サイズ上限":  {big},
		"件数上限":   {writeFile(t, dir, "1.so", "x"), writeFile(t, dir, "2.so", "x"), writeFile(t, dir, "3.so", "x"), writeFile(t, dir, "4.so", "x")},
		"ファイル無し": {dir + "/missing.wasm"},
		"指定無し":   {},
	}
	for name, files := range cases {
		t.Run(name, func(t *testing.T) {
			var log []string
			srv := gdextensionServer(t, true, &log)
			defer srv.Close()
			if err := newTestClient(srv.URL).UploadGDExtensions(context.Background(), "x", files, nil); err == nil {
				t.Error("エラーを期待した")
			}
			if len(log) != 0 {
				t.Errorf("検証前に送信された: %v", log)
			}
		})
	}
}

func TestUploadGDExtensions_Unityのゲームでは案内する(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<body class="pg_games-settings-webgl_uploads">Unity</body>`))
	}))
	defer srv.Close()
	err := newTestClient(srv.URL).UploadGDExtensions(context.Background(), "x", []string{"a.wasm"}, nil)
	if err == nil || !strings.Contains(err.Error(), "Godot") {
		t.Errorf("err = %v", err)
	}
}

func TestListGDExtensions(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/games/x/settings/gdextensions/files.json" {
			t.Errorf("path = %s", r.URL.Path)
		}
		w.Write([]byte(`{"files":[{"path":"a.wasm","size":12,"last_modified":"2026-12-12T10:00:00Z"}]}`))
	}))
	defer srv.Close()
	files, err := newTestClient(srv.URL).ListGDExtensions(context.Background(), "x")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Path != "a.wasm" || files[0].Size != 12 {
		t.Errorf("files = %+v", files)
	}
}

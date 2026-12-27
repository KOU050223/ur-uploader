package unityroom

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestStreamingAssetsFiles_フォルダ構成を保ち隠しファイルを除く(t *testing.T) {
	dir := t.TempDir()
	for _, p := range []string{"a.txt", "sub/deep/b.json", ".DS_Store", ".git/config", "sub/.keep"} {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Dir(full), filepath.Base(full), "x")
	}
	writeFile(t, dir, "empty.txt", "")
	files, empty, err := StreamingAssetsFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range files {
		got = append(got, f.Path)
	}
	if want := []string{"a.txt", "sub/deep/b.json"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if len(empty) != 1 || empty[0].Path != "empty.txt" {
		t.Errorf("empty = %v", empty)
	}
}

// streamingServer は StreamingAssets の画面を模す。上限は 5 バイト・2件・パス12文字。
func streamingServer(t *testing.T, log *[]string) *Client {
	t.Helper()
	const base = "/games/x/settings/streaming_assets"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch r.Method + " " + r.URL.Path {
		case "GET " + base:
			fmt.Fprint(w, `<meta name="csrf-token" content="T" /><div id="streaming-assets-uploader" `+
				`data='{"permalink":"x","max_path_length":12,"max_file_size":5,"max_file_count":2}'></div>`)
		case "POST " + base + "/upload_url":
			var req struct {
				Path string `json:"path"`
				Size int64  `json:"file_size"`
			}
			json.Unmarshal(body, &req)
			*log = append(*log, fmt.Sprintf("url:%s:%d", req.Path, req.Size))
			json.NewEncoder(w).Encode(map[string]string{"put_path": "/storage/" + req.Path, "content_type": "text/plain"})
		case "POST " + base + "/upload_complete":
			*log = append(*log, "complete:"+string(body))
		default:
			if r.Method != http.MethodPut {
				t.Errorf("想定外のリクエスト: %s %s", r.Method, r.URL.Path)
			}
			*log = append(*log, "put:"+strings.TrimPrefix(r.URL.Path, "/storage/")+":"+string(body))
		}
	}))
	t.Cleanup(srv.Close)
	return newTestClient(srv.URL)
}

func TestUploadStreamingAssets(t *testing.T) {
	var log []string
	c := streamingServer(t, &log)
	dir := t.TempDir()
	files := []LocalFile{
		{Path: "sub/b.json", Local: writeFile(t, dir, "b", "bb")},
		{Path: "a.txt", Local: writeFile(t, dir, "a", "a")},
	}
	if err := c.UploadStreamingAssets(t.Context(), "x", files, nil); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"url:sub/b.json:2", "put:sub/b.json:bb", `complete:{"path":"sub/b.json"}`,
		"url:a.txt:1", "put:a.txt:a", `complete:{"path":"a.txt"}`,
	}
	if !slices.Equal(log, want) {
		t.Errorf("手順 =\n %q\nwant\n %q", log, want)
	}
}

func TestUploadStreamingAssets_制約を満たさなければ何も送らない(t *testing.T) {
	dir := t.TempDir()
	ok := writeFile(t, dir, "ok", "x")
	for name, files := range map[string][]LocalFile{
		"文字":  {{Path: "ok", Local: ok}, {Path: "日本語.txt", Local: ok}},
		"空白":  {{Path: "a b.txt", Local: ok}},
		"長さ":  {{Path: "sub/12345678.txt", Local: ok}},
		"サイズ": {{Path: "big", Local: writeFile(t, dir, "big", "123456")}},
		"空":   {{Path: "ok", Local: ok}, {Path: "empty", Local: writeFile(t, dir, "empty", "")}},
		"件数":  {{Path: "1", Local: ok}, {Path: "2", Local: ok}, {Path: "3", Local: ok}},
	} {
		var log []string
		c := streamingServer(t, &log)
		if err := c.CheckStreamingAssets(t.Context(), "x", files); err == nil {
			t.Errorf("%s: 事前の確認で受理した", name)
		}
		if err := c.UploadStreamingAssets(t.Context(), "x", files, nil); err == nil || len(log) != 0 {
			t.Errorf("%s: err = %v, 送信 = %v", name, err, log)
		}
	}
}

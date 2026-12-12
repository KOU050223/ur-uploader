package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDetect(t *testing.T) {
	t.Run("godotを判定する", func(t *testing.T) {
		dir := t.TempDir()
		mustWrite(t, filepath.Join(dir, "project.godot"), "")

		eng, err := Detect(dir)
		if err != nil {
			t.Fatalf("Detect: %v", err)
		}
		if eng.Name() != "godot" {
			t.Errorf("Name = %q, want godot", eng.Name())
		}
	})

	t.Run("unityを判定する", func(t *testing.T) {
		dir := t.TempDir()
		mustMkdir(t, filepath.Join(dir, "Assets"))
		mustMkdir(t, filepath.Join(dir, "ProjectSettings"))

		eng, err := Detect(dir)
		if err != nil {
			t.Fatalf("Detect: %v", err)
		}
		if eng.Name() != "unity" {
			t.Errorf("Name = %q, want unity", eng.Name())
		}
	})

	t.Run("該当なしはエラー", func(t *testing.T) {
		if _, err := Detect(t.TempDir()); err == nil {
			t.Error("エラーを期待したが nil")
		}
	})

	t.Run("Assetsだけではunityと判定しない", func(t *testing.T) {
		dir := t.TempDir()
		mustMkdir(t, filepath.Join(dir, "Assets"))

		if _, err := Detect(dir); err == nil {
			t.Error("エラーを期待したが nil")
		}
	})
}

func TestByName(t *testing.T) {
	for _, name := range []string{"godot", "unity"} {
		eng, err := ByName(name)
		if err != nil {
			t.Errorf("ByName(%q): %v", name, err)
			continue
		}
		if eng.Name() != name {
			t.Errorf("Name = %q, want %q", eng.Name(), name)
		}
	}

	if _, err := ByName("unreal"); err == nil {
		t.Error("未対応エンジンはエラーになるべき")
	}
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustMkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func touch(t *testing.T, dir string, names ...string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCollectUnityBuild_Gzipの出力を集める(t *testing.T) {
	out := t.TempDir()
	build := filepath.Join(out, "Build")
	touch(t, build, "web.loader.js", "web.framework.js.gz", "web.data.gz", "web.wasm.gz")
	touch(t, out, "index.html")

	// 出力先と Build フォルダのどちらを指定しても同じ結果になる。
	for _, dir := range []string{out, build} {
		files, err := CollectUnityBuild(dir)
		if err != nil {
			t.Fatalf("%s: %v", dir, err)
		}
		want := map[string]string{
			"loader":        filepath.Join(build, "web.loader.js"),
			"wasmframework": filepath.Join(build, "web.framework.js.gz"),
			"data":          filepath.Join(build, "web.data.gz"),
			"wasmcode":      filepath.Join(build, "web.wasm.gz"),
		}
		for k, v := range want {
			if files[k] != v {
				t.Errorf("%s = %q, want %q", k, files[k], v)
			}
		}
	}
}

func TestCollectUnityBuild_圧縮形式の違いを案内する(t *testing.T) {
	cases := map[string][]string{
		"Brotli":    {"w.loader.js", "w.framework.js.br", "w.data.br", "w.wasm.br"},
		"unityweb":  {"w.loader.js", "w.framework.js.unityweb", "w.data.unityweb", "w.wasm.unityweb"},
		"圧縮されていません": {"w.loader.js", "w.framework.js", "w.data", "w.wasm"},
	}
	for want, names := range cases {
		dir := filepath.Join(t.TempDir(), "Build")
		touch(t, dir, names...)
		_, err := CollectUnityBuild(dir)
		if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "Gzip") {
			t.Errorf("%s: err = %v", want, err)
		}
	}
}

func TestCollectUnityBuild_複数あれば曖昧として止める(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Build")
	touch(t, dir, "a.loader.js", "b.loader.js", "a.framework.js.gz", "a.data.gz", "a.wasm.gz")
	if _, err := CollectUnityBuild(dir); err == nil || !strings.Contains(err.Error(), "複数") {
		t.Errorf("err = %v", err)
	}
}

func TestCheckFresh_古い成果物を検出する(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Build")
	touch(t, dir, "w.loader.js", "w.framework.js.gz", "w.data.gz", "w.wasm.gz")
	files, err := CollectUnityBuild(dir)
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(files["data"], old, old); err != nil {
		t.Fatal(err)
	}
	err = checkFresh(files, time.Now().Add(-time.Minute))
	if err == nil || !strings.Contains(err.Error(), "w.data.gz") {
		t.Errorf("err = %v", err)
	}
	if err := os.Chtimes(files["data"], time.Now(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := checkFresh(files, time.Now().Add(-time.Minute)); err != nil {
		t.Errorf("更新済みなのに: %v", err)
	}
}

func TestUnityExecFrom(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "Unity.app")
	touch(t, filepath.Join(app, "Contents", "MacOS"), "Unity")
	if got, err := unityExecFrom(app); err != nil || got != filepath.Join(app, "Contents", "MacOS", "Unity") {
		t.Errorf(".app: got %q, err %v", got, err)
	}
	if _, err := unityExecFrom(root); err == nil {
		t.Error("ただのディレクトリを受理した")
	}
	bin := filepath.Join(app, "Contents", "MacOS", "Unity")
	if got, err := unityExecFrom(bin); err != nil || got != bin {
		t.Errorf("ファイル: got %q, err %v", got, err)
	}
}

package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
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

func TestStashUnityBuild(t *testing.T) {
	setup := func(t *testing.T) (string, map[string]string) {
		out := t.TempDir()
		touch(t, filepath.Join(out, "Build"), "w.loader.js", "w.framework.js.gz", "w.data.gz", "w.wasm.gz")
		files, err := CollectUnityBuild(out)
		if err != nil {
			t.Fatal(err)
		}
		mustWrite(t, files["data"], "previous")
		return out, files
	}
	noStash := func(t *testing.T, out string) {
		t.Helper()
		if left, _ := filepath.Glob(filepath.Join(out, ".ur-previous-*")); len(left) > 0 {
			t.Errorf("退避先が残っている: %v", left)
		}
	}

	t.Run("出力されなければ前回の成果物を使わず元に戻す", func(t *testing.T) {
		out, files := setup(t)
		restore, _, err := stashUnityBuild(out)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := CollectUnityBuild(out); err == nil {
			t.Error("前回の成果物を今回のものとして扱った")
		}
		if err := restore(); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(files["data"]); err != nil || string(got) != "previous" {
			t.Errorf("戻っていない: %q, err %v", got, err)
		}
		noStash(t, out)
	})

	t.Run("今回の出力は上書きしない", func(t *testing.T) {
		out, files := setup(t)
		restore, _, err := stashUnityBuild(out)
		if err != nil {
			t.Fatal(err)
		}
		mustWrite(t, files["data"], "new")
		if err := restore(); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(files["data"]); string(got) != "new" {
			t.Errorf("今回の出力を上書きした: %q", got)
		}
		if !exists(files["loader"]) {
			t.Error("残りの成果物が戻っていない")
		}
	})

	t.Run("成功したら退避先を片付ける", func(t *testing.T) {
		out, _ := setup(t)
		_, discard, err := stashUnityBuild(out)
		if err != nil {
			t.Fatal(err)
		}
		discard()
		noStash(t, out)
	})

	t.Run("前回の成果物が無くてもよい", func(t *testing.T) {
		restore, discard, err := stashUnityBuild(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if err := restore(); err != nil {
			t.Error(err)
		}
		discard()
	})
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

func TestProjectUnityVersion(t *testing.T) {
	dir := t.TempDir()
	if got := projectUnityVersion(dir); got != "" {
		t.Errorf("ファイルなし: got %q", got)
	}
	mustMkdir(t, filepath.Join(dir, "ProjectSettings"))
	mustWrite(t, filepath.Join(dir, "ProjectSettings", "ProjectVersion.txt"),
		"m_EditorVersion: 6000.7.1f1\r\nm_EditorVersionWithRevision: 6000.7.1f1 (d6f3d73be958)\r\n")
	if got := projectUnityVersion(dir); got != "6000.7.1f1" {
		t.Errorf("got %q", got)
	}
}

func TestFindUnityEditor(t *testing.T) {
	hub := t.TempDir()
	hubExec := func(v string) string {
		return filepath.Join(hub, v, hubEditorExec(runtime.GOOS))
	}
	touch(t, filepath.Dir(hubExec("6000.3.1f1")), filepath.Base(hubExec("6000.3.1f1")))
	touch(t, filepath.Dir(hubExec("6000.7.1f1")), filepath.Base(hubExec("6000.7.1f1")))

	// Unity CLI（小文字の unity）が PATH にあっても、エディタとして使わない。
	bin := t.TempDir()
	for _, name := range []string{"unity", "unity.exe"} {
		if err := os.WriteFile(filepath.Join(bin, name), nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)

	for version, want := range map[string]string{
		"6000.3.1f1": hubExec("6000.3.1f1"), // 最新でなくてもプロジェクトに合わせる
		"":           hubExec("6000.7.1f1"), // 不明なら新しいもの
	} {
		if got, err := findUnityEditor([]string{hub}, version); err != nil || got != want {
			t.Errorf("version %q: got %q, err %v", version, got, err)
		}
	}

	_, err := findUnityEditor([]string{hub}, "6000.5.0f1")
	if err == nil || !strings.Contains(err.Error(), "6000.5.0f1") || !strings.Contains(err.Error(), "6000.7.1f1") {
		t.Errorf("同じバージョンが無い: err %v", err)
	}
	if got, err := findUnityEditor([]string{t.TempDir()}, ""); err == nil {
		t.Errorf("CLI しか無いのに受理した: %q", got)
	}
}

func TestUnityHubの場所(t *testing.T) {
	for _, c := range []struct{ goos, home, programFiles, dir, exec string }{
		{"darwin", "/Users/a", "", "/Applications/Unity/Hub/Editor", "Unity.app/Contents/MacOS/Unity"},
		{"windows", "", "D:/Programs", "D:/Programs/Unity/Hub/Editor", "Editor/Unity.exe"},
		{"linux", "/home/a", "", "/home/a/Unity/Hub/Editor", "Editor/Unity"},
		{"linux", "", "", "", "Editor/Unity"},
	} {
		if got := filepath.ToSlash(defaultHubDir(c.goos, c.home, c.programFiles)); got != c.dir {
			t.Errorf("%s: dir = %q, want %q", c.goos, got, c.dir)
		}
		if got := filepath.ToSlash(hubEditorExec(c.goos)); got != c.exec {
			t.Errorf("%s: exec = %q, want %q", c.goos, got, c.exec)
		}
	}
}

// 実行中の OS の環境変数と設定ファイルから、実際に見つけられることを確かめる。
func TestUnityResolveExec_Hubから探す(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("AppData", filepath.Join(root, "AppData"))
	t.Setenv("ProgramFiles", filepath.Join(root, "Program Files"))
	t.Setenv("PATH", "")

	install := func(hub, version string) string {
		p := filepath.Join(hub, version, hubEditorExec(runtime.GOOS))
		touch(t, filepath.Dir(p), filepath.Base(p))
		return p
	}
	check := func(version, want string) {
		t.Helper()
		project := t.TempDir()
		mustMkdir(t, filepath.Join(project, "ProjectSettings"))
		mustWrite(t, filepath.Join(project, "ProjectSettings", "ProjectVersion.txt"), "m_EditorVersion: "+version+"\n")
		if got, err := (&Unity{}).resolveExec("", project); err != nil || got != want {
			t.Errorf("%s: got %q, err %v\nwant %q", version, got, err, want)
		}
	}

	// 既定の場所。macOS は固定のパスなので、ここでは試せない。
	if runtime.GOOS != "darwin" {
		hub := defaultHubDir(runtime.GOOS, root, os.Getenv("ProgramFiles"))
		check("9999.1.0f1", install(hub, "9999.1.0f1"))
	}

	// Hub で変更した場所。
	custom := filepath.Join(root, "my editors")
	want := install(custom, "9999.2.0f1")
	config, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	mustMkdir(t, filepath.Join(config, "UnityHub"))
	data, _ := json.Marshal(custom)
	mustWrite(t, filepath.Join(config, "UnityHub", "secondaryInstallPath.json"), string(data))
	check("9999.2.0f1", want)

	// 変更していなければ空文字列が入っている。
	mustWrite(t, filepath.Join(config, "UnityHub", "secondaryInstallPath.json"), `""`)
	if got := unityHubDirs(); len(got) != 1 {
		t.Errorf("既定の場所だけのはず: %v", got)
	}
}

func TestIsUnityEditor_リンク先の名前で見分ける(t *testing.T) {
	dir := t.TempDir()
	touch(t, filepath.Join(dir, "app"), "Unity")
	link := filepath.Join(dir, "unity")
	if err := os.Symlink(filepath.Join(dir, "app", "Unity"), link); err != nil {
		t.Skipf("シンボリックリンクを作れない環境: %v", err)
	}
	if !isUnityEditor(link) {
		t.Error("エディタへのリンクを受理しなかった")
	}
}

func TestParseGodotVersion(t *testing.T) {
	for in, want := range map[string]string{
		"4.7.1.stable.official.a13da4feb\n": "4.7.1",
		"4.8.stable.official.abc":           "4.8",
	} {
		if got, err := parseGodotVersion(in); err != nil || got != want {
			t.Errorf("%q: got %q, err %v", in, got, err)
		}
	}
	if got, err := parseGodotVersion("4.9.beta1.official.abc"); err == nil {
		t.Errorf("開発版を受理した: %q", got)
	}
}

func TestUnityStreamingAssets(t *testing.T) {
	out := filepath.Join(t.TempDir(), "WebGL")
	build, sa := filepath.Join(out, "Build"), filepath.Join(out, "StreamingAssets")
	if err := os.MkdirAll(build, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := UnityStreamingAssets(out); got != "" {
		t.Errorf("無いのに見つけた: %s", got)
	}
	if err := os.MkdirAll(sa, 0o755); err != nil {
		t.Fatal(err)
	}
	// 出力先と、その中の Build のどちらを指定しても見つける。
	for _, dir := range []string{out, build, build + "/"} {
		if got := UnityStreamingAssets(dir); got != sa {
			t.Errorf("%s: got %q", dir, got)
		}
	}
	// 関係のない隣のフォルダは対象にしない。
	other := filepath.Join(out, "Other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := UnityStreamingAssets(other); got != "" {
		t.Errorf("無関係なフォルダを見つけた: %s", got)
	}
}

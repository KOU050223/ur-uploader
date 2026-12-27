package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// Unity は Unity のビルドを扱う。
type Unity struct{}

func (u *Unity) Name() string { return "unity" }

// Detect は Unity プロジェクトの構成で判定する。
func (u *Unity) Detect(dir string) bool {
	return isDir(filepath.Join(dir, "Assets")) &&
		isDir(filepath.Join(dir, "ProjectSettings"))
}

// resolveExec は dir のプロジェクトに使う Unity エディタの実行ファイルを解決する。
func (u *Unity) resolveExec(explicit, dir string) (string, error) {
	if explicit != "" {
		return unityExecFrom(explicit)
	}
	return findUnityEditor(unityHubDirs(), projectUnityVersion(dir))
}

// unityHubDirs は Unity Hub がエディタを入れる場所を返す。
// 直下にバージョンごとのフォルダが並ぶ。
func unityHubDirs() []string {
	var dirs []string
	home, _ := os.UserHomeDir()
	if d := defaultHubDir(runtime.GOOS, home, os.Getenv("ProgramFiles")); d != "" {
		dirs = append(dirs, d)
	}
	// Hub でインストール先を変えると、その場所が JSON の文字列として保存される。
	// 変えていなければ空文字列になっている。
	if config, err := os.UserConfigDir(); err == nil {
		data, err := os.ReadFile(filepath.Join(config, "UnityHub", "secondaryInstallPath.json"))
		var custom string
		if err == nil && json.Unmarshal(data, &custom) == nil && custom != "" {
			dirs = append(dirs, custom)
		}
	}
	return dirs
}

// defaultHubDir は Unity Hub の既定のインストール先を返す。分からなければ空。
func defaultHubDir(goos, home, programFiles string) string {
	switch goos {
	case "darwin":
		return "/Applications/Unity/Hub/Editor"
	case "windows":
		if programFiles == "" {
			programFiles = `C:\Program Files`
		}
		return filepath.Join(programFiles, "Unity", "Hub", "Editor")
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, "Unity", "Hub", "Editor")
}

// hubEditorExec は、バージョンごとのフォルダから見たエディタの実行ファイルの場所を返す。
func hubEditorExec(goos string) string {
	switch goos {
	case "darwin":
		return filepath.Join("Unity.app", "Contents", "MacOS", "Unity")
	case "windows":
		return filepath.Join("Editor", "Unity.exe")
	}
	return filepath.Join("Editor", "Unity")
}

// findUnityEditor は Unity Hub の配置と PATH からエディタを探す。
//
// version（プロジェクトのバージョン）が分かる場合、Hub からは同じバージョンだけを使う。
// 別のバージョンで開くと、プロジェクトが変換されてしまうことがあるため。
func findUnityEditor(hubs []string, version string) (string, error) {
	rel := hubEditorExec(runtime.GOOS)
	if version != "" {
		for _, hub := range hubs {
			if p := filepath.Join(hub, version, rel); exists(p) {
				return p, nil
			}
		}
	}

	if path, err := exec.LookPath("unity"); err == nil && isUnityEditor(path) {
		return path, nil
	}

	found := map[string]string{} // バージョン → 実行ファイル
	for _, hub := range hubs {
		entries, err := os.ReadDir(hub)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if p := filepath.Join(hub, e.Name(), rel); exists(p) {
				found[e.Name()] = p
			}
		}
	}
	if len(found) == 0 {
		msg := "Unity が見つかりません。--unity-path で実行ファイルを指定してください"
		if len(hubs) > 0 {
			msg += "\n  探した場所: " + strings.Join(hubs, ", ")
		}
		return "", errors.New(msg)
	}
	versions := slices.Sorted(maps.Keys(found))
	if version != "" {
		return "", fmt.Errorf(
			"プロジェクトと同じバージョンの Unity (%s) が見つかりません。インストール済み: %s\n"+
				"  Unity Hub でインストールするか、--unity-path で使用する Unity を指定してください",
			version, strings.Join(versions, ", "))
	}
	return found[versions[len(versions)-1]], nil
}

// isUnityEditor は PATH で見つかった unity がエディタ本体かを判定する。
//
// Unity CLI も unity という名前だが、-batchmode などエディタの引数を受け付けない。
// エディタの実行ファイル名は大文字始まりの Unity なので、リンクを辿った先の名前で見分ける。
func isUnityEditor(path string) bool {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	name := filepath.Base(real)
	return name == "Unity" || name == "Unity.exe"
}

// projectUnityVersion はプロジェクトの Unity バージョンを返す。読み取れなければ空。
func projectUnityVersion(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "ProjectSettings", "ProjectVersion.txt"))
	if err != nil {
		return ""
	}
	for line := range strings.Lines(string(data)) {
		if v, ok := strings.CutPrefix(line, "m_EditorVersion:"); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// Build は batchmode で WebGL ビルドを行う。
func (u *Unity) Build(ctx context.Context, dir string, opts BuildOptions) (*Artifact, error) {
	bin, err := u.resolveExec(opts.ExecPath, dir)
	if err != nil {
		return nil, err
	}

	method := opts.BuildMethod
	if method == "" {
		return nil, fmt.Errorf(
			"Unity のビルドには --build-method の指定が必要です。\n" +
				"例: --build-method BuildScript.BuildWebGL\n" +
				"プロジェクト側に WebGL ビルドを行う静的メソッドを用意してください")
	}

	outDir := opts.OutputDir
	if outDir == "" {
		outDir = DefaultUnityOutput
	}
	outDir = abs(dir, outDir)

	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, fmt.Errorf("出力先を作成できません: %w", err)
	}

	logFile := filepath.Join(outDir, "unity-build.log")
	args := []string{
		"-batchmode",
		"-quit",
		"-nographics",
		"-projectPath", dir,
		"-buildTarget", "WebGL",
		"-executeMethod", method,
		"-logFile", logFile,
		// ビルドメソッド側で出力先を揃えられるよう、独自の引数で渡す。
		// （Environment.GetCommandLineArgs() で読める。README のサンプル参照）
		"-urOutputPath", outDir,
	}

	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	if opts.Verbose {
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
	}

	// 前回の成果物を退避しておき、ビルド後にある成果物が今回の出力だと分かるようにする。
	// 差分ビルドでは変更のないファイルが書き直されず、更新時刻では判定できないため。
	// 退避したファイルが無くなっていれば、Unity は変更がなくても出力し直す。
	restore, discard, err := stashUnityBuild(outDir)
	if err != nil {
		return nil, err
	}

	if err := cmd.Run(); err != nil {
		err = errors.Join(err, restore())
		hint := ""
		if data, rerr := os.ReadFile(logFile); rerr == nil {
			hint = "\n" + tail(string(data), 20)
		}
		return nil, fmt.Errorf("Unity のビルドに失敗しました: %w%s", err, hint)
	}

	files, err := CollectUnityBuild(outDir)
	if err != nil {
		return nil, fmt.Errorf("ビルドは成功しましたが、成果物を確認できません: %w\n"+
			"  ビルドメソッドが -urOutputPath（%s）に出力しているか確認してください",
			errors.Join(err, restore()), outDir)
	}
	discard()
	return &Artifact{Files: files, StreamingAssets: UnityStreamingAssets(outDir)}, nil
}

// unityTargets は unityroom が Unity に要求するファイル（キーと拡張子）。
// Compression Format が Gzip のときの Unity の出力名に対応する。
var unityTargets = []struct{ key, suffix string }{
	{"loader", ".loader.js"},
	{"wasmframework", ".framework.js.gz"},
	{"data", ".data.gz"},
	{"wasmcode", ".wasm.gz"},
}

// DefaultUnityOutput は Unity のビルド出力先の既定値（プロジェクトからの相対）。
const DefaultUnityOutput = "Build/WebGL"

// CollectUnityBuild は Unity の WebGL ビルド出力から unityroom に送るファイルを集める。
//
// dir にはビルド出力先（index.html がある場所）と、その中の Build フォルダの
// どちらを指定してもよい。unityroom は Compression Format が Gzip の出力のみ受け付ける。
func CollectUnityBuild(dir string) (map[string]string, error) {
	buildDir := dir
	if isDir(filepath.Join(dir, "Build")) {
		buildDir = filepath.Join(dir, "Build")
	}
	entries, err := os.ReadDir(buildDir)
	if err != nil {
		return nil, fmt.Errorf("Unity のビルド出力が見つかりません: %s", dir)
	}

	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}

	files := map[string]string{}
	var missing []string
	for _, t := range unityTargets {
		var found []string
		for _, n := range names {
			if strings.HasSuffix(n, t.suffix) {
				found = append(found, n)
			}
		}
		switch len(found) {
		case 0:
			missing = append(missing, t.suffix)
		case 1:
			files[t.key] = filepath.Join(buildDir, found[0])
		default:
			return nil, fmt.Errorf("%s のファイルが複数あります (%s): %s\n"+
				"  古いビルドが残っていないか確認してください",
				t.suffix, buildDir, strings.Join(found, ", "))
		}
	}
	if len(missing) == 0 {
		return files, nil
	}

	// 原因として多いのは圧縮形式の設定違いなので、それを判別して伝える。
	switch {
	case hasSuffix(names, ".br"):
		return nil, fmt.Errorf("ビルドが Brotli 圧縮になっています (%s)。\n%s", buildDir, gzipHint)
	case hasSuffix(names, ".unityweb"):
		return nil, fmt.Errorf("ビルドが Decompression Fallback 有効の形式（.unityweb）になっています (%s)。\n"+
			"  Decompression Fallback を無効にしてください。\n%s", buildDir, gzipHint)
	case hasSuffix(names, ".wasm") || hasSuffix(names, ".data"):
		return nil, fmt.Errorf("ビルドが圧縮されていません (%s)。\n%s", buildDir, gzipHint)
	}
	return nil, fmt.Errorf("Unity のビルド成果物が揃っていません (%s)。不足: %s",
		buildDir, strings.Join(missing, ", "))
}

// UnityStreamingAssets はビルド出力に含まれる StreamingAssets フォルダを返す。無ければ空。
// dir には CollectUnityBuild と同じものを指定する。
func UnityStreamingAssets(dir string) string {
	dir = filepath.Clean(dir)
	if p := filepath.Join(dir, "StreamingAssets"); isDir(p) {
		return p
	}
	// Build フォルダを直接指定された場合は、その隣にある。
	if dir, err := filepath.Abs(dir); err == nil && filepath.Base(dir) == "Build" && !isDir(filepath.Join(dir, "Build")) {
		if p := filepath.Join(filepath.Dir(dir), "StreamingAssets"); isDir(p) {
			return p
		}
	}
	return ""
}

const gzipHint = "  unityroom は Gzip 圧縮のみ対応しています。\n" +
	"  Player Settings → Publishing Settings → Compression Format を Gzip にしてビルドし直してください"

func hasSuffix(names []string, suffix string) bool {
	for _, n := range names {
		if strings.HasSuffix(n, suffix) {
			return true
		}
	}
	return false
}

// unityExecFrom は --unity-path の指定を実行ファイルに解決する。
// macOS では Unity.app が指定されることが多いため、中の実行ファイルを使う。
func unityExecFrom(path string) (string, error) {
	st, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("指定された Unity が見つかりません: %s", path)
	}
	if !st.IsDir() {
		return path, nil
	}
	inner := filepath.Join(path, "Contents", "MacOS", "Unity")
	if st, err := os.Stat(inner); err == nil && !st.IsDir() {
		return inner, nil
	}
	return "", fmt.Errorf("指定された Unity はディレクトリです: %s\n"+
		"  Unity の実行ファイル（macOS では Unity.app でも可）を指定してください", path)
}

// stashUnityBuild は outDir にある前回の成果物を、同じ場所の一時フォルダへ退避する。
//
// restore は成果物を元に戻す（今回の出力が既にあるファイルは、そちらを残す）。
// discard は退避した成果物を捨てる。前回の成果物が揃っていなければ何もしない。
func stashUnityBuild(outDir string) (restore func() error, discard func(), err error) {
	files, err := CollectUnityBuild(outDir)
	if err != nil {
		return func() error { return nil }, func() {}, nil
	}
	stash, err := os.MkdirTemp(outDir, ".ur-previous-")
	if err != nil {
		return nil, nil, fmt.Errorf("前回の成果物を退避できません: %w", err)
	}

	restore = func() error {
		for _, path := range files {
			saved := filepath.Join(stash, filepath.Base(path))
			if !exists(saved) || exists(path) {
				continue
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return fmt.Errorf("前回の成果物を戻せません（%s に残っています）: %w", stash, err)
			}
			if err := os.Rename(saved, path); err != nil {
				return fmt.Errorf("前回の成果物を戻せません（%s に残っています）: %w", stash, err)
			}
		}
		return os.RemoveAll(stash)
	}
	for _, path := range files {
		if err := os.Rename(path, filepath.Join(stash, filepath.Base(path))); err != nil {
			return nil, nil, errors.Join(fmt.Errorf("前回の成果物を退避できません: %w", err), restore())
		}
	}
	return restore, func() { os.RemoveAll(stash) }, nil
}

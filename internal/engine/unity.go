package engine

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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

// resolveExec は Unity の実行ファイルを解決する。
//
// Unity はバージョンごとに別パスへ入るため、自動検出は Unity Hub の
// 既定の配置のみを見る。確実なのは --unity-path での明示指定。
func (u *Unity) resolveExec(explicit string) (string, error) {
	if explicit != "" {
		if !exists(explicit) {
			return "", fmt.Errorf("指定された Unity が見つかりません: %s", explicit)
		}
		return explicit, nil
	}

	if path, err := exec.LookPath("unity"); err == nil {
		return path, nil
	}

	// Unity Hub の既定の配置から探す（新しいバージョンを優先）。
	hub := "/Applications/Unity/Hub/Editor"
	entries, err := os.ReadDir(hub)
	if err == nil {
		var found []string
		for _, e := range entries {
			p := filepath.Join(hub, e.Name(), "Unity.app/Contents/MacOS/Unity")
			if exists(p) {
				found = append(found, p)
			}
		}
		if len(found) > 0 {
			return found[len(found)-1], nil
		}
	}

	return "", fmt.Errorf(
		"Unity が見つかりません。--unity-path で実行ファイルを指定してください")
}

// Build は batchmode で WebGL ビルドを行う。
func (u *Unity) Build(ctx context.Context, dir string, opts BuildOptions) (*Artifact, error) {
	bin, err := u.resolveExec(opts.ExecPath)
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

	// 前回の成果物が残っていると、ビルドが出力しなかった場合でも
	// 古いファイルをアップロードしてしまうため先に消す。
	// 出力先は利用者が指定できるので、消すのは成果物の拡張子に一致するファイルだけにする。
	if err := removeUnityArtifacts(filepath.Join(outDir, "Build")); err != nil {
		return nil, fmt.Errorf("古いビルド成果物を削除できません: %w", err)
	}

	if err := cmd.Run(); err != nil {
		hint := ""
		if data, rerr := os.ReadFile(logFile); rerr == nil {
			hint = "\n" + tail(string(data), 20)
		}
		return nil, fmt.Errorf("Unity のビルドに失敗しました: %w%s", err, hint)
	}

	files, err := CollectUnityBuild(outDir)
	if err != nil {
		return nil, fmt.Errorf("ビルドは成功しましたが、成果物を確認できません: %w\n"+
			"  ビルドメソッドが -urOutputPath（%s）に出力しているか確認してください", err, outDir)
	}
	return &Artifact{Files: files}, nil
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

// removeUnityArtifacts は dir 内にある前回の成果物（unityroom に送る種類のファイル）を消す。
func removeUnityArtifacts(dir string) error {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		for _, t := range unityTargets {
			if strings.HasSuffix(e.Name(), t.suffix) {
				if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
					return err
				}
				break
			}
		}
	}
	return nil
}

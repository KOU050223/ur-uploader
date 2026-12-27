package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/KOU050223/ur-uploader/internal/auth"
	"github.com/KOU050223/ur-uploader/internal/engine"
	"github.com/KOU050223/ur-uploader/internal/unityroom"
	"github.com/spf13/cobra"
)

// buildFlags はビルド関連の共通フラグ。
type buildFlags struct {
	dir         string
	engineName  string
	godotPath   string
	unityPath   string
	outputDir   string
	preset      string
	buildMethod string
	verbose     bool
}

func (f *buildFlags) register(cmd *cobra.Command) {
	fl := cmd.Flags()
	fl.StringVarP(&f.dir, "dir", "C", ".", "プロジェクトのディレクトリ")
	fl.StringVar(&f.engineName, "engine", "", "エンジンを明示指定 (godot|unity)")
	fl.StringVar(&f.godotPath, "godot-path", "", "Godot 実行ファイルのパス")
	fl.StringVar(&f.unityPath, "unity-path", "", "Unity 実行ファイルのパス")
	fl.StringVarP(&f.outputDir, "output", "o", "",
		"ビルド出力先 (既定: Godot は export_presets.cfg の設定、Unity は "+engine.DefaultUnityOutput+")")
	fl.StringVar(&f.preset, "preset", "", "Godot のエクスポートプリセット名 (既定: Web 向けのプリセットを自動選択)")
	fl.StringVar(&f.buildMethod, "build-method", "", "Unity の -executeMethod に渡す値 (例: BuildScript.BuildWebGL)")
	fl.BoolVarP(&f.verbose, "verbose", "v", false, "エンジンの出力を表示する")
}

// resolve はエンジンとビルド設定を確定する。
func (f *buildFlags) resolve() (engine.Engine, string, engine.BuildOptions, error) {
	dir, err := filepath.Abs(f.dir)
	if err != nil {
		return nil, "", engine.BuildOptions{}, err
	}

	var eng engine.Engine
	if f.engineName != "" {
		eng, err = engine.ByName(f.engineName)
	} else {
		eng, err = engine.Detect(dir)
	}
	if err != nil {
		return nil, "", engine.BuildOptions{}, err
	}

	execPath := f.godotPath
	if eng.Name() == "unity" {
		execPath = f.unityPath
	}

	return eng, dir, engine.BuildOptions{
		ExecPath:    execPath,
		OutputDir:   f.outputDir,
		Preset:      f.preset,
		BuildMethod: f.buildMethod,
		Verbose:     f.verbose,
	}, nil
}

// uploadFlags はアップロード関連の共通フラグ。
type uploadFlags struct {
	pck          string
	gdextensions []string
	purgeCache   bool
	noStreaming  bool
}

func (u *uploadFlags) register(cmd *cobra.Command) {
	fl := cmd.Flags()
	fl.StringVar(&u.pck, "pck", "", "アップロードする Godot の pck ファイルを直接指定する")
	fl.StringArrayVar(&u.gdextensions, "gdextension", nil,
		"併せてアップロードする GDExtension の .so / .wasm ファイル (複数指定可)")
	fl.BoolVar(&u.noStreaming, "no-streaming-assets", false, "Unity の StreamingAssets をアップロードしない")
	fl.BoolVar(&u.purgeCache, "purge-cache", false, "アップロード後にサーバーのキャッシュをクリアする")
}

// newClient は保存済みの認証情報で Client を作る。
func newClient() (*unityroom.Client, error) {
	creds, err := auth.Load()
	if err != nil {
		return nil, err
	}
	c := unityroom.New(creds)
	c.SetUserAgent("ur-uploader/" + version + " (+https://github.com/KOU050223/ur-uploader)")
	return c, nil
}

func newDeployCommand() *cobra.Command {
	var f buildFlags
	var u uploadFlags
	var noBuild bool

	cmd := &cobra.Command{
		Use:   "deploy <game-id>",
		Short: "ビルドして unityroom にアップロードする",
		Long: `プロジェクトをビルドし、unityroom にアップロードします。

game-id は unityroom のゲームURLの末尾部分です。
  https://unityroom.com/games/my-game  ->  my-game

ビルドの前に unityroom 側の設定（ログイン状態・エンジン設定）を確認するため、
設定の不備でビルド時間を無駄にすることはありません。
unityroom 側でエンジンのバージョンが未選択なら、プロジェクトに合わせて設定します。`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			src := source{noBuild: noBuild, pck: u.pck}
			return runDeploy(cmd.Context(), args[0], &f, src, &u)
		},
	}

	f.register(cmd)
	u.register(cmd)
	cmd.Flags().BoolVar(&noBuild, "no-build", false, "ビルドせず既存の成果物を使う")
	return cmd
}

// source はアップロードする成果物の出どころ。
type source struct {
	noBuild  bool   // ビルドせず、設定どおりの出力先にある成果物を使う
	pck      string // Godot の pck を直接指定
	buildDir string // Unity のビルド出力を直接指定
}

func runDeploy(ctx context.Context, permalink string, f *buildFlags, src source, u *uploadFlags) error {
	client, err := newClient()
	if err != nil {
		return err
	}

	// 先に unityroom 側を確認する。ビルド後に落ちると時間を無駄にするため。
	info, err := client.Inspect(ctx, permalink)
	// 作成直後のゲームはエンジンが未選択なので、プロジェクトに合わせて設定する。
	// 設定済みのものは変更しない。成果物を直接指定された場合はバージョンが分からない。
	if errors.Is(err, unityroom.ErrEngineNotSelected) && src.pck == "" && src.buildDir == "" {
		if err := configureFromProject(ctx, client, permalink, f); err != nil {
			return err
		}
		info, err = client.Inspect(ctx, permalink)
	}
	if err != nil {
		return err
	}
	fmt.Printf("✓ unityroom: %s (%s)\n", permalink, engineLabel(info.Engine))
	if len(u.gdextensions) > 0 {
		if info.Engine != unityroom.EngineGodot {
			return fmt.Errorf("GDExtension は Godot のゲームでのみ使えます")
		}
		// Web ビルドだけが更新されて GDExtension が古いまま残る事態を避けるため、
		// ビルドやアップロードより前に検証しておく。
		if err := client.CheckGDExtensions(ctx, permalink, u.gdextensions); err != nil {
			return err
		}
	}

	artifact, err := collectFiles(ctx, f, src, info, permalink)
	if err != nil {
		return err
	}
	var streaming []unityroom.LocalFile
	if artifact.StreamingAssets != "" && !u.noStreaming {
		// GDExtension と同じく、Web ビルドだけが更新される事態を避けるため先に検証する。
		if streaming, err = streamingAssets(ctx, client, permalink, artifact.StreamingAssets); err != nil {
			return fmt.Errorf("%w\n  StreamingAssets を送らない場合は --no-streaming-assets を付けてください", err)
		}
	}

	if err := uploadWithProgress(ctx, client, permalink, artifact.Files); err != nil {
		return err
	}

	if len(streaming) > 0 {
		if err := uploadStreamingAssets(ctx, client, permalink, streaming); err != nil {
			return err
		}
	}
	if len(u.gdextensions) > 0 {
		if err := uploadGDExtensions(ctx, client, permalink, u.gdextensions, true); err != nil {
			return err
		}
	}

	if u.purgeCache {
		if err := client.PurgeCache(ctx, permalink); err != nil {
			return fmt.Errorf("キャッシュのクリアに失敗しました: %w", err)
		}
		fmt.Println("✓ サーバーのキャッシュをクリアしました")
	}

	fmt.Println()
	fmt.Println(unityroom.GameURL(permalink))
	return nil
}

// collectFiles はアップロードするファイルを確定する（必要ならビルドする）。
func collectFiles(ctx context.Context, f *buildFlags, src source, info *unityroom.GameInfo, permalink string) (*engine.Artifact, error) {
	switch {
	case src.pck != "":
		if err := requireFile(src.pck); err != nil {
			return nil, err
		}
		if err := info.CheckEngine(unityroom.EngineGodot, permalink); err != nil {
			return nil, err
		}
		fmt.Printf("✓ アップロードするファイル: %s\n", src.pck)
		return &engine.Artifact{Files: map[string]string{"pck": src.pck}}, nil

	case src.buildDir != "":
		if err := info.CheckEngine(unityroom.EngineUnity, permalink); err != nil {
			return nil, err
		}
		artifact, err := unityArtifact(src.buildDir)
		if err != nil {
			return nil, err
		}
		fmt.Printf("✓ アップロードするビルド: %s\n", src.buildDir)
		return artifact, nil
	}

	eng, dir, opts, err := f.resolve()
	if err != nil {
		return nil, err
	}
	if err := info.CheckEngine(eng.Name(), permalink); err != nil {
		return nil, err
	}

	if src.noBuild {
		artifact, err := existingArtifact(eng, dir, opts)
		if err != nil {
			return nil, err
		}
		fmt.Printf("✓ %s プロジェクト（ビルドをスキップ）\n", eng.Name())
		return artifact, nil
	}

	fmt.Printf("✓ %s プロジェクトを検出しました\n", eng.Name())
	progressf("  ビルド中...")
	start := time.Now()
	artifact, err := eng.Build(ctx, dir, opts)
	if err != nil {
		clearLine()
		return nil, err
	}
	donef("✓ ビルド完了 (%.1fs)\n", time.Since(start).Seconds())
	return artifact, nil
}

// existingArtifact はビルドせずに、ビルド時と同じ規則で成果物を探す。
func existingArtifact(eng engine.Engine, dir string, opts engine.BuildOptions) (*engine.Artifact, error) {
	switch eng.Name() {
	case "godot":
		// export_presets.cfg 準拠で成果物を探す。
		_, pck, err := engine.ResolveGodotPck(dir, opts.Preset, opts.OutputDir)
		if err != nil {
			return nil, err
		}
		if _, err := os.Stat(pck); err != nil {
			return nil, fmt.Errorf(
				"ビルド成果物が見つかりません: %s\n--no-build を外すか --pck で指定してください", pck)
		}
		return &engine.Artifact{Files: map[string]string{"pck": pck}}, nil
	case "unity":
		out := opts.OutputDir
		if out == "" {
			out = engine.DefaultUnityOutput
		}
		if !filepath.IsAbs(out) {
			out = filepath.Join(dir, out)
		}
		return unityArtifact(out)
	}
	return nil, fmt.Errorf("未対応のエンジンです: %s", eng.Name())
}

func unityArtifact(dir string) (*engine.Artifact, error) {
	files, err := engine.CollectUnityBuild(dir)
	if err != nil {
		return nil, err
	}
	return &engine.Artifact{Files: files, StreamingAssets: engine.UnityStreamingAssets(dir)}, nil
}

func requireFile(path string) error {
	st, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("指定されたファイルが見つかりません: %s", path)
	}
	if !st.Mode().IsRegular() {
		return fmt.Errorf("ファイルではありません: %s", path)
	}
	return nil
}

func engineLabel(e string) string {
	switch e {
	case unityroom.EngineGodot:
		return "Godot"
	case unityroom.EngineUnity:
		return "Unity"
	}
	return "エンジン不明"
}

// progressPrinter はアップロード進捗を表示する ProgressFunc を返す。
func progressPrinter(label string) unityroom.ProgressFunc {
	lastPct := -1
	return func(_ string, done, total int64) {
		if total <= 0 {
			return
		}
		pct := int(done * 100 / total)
		if pct != lastPct {
			lastPct = pct
			progressf("  %s... %d%% (%s / %s)", label, pct, humanSize(done), humanSize(total))
		}
	}
}

func uploadWithProgress(ctx context.Context, c *unityroom.Client, permalink string, files map[string]string) error {
	start := time.Now()
	if err := c.Upload(ctx, permalink, files, progressPrinter("アップロード中")); err != nil {
		clearLine()
		return err
	}
	donef("✓ アップロード完了 (%.1fs)\n", time.Since(start).Seconds())
	return nil
}

func uploadGDExtensions(ctx context.Context, c *unityroom.Client, permalink string, files []string, purge bool) error {
	if err := c.UploadGDExtensions(ctx, permalink, files, progressPrinter("GDExtension をアップロード中")); err != nil {
		clearLine()
		return err
	}
	donef("✓ GDExtension をアップロードしました (%d件)\n", len(files))
	if !purge {
		return nil
	}
	// 上書き時は必ずキャッシュをクリアするよう unityroom の画面に書かれている。
	if err := c.PurgeGDExtensionCache(ctx, permalink); err != nil {
		return fmt.Errorf("GDExtension のキャッシュクリアに失敗しました: %w", err)
	}
	fmt.Println("✓ GDExtension のキャッシュをクリアしました")
	return nil
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1fMB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1fKB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%dB", n)
}

func newBuildCommand() *cobra.Command {
	var f buildFlags

	cmd := &cobra.Command{
		Use:   "build",
		Short: "Web 向けビルドのみを行う",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			eng, dir, opts, err := f.resolve()
			if err != nil {
				return err
			}
			fmt.Printf("✓ %s プロジェクトを検出しました\n", eng.Name())

			progressf("  ビルド中...")
			start := time.Now()
			artifact, err := eng.Build(cmd.Context(), dir, opts)
			if err != nil {
				clearLine()
				return err
			}
			donef("✓ ビルド完了 (%.1fs)\n", time.Since(start).Seconds())
			for key, path := range artifact.Files {
				fmt.Printf("  %s: %s\n", key, path)
			}
			return nil
		},
	}

	f.register(cmd)
	return cmd
}

func newUploadCommand() *cobra.Command {
	var u uploadFlags

	cmd := &cobra.Command{
		Use:   "upload <game-id> [path]",
		Short: "既存のビルド成果物をアップロードする",
		Long: `ビルド済みの成果物を unityroom にアップロードします。

path には次のいずれかを指定します。
  Godot: pck ファイル                 (例: build/Build.pck)
  Unity: WebGL ビルドの出力フォルダ    (例: Build/WebGL)

--pck でも Godot の pck を指定できます。`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			var src source
			switch {
			case len(args) == 2 && u.pck != "":
				return fmt.Errorf("path と --pck は同時に指定できません")
			case len(args) == 2:
				st, err := os.Stat(args[1])
				if err != nil {
					return fmt.Errorf("指定されたパスが見つかりません: %s", args[1])
				}
				if st.IsDir() {
					src.buildDir = args[1]
				} else {
					src.pck = args[1]
				}
			case u.pck != "":
				src.pck = u.pck
			default:
				return fmt.Errorf("アップロードするファイルを指定してください\n" +
					"  例: ur-uploader upload <game-id> build/Build.pck")
			}
			return runDeploy(cmd.Context(), args[0], &buildFlags{dir: "."}, src, &u)
		},
	}

	u.register(cmd)
	return cmd
}

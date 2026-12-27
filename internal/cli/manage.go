package cli

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/KOU050223/ur-uploader/internal/auth"
	"github.com/KOU050223/ur-uploader/internal/engine"
	"github.com/KOU050223/ur-uploader/internal/unityroom"
	"github.com/spf13/cobra"
)

func newGamesCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "games",
		Short: "自分が管理しているゲームの game-id を一覧する",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := newClient()
			if err != nil {
				return err
			}
			games, err := client.ListGames(cmd.Context())
			if err != nil {
				return err
			}
			if len(games) == 0 {
				fmt.Println("管理しているゲームがありません")
				return nil
			}
			for _, g := range games {
				fmt.Println(g)
			}
			return nil
		},
	}
}

func newPurgeCacheCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "purge-cache <game-id>",
		Short: "Web ビルドについてサーバーのキャッシュをクリアする",
		Long: `unityroom の「サーバーのキャッシュをクリア」ボタンと同じ操作を行います。
アップロードしたゲームが反映されない、うまく読み込まれない場合に使います。`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := newClient()
			if err != nil {
				return err
			}
			if err := client.PurgeCache(cmd.Context(), args[0]); err != nil {
				return err
			}
			fmt.Println("✓ サーバーのキャッシュをクリアしました")
			return nil
		},
	}
}

func newGDExtensionCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "gdextension",
		Aliases: []string{"gdext"},
		Short:   "GDExtension の .so / .wasm ファイルを管理する (Godot)",
	}

	var noPurge bool
	upload := &cobra.Command{
		Use:   "upload <game-id> <file>...",
		Short: "GDExtension のファイルをアップロードする",
		Long: `GDExtension の .so / .wasm ファイルを unityroom にアップロードします。
unityroom 上のパスはファイル名になります（フォルダは作られません）。

上書き時に必要なため、アップロード後にキャッシュを自動でクリアします。`,
		Args: cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := newClient()
			if err != nil {
				return err
			}
			return uploadGDExtensions(cmd.Context(), client, args[0], args[1:], !noPurge)
		},
	}
	upload.Flags().BoolVar(&noPurge, "no-purge", false, "アップロード後のキャッシュクリアを行わない")

	list := &cobra.Command{
		Use:   "list <game-id>",
		Short: "アップロード済みの GDExtension のファイルを一覧する",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := newClient()
			if err != nil {
				return err
			}
			files, err := client.ListGDExtensions(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if len(files) == 0 {
				fmt.Println("アップロード済みのファイルはありません")
				return nil
			}
			for _, f := range files {
				fmt.Printf("%-40s %10s  %s\n", f.Path, humanSize(f.Size), f.LastModified)
			}
			return nil
		},
	}

	purge := &cobra.Command{
		Use:   "purge-cache <game-id>",
		Short: "GDExtension についてサーバーのキャッシュをクリアする",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := newClient()
			if err != nil {
				return err
			}
			if err := client.PurgeGDExtensionCache(cmd.Context(), args[0]); err != nil {
				return err
			}
			fmt.Println("✓ GDExtension のキャッシュをクリアしました")
			return nil
		},
	}

	cmd.AddCommand(upload, list, purge)
	return cmd
}

func newDoctorCommand() *cobra.Command {
	var f buildFlags

	cmd := &cobra.Command{
		Use:   "doctor [game-id]",
		Short: "ログイン状態・unityroom 側の設定・ビルド環境を確認する",
		Long: `デプロイに必要な条件を、何もアップロードせずに確認します。

  - 認証情報が保存され、unityroom にログインできるか
  - game-id を指定した場合、そのゲームのエンジン設定と要求されるファイル
  - カレントディレクトリ（-C）のプロジェクトと、ビルドに使うエンジンの有無

unityroom 側の仕様変更で動かなくなったときの切り分けにも使えます。`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			ok := true
			fail := func(format string, a ...any) {
				ok = false
				fmt.Printf("✗ "+format+"\n", a...)
			}

			// 1. 認証
			var client *unityroom.Client
			path, _ := auth.Path()
			if auth.FromEnv() {
				path = "環境変数 " + auth.EnvToken
				fmt.Printf("  認証情報: %s を使います\n", path)
			}
			c, err := newClient()
			switch {
			case errors.Is(err, auth.ErrNotLoggedIn):
				fail("認証情報がありません (%s)。`ur-uploader login` を実行してください", path)
			case err != nil:
				fail("%v", err)
			default:
				if err := c.CheckLogin(ctx); err != nil {
					fail("unityroom にログインできません: %v", err)
				} else {
					fmt.Println("✓ unityroom にログインしています")
					client = c
				}
			}

			// 2. unityroom 側のゲーム設定
			var remote *unityroom.GameInfo
			if client != nil && len(args) == 1 {
				info, err := client.Inspect(ctx, args[0])
				if errors.Is(err, unityroom.ErrEngineNotSelected) {
					fmt.Printf("- %s: エンジンのバージョンが未選択です（deploy の実行時に自動で設定します）\n", args[0])
				} else if err != nil {
					fail("%v", err)
				} else {
					remote = info
					fmt.Printf("✓ %s: %s のアップロードを受け付けています\n", args[0], engineLabel(info.Engine))
					for _, t := range info.Targets {
						enc := ""
						if t.ContentEncoding != "" {
							enc = " (" + t.ContentEncoding + ")"
						}
						fmt.Printf("    - %s: *%s%s\n", t.Key, t.FileExtension, enc)
					}
				}
			} else if client != nil {
				if games, err := client.ListGames(ctx); err == nil && len(games) > 0 {
					fmt.Printf("  管理しているゲーム: %v\n", games)
					fmt.Println("  game-id を指定すると、そのゲームの設定も確認します")
				}
			}

			// 3. ローカルのプロジェクトとエンジン
			dir, _ := filepath.Abs(f.dir)
			var eng engine.Engine
			if f.engineName != "" {
				eng, err = engine.ByName(f.engineName)
			} else {
				eng, err = engine.Detect(dir)
			}
			explicit := cmd.Flags().Changed("dir") || f.engineName != ""
			if err != nil && explicit {
				// プロジェクトを明示したのに解決できない＝同じ指定の deploy も失敗する。
				fail("プロジェクト: %v", err)
			} else if err != nil {
				fmt.Printf("- プロジェクト: 検出できませんでした (%s)\n", dir)
			} else {
				fmt.Printf("✓ プロジェクト: %s (%s)\n", eng.Name(), dir)
				if remote != nil {
					if err := remote.CheckEngine(eng.Name(), args[0]); err != nil {
						fail("%v", err)
					}
				}
				exec := f.godotPath
				if eng.Name() == "unity" {
					exec = f.unityPath
				}
				if p, err := engine.FindExecutable(eng, dir, exec); err != nil {
					fail("%v", err)
				} else {
					fmt.Printf("✓ %s: %s\n", eng.Name(), p)
				}
			}

			if !ok {
				return fmt.Errorf("問題が見つかりました")
			}
			fmt.Println("\n問題は見つかりませんでした")
			return nil
		},
	}

	fl := cmd.Flags()
	fl.StringVarP(&f.dir, "dir", "C", ".", "プロジェクトのディレクトリ")
	fl.StringVar(&f.engineName, "engine", "", "エンジンを明示指定 (godot|unity)")
	fl.StringVar(&f.godotPath, "godot-path", "", "Godot 実行ファイルのパス")
	fl.StringVar(&f.unityPath, "unity-path", "", "Unity 実行ファイルのパス")
	return cmd
}

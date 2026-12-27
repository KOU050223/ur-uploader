package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/KOU050223/ur-uploader/internal/engine"
	"github.com/KOU050223/ur-uploader/internal/unityroom"
)

func newConfigureCommand() *cobra.Command {
	var f buildFlags
	var version string

	cmd := &cobra.Command{
		Use:   "configure <game-id>",
		Short: "unityroom 側のエンジンとバージョンをプロジェクトに合わせる",
		Long: `unityroom の「Webビルド設定」で、エンジンとバージョンをプロジェクトに合わせて設定します。
表示サイズや操作方法など、ほかの設定は変更しません。

バージョンが未選択のゲームは deploy が自動で設定するため、このコマンドは不要です。
エンジンのバージョンを上げたときや、設定だけを先に済ませたいときに使います。

設定済みのエンジンを切り替える場合（Godot → Unity など）は --engine の指定が必要です。`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, permalink := cmd.Context(), args[0]
			eng, dir, opts, err := f.resolve()
			if err != nil {
				return err
			}
			client, err := newClient()
			if err != nil {
				return err
			}
			cur, err := client.EngineSetting(ctx, permalink)
			if err != nil {
				return err
			}
			if cur.Version != "" && cur.Engine != eng.Name() && f.engineName == "" {
				return fmt.Errorf("%s は %s に設定されています。%s に切り替える場合は --engine %s を付けてください",
					permalink, engineLabel(cur.Engine), engineLabel(eng.Name()), eng.Name())
			}
			if cur.Version != "" {
				fmt.Printf("  現在の設定: %s %s\n", engineLabel(cur.Engine), cur.Version)
			}
			if version == "" {
				if version, err = engine.Version(ctx, eng, dir, opts.ExecPath); err != nil {
					return err
				}
			}
			return setEngine(ctx, client, permalink, eng.Name(), version)
		},
	}

	fl := cmd.Flags()
	fl.StringVarP(&f.dir, "dir", "C", ".", "プロジェクトのディレクトリ")
	fl.StringVar(&f.engineName, "engine", "", "エンジンを明示指定 (godot|unity)")
	fl.StringVar(&f.godotPath, "godot-path", "", "Godot 実行ファイルのパス")
	fl.StringVar(&version, "engine-version", "", "エンジンのバージョン (既定: プロジェクトから判定。例: 6000.7.1f1、4.7.1)")
	return cmd
}

// configureFromProject は、未選択のエンジン設定をプロジェクトに合わせて設定する。
func configureFromProject(ctx context.Context, c *unityroom.Client, permalink string, f *buildFlags) error {
	eng, dir, opts, err := f.resolve()
	if err != nil {
		return err
	}
	version, err := engine.Version(ctx, eng, dir, opts.ExecPath)
	if err != nil {
		return err
	}
	return setEngine(ctx, c, permalink, eng.Name(), version)
}

func setEngine(ctx context.Context, c *unityroom.Client, permalink, name, version string) error {
	choice, err := c.SetEngine(ctx, permalink, name, version)
	if err != nil {
		return err
	}
	fmt.Printf("✓ unityroom のエンジン設定: %s %s\n", engineLabel(name), choice)
	return nil
}

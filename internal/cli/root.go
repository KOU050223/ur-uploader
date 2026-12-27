// Package cli は ur-uploader のコマンドを定義する。
package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

// version はビルド時に -ldflags で埋め込む。
var version = "dev"

// SetVersion はビルド時のバージョンを設定する。
func SetVersion(v string) {
	if v != "" {
		version = v
	}
}

func init() {
	// Windows でエクスプローラーからダブルクリックされたときに出す案内（他の OS では使われない）。
	// 表示時間を 0 にすると、5 秒で閉じずに Enter を待つ。
	cobra.MousetrapHelpText = `ur-uploader はコマンドラインツールです。ダブルクリックでは使えません。

使い方:
  1. ur-uploader.exe をゲームのプロジェクトフォルダーに置く
     （Godot は project.godot、Unity は Assets フォルダーがある場所）
  2. そのフォルダーをエクスプローラーで開き、アドレスバーに powershell と入力して Enter
  3. 開いたウィンドウで次のように実行する

     .\ur-uploader.exe login
     .\ur-uploader.exe deploy <ゲームID>

詳しくは https://github.com/KOU050223/ur-uploader を参照してください。`
	cobra.MousetrapDisplayDuration = 0
}

// NewRootCommand はルートコマンドを作る。
func NewRootCommand() *cobra.Command {
	root := &cobra.Command{
		Use:   "ur-uploader",
		Short: "unityroom へのゲームアップロードを自動化する非公式CLI",
		Long: `ur-uploader は unityroom へのゲームアップロードを自動化する非公式ツールです。

Godot / Unity でビルドし、unityroom にアップロードするまでを1コマンドで実行します。

  ur-uploader login              初回のログイン（ブラウザが開きます）
  ur-uploader deploy <game-id>   ビルドしてアップロード
  ur-uploader doctor <game-id>   設定と環境の確認（何もアップロードしません）

これは非公式ツールであり、unityroom 運営とは関係ありません。`,
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	root.AddCommand(
		newLoginCommand(),
		newCreateCommand(),
		newDeployCommand(),
		newUploadCommand(),
		newConfigureCommand(),
		newIconCommand(),
		newSettingsCommand(),
		newPublishCommand(),
		newBuildCommand(),
		newGDExtensionCommand(),
		newStreamingAssetsCommand(),
		newPurgeCacheCommand(),
		newGamesCommand(),
		newDoctorCommand(),
	)
	return root
}

// Execute はコマンドを実行する。
func Execute() {
	if err := NewRootCommand().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "エラー:", err)
		os.Exit(1)
	}
}

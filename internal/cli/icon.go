package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/KOU050223/ur-uploader/internal/unityroom"
)

func newIconCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "icon <game-id> <画像>",
		Short: "ゲームのアイコンを設定する",
		Long: `ゲームページや一覧に表示されるアイコンを設定します。設定済みのアイコンは置き換えます。
タイトルや紹介文など、ほかの設定は変更しません。

  形式:   JPEG (.jpg / .jpeg)・GIF・PNG
  サイズ: 512KB 以下、推奨 512×512px（超える場合は unityroom 側で縮小されます）

画像は変換せず、そのまま送ります。`,
		Example: "  ur-uploader icon my-game icon.png",
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			icon, err := unityroom.LoadIcon(args[1])
			if err != nil {
				return err
			}
			client, err := newClient()
			if err != nil {
				return err
			}
			if err := client.SetIcon(cmd.Context(), args[0], icon); err != nil {
				return err
			}
			fmt.Printf("✓ アイコンを設定しました (%s)\n\n%s\n", icon.ContentType, unityroom.GameURL(args[0]))
			return nil
		},
	}
}

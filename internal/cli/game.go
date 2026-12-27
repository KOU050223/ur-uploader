package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/KOU050223/ur-uploader/internal/unityroom"
)

func newCreateCommand() *cobra.Command {
	var g unityroom.NewGame

	cmd := &cobra.Command{
		Use:   "create <game-id>",
		Short: "unityroom にゲームを新規登録する",
		Long: `unityroom にゲームを新規登録します。ビルドのアップロードや公開はしません。

game-id はゲームページの URL になります（半角の英小文字・数字・ハイフン・アンダーバー）。
  my-game  ->  https://unityroom.com/games/my-game`,
		Example: `  ur-uploader create my-game --title "ゲーム名" --playtime 10`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			g.Permalink = args[0]
			if g.Playtime != "" && !slices.Contains(unityroom.Playtimes, g.Playtime) {
				return fmt.Errorf("--playtime は %s のいずれかを指定してください (分。120 は2時間以上)",
					strings.Join(unityroom.Playtimes, " / "))
			}
			client, err := newClient()
			if err != nil {
				return err
			}
			if err := client.CreateGame(cmd.Context(), g); err != nil {
				return err
			}
			fmt.Printf("✓ ゲームを登録しました: %s\n", g.Title)
			// 登録は済んでいるので、確認できなくても失敗にはしない。
			if level, err := client.PublishLevel(cmd.Context(), g.Permalink); err == nil {
				fmt.Printf("  公開設定: %s\n", levelLabel(level))
			}
			fmt.Printf("\n%s\n\n次は `ur-uploader deploy %s` でビルドをアップロードできます\n",
				unityroom.GameURL(g.Permalink), g.Permalink)
			return nil
		},
	}

	fl := cmd.Flags()
	fl.StringVar(&g.Title, "title", "", "タイトル (必須)")
	fl.StringVar(&g.Introduction, "description", "", "紹介文")
	fl.StringVar(&g.Playtime, "playtime", "", "想定プレイ時間 (分): 3 / 10 / 30 / 60 / 120 (120 は2時間以上)")
	cmd.MarkFlagRequired("title")
	return cmd
}

// publishLevels は --level の値と公開設定の対応。
var publishLevels = map[string]unityroom.PublishLevel{
	"private": unityroom.PublishPrivate,
	"limited": unityroom.PublishLimited,
	"public":  unityroom.PublishPublic,
}

func levelLabel(l unityroom.PublishLevel) string {
	switch l {
	case unityroom.PublishPrivate:
		return "非公開 (private)"
	case unityroom.PublishLimited:
		return "限定公開 (limited)"
	case unityroom.PublishPublic:
		return "一般公開 (public)"
	}
	return string(l)
}

func newPublishCommand() *cobra.Command {
	var level string
	var yes bool

	cmd := &cobra.Command{
		Use:   "publish <game-id>",
		Short: "ゲームの公開設定を表示・変更する",
		Long: `ゲームの公開設定を変更します。--level を省略すると、現在の設定を表示するだけです。

  private   非公開    投稿者だけが見られる
  limited   限定公開  URL を知っている人が見られる（一覧や検索には出ない）
  public    一般公開  誰でも見られる（一覧に出る）

public にするときは確認を求めます。--yes で省略できます。`,
		Example: "  ur-uploader publish my-game --level limited",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, permalink := cmd.Context(), args[0]
			want, ok := publishLevels[level]
			if cmd.Flags().Changed("level") && !ok {
				return errors.New("--level は private / limited / public のいずれかを指定してください")
			}
			client, err := newClient()
			if err != nil {
				return err
			}
			cur, err := client.PublishLevel(ctx, permalink)
			if err != nil {
				return err
			}
			if !ok || cur == want {
				fmt.Printf("公開設定: %s\n", levelLabel(cur))
				return nil
			}
			if want == unityroom.PublishPublic && !yes {
				if err := confirm(os.Stdin, stdinIsTTY(),
					fmt.Sprintf("%s を一般公開します。unityroom の一覧に表示されます。よろしいですか？", permalink)); err != nil {
					return err
				}
			}
			if err := client.SetPublishLevel(ctx, permalink, want); err != nil {
				return err
			}
			fmt.Printf("✓ 公開設定を変更しました: %s → %s\n\n%s\n",
				levelLabel(cur), levelLabel(want), unityroom.GameURL(permalink))
			return nil
		},
	}

	fl := cmd.Flags()
	fl.StringVar(&level, "level", "", "公開設定 (private|limited|public)")
	fl.BoolVarP(&yes, "yes", "y", false, "一般公開の確認を省略する")
	return cmd
}

func stdinIsTTY() bool {
	st, err := os.Stdin.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// confirm は y の入力を求める。端末でなければ、意図しない実行を防ぐため拒否する。
func confirm(in io.Reader, tty bool, question string) error {
	if !tty {
		return errors.New("確認が必要な操作です。端末で実行するか、--yes を付けてください")
	}
	fmt.Printf("%s [y/N]: ", question)
	line, _ := bufio.NewReader(in).ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return nil
	}
	return errors.New("中止しました")
}

package cli

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/KOU050223/ur-uploader/internal/unityroom"
)

// windowFits は --fullscreen の値と設定の対応。
var windowFits = map[string]unityroom.WindowFit{
	"fixed": unityroom.FitFixed,
	"fit":   unityroom.FitContain,
	"fill":  unityroom.FitFill,
}

func newSettingsCommand() *cobra.Command {
	var width, height int
	var fullscreen, howto, memory, policy, policyText string
	var pixelated, mobile bool

	cmd := &cobra.Command{
		Use:   "settings <game-id>",
		Short: "表示サイズ・操作方法・実況ポリシーなどを表示・変更する",
		Long: `ゲームの設定を変更します。指定した項目だけを変更し、ほかは今の設定のまま残します。
オプションをすべて省略すると、現在の設定を表示するだけです。

--fullscreen (フルスクリーン表示の動作)
  fixed  表示サイズのまま、拡大縮小しない
  fit    縦横比を維持して、なるべく大きく表示する (unityroom の推奨)
  fill   縦横比に関係なく、画面全体に表示する

--live-policy (実況ポリシー。一般公開するには設定が必要)
  ok      自由に実況してよい (unityroomゲーム実況ポリシーが適用される)
  ng      実況してほしくない
  custom  独自のポリシー (--live-policy-text で内容を指定する)`,
		Example: `  ur-uploader settings my-game --width 960 --height 540 --howto "矢印キーで移動"
  ur-uploader settings my-game --memory 512 --mobile
  ur-uploader settings my-game --live-policy ok`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, permalink := cmd.Context(), args[0]
			set := cmd.Flags().Changed

			// 一部だけ保存される事態を避けるため、送信の前にすべての値を確かめる。
			if set("width") && width < 0 || set("height") && height < 0 {
				return errors.New("--width と --height は 0 以上で指定してください (0 は未設定に戻す)")
			}
			fit, ok := windowFits[fullscreen]
			if set("fullscreen") && !ok {
				return errors.New("--fullscreen は fixed / fit / fill のいずれかを指定してください")
			}
			memoryMB := 0
			if set("memory") {
				var err error
				if memoryMB, err = parseMemory(memory); err != nil {
					return err
				}
			}
			switch policy {
			case unityroom.PolicyOK, unityroom.PolicyNG:
				if set("live-policy-text") {
					return errors.New("--live-policy-text は --live-policy custom と併せて指定してください")
				}
			case unityroom.PolicyCustom:
				if strings.TrimSpace(policyText) == "" {
					return errors.New("--live-policy custom には --live-policy-text でポリシーの内容を指定してください")
				}
			default:
				if set("live-policy") {
					return errors.New("--live-policy は ok / ng / custom のいずれかを指定してください")
				}
				if set("live-policy-text") {
					return errors.New("--live-policy-text は --live-policy custom と併せて指定してください")
				}
			}

			client, err := newClient()
			if err != nil {
				return err
			}
			display, err := client.UpdateDisplaySettings(ctx, permalink, func(d *unityroom.DisplaySettings) {
				if set("width") {
					d.Width = width
				}
				if set("height") {
					d.Height = height
				}
				if set("fullscreen") {
					d.Fit = fit
				}
				if set("howto") {
					d.HowTo = howto
				}
				if set("memory") {
					d.MemoryMB = memoryMB
				}
				if set("pixelated") {
					d.Pixelated = pixelated
				}
				if set("mobile") {
					d.Mobile = mobile
				}
			})
			if err != nil {
				return err
			}
			if set("live-policy") {
				err := client.SetGameplayPolicy(ctx, permalink, unityroom.GameplayPolicy{Kind: policy, Text: policyText})
				if err != nil {
					return fmt.Errorf("実況ポリシー: %w", err)
				}
			}
			live, err := client.GameplayPolicy(ctx, permalink)
			if err != nil {
				return err
			}
			if cmd.Flags().NFlag() > 0 {
				fmt.Println("✓ 設定しました")
			}
			printSettings(display, live)
			return nil
		},
	}

	fl := cmd.Flags()
	fl.IntVar(&width, "width", 0, "表示サイズの幅 (0 で未設定に戻す)")
	fl.IntVar(&height, "height", 0, "表示サイズの高さ (0 で未設定に戻す)")
	fl.StringVar(&fullscreen, "fullscreen", "", "フルスクリーン表示の動作 (fixed|fit|fill)")
	fl.StringVar(&howto, "howto", "", "操作方法の説明")
	fl.StringVar(&memory, "memory", "", "割り当てメモリサイズ (例: 256、512MB、1GB)")
	fl.BoolVar(&pixelated, "pixelated", false, "ドット絵をはっきり表示する (解除は --pixelated=false)")
	fl.BoolVar(&mobile, "mobile", false, "モバイルブラウザで遊べる (解除は --mobile=false)")
	fl.StringVar(&policy, "live-policy", "", "実況ポリシー (ok|ng|custom)")
	fl.StringVar(&policyText, "live-policy-text", "", "独自の実況ポリシーの内容")
	return cmd
}

// parseMemory は 256、512MB、1GB などを MB 単位の数値にする。
func parseMemory(s string) (int, error) {
	num, unit := strings.ToUpper(strings.TrimSpace(s)), 1
	if n, ok := strings.CutSuffix(num, "GB"); ok {
		num, unit = n, 1024
	} else {
		num = strings.TrimSuffix(num, "MB")
	}
	n, err := strconv.Atoi(strings.TrimSpace(num))
	if err != nil || n <= 0 || n > 1<<20 {
		return 0, fmt.Errorf("--memory は 256、512MB、1GB のように指定してください: %q", s)
	}
	return n * unit, nil
}

func printSettings(d unityroom.DisplaySettings, live unityroom.GameplayPolicy) {
	size := func(n int) string {
		if n == 0 {
			return "未設定"
		}
		return strconv.Itoa(n)
	}
	yesNo := func(b bool) string {
		if b {
			return "はい"
		}
		return "いいえ"
	}
	// 複数行の文章は、2行目以降も字下げする。
	text := func(s string) string {
		if strings.TrimSpace(s) == "" {
			return "未設定"
		}
		return strings.ReplaceAll(strings.TrimSpace(s), "\n", "\n    ")
	}
	fit := string(d.Fit)
	for name, f := range windowFits {
		if f == d.Fit {
			fit = name
		}
	}
	policy := map[string]string{
		"": "未設定", unityroom.PolicyOK: "OK (ok)", unityroom.PolicyNG: "NG (ng)",
		unityroom.PolicyCustom: "カスタム (custom)\n    " + text(live.Text),
	}[live.Kind]

	fmt.Printf("  表示サイズ: 幅 %s / 高さ %s\n", size(d.Width), size(d.Height))
	fmt.Printf("  フルスクリーン表示: %s\n", fit)
	fmt.Printf("  メモリサイズ: %dMB\n", d.MemoryMB)
	fmt.Printf("  ドット絵をはっきり表示: %s\n", yesNo(d.Pixelated))
	fmt.Printf("  モバイルブラウザで遊べる: %s\n", yesNo(d.Mobile))
	fmt.Printf("  操作方法: %s\n", text(d.HowTo))
	fmt.Printf("  実況ポリシー: %s\n", policy)
}

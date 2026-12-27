package cli

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/KOU050223/ur-uploader/internal/auth"
	"github.com/KOU050223/ur-uploader/internal/browser"
	"github.com/spf13/cobra"
)

func newLoginCommand() *cobra.Command {
	var (
		manual      bool
		browserPath string
		timeout     time.Duration
	)

	cmd := &cobra.Command{
		Use:   "login",
		Short: "unityroom にログインして認証情報を保存する",
		Long: `unityroom の認証情報を保存します。

ブラウザが開くので、unityroom にログインしてください。
ログインを検知すると自動的に認証情報を保存し、ブラウザを閉じます。

保存は初回の一度だけで済みます。`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if manual {
				return runManualLogin()
			}
			if err := runBrowserLogin(cmd.Context(), browserPath, timeout); err != nil {
				// ブラウザが見つからない場合などは手動方式を案内する。
				return fmt.Errorf("%w\n\n`ur-uploader login --manual` で手動入力に切り替えられます", err)
			}
			return nil
		},
	}

	fl := cmd.Flags()
	fl.BoolVar(&manual, "manual", false, "ブラウザを使わず Cookie を手入力する")
	fl.StringVar(&browserPath, "browser", "", "使用するブラウザの実行ファイル")
	fl.DurationVar(&timeout, "timeout", 5*time.Minute, "ログイン待機のタイムアウト")
	return cmd
}

func newTokenCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "token",
		Short: "CI 用に、保存済みの認証トークンを出力する",
		Long: `保存済みの認証情報（Cookie）を、1行の文字列として標準出力に出します。

CI では、この値を環境変数 ` + auth.EnvToken + ` に設定すると
login なしで deploy などを実行できます。GitHub Actions なら次のように登録できます。

  ur-uploader token | gh secret set ` + auth.EnvToken + `

出力はログイン状態そのものです。他人に見せたり、リポジトリにコミットしたりしないでください。`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if auth.FromEnv() {
				return fmt.Errorf("環境変数 %s が設定されています。保存済みのトークンを出すには、外してから実行してください", auth.EnvToken)
			}
			creds, err := auth.Load()
			if err != nil {
				return err
			}
			if isTTY {
				fmt.Fprintln(os.Stderr, "注意: 以下はログイン状態そのものです。他人に見せないでください。")
			}
			fmt.Println(creds.Header())
			return nil
		},
	}
}

// runBrowserLogin はブラウザを起動し、ログイン完了を検知して保存する。
func runBrowserLogin(ctx context.Context, browserPath string, timeout time.Duration) error {
	b, err := browser.Find(browserPath)
	if err != nil {
		return err
	}
	fmt.Printf("✓ ブラウザ: %s\n", b.Name)

	sess, err := browser.Launch(ctx, b, browser.LoginURL)
	if err != nil {
		return err
	}
	defer sess.Close()

	fmt.Println()
	fmt.Println("ブラウザで unityroom にログインしてください。")
	fmt.Println("（このウィンドウは普段のブラウザとは別のプロファイルで動いています）")
	fmt.Println()

	last := -1
	cookies, err := browser.WaitForLogin(ctx, sess, timeout, func(elapsed time.Duration) {
		if s := int(elapsed.Seconds()); s != last {
			last = s
			progressf("  ログイン待機中... %ds", s)
		}
	})
	clearLine()
	if err != nil {
		return err
	}

	creds := &auth.Credentials{}
	for _, c := range cookies {
		creds.Cookies = append(creds.Cookies, auth.Cookie{Name: c.Name, Value: c.Value})
	}
	if err := auth.Save(creds); err != nil {
		return err
	}

	path, _ := auth.Path()
	fmt.Println("✓ ログインを検知しました")
	fmt.Printf("✓ 認証情報を保存しました: %s\n", path)
	return nil
}

// runManualLogin はブラウザ制御を使わず、Cookie を手入力してもらう。
func runManualLogin() error {
	fmt.Println("unityroom にログインします。")
	fmt.Println()

	if err := openBrowser(browser.LoginURL); err != nil {
		fmt.Printf("ブラウザで開いてください: %s\n", browser.LoginURL)
	} else {
		fmt.Printf("ブラウザで開きました: %s\n", browser.LoginURL)
	}

	fmt.Println()
	fmt.Println("ログイン後、以下の手順で Cookie の値を取得してください:")
	fmt.Println()
	fmt.Println("  1. F12 で開発者ツールを開く")
	fmt.Println("  2. Application（アプリケーション）タブ → Cookies → https://unityroom.com")
	fmt.Println("  3. remember_token と user_id の Value をそれぞれコピー")
	fmt.Println("     （両方そろわないとログイン状態になりません）")
	fmt.Println()

	r := bufio.NewReader(os.Stdin)
	creds := &auth.Credentials{}
	for _, name := range []string{auth.RequiredCookie, auth.UserIDCookie} {
		fmt.Printf("%s を貼り付けてください: ", name)
		v, err := readLine(r)
		if err != nil {
			return err
		}
		v = strings.TrimSpace(v)
		// 誤って "name=xxx" の形で貼られることを想定して吸収する。
		if n, rest, ok := strings.Cut(v, "="); ok && strings.TrimSpace(n) == name {
			v = strings.TrimSpace(rest)
		}
		if v == "" {
			return fmt.Errorf("%s が空です", name)
		}
		creds.Cookies = append(creds.Cookies, auth.Cookie{Name: name, Value: v})
	}
	if err := auth.Save(creds); err != nil {
		return err
	}

	path, _ := auth.Path()
	fmt.Println()
	fmt.Printf("✓ 認証情報を保存しました: %s\n", path)
	return nil
}

func readLine(r *bufio.Reader) (string, error) {
	line, err := r.ReadString('\n')
	if err != nil && line == "" {
		return "", fmt.Errorf("入力を読み取れません: %w", err)
	}
	return line, nil
}

// openBrowser は既定のブラウザで URL を開く。
func openBrowser(url string) error {
	var cmd string
	var args []string

	switch runtime.GOOS {
	case "darwin":
		cmd = "open"
		args = []string{url}
	case "windows":
		cmd = "rundll32"
		args = []string{"url.dll,FileProtocolHandler", url}
	default:
		cmd = "xdg-open"
		args = []string{url}
	}
	return exec.Command(cmd, args...).Start()
}

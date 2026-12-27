package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/KOU050223/ur-uploader/internal/engine"
	"github.com/KOU050223/ur-uploader/internal/unityroom"
)

func newStreamingAssetsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "streaming-assets",
		Short: "Unity の StreamingAssets を管理する",
		Long: `Unity の StreamingAssets を管理します。
deploy と upload は StreamingAssets も自動でアップロードするため、通常は不要です。`,
	}

	upload := &cobra.Command{
		Use:   "upload <game-id> <path>",
		Short: "ビルド出力に含まれる StreamingAssets だけをアップロードする",
		Long: `Unity の WebGL ビルドの出力フォルダ (例: Build/WebGL) にある StreamingAssets をアップロードします。

unityroom にあるファイルは、同じパスのものだけが上書きされます。削除はしません。`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, permalink := cmd.Context(), args[0]
			dir := engine.UnityStreamingAssets(args[1])
			if dir == "" {
				return fmt.Errorf("StreamingAssets フォルダが見つかりません: %s\n"+
					"  Unity の WebGL ビルドの出力フォルダを指定してください", args[1])
			}
			client, err := newClient()
			if err != nil {
				return err
			}
			files, err := streamingAssets(ctx, client, permalink, dir)
			if err != nil {
				return err
			}
			if len(files) == 0 {
				return fmt.Errorf("アップロードするファイルがありません: %s", dir)
			}
			return uploadStreamingAssets(ctx, client, permalink, files)
		},
	}

	list := &cobra.Command{
		Use:   "list <game-id>",
		Short: "アップロード済みの StreamingAssets のファイルを一覧する",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := newClient()
			if err != nil {
				return err
			}
			files, err := client.ListStreamingAssets(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			printStoredFiles(files)
			return nil
		},
	}

	cmd.AddCommand(upload, list)
	return cmd
}

// streamingAssets は dir のファイルを集め、unityroom の制約を満たすかを確かめる。
func streamingAssets(ctx context.Context, c *unityroom.Client, permalink, dir string) ([]unityroom.LocalFile, error) {
	files, empty, err := unityroom.StreamingAssetsFiles(dir)
	for _, f := range empty {
		fmt.Printf("  空のファイルは unityroom が受け付けないため送りません: StreamingAssets/%s\n", f.Path)
	}
	if err != nil || len(files) == 0 {
		return nil, err
	}
	if err := c.CheckStreamingAssets(ctx, permalink, files); err != nil {
		return nil, fmt.Errorf("StreamingAssets をアップロードできません: %w", err)
	}
	return files, nil
}

func uploadStreamingAssets(ctx context.Context, c *unityroom.Client, permalink string, files []unityroom.LocalFile) error {
	if err := c.UploadStreamingAssets(ctx, permalink, files, progressPrinter("StreamingAssets をアップロード中")); err != nil {
		clearLine()
		return fmt.Errorf("StreamingAssets をアップロードできませんでした: %w", err)
	}
	donef("✓ StreamingAssets をアップロードしました (%d件)\n", len(files))
	// 上書き時は必ずキャッシュをクリアするよう unityroom の画面に書かれている。
	if err := c.PurgeStreamingAssetsCache(ctx, permalink); err != nil {
		return fmt.Errorf("StreamingAssets のキャッシュクリアに失敗しました: %w", err)
	}
	fmt.Println("✓ StreamingAssets のキャッシュをクリアしました")

	// 以前のファイルは unityroom に残る。アップロードは済んでいるので、一覧を取れなくても失敗にはしない。
	if stored, err := c.ListStreamingAssets(ctx, permalink); err == nil {
		if n := countOnlyStored(stored, files); n > 0 {
			fmt.Printf("  今回のビルドに無いファイルが unityroom に %d 件残っています。不要なら画面から削除してください\n", n)
		}
	}
	return nil
}

// countOnlyStored は unityroom にだけあるファイルの数を返す。
func countOnlyStored(stored []unityroom.StoredFile, files []unityroom.LocalFile) int {
	local := map[string]bool{}
	for _, f := range files {
		local[f.Path] = true
	}
	n := 0
	for _, s := range stored {
		if !local[s.Path] {
			n++
		}
	}
	return n
}

func printStoredFiles(files []unityroom.StoredFile) {
	if len(files) == 0 {
		fmt.Println("アップロード済みのファイルはありません")
		return
	}
	for _, f := range files {
		fmt.Printf("%-40s %10s  %s\n", f.Path, humanSize(f.Size), f.LastModified)
	}
}

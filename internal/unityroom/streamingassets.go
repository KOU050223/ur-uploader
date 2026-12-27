package unityroom

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
)

var streamingAssetsStore = newFileStore("streaming_assets", "streaming-assets-uploader",
	errors.New("StreamingAssets のアップロード画面を読み取れません。unityroom側の仕様変更の可能性があります"))

// StreamingAssetsFiles は StreamingAssets フォルダの中でアップロードの対象になるファイルを集める。
// 名前が . で始まるファイルとフォルダは、Web UI と同じく対象にしない。
// 空のファイルは unityroom が受け付けないため、empty に分けて返す。
func StreamingAssetsFiles(dir string) (files, empty []LocalFile, err error) {
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p != dir && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		f := LocalFile{Path: filepath.ToSlash(rel), Local: p}
		if info, err := d.Info(); err != nil {
			return err
		} else if info.Mode().IsRegular() && info.Size() == 0 {
			empty = append(empty, f)
			return nil
		}
		files = append(files, f)
		return nil
	})
	if err != nil {
		return nil, nil, fmt.Errorf("StreamingAssets を読み取れません: %w", err)
	}
	return files, empty, nil
}

// CheckStreamingAssets はアップロードせずに、ファイルが unityroom の制約を満たすかを確かめる。
func (c *Client) CheckStreamingAssets(ctx context.Context, permalink string, files []LocalFile) error {
	return c.checkStore(ctx, permalink, streamingAssetsStore, files)
}

// UploadStreamingAssets は StreamingAssets をアップロードする。
func (c *Client) UploadStreamingAssets(ctx context.Context, permalink string, files []LocalFile, onProgress ProgressFunc) error {
	return c.uploadStore(ctx, permalink, streamingAssetsStore, files, onProgress)
}

// ListStreamingAssets は unityroom に保存されている StreamingAssets のファイルを返す。
func (c *Client) ListStreamingAssets(ctx context.Context, permalink string) ([]StoredFile, error) {
	return c.listStore(ctx, permalink, streamingAssetsStore)
}

// PurgeStreamingAssetsCache は StreamingAssets についてサーバーのキャッシュをクリアする。
func (c *Client) PurgeStreamingAssetsCache(ctx context.Context, permalink string) error {
	return c.purgeStore(ctx, permalink, streamingAssetsStore)
}

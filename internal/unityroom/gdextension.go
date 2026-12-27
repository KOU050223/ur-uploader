package unityroom

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

var gdextensionStore = newFileStore("gdextensions", "gdextensions-uploader",
	// Unity のゲームではこの画面にアップローダが表示されない。
	errors.New("GDExtension のアップロード画面が見つかりません。\n"+
		"  unityroom 側のエンジン設定が Godot になっているか確認してください"))

// gdextensionFiles は unityroom 上のパスをファイル名（フォルダなし）にする。
func gdextensionFiles(files []string) ([]LocalFile, error) {
	if len(files) == 0 {
		return nil, errors.New("アップロードする .so / .wasm ファイルを指定してください")
	}
	var out []LocalFile
	for _, f := range files {
		name := filepath.Base(f)
		if !strings.HasSuffix(name, ".so") && !strings.HasSuffix(name, ".wasm") {
			return nil, fmt.Errorf(".so または .wasm ファイルのみアップロードできます: %s", f)
		}
		out = append(out, LocalFile{Path: name, Local: f})
	}
	return out, nil
}

// CheckGDExtensions はアップロードせずに、ファイルが unityroom の制約を満たすかを確かめる。
// 他の成果物を送る前に呼び、途中で失敗して一部だけ更新される事態を避けるために使う。
func (c *Client) CheckGDExtensions(ctx context.Context, permalink string, files []string) error {
	local, err := gdextensionFiles(files)
	if err != nil {
		return err
	}
	return c.checkStore(ctx, permalink, gdextensionStore, local)
}

// UploadGDExtensions は GDExtension の .so / .wasm ファイルをアップロードする。
// unityroom 上のパスはファイル名（フォルダなし）になる。
func (c *Client) UploadGDExtensions(ctx context.Context, permalink string, files []string, onProgress ProgressFunc) error {
	local, err := gdextensionFiles(files)
	if err != nil {
		return err
	}
	return c.uploadStore(ctx, permalink, gdextensionStore, local, onProgress)
}

// ListGDExtensions は unityroom に保存されている GDExtension のファイルを返す。
func (c *Client) ListGDExtensions(ctx context.Context, permalink string) ([]StoredFile, error) {
	return c.listStore(ctx, permalink, gdextensionStore)
}

// PurgeGDExtensionCache は GDExtension についてサーバーのキャッシュをクリアする。
func (c *Client) PurgeGDExtensionCache(ctx context.Context, permalink string) error {
	return c.purgeStore(ctx, permalink, gdextensionStore)
}

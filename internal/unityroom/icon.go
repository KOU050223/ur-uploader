package unityroom

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"strings"

	"golang.org/x/net/html"
)

// maxIconSize は unityroom が受け付けるアイコンの最大サイズ。
const maxIconSize = 512 << 10

// iconExtensions は unityroom が受け付ける画像の形式と、送信時の拡張子。
var iconExtensions = map[string]string{
	"image/jpeg": ".jpg",
	"image/gif":  ".gif",
	"image/png":  ".png",
}

var errInfoChanged = errors.New(
	"基本情報のフォームを読み取れません。unityroom側の仕様変更の可能性があります")

// Icon は検証済みのアイコン画像。
type Icon struct {
	// ContentType は中身から判定した形式（image/jpeg など）。
	ContentType string
	data        []byte
}

// LoadIcon は画像を読み込み、unityroom が受け付けるものかを確認する。
//
// 拡張子は大文字だったり中身と違っていたりするため、形式は中身で判定する。
// 再エンコードすると GIF のアニメーションや画質が失われるため、データは変換しない。
func LoadIcon(path string) (*Icon, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("画像を開けません: %w", err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("画像を読み取れません: %w", err)
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("ファイルではありません: %s", path)
	}

	// 大きなファイルを読み切らないよう、上限を超えたと分かる分だけ読む。
	data, err := io.ReadAll(io.LimitReader(f, maxIconSize+1))
	if err != nil {
		return nil, fmt.Errorf("画像を読み取れません: %w", err)
	}
	contentType := http.DetectContentType(data)
	if _, ok := iconExtensions[contentType]; !ok {
		return nil, fmt.Errorf("対応していない形式です: %s\n"+
			"  JPEG (.jpg / .jpeg)・GIF・PNG のいずれかを指定してください", path)
	}
	if len(data) > maxIconSize {
		return nil, fmt.Errorf("画像が大きすぎます (%dKB): %s\n"+
			"  512KB 以下にしてください（推奨サイズは 512×512px）", (st.Size()+1023)/1024, path)
	}
	return &Icon{ContentType: contentType, data: data}, nil
}

// SetIcon はゲームのアイコンを設定する。
// 同じフォームにあるタイトルや紹介文などは、現在の値のまま送る。
func (c *Client) SetIcon(ctx context.Context, permalink string, icon *Icon) error {
	pageURL := c.settingsURL(permalink, "info")
	page, err := c.getPage(ctx, pageURL)
	if err != nil {
		return c.friendly(err, permalink)
	}
	form := findSettingsForm(page.body, "info")
	if form == nil {
		return errInfoChanged
	}
	values := formValues(form, nil)
	field := iconField(form)
	if field == "" || values.Get("authenticity_token") == "" || values.Get("game[title]") == "" {
		return errInfoChanged
	}

	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for name, vs := range values {
		for _, v := range vs {
			if err := w.WriteField(name, v); err != nil {
				return err
			}
		}
	}
	header := textproto.MIMEHeader{}
	// 手元のファイル名は送らず、中身の形式に合う拡張子を付ける。
	header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="icon%s"`,
		field, iconExtensions[icon.ContentType]))
	header.Set("Content-Type", icon.ContentType)
	part, err := w.CreatePart(header)
	if err != nil {
		return err
	}
	if _, err := part.Write(icon.data); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}

	req, err := c.newRequest(ctx, http.MethodPost, c.base+attr(form, "action"), &body, page.jar)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Origin", c.base)
	req.Header.Set("Referer", pageURL)
	resp, err := c.page.Do(req)
	if err != nil {
		return fmt.Errorf("アイコンの送信に失敗しました: %w", err)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return fmt.Errorf("アイコンを設定できませんでした (status=%d)", resp.StatusCode)
	}

	// 入力エラーでも 200 で画面が返ることがあるため、保存されたことを読み直して確かめる。
	saved, err := c.getPage(ctx, pageURL)
	if err != nil {
		return c.friendly(err, permalink)
	}
	title := values.Get("game[title]")
	if after := iconURL(saved.body, title); after == "" || after == iconURL(page.body, title) {
		return fmt.Errorf("アイコンが保存されたことを確認できませんでした。\n"+
			"  %s を開いて確認してください", pageURL)
	}
	return nil
}

// iconField はアイコンのファイル選択欄の名前を返す。
func iconField(form *html.Node) string {
	for n := range form.Descendants() {
		if n.Type == html.ElementNode && n.Data == "input" && attr(n, "type") == "file" &&
			attr(n, "name") == "game[filename]" {
			return attr(n, "name")
		}
	}
	return ""
}

// iconURL は設定画面に表示されているアイコンの URL を返す。未設定なら空。
// URL には更新時刻が含まれ、保存のたびに変わる。
func iconURL(body []byte, title string) string {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return ""
	}
	for n := range doc.Descendants() {
		// 投稿者のアイコンも同じ形式なので、代替テキスト（タイトル）と遅延読み込みで見分ける。
		if n.Type == html.ElementNode && n.Data == "img" && attr(n, "alt") == title && hasAttr(n, "loading") {
			if src := attr(n, "src"); !strings.Contains(src, "/no_image") {
				return src
			}
		}
	}
	return ""
}

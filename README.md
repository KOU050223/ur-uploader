# ur-uploader

**unityroom へのゲームアップロードを自動化する非公式CLIツール**

```bash
$ ur-uploader deploy my-game

✓ unityroom: my-game (Godot)
✓ godot プロジェクトを検出しました
✓ ビルド完了 (2.3s)
✓ アップロード完了 (1.2s)

https://unityroom.com/games/my-game
```

> [!IMPORTANT]
> これは**非公式ツール**です。unityroom 運営とは関係ありません。
> 公式APIが提供されていないため、Web UI が内部で使っているエンドポイントを
> 利用しています。予告なく動作しなくなる可能性があります。

## できること

- **Godot / Unity** の Web ビルド → unityroom へのアップロードを1コマンドで
- 単一バイナリで動作（ランタイム不要）
- エンジンの自動判定と、**ビルド前の事前確認**（ログイン状態・unityroom 側のエンジン設定）
- GDExtension（.so / .wasm）のアップロード
- ゲームの新規登録と、公開設定の変更
- 表示サイズ・操作方法・実況ポリシーなどの設定
- unityroom 側のエンジン・バージョンの設定
- ゲームのアイコンの設定（JPEG / GIF / PNG）
- サーバーのキャッシュクリア
- `doctor` による設定・環境の確認

現在の対応状況（2026-12-28 時点の unityroom で確認）:

| | 状況 |
|---|---|
| Godot の Web ビルド | ✅ 対応（実アップロードで確認済み） |
| GDExtension | ✅ 対応（実アップロードで確認済み） |
| Unity の WebGL ビルド | ✅ 対応（Gzip 圧縮のみ。実アップロードで確認済み） |

## インストール

### Windows

[![Windows 版をダウンロード](https://img.shields.io/badge/Windows-ur--uploader.exe%20をダウンロード-0078D4?style=for-the-badge&logo=windows&logoColor=white)](https://github.com/KOU050223/ur-uploader/releases/latest/download/ur-uploader.exe)

ボタンから最新版の `ur-uploader.exe` を直接ダウンロードできます。展開やインストールは不要です。

1. ダウンロードした `ur-uploader.exe` を、ゲームのプロジェクトフォルダーに置く
   （Godot は `project.godot`、Unity は `Assets` フォルダーがある場所）
2. そのフォルダーをエクスプローラーで開き、アドレスバーに `powershell` と入力して Enter
3. 開いたウィンドウで実行する

```powershell
.\ur-uploader.exe login
.\ur-uploader.exe deploy my-game
```

> [!NOTE]
> 署名のないアプリのため、初回の実行時に「Windows によって PC が保護されました」と表示されることがあります。
> 「詳細情報」→「実行」で起動できます。
> Git で管理しているプロジェクトでは、`ur-uploader.exe` を `.gitignore` に追加してください。

どのフォルダーからでも `ur-uploader` で呼び出したい場合は、exe を任意のフォルダーに置き、そのフォルダーを環境変数 `PATH` に追加してください。

### macOS / Linux（Homebrew）

```bash
brew install --cask KOU050223/tap/ur-uploader
```

### その他のバイナリ

[最新のリリース](https://github.com/KOU050223/ur-uploader/releases/latest)の Assets から、お使いの環境のファイルをダウンロードして展開し、PATH の通った場所に置いてください。

| OS | ファイル |
|---|---|
| macOS (Apple Silicon) | `ur-uploader_<バージョン>_darwin_arm64.tar.gz` |
| macOS (Intel) | `ur-uploader_<バージョン>_darwin_amd64.tar.gz` |
| Linux | `ur-uploader_<バージョン>_linux_amd64.tar.gz` / `linux_arm64.tar.gz` |
| Windows（zip 版） | `ur-uploader_<バージョン>_windows_amd64.zip` |

### go install

```bash
go install github.com/KOU050223/ur-uploader@latest
```

## 使い方

### 1. ログイン（初回のみ）

```bash
ur-uploader login
```

ブラウザが開くので unityroom にログインしてください。
ログインを検知すると自動的に認証情報を保存し、ブラウザを閉じます。

認証情報は `~/.ur-uploader/auth.json` に保存されます（パーミッション 0600）。

> [!NOTE]
> ブラウザは同梱していません。お使いの **Chrome / Edge / Brave** を使います。
> 普段のブラウザとは別の一時プロファイルで起動するため、
> 起動中のブラウザを閉じる必要はなく、そちらには影響しません。
> 一時プロファイルは終了時に削除されます。

<details>
<summary>ブラウザの起動オプションについて</summary>

`login` では、起動したブラウザに
`--disable-blink-features=AutomationControlled` を指定しています。

これを付けないと、Google のログイン画面が
「このブラウザまたはアプリは安全でない可能性があります」として
ログインを拒否し、**自分のアカウントにログインできません**。

ログイン操作そのものは利用者ご自身が手動で行います。
このツールが ID やパスワードを入力・保存することはありません。
取得するのは、ログイン後に発行される Cookie のみです。

この挙動を避けたい場合は `--manual` をご利用ください。

</details>

ブラウザが見つからない場合や、自動起動を使いたくない場合は手動入力も使えます。

```bash
ur-uploader login --manual   # Cookie を自分で貼り付ける
ur-uploader login --browser /path/to/chrome   # ブラウザを明示指定
```

### 2. 確認（任意）

```bash
ur-uploader doctor <game-id>
```

ログイン状態、unityroom 側のエンジン設定、ビルドに使うエンジンの有無を確認します。
何もアップロードしません。

### 3. ゲームの登録（新しいゲームの場合）

```bash
ur-uploader create my-game --title "ゲーム名" --description "紹介文" --playtime 10
```

`my-game` はゲームページの URL になります。半角の英小文字・数字・ハイフン・アンダーバーが使えます。
登録だけを行い、ビルドのアップロードや公開はしません。

### 4. デプロイ

```bash
# プロジェクトのディレクトリで
ur-uploader deploy <game-id>
```

`game-id` は unityroom のゲームURLの末尾部分です（`ur-uploader games` でも一覧できます）。

```
https://unityroom.com/games/my-game
                            ^^^^^^^ これ
```

ビルドの前に unityroom 側の設定を確認するため、
エンジン設定の食い違いやログイン切れでビルド時間を無駄にすることはありません。

作成直後でエンジンのバージョンが未選択のゲームは、`deploy` がプロジェクトに合わせて自動で設定します。
設定済みのゲームは変更しません。エンジンのバージョンを上げたときは `configure` を実行してください。

```bash
ur-uploader configure my-game
```

## コマンド

| コマンド | 説明 |
|---|---|
| `login` | 認証情報を保存する（初回のみ） |
| `deploy <game-id>` | ビルドしてアップロード |
| `configure <game-id>` | unityroom 側のエンジンとバージョンをプロジェクトに合わせる |
| `icon <game-id> <画像>` | ゲームのアイコンを設定する |
| `create <game-id>` | ゲームを新規登録する（公開はしない） |
| `publish <game-id>` | 公開設定を表示・変更する |
| `settings <game-id>` | 表示サイズ・操作方法・実況ポリシーなどを表示・変更する |
| `build` | ビルドのみ |
| `upload <game-id> <path>` | 既存の成果物をアップロード（Godot は pck、Unity は出力フォルダ） |
| `gdextension upload <game-id> <file>...` | GDExtension の .so / .wasm をアップロード |
| `gdextension list <game-id>` | アップロード済みの GDExtension を一覧 |
| `streaming-assets upload <game-id> <path>` | Unity の StreamingAssets だけをアップロード |
| `streaming-assets list <game-id>` | アップロード済みの StreamingAssets を一覧 |
| `purge-cache <game-id>` | サーバーのキャッシュをクリア |
| `games` | 自分が管理しているゲームの game-id を一覧 |
| `doctor [game-id]` | ログイン状態・unityroom 側の設定・ビルド環境を確認 |

### 主なオプション

```bash
-C, --dir <path>          プロジェクトのディレクトリ（既定: .）
    --engine <name>       エンジンを明示指定 (godot|unity)
    --no-build            ビルドせず既存の成果物を使う
    --pck <file>          アップロードする pck を直接指定（Godot）
    --gdextension <file>  併せて GDExtension をアップロード（複数指定可）
    --no-streaming-assets StreamingAssets をアップロードしない（Unity）
    --purge-cache         アップロード後にサーバーのキャッシュをクリア
-o, --output <dir>        ビルド出力先（既定: Godot は export_presets.cfg、Unity は Build/WebGL）
    --preset <name>       Godot のエクスポートプリセット名（既定: Web 向けを自動選択）
    --build-method <m>    Unity のビルドメソッド（例: BuildScript.BuildWebGL）
-v, --verbose             エンジンの出力を表示
```

アップロードしたゲームが反映されない場合は `--purge-cache`（または `purge-cache`）を試してください。

### アイコン

```bash
ur-uploader icon my-game icon.gif
```

- 使える形式は **JPEG (.jpg / .jpeg)・GIF・PNG** です。拡張子ではなく、ファイルの中身で判定します。
- **512KB 以下**にしてください。推奨サイズは 512×512px です（超える場合は unityroom 側で縮小されます）。
- 画像は変換せず、そのまま送ります。
- タイトルや紹介文など、ほかの設定は変更しません。

### 表示サイズ・操作方法・実況ポリシーなど

```bash
ur-uploader settings my-game                              # 現在の設定を表示
ur-uploader settings my-game --width 960 --height 540 --howto "矢印キーで移動"
ur-uploader settings my-game --live-policy ok
```

| オプション | 設定 |
|---|---|
| `--width` / `--height` | 表示サイズ（`0` で未設定に戻す） |
| `--fullscreen` | フルスクリーン表示の動作。`fixed`（固定サイズ）/ `fit`（縦横比を維持。推奨）/ `fill`（画面全体） |
| `--howto` | 操作方法の説明 |
| `--memory` | 割り当てメモリサイズ（例: `256`、`512MB`、`1GB`） |
| `--pixelated` | ドット絵をはっきり表示する（解除は `--pixelated=false`） |
| `--mobile` | モバイルブラウザで遊べる（解除は `--mobile=false`） |
| `--live-policy` | 実況ポリシー。`ok` / `ng` / `custom`（内容は `--live-policy-text` で指定） |

指定した項目だけを変更し、ほかの設定はそのまま残します。

### 公開設定

```bash
ur-uploader publish my-game                   # 現在の設定を表示
ur-uploader publish my-game --level limited   # 変更
```

| `--level` | 設定 | 見られる人 |
|---|---|---|
| `private` | 非公開 | 投稿者だけ |
| `limited` | 限定公開 | URL を知っている人（一覧や検索には出ない） |
| `public` | 一般公開 | 誰でも（一覧に出る） |

- `public` にするときは確認を求めます。CI などでは `--yes` で省略できます。
- 一般公開するには、先にビルドのアップロード、アイコンの設定、実況ポリシーの設定が必要です。
  実況ポリシーは `settings --live-policy` で設定できます。足りないものがあれば、理由を表示して止まります。
- `deploy` や `upload` が公開設定を変えることはありません。

## 事前準備

### Godot

エクスポートプリセットに **Web** 向けの設定が必要です。
Godot エディタの「プロジェクト → エクスポート」から追加してください。

`export_presets.cfg` がコミットされていれば CI でも動きます。

プリセットと出力先はエディタで設定した内容をそのまま使います。

- プリセットは Web 向けのものを自動で選びます。複数ある場合は `--preset` で指定してください。
- 出力先はプリセットの「エクスポートパス」に従います。
  `--output` を指定した場合はディレクトリだけを差し替え、ファイル名は設定のままです。

> [!NOTE]
> Godot の **.NET版は Web エクスポートに非対応**です（unityroom 公式ヘルプに記載）。

#### GDExtension

Web 向けにビルドした `.wasm`（および `.so`）を指定します。
unityroom 上のパスはファイル名になります。上書き時に必要なため、アップロード後にキャッシュを自動でクリアします。

```bash
ur-uploader deploy my-game --gdextension bin/libmyext.wasm
ur-uploader gdextension upload my-game bin/libmyext.wasm   # GDExtension だけを送る
```

### Unity

unityroom は **Compression Format が Gzip** のビルドのみ受け付けます。
Player Settings → Publishing Settings で以下を設定してください。

- Compression Format: **Gzip**
- Decompression Fallback: **無効**

Unity はコマンドラインから WebGL ビルドを直接実行できないため、
ビルド用の静的メソッドをプロジェクトに用意し、`--build-method` で指定します。
ur-uploader は出力先を `-urOutputPath` 引数で渡すので、それに従って出力してください。

<details>
<summary>サンプル: <code>Assets/Editor/BuildScript.cs</code></summary>

```csharp
using System;
using System.Linq;
using UnityEditor;

public static class BuildScript
{
    public static void BuildWebGL()
    {
        var args = Environment.GetCommandLineArgs();
        var i = Array.IndexOf(args, "-urOutputPath");
        var output = i >= 0 && i + 1 < args.Length ? args[i + 1] : "Build/WebGL";

        PlayerSettings.WebGL.compressionFormat = WebGLCompressionFormat.Gzip;
        PlayerSettings.WebGL.decompressionFallback = false;

        var report = BuildPipeline.BuildPlayer(new BuildPlayerOptions
        {
            scenes = EditorBuildSettings.scenes.Where(s => s.enabled).Select(s => s.path).ToArray(),
            locationPathName = output,
            target = BuildTarget.WebGL,
        });
        if (report.summary.result != UnityEditor.Build.Reporting.BuildResult.Succeeded)
            EditorApplication.Exit(1);
    }
}
```

</details>

ビルドには、Unity Hub でインストールした、プロジェクトと同じバージョンの Unity を使います（macOS / Windows / Linux）。
Hub でインストール先を変えている場合も、その場所から探します。
見つからない場合や別の Unity を使う場合は、`--unity-path` で指定してください。

```bash
ur-uploader deploy my-game --build-method BuildScript.BuildWebGL
# エディタでビルド済みなら
ur-uploader upload my-game Build/WebGL
```

#### StreamingAssets

ビルド出力に `StreamingAssets` フォルダがあれば、`deploy` と `upload` が自動でアップロードします（キャッシュのクリアも行います）。

- unityroom の制限は **1ファイル 100MB まで・100件まで**で、パスに使えるのは英数字と `( ) _ . / -` だけです。
  満たさないファイルがあれば、何もアップロードせずに止まります。
- 空（0 バイト）のファイルは unityroom が受け付けないため、名前を表示して除きます。
- 送る必要がなければ `--no-streaming-assets` を付けてください。
- 以前アップロードしたファイルは unityroom に残ります。残っている件数は表示しますが、削除は unityroom の画面から行ってください。

## 仕組み

```
エンジン判定 → Web ビルド → unityroom へアップロード
```

アップロードは以下の3ステップで行われます。

1. **GET** アップロード画面から署名付きURLとCSRFトークンを取得
2. **PUT** オブジェクトストレージ（Cloudflare R2）へ直接アップロード
3. **PATCH** unityroom へ完了を通知

署名付きURLの有効期限は30分です。複数ファイルを送る途中で期限が近づいた場合は、自動で取り直します。

`deploy` はブラウザを使わず HTTP のみで動作するため、軽量で CI でも動きます。
ブラウザを使うのは `login` のときだけです（OAuth ログインのため）。
その際も同梱はせず、CDP 経由でお使いのブラウザを操作します。

詳細は [INVESTIGATION.md](INVESTIGATION.md) を参照してください。

## 注意事項

- **自分のゲームに対してのみ**使用してください
- unityroom の[利用規約](https://unityroom.com/terms)に従ってください
- サーバーに負荷をかける使い方（連続実行、並列アップロード）は避けてください

## ライセンス

MIT

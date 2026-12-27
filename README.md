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
- unityroom 側のエンジン・バージョンの設定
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
CI で使う場合は [CI で使う](#ci-で使う) を参照してください。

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

### 3. デプロイ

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
| `token` | CI 用に、保存済みの認証情報を1行で出力する |
| `deploy <game-id>` | ビルドしてアップロード |
| `configure <game-id>` | unityroom 側のエンジンとバージョンをプロジェクトに合わせる |
| `build` | ビルドのみ |
| `upload <game-id> <path>` | 既存の成果物をアップロード（Godot は pck、Unity は出力フォルダ） |
| `gdextension upload <game-id> <file>...` | GDExtension の .so / .wasm をアップロード |
| `gdextension list <game-id>` | アップロード済みの GDExtension を一覧 |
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
    --purge-cache         アップロード後にサーバーのキャッシュをクリア
-o, --output <dir>        ビルド出力先（既定: Godot は export_presets.cfg、Unity は Build/WebGL）
    --preset <name>       Godot のエクスポートプリセット名（既定: Web 向けを自動選択）
    --build-method <m>    Unity のビルドメソッド（例: BuildScript.BuildWebGL）
-v, --verbose             エンジンの出力を表示
```

アップロードしたゲームが反映されない場合は `--purge-cache`（または `purge-cache`）を試してください。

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

ビルドには、Unity Hub でインストールした、プロジェクトと同じバージョンの Unity を使います（macOS）。
見つからない場合や別の Unity を使う場合は、`--unity-path` で指定してください。

```bash
ur-uploader deploy my-game --build-method BuildScript.BuildWebGL
# エディタでビルド済みなら
ur-uploader upload my-game Build/WebGL
```

## CI で使う

`deploy` はブラウザを使わないので、CI でも動きます。
CI でブラウザを使ったログインはできないため、手元で `login` して得た認証情報を環境変数 `UR_UPLOADER_TOKEN` で渡します。

### 1. 認証情報をシークレットに登録する

手元で `login` を済ませてから、`token` の出力をシークレットに登録します。

```bash
ur-uploader token | gh secret set UR_UPLOADER_TOKEN
```

値は `remember_token=...; user_id=...` の形式の1行です。
`UR_UPLOADER_TOKEN` が設定されていると、`~/.ur-uploader/auth.json` より優先して使います。

> [!WARNING]
> この値はログイン状態そのものです。持っている人は誰でもあなたとして unityroom を操作できます。
> - ログに出したり、リポジトリにコミットしたりしないでください
> - フォークからの pull request で動くワークフローには渡さないでください
> - CI で「有効期限が切れた」と出たら、手元で `login` し直し、同じ手順でシークレットを更新してください

### 2. ワークフローの例（GitHub Actions・Godot）

```yaml
name: deploy
on:
  push:
    tags: ["v*"]
  workflow_dispatch:

jobs:
  deploy:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7

      # Godot 本体と Web 用のエクスポートテンプレートを用意する（方法は任意）。
      # godot コマンドが PATH から呼べれば ur-uploader が使います。

      - name: ur-uploader を入れる
        env:
          GH_TOKEN: ${{ github.token }}
        run: |
          gh release download -R KOU050223/ur-uploader -p '*_linux_amd64.tar.gz' -O - | tar -xz ur-uploader
          sudo mv ur-uploader /usr/local/bin/

      - name: unityroom にデプロイ
        env:
          UR_UPLOADER_TOKEN: ${{ secrets.UR_UPLOADER_TOKEN }}
        run: ur-uploader deploy my-game --purge-cache
```

ビルドを別のステップで済ませている場合は、`ur-uploader upload my-game <pck またはフォルダ>` でアップロードだけを行えます。
設定を確かめたいときは、同じ環境変数を付けて `ur-uploader doctor my-game` を実行してください。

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

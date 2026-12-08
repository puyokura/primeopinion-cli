# primeopinion-cli

Prime Opinion のアンケート一覧と事前質問を扱う CLI/MCP クライアント。CLI と MCP サーバーを同一バイナリで提供する。

## できること

- アンケート一覧の取得（報酬・想定時間・ボーナス）
- アンケート開始時の事前質問（プレクオリフィケーション）の取得と回答
- 回答後の状態（継続・合格・不合格）と本編アンケート URL の取得
- 合格したアンケートを端末のブラウザで開く
- 端末の画面取得・タップ・スワイプ（AI エージェントが配信元アンケートを進めるため）
- アカウント情報と疎通確認
- 上記を MCP ツールとして AI エージェントへ提供

本編アンケートは配信元の外部サイトで動く。CLI は合格時にその URL を返すところまでを担当する。

## 認証

端末のアプリ WebView からセッションを取得する。MuMu Player など adb で接続できるエミュレータを想定する。

```sh
primeopinion auth device
```

`auth device` は次を行う。

1. `adb` を探す（`PRIMEOPINION_ADB`、PATH、MuMu Player の導入先）
2. アプリのプロセスを探す（既定の識別子は `primeopinion`）
3. WebView の DevTools ソケットを転送し、`document.cookie` からトークンを読む
4. 状態ファイルへ保存する

手入力で移す場合:

```sh
primeopinion auth import --token "<account token>" --ps-uhash "<survey user hash>"
primeopinion auth show
```

## コマンド

| コマンド | 説明 |
|---|---|
| `auth device` | 端末のアプリからセッションを取り込む |
| `auth import` | トークンを手入力で保存する |
| `auth show` | 保存状態を有無と長さだけで表示する |
| `doctor` | 状態と API 疎通を確認する |
| `profile` | アカウント情報を表示する |
| `surveys list` | アンケート一覧を表示する |
| `surveys start <hash>` | アンケートを開始し、最初の事前質問を表示する |
| `surveys answer <hash> --question <id> --answer <id,...>` | 事前質問に回答し、次の質問か結果を表示する |
| `surveys open <url>` | アンケートを端末のブラウザで開く |
| `device shot` | 端末の画面を PNG で保存する |
| `device tap` / `device swipe` | 端末を操作する |
| `mcp` | stdio の MCP サーバーを起動する |
| `version` | 版を表示する |

主なフラグは `--state`、`--json`、`surveys list --limit`、`surveys start --policy=false --open`、`surveys answer --skip --open`。

## MCP

```json
{
  "mcpServers": {
    "primeopinion": {
      "command": "primeopinion",
      "args": ["mcp"]
    }
  }
}
```

ツールは `primeopinion_profile`、`primeopinion_surveys`、`primeopinion_survey_start`、`primeopinion_survey_answer`、`primeopinion_survey_open`、`primeopinion_device_screenshot`、`primeopinion_device_tap`、`primeopinion_device_swipe`、`primeopinion_doctor`。

## 状態ファイル

| OS | 既定の保存先 |
|---|---|
| Windows | `%APPDATA%\primeopinion\state.json` |
| macOS | `~/Library/Application Support/primeopinion/state.json` |
| Linux | `$XDG_CONFIG_HOME/primeopinion/state.json`。未設定なら `~/.config/primeopinion/state.json` |

| 環境変数 | 対応フラグ | 用途 |
|---|---|---|
| `PRIMEOPINION_STATE` | `--state` | 状態ファイルの保存先 |
| `PRIMEOPINION_ADB` | `--adb` | adb 実行ファイル |
| `PRIMEOPINION_CDP_PORT` | `--port` | WebView 転送に使うローカルポート |
| `PRIMEOPINION_MAX_QUALIFY_PER_HOUR` | なし | 1 時間あたりのアンケート開始上限。既定 6 |

保存は一時ファイルと rename で行い、Unix では `0600` にする。トークンは表示しない。

## 終了コード

| コード | 意味 |
|---|---|
| 0 | 成功 |
| 1 | API か端末の失敗 |
| 2 | 引数の誤り |
| 3 | 未認証、再取り込みが必要 |

## ビルド

```sh
go build -o primeopinion ./cmd/primeopinion
```

## 注意

- 認証はアプリと同じセッションを使う。パスワードや OTP は扱わない。
- 回答はアカウントのプロフィールとして送信される。内容に責任を持つ。
- アンケートは多層になる。アプリ内の事前質問のあと、合格 URL が配信元のプレスクリーナーへ転送し、その先に本編がある。CLI は各層の URL を開き、スクリーンショットとタップを MCP で公開するので、AI エージェントが画面を見て層ごとに進める。
- 連続送信を避けるため、アンケート開始は 1 時間あたり既定 6 回で止める。

## ライセンス
AGPL-3.0-only。詳細は LICENSE を参照。



# Changelog

## 0.1.0 - 2026-12-09

### 変更点

- 初版。Go の単一バイナリで CLI と MCP を同居させた。
- 端末の WebView からセッションを取り込む `auth device` を実装した。

### 新機能

- `surveys list` でアンケート一覧を取得する。
- `surveys start` / `surveys answer` で事前質問を進める。
- MCP ツールとして `primeopinion_profile`、`primeopinion_surveys`、`primeopinion_survey_start`、`primeopinion_survey_answer`、`primeopinion_survey_open`、`primeopinion_device_screenshot`、`primeopinion_device_tap`、`primeopinion_device_swipe`、`primeopinion_doctor` を提供する。
- 合格したアンケートを端末のブラウザで開く `surveys open` と、画面取得・タップ・スワイプを追加する。
- アンケート開始の回数制限（既定 1 時間 6 回）を追加する。
- 配信元の本編アンケートを cid で質問取得・回答送信・完了処理する `surveys ext` と MCP ツールを追加する。
- 端末の Chrome 履歴から cid を取り出す `surveys ext cid` を追加する。

### 注意点

- 本編アンケートは外部配信先で動く。CLI は合格時の URL を返すまでを担当する。
- 回答はアカウントのプロフィールとして送信される。




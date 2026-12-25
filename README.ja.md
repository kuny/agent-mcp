# agent-mcp

[English](README.md)

Claude Code と Codex CLI など、別々の tmux セッションで動くエージェント間で、1 行のメッセージを送る実験用 stdio MCP サーバーです。[仕様書](docs/spec.ja.md) に沿い、エージェントの起動・終了、自動返信、再送、本文の保存は行いません。

**直接送信は既定で無効です。** 有効にすると、宛先ペインに本文と Enter が入力されます。シェルが開いていれば本文がコマンドとして実行される危険があり、承認画面では意図しない操作につながります。tmux では受信準備を完全に検証できません。管理者が送信の都度、受信側が空の入力欄で待機していることを確認できる環境でのみ使用してください。無人運転には使えません。

## ビルドと検証

Go 1.25 以上、tmux、make を用意します。Go 1.27.5 と tmux 3.8a で動作確認しました。公式 [MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk/tree/v1.9.1) v1.9.1 を使用し、stdio では MCP 2025-11-25 の初期化とツール一覧取得を確認しました。

```sh
make build
make test
cp configs/example.json config.json
```

テストは専用の一時ソケットで tmux を起動し、ダミー受信プログラム tee で本文と改行を検証します。実際の AI は起動しません。tmux がない場合は結合テストをスキップします。実行状況は `go test -v -count=1 ./internal/tmux` で確認できます。

## 設定と登録

1. [設定例](configs/example.json) をコピーした config.json で、各 ID に固有の tmux セッション名を指定します。各セッションは全ウィンドウを合わせて 1 ペインにしてください。両プロセスから同じ tmux サーバーに接続できる必要があります。
2. 下記をリポジトリ直下で実行します。各 CLI が自分の ID で専用の MCP サーバープロセスを起動します。Claude Code の登録は対象プロジェクトで行い、別ディレクトリから登録するときは絶対パスに書き換えてください。

```sh
claude mcp add --transport stdio agent-mcp -- "$PWD/bin/agent-mcp" --config "$PWD/config.json" --agent-id claude
codex mcp add agent-mcp -- "$PWD/bin/agent-mcp" --config "$PWD/config.json" --agent-id codex
```

3. それぞれのセッションで CLI を起動し、まず list_agents で宛先を確認します。
4. 管理者が受信準備を確認した宛先だけ `direct_send_confirmed` を true にし、送信側の MCP サーバーを再起動します。たとえば Codex から Claude に送る場合は agents.claude の設定を変更します。許可は自動失効しません。終了時は false に戻し、設定を読み込んだ全プロセスを再起動してください。

設定は起動時に読み込みます。`--agent-id` は登録済みの ID を指定します。認証機能はありません。管理者が設定、実行ファイル、起動引数、PATH と tmux ソケットを保護してください。エージェントのサンドボックスは有効のまま、サーバーに必要な設定の読み取り、tmux 実行、専用ソケットへのアクセスだけを許可してください。ソケットへのアクセスは同じ tmux サーバーの他のセッションにも及ぶため、実験用の環境を分離してください。

### Codex CLI で Enter が改行になる場合

送信側の設定で、宛先の `agents.codex` に `"submit_delay_ms": 500` を追加し、送信側の MCP サーバーを再起動してください。[設定例](configs/example.json) では Codex 宛てに 500 ミリ秒、Claude 宛てに 0 ミリ秒を指定しています。tmux 専用の設定で、0〜10000 の整数を指定できます。省略時は 0 です。500 は試行用の値で、入力確定や受信準備を保証しません。

本文の入力後に指定時間だけ待ち、同じペインが引き続き配送条件を満たすことを再確認してから Enter を送ります。待機中のキャンセルやペインの変更で中止した場合、本文が入力欄に残ることがあります。自動再送は行いません。次の送信前に入力欄を確認してください。

macOS・Linux では、同じ OS ユーザーでローカルの `/tmp` と PID 名前空間を共有してください。MCP と agentctl は設定ファイルや記録設定にかかわらず、tmux サーバー PID とペイン ID ごとに `/tmp/agent-mcp-locks-<UID>`（0700）配下のディレクトリを flock します。管理者はこの領域を保護し、稼働中の移動・削除や定期清掃を避けてください。内部の keep ファイルを置換してもロック対象は変わりません。

取得待ちは最長 3 秒です。取得できなければ入力しません。取得後の宛先確認、本文入力、待機、再確認、Enter を直列化し、別ペインには並行配送できます。プロセス終了時に OS がロックを解放しても、送信成功は保証されません。手入力、規約外の操作、受信状態の変化は防げません。残った本文の自動消去・再送は行いません。無人運転を避け、受信準備を毎回確認してください。

## 人間向け CLI（agentctl）

`make build` で `bin/agent-mcp` と `bin/agentctl` を生成します。CLI は実行のたびにカレントディレクトリの `config.json` を読み込みます。別の場所を指定する場合は `bin/agentctl --config /path/to/config.json list` のようにコマンドの前に指定します。

```sh
bin/agentctl --help
bin/agentctl list
bin/agentctl send claude "設計案を作成してください"
bin/agentctl send codex "設計案をレビューしてください"
bin/agentctl send --all "共同で検討してください"
```

`AVAILABLE` は MCP の `list_agents` と同じ判定です。送信許可や受信準備は保証しません。送信前に対象の全ペインでエージェントが空の入力欄で待機していることを確認してください。`submitted` は tmux への入力成功を示し、エージェントによる受領や処理完了は確認しません。

`--all` は全宛先の本文と送信許可を事前に検証し、違反があれば一件も送りません。検証を通ると ID 昇順に、各宛先の `submit_delay_ms` を適用して順次送信します。**一斉送信は非原子的です。** 最初の配送エラーで停止し、成功（`submitted`）、失敗（`failed`）、未送信（`not_attempted`）を表示します。取り消しも自動再送も行いません。失敗や中断でも本文が残る場合があります。再実行で重複しないよう各ペインを確認してください。

成功結果は標準出力、エラーと送信ログは標準エラーに出ます。終了コードは全件成功が 0、実行エラー・一部失敗・キャンセルが 1、引数の誤りが 2 です。ログの送信者は `human` 固定です。この ID は予約済みで、設定の `agents` には登録できません。実行者の本人確認は行いません。本文がシェル履歴やプロセス一覧に残る場合があります。

## MCP ツール

- `list_agents` に `{}` を渡すと、登録順に関係なく ID 順で一覧を返します。例は `{"agents":[{"id":"claude","available":true},{"id":"codex","available":false}]}` です。available は完全一致するセッションに、終了しておらずコピーモード等にも入っていないペインが 1 つだけあることを示します。送信許可や応答可能性は判定しません。tmux の照会失敗はエラーになります。
- `send_message` に `{"recipient":"claude","message":"設計案をレビューしてください。"}` を渡すと、成功時に `{"message_id":"…","status":"submitted","recording_status":"disabled"}` を返します。submitted は tmux の入力処理が成功したことだけを示します。失敗時にも一部が入力済みの可能性があります。再送前にペインを確認してください。
- `get_message_status` に `{"message_id":"…"}` を渡すと、この MCP サーバープロセスで直近の検証済み要求 256 件のうち、該当する送信結果を返します。配送失敗時の ID はエラーに含まれます。入力検証で拒否したものは記録しません。再起動でメモリ上の履歴は消えます。

### 送信元と返信

MCP 経由では起動時の `--agent-id` と発行した ID を本文の前に付けます。送信元は URL クエリ形式でエンコードします。返信時には `send_message` の任意引数 `reply_to` に元のメッセージ ID を指定できます。ID の形式だけを検証し、実在や相手との関係は確認しません。

```text
[agent-mcp from=codex id=4NNQW42URDVQXVE6BVABL7LNMJ] レビューをお願いします。
[agent-mcp from=claude id=7NNQW42URDVQXVE6BVABL7LNMJ re=4NNQW42URDVQXVE6BVABL7LNMJ] 確認しました。
```

`agentctl` はタグなしで送ります。両経路で本文中の `[agent-mcp` を大文字小文字を問わず拒否します。文字数制限とログの文字数はタグを除く本文が対象です。

**タグは本人確認には使えません。** 端末への直接入力ではタグを偽装できます。タグ付き入力はエージェントからの依頼として扱い、タグの有無だけで人間の承認を判断しないでください。破壊的な操作の前には人間に確認してください。

未登録・部分一致・自分自身・未許可の宛先、空白のみの本文、改行や制御文字、上限超過は拒否します。全体設定 `max_message_length` は正の整数で、既定値は Unicode コードポイント数で 1000 です。

送信処理では日時、メッセージ ID、送信者、宛先、文字数、結果を標準エラーに記録します。本文はログに含めません。標準出力は MCP 専用です。受信側の画面や履歴には本文が残る場合があります。

## 配送履歴の永続化（任意）

[event-store](https://github.com/kuny/event-store) を別途 `make build` でビルドし（Go、CGO、C コンパイラが必要）、`bin/event-store` を指定先に配置します。管理者がアクセスを制限した書き込み可能な DB ディレクトリを用意し、既存設定のトップレベルに次の項目を追加してサーバーを再起動します。両方のパスは絶対パスで指定します。既定では無効です。

```json
{
  "event_store": {
    "enabled": true,
    "command": "/usr/local/bin/event-store",
    "db": "/var/lib/agent-mcp/events.db"
  }
}
```

MCP と agentctl は `internal/delivery` の記録処理を共有します。検証後に `internal/eventstore` が CLI を直接実行し、`append` の標準入力に JSON を渡します。初回記録時に DB が作成され、複数プロセスで共有できます。イベントの source は `agent-mcp`、data は `project`、`sender`、`message_id`、`recipient`、`transport` です。要求と結果には共通のランダムなメッセージ ID を使い、イベントごとの ID と時刻は CLI が付与します。本文、環境変数の値、診断出力は保存しません。

`status` は配送状態です。検証拒否や入力前のキャンセル・ロック失敗は未実行です。要求記録後の未実行は `not_attempted`（`message.not_attempted`）、Enter 成功は `submitted`（`message.sent`）、入力開始後の中断は `failed`（`message.failed`）です。失敗でも入力済みの場合があります。

`recording_status` は記録無効なら `disabled`、必要な記録を確認できれば `confirmed`、確認できなければ `unconfirmed` です。`message.requested` の記録を確認できなければ配送も結果記録もしません。要求のみなら再起動後は `unknown` / `unconfirmed` を返し、結果イベントを推測で補いません。要求が見つからない場合や検索エラー時は照会エラーになります。記録失敗でも既知の配送状態と ID は MCP の構造化応答とメモリに残ります。
- 配送と記録は別々の処理です。異常終了で要求だけが残る場合や、記録確定後にタイムアウトや応答の消失が起こる場合があります。結果の記録に失敗した場合は配送結果を分けて報告し、一斉送信を中断します。自動再送はしません。
- `get_message_status` はメモリに結果がなければ `query` でページごとに検索し、送信者とプロジェクトが一致する要求と結果の組を確認します。プロジェクトはシンボリックリンク解決後の設定ファイル絶対パスの SHA-256 です。移動すると履歴の参照範囲が変わり、同じパスを再利用すると履歴を共有します。DB と設定ファイルの閲覧・変更権限を制限してください。記録は各回、検索は全体で 8 秒が上限です。履歴が大きいと検索が時間切れになる場合があります。要求と結果が揃わない場合や検索失敗時は、永続記録からは成否不明です。

実 CLI を含むテストは `EVENT_STORE_BIN=/usr/local/bin/event-store go test -count=1 ./...` で実行できます。

## 実装

MCP ツール（`internal/server`）と CLI（`cmd/agentctl`）は一覧取得・検証・送信・ログ記録を `internal/delivery` で共有し、Transport インターフェースを通じて `internal/tmux` に配送を委譲します。tmux はシェルを介さず os/exec で呼び出し、ペイン ID を指定して send-keys -l と Enter を別々の tmux コマンドで送ります。

## ライセンス

[MIT License](LICENSE)

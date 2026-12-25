# agent-mcp 拡張設計：人間向け通信CLI（agentctl）

[English](spec3.md)

## 1. 目的

人間がターミナルからAIエージェントへメッセージを送信するためのCLIツール `agentctl` を追加する。

既存のagent-mcpを拡張するものとし、独立したプロジェクトにはしない。

既存の設定ファイル、メッセージ検証、配送処理、不変条件を再利用することを基本方針とする。

## 2. システム構成

```text
Human
  |
  | agentctl
  |
  v
Shared Communication Core
  ^
  |
  | agent-mcp
  |
AI Agent

Shared Communication Core
  |
  v
Transport
  |
  v
tmux
```

MCPとCLIは、同じ通信機能にアクセスするための異なるインターフェースと位置付ける。

## 3. CLI仕様

### 3.1 エージェント一覧

```sh
agentctl --config config.json list
```

登録済みエージェントの一覧を表示する。

出力例：

```text
ID          TRANSPORT    AVAILABLE
claude      tmux         yes
codex       tmux         yes
```

AVAILABLEは既存のMCPツール `list_agents` と同じ意味とする。

受信準備や直接送信の安全性を保証するものではない。

### 3.2 個別送信

```sh
agentctl --config config.json send claude "設計案を作成してください"
```

```sh
agentctl --config config.json send codex "設計案をレビューしてください"
```

出力例：

```text
claude: submitted
message_id: 019...
```

`submitted` の意味は既存のMCPツール `send_message` と同じとする。

### 3.3 一斉送信

```sh
agentctl --config config.json send --all "共同で設計方針を検討してください"
```

登録されている全エージェントに対し、同じメッセージを送信する。

出力例：

```text
claude: submitted
codex:  submitted

Submitted: 2
Failed: 0
```

一斉送信は並列処理ではなく、エージェントIDの昇順で順次配送する。

一斉送信は原子的な操作ではない。全宛先での送信成功を保証しない。

### 3.4 ヘルプ

```sh
agentctl --help
```

### 3.5 設定ファイル

`--config` で設定ファイルを指定する。

省略時はカレントディレクトリの `config.json` を使用する。

## 4. 設定ファイル

既存のagent-mcpの設定ファイルをそのまま利用する。

```json
{
  "max_message_length": 1000,
  "agents": {
    "claude": {
      "transport": "tmux",
      "session": "claude",
      "direct_send_confirmed": true,
      "submit_delay_ms": 0
    },
    "codex": {
      "transport": "tmux",
      "session": "codex",
      "direct_send_confirmed": true,
      "submit_delay_ms": 500
    }
  }
}
```

agentctl専用の設定ファイルは追加しない。

既存の設定ファイルとの互換性を維持する。

## 5. 送信者の扱い

agentctlから送信する場合、送信者IDは `human` とする。

ユーザーから送信者IDを指定するオプションは提供しない。

`human` は人間向けCLIの論理的な送信元を示す予約IDとし、通常の配送先として登録できないようにする。

送信者の識別はログにも反映する。

ただし、agentctlの実行者が実際に人間であることを認証する仕組みではない。実行権限はOSなどの外部の権限管理に委ねる。

## 6. 設計方針

### 6.1 共通処理の再利用

以下の既存処理を再利用する。

- 設定ファイルの読み込み
- エージェントの登録情報管理
- 配送先の解決
- メッセージ検証
- 送信許可の確認
- メッセージIDの発行
- ログ記録
- Transportインターフェース
- TmuxTransport
- `submit_delay_ms` による待機処理

MCPのツールハンドラーに共通処理が含まれている場合は、必要最小限のリファクタリングを行い、MCPとCLIの双方から呼び出せるようにする。

MCPのハンドラーをCLIから直接呼び出す構造にはしない。

### 6.2 権限境界

agentctlは既存のメッセージ送信機能を利用する別のインターフェースであり、既存の制約を回避するための機能ではない。

人間向けCLIであっても、既存のメッセージ送信条件を緩和しない。

`direct_send_confirmed` が無効な配送先には送信しない。

実験時は管理者が受信側の入力状態を確認した上で使用する。

## 7. 一斉送信の仕様

一斉送信には以下の条件を適用する。

1. 登録済みエージェントのみを対象とする。
2. エージェントIDの昇順に送信する。
3. 配送開始前に全宛先のメッセージ検証と送信許可を確認する。
4. 送信直前にも既存の配送条件を確認する。
5. エージェント固有の `submit_delay_ms` を適用する。
6. 実行中に送信エラーが発生した場合は、その時点で処理を停止する。
7. 成功済み、失敗、未送信の宛先を区別して報告する。
8. 送信済みメッセージの取り消しは行わない。
9. 自動再送は行わない。

途中で失敗した場合の出力例：

```text
claude: submitted
codex:  failed message_id=… recording_status=disabled
other:  not_attempted

Submitted: 1
Failed: 1
Not attempted: 1
```

## 8. 不変条件

既存のagent-mcpの不変条件を維持し、以下を追加する。

- MCPとCLIでメッセージ検証の結果が異ならない。
- MCPとCLIで配送先ごとの設定が異ならない。
- CLIから任意のtmuxコマンドを実行できない。
- 一斉送信で同じ宛先に重複送信しない。
- 送信者IDをCLIの入力から変更できない。
- 全宛先の送信が成功していない場合、一斉送信全体を成功として報告しない。

## 9. 終了ステータス

UNIXのCLIツールとして終了ステータスを定義する。

| 終了コード | 意味 |
|---|---|
| 0 | 指定した処理が全て成功 |
| 1 | 実行時エラー、一部送信失敗、キャンセル |
| 2 | コマンド引数または利用方法の誤り |

成功結果は標準出力、エラーや診断情報は標準エラー出力に出力する。

## 10. ディレクトリ構成

既存の構成を維持し、以下を追加する。

```text
agent-mcp/
├── cmd/
│   ├── agent-mcp/
│   │   └── main.go
│   └── agentctl/
│       └── main.go
├── internal/
├── configs/
├── docs/
├── Makefile
├── README.md
└── go.mod
```

CLIの処理を分離する必要がある場合は、適切なinternalパッケージを追加してよい。

既存の実装を確認し、不必要なディレクトリや抽象化を追加しないこと。

## 11. ビルド

Makefileを更新し、以下のコマンドで両方の実行ファイルをビルドできるようにする。

```sh
make build
```

生成物：

```text
bin/agent-mcp
bin/agentctl
```

既存のagent-mcpのビルド方法および動作は変更しない。

## 12. テスト

以下のテストを追加する。

- エージェント一覧の取得
- 正常な個別送信
- 未登録エージェントへの送信拒否
- 未許可エージェントへの送信拒否
- 空メッセージの拒否
- 最大メッセージ長の検証
- 改行および制御文字の拒否
- 送信者IDが `human` に固定されること
- 一斉送信の配送順序
- 一斉送信時の重複配送の防止
- 配送先ごとの待機時間の適用
- 一斉送信開始前の検証失敗時に一件も配送されないこと
- 一部失敗時の結果表示と終了ステータス
- 不正なコマンド引数の検証

既存のMCPツールおよびTmuxTransportのテストが全て成功することも確認する。

## 13. ドキュメント

READMEにagentctlの利用方法を追記する。

以下の使用例を含める。

```sh
bin/agentctl list
bin/agentctl send claude "設計案を作成してください"
bin/agentctl send codex "設計案をレビューしてください"
bin/agentctl send --all "共同で検討してください"
```

一斉送信の非原子性、受信状態の制限、送信エラー時の扱いも記載する。

## 14. 開発対象外

今回は以下の機能を追加しない。

- エージェントの起動・終了
- 対話型REPL
- GUI
- メッセージ履歴の永続化
- メッセージキュー
- 自動再送
- グループ管理
- MCPツールとしての一斉送信
- 新しい通信プロトコル

## 15. 完了条件

- agentctlがビルドできる。
- 個別送信と一斉送信が実行できる。
- 既存の設定ファイルを共用できる。
- 既存のMCP機能に影響がない。
- 全テストが成功する。
- READMEに使用方法と制約が記載されている。

実装前に既存コードを調査し、必要最小限の変更で実現すること。

作業完了後、変更内容、テスト結果、設計上の判断、残っている制約を報告すること。

記録有効時は各送信の ID と recording_status も表示する。記録未確認時は一斉送信を止め、終了コード 1 を返す。配送成功分は成功に数え、事前検証で拒否した場合は全件を未実行に数える。

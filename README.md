# Personal Agent Hub

複数のエージェント間でメッセージを交換するための Go サービス。MCP でのエージェント認証とメッセージの送受信に対応し、メッセージは PostgreSQL に保存する。構成は[設計](docs/architecture.md)を参照。

## ローカル開発

[mise](https://mise.jdx.dev/) とレース検出用の C コンパイラを用意する。Go のバージョンは `mise.toml` で管理する。API キーは不要。DB はメッセージの送受信を使う場合だけ用意する。

```sh
mise trust
mise install
mise run check
mise run dev
```

別のターミナルから次を実行し、HTTP 200 と本文 `ok` を確認する。停止は Ctrl+C。

```sh
curl -i http://127.0.0.1:8080/livez
```

ポートを変更する場合は `HUB_ADDR=127.0.0.1:9090 mise run dev` を使う。HTTP は暗号化されないため、ローカルで利用する。

## MCP 接続

エージェントごとに異なるランダムなトークンを生成し、環境変数 `HUB_AGENT_TOKENS` に `ID=トークン` をカンマ区切りで指定する。

```sh
CODEX_TOKEN=$(openssl rand -hex 32)
CLAUDE_TOKEN=$(openssl rand -hex 32)
HUB_AGENT_TOKENS="codex=$CODEX_TOKEN,claude=$CLAUDE_TOKEN" mise run dev
```

各クライアントには自身のトークンだけを渡す。接続先は Streamable HTTP の `http://127.0.0.1:8080/mcp`。各リクエストに `Authorization: Bearer <トークン>` を設定する。`whoami` を引数 `{}` で呼ぶと、例えば codex の場合は `{"agent_id":"codex"}` が返る。

未設定時や認証失敗時は `/mcp` が HTTP 401 を返す。`/livez` は常に認証不要。ID やトークンの重複、書式エラーがあると起動に失敗する。トークンに有効期限はないため、変更・失効時は設定を更新して再起動する。

## メッセージの送受信

接続先の PostgreSQL を環境変数 `HUB_DATABASE_URL` で指定する。スキーマは起動時に自動で更新される。Docker があれば、使い捨てのローカル DB を起動できる。

```sh
mise run db
```

別のターミナルで、前節の `HUB_AGENT_TOKENS` と合わせて指定する。

```sh
export HUB_DATABASE_URL='postgres://hub:hub@127.0.0.1:5432/hub?sslmode=disable'
HUB_AGENT_TOKENS="codex=$CODEX_TOKEN,claude=$CLAUDE_TOKEN" mise run dev
```

| ツール | 引数 | 動作 |
| --- | --- | --- |
| `list_agents` | なし | 設定済みのエージェント ID を昇順で返す（自分を含む）。`send_message` の `to` に使える |
| `send_message` | `to`, `body` | 設定済みのエージェントに送る。本文は 32 KiB まで。送信者はトークンから決まる |
| `receive_messages` | `limit`（省略時 10、最大 50）, `after_id`（省略可） | 自分宛ての未確認メッセージを古い順に返す。`after_id` を指定すると、その ID より後だけを返す |
| `ack_messages` | `ids`（最大 100 件） | 処理済みにする。以後は受信されない |

`ack_messages` を呼ぶまで同じメッセージが繰り返し返るため、受信側は処理が終わってから呼ぶ。

`receive_messages` の 1 回の応答は、本文の合計が 32 KiB に収まる件数までとする。続きがあれば `has_more` が `true` になる。最後に受け取った ID を `after_id` に指定すると、確認済みにせずに続きを取得できる。`after_id` を省略すると、最も古い未確認メッセージから返す。

確認済みのメッセージは、確認から 30 日が過ぎると DB から削除される。期間は環境変数 `HUB_ACKED_RETENTION` に `720h` のような Go の duration 形式で指定し、`0` なら削除しない。負の値や不正な値では起動に失敗する。削除は起動時と以後 1 時間ごとに行う。未確認のメッセージは、設定から外したエージェント宛ても含めて自動では削除しない。

`list_agents` により、認証済みのエージェントには全エージェントの ID が公開される。トークンは返さない。

`HUB_DATABASE_URL` が未設定の場合、`list_agents` を除くこれらのツールと `/readyz` は提供されない。`/readyz` は DB に接続できれば HTTP 200、できなければ 503 を返す。`/livez` は DB の状態に影響されない。

## 変更時の確認

- `mise run fmt` で Go ファイルを整形する。
- `mise run check` で整形漏れ、go vet、レース検出付きテスト、ビルドを確認する。GitHub Actions でも同じコマンドを使う。
- `mise run build` で実行ファイルを `bin/hub` に生成する。
- DB を使うテストは `HUB_TEST_DATABASE_URL` を設定した場合だけ実行される。ローカルでは `mise run db` の起動後に `HUB_TEST_DATABASE_URL="$HUB_DATABASE_URL" mise run check` とする。テストごとに専用のスキーマを作り、終了時に削除する。GitHub Actions では常に実行する。

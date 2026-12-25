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

別のターミナルから次を実行し、HTTP 200 と本文 `ok` を確認する。停止は Ctrl+C。SIGINT または SIGTERM を受けると、処理中のリクエストに応答してから終了する。8 秒以内に終わらない場合は打ち切り、終了コード 1 で終了する。もう一度シグナルを送ると即座に終了する。

```sh
curl -i http://127.0.0.1:8080/livez
```

ポートを変更する場合は `HUB_ADDR=127.0.0.1:9090 mise run dev` を使う。HTTP は暗号化されないため、ローカルで利用する。

## MCP 接続

エージェントごとに異なるランダムなトークンを一度だけ生成し、Git 管理外の `.env` に保存する。

```sh
(
  set -C
  umask 077
  cat > .env <<EOF
CODEX_TOKEN=$(openssl rand -hex 32)
CLAUDE_TOKEN=$(openssl rand -hex 32)
EOF
)
```

`.env` は自分だけが読み書きできる権限で作られる。既にある場合はエラーになり、内容は変わらない。トークンを作り直す場合は `.env` を削除してから実行する。

起動中の hub を Ctrl+C で止める。`.env` を読み込み、環境変数 `HUB_AGENT_TOKENS` に `ID=トークン` をカンマ区切りで指定して起動する。

```sh
. ./.env
HUB_AGENT_TOKENS="codex=$CODEX_TOKEN,claude=$CLAUDE_TOKEN" mise run dev
```

各クライアントには自身のトークンだけを渡す。接続先は Streamable HTTP の `http://127.0.0.1:8080/mcp`。各リクエストに `Authorization: Bearer <トークン>` を設定する。`whoami` を引数 `{}` で呼ぶと、例えば codex の場合は `{"agent_id":"codex"}` が返る。別のターミナルから curl でも確認できる。

```sh
. ./.env
curl -s http://127.0.0.1:8080/mcp \
  -H "Authorization: Bearer $CODEX_TOKEN" \
  -H 'Content-Type: application/json' \
  -H 'Accept: application/json, text/event-stream' \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"whoami","arguments":{}}}'
```

未設定時や認証失敗時は `/mcp` が HTTP 401 を返す。`/livez` は常に認証不要。ID やトークンの重複、書式エラーがあると起動に失敗する。トークンに有効期限はないため、変更・失効時は設定を更新して再起動する。

### Cloudflare Access の OAuth で接続する

ChatGPT の dots や Meta の Muse のように、任意のヘッダーではなく OAuth で接続するクライアントには、[Cloudflare Access の Managed OAuth](https://developers.cloudflare.com/cloudflare-one/access-controls/applications/http-apps/managed-oauth/) を使う。エージェントごとに別のホスト名と Access Application を用意し、hub は Access が付ける JWT の宛先（AUD）でエージェントを識別する。

| 環境変数 | 値 |
| --- | --- |
| `HUB_ACCESS_ISSUER` | チームドメイン。例: `https://example.cloudflareaccess.com` |
| `HUB_ACCESS_AGENTS` | `ID=AUD` のカンマ区切り。例: `dots=<AUD>,muse=<AUD>` |

両方を指定した場合だけ有効になる。`HUB_AGENT_TOKENS` と併用でき、ID は両方を通して重複できない。JWT が設定したエージェントのものでなければ、Bearer トークンで認証する。JWT の署名、発行者、期限は hub でも検証する。

## メッセージの送受信

接続先の PostgreSQL を環境変数 `HUB_DATABASE_URL` で指定する。スキーマは起動時に自動で更新される。Docker があれば、使い捨てのローカル DB を起動できる。

```sh
mise run db
```

起動中の hub を Ctrl+C で止め、別のターミナルで、前節で作成した `.env` のトークンと合わせて指定する。

```sh
. ./.env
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

DB の操作が 5 秒以内に終わらない場合、各ツールは `internal error` を返す。このとき処理が DB に反映済みのこともあるため、`send_message` を再試行するとメッセージが重複する場合がある。

`HUB_DATABASE_URL` が未設定の場合、`list_agents` を除くこれらのツールと `/readyz` は提供されない。`/readyz` は DB に接続できれば HTTP 200、できなければ 503 を返す。`/livez` は DB の状態に影響されない。

別のターミナルから次を実行すると、codex から claude に送ったメッセージを claude として受信できる。

```sh
. ./.env
call_tool() {
  curl -s http://127.0.0.1:8080/mcp \
    -H "Authorization: Bearer $1" \
    -H 'Content-Type: application/json' \
    -H 'Accept: application/json, text/event-stream' \
    -d '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":'"$2"'}'
}
call_tool "$CODEX_TOKEN" '{"name":"send_message","arguments":{"to":"claude","body":"hello"}}'
call_tool "$CLAUDE_TOKEN" '{"name":"receive_messages","arguments":{}}'
```

## リリースとコンテナイメージ

main に変更が入るたびに、[Release Drafter](https://github.com/release-drafter/release-drafter) が次のリリースの下書きを更新する。変更点は PR のラベル `enhancement`、`bug`、`documentation` で分類する。次のバージョンは、`enhancement` の PR があればマイナー、なければパッチを上げたものになる。

[Releases](https://github.com/rakiyoshi/personal-agent-hub/releases) で下書きを確認して公開すると、タグが作られ、GitHub Actions が検査の後に、[ko](https://ko.build/) でビルドした linux/arm64 のイメージを `ghcr.io/rakiyoshi/personal-agent-hub` に公開する。タグ `v0.1.0` のイメージは `0.1.0` になる。ダイジェストは実行結果のサマリーに表示される。タグを push しただけでは公開しない。

イメージ内の既定の待ち受けは `0.0.0.0:8080`。HTTP は暗号化されないため、外部には TLS を終端するプロキシを経由して公開する。DB のパスワードは `HUB_DATABASE_URL` に含めず、環境変数 `PGPASSWORD` でも渡せる。

デプロイの設定は [infra-lab](https://github.com/rakiyoshi/infra-lab) の `kubernetes/oci/platform/personal-agent-hub` にある。

## 変更時の確認

- `mise run fmt` で Go ファイルを整形する。
- `mise run check` で整形漏れ、go vet、レース検出付きテスト、ビルドを確認する。GitHub Actions でも同じコマンドを使う。
- `mise run build` で実行ファイルを `bin/hub` に生成する。
- DB を使うテストは `HUB_TEST_DATABASE_URL` を設定した場合だけ実行される。ローカルでは `mise run db` の起動後に次を実行する。テストごとに専用のスキーマを作り、終了時に削除する。GitHub Actions では常に実行する。

  ```sh
  HUB_TEST_DATABASE_URL='postgres://hub:hub@127.0.0.1:5432/hub?sslmode=disable' mise run check
  ```

# Personal Agent Hub

複数のエージェント間でメッセージを交換するための Go サービス。現在は MCP でのエージェント認証と生存確認に対応。機能の追加先は[初期設計](docs/architecture.md)を参照。

## ローカル開発

[mise](https://mise.jdx.dev/) とレース検出用の C コンパイラを用意する。Go のバージョンは `mise.toml` で管理する。DB や API キーは不要。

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

## 変更時の確認

- `mise run fmt` で Go ファイルを整形する。
- `mise run check` で整形漏れ、go vet、レース検出付きテスト、ビルドを確認する。GitHub Actions でも同じコマンドを使う。
- `mise run build` で実行ファイルを `bin/hub` に生成する。

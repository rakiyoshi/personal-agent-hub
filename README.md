# Personal Agent Hub

複数のエージェント間でメッセージを交換するための Go サービス。現在は HTTP サーバーと生存確認のみ実装済み。機能の追加先は[初期設計](docs/architecture.md)を参照。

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

ポートを変更する場合は `HUB_ADDR=127.0.0.1:9090 mise run dev` を使う。認証は未実装のため、ローカルで利用する。

## 変更時の確認

- `mise run fmt` で Go ファイルを整形する。
- `mise run check` で整形漏れ、go vet、レース検出付きテスト、ビルドを確認する。GitHub Actions でも同じコマンドを使う。
- `mise run build` で実行ファイルを `bin/hub` に生成する。

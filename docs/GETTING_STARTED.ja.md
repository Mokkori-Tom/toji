# はじめかた

[toji](https://github.com/Mokkori-Tom/toji)(綴じ)は、[目録(mokuroku)](https://github.com/Mokkori-Tom/mokuroku)の取り決めで置いたフォルダを扱うコマンドです。
各フォルダの `index.md` に、中身を 1 行ずつ書きます。資料の形式は問いません(PDF も画像も CSV も 1 行で載せます)。
人は端末で、エージェントやスクリプトは JSON で、同じことができます。

```
資料/index.md
- [職場/](./職場/index.md) - 職場の資料 +職場NAS @A社
- [取引先/](./取引先/index.md) - 取引先の窓口 @B社

資料/職場/index.md
- [見積書.pdf](./見積書.pdf) - B社の見積 +職場NAS @B社 type:見積 date:2026-12-10
```

## 1. 入れる

Go 1.27 以上が必要です。

```bash
go install github.com/Mokkori-Tom/toji/cmd/toji@latest
# または clone して: go build -o ~/.local/bin/toji ./cmd/toji   (Termux は $PREFIX/bin/toji)
# Termux の Go が古いときは PC で: CGO_ENABLED=0 GOOS=android GOARCH=arm64 go build ./cmd/toji
```

## 2. フォルダを決める

```bash
export TOJI_BUNDLE="$HOME/資料"     # zsh は ~/.zshenv に書く(エージェントの非対話シェルにも届く)
toji completion zsh >/dev/null 2>&1 && source <(toji completion zsh)   # 補完(bash は completion bash)
```

`TOJI_BUNDLE` が無ければ、今いるフォルダを使います。**toji に渡したフォルダがルートになります。**

## 3. 決まり

- フォルダに入っているものは、そのフォルダの `index.md` に必ず 1 行ずつ書く。ほかの場所の資料へのリンクも書いてよい。
- 行は `- [名前](./パス) - 説明` の後ろに記号を並べる。`+所属` `@文脈` `key:値`。
- 子フォルダの `index.md` で使える `+` `@` は、親フォルダの `index.md` に出てくるものだけ。ルートの `index.md` は自由。`key:値` はいつでも自由。
- したことは `log.md` に 1 操作 1 項目で書く。
- frontmatter は書かなくてよい。

取り決めの全体と理由は [mokuroku の RECIPE.md](https://github.com/Mokkori-Tom/mokuroku/blob/main/RECIPE.md) にあります。

## 4. 使う

```bash
toji show index                      # ルートの index.md を読む
toji show 職場/見積の要点             # ページを読む(端末では整形して表示)
toji search +職場NAS type:見積        # 記号は語として完全一致。PDF など Markdown 以外も出る
toji search 総額                      # index の行・タイトル・本文から探す。かな/カナ・全角半角を吸収
toji append 職場/index --body '- [見積書.pdf](./見積書.pdf) - B社の見積 +職場NAS'   # 行を足す
toji replace 職場/index --old 'B社の見積' --new 'B社の見積(改訂)'                    # 行を直す
toji append log --body '- 2026-12-17 tua 見積書.pdf を 職場/ に置いた +職場NAS'       # 記録
toji index                           # 行の無い資料に空の行を足す。書いてある行は書き換えない
toji validate                        # 決まりどおりかを検査(資料の中身は読まない)
toji new 職場/打ち合わせ --index      # Markdown のページを作り、そのフォルダの index.md にも行を足す
```

どのコマンドも `-h` で詳しい説明が出ます(`toji help new` も同じ)。
端末では人が読む表示、パイプでは JSON になります(`--human` / `--json` で固定)。

`toji validate` のエラー:

| 規則 | 意味 |
|---|---|
| `mokuroku/unlisted` | index.md に行の無い資料・フォルダ |
| `mokuroku/no-index` | 資料があるのに index.md の無いフォルダ |
| `mokuroku/missing` | 行のリンク先が無い |
| `mokuroku/pair` | `note:` `src:` の相手が無い |
| `mokuroku/symbol` | 親フォルダの index.md に出てこない `+` `@` |

## 5. OKF として使う

toji は OKF の検証ツール okfcli/okf のフォークで、その機能はすべて残っています。
どのコマンドも `--okf` を付けると、目録でなく素の OKF バンドルとして読みます。
`toji validate --strict` と `toji lint` は、いつも OKF の検査です。

## 6. PicoClaw から使う

[picoclaw/AGENT.md](picoclaw/AGENT.md) を PicoClaw の `workspace/AGENT.md` に置き、`TOJI_BUNDLE` を設定して起動します。
「消さない」の行は外さないでください。無いと、モデルが既存のファイルを `rm` で消して作り直すことがあります。

## 7. 困ったとき

- **何も見つからない**:フォルダの path が違います。`toji show index --human` で確かめてください。
- **`search` の第1引数が検索語にならない**:第1引数が既存のフォルダか、`/` を含むか `.`・`~` で始まると、フォルダの path として扱います。
- **機械向けの説明**:`toji schema`。

---
name: toji
description: >
  ユーザーの資料・ノートのフォルダ（目録 mokuroku、場所は $TOJI_BUNDLE）を toji コマンドで検索・閲覧・追加・検証する。
  ユーザーの環境・過去の作業・設定・検証結果、このマシンのツールの挙動について聞かれたとき、
  メモやノートを残してと言われたとき、資料を置いて・整理してと言われたとき、Obsidian のノートを扱うときは、
  自分の知識や grep より先にこれを使う。
---

# toji

資料は [目録（mokuroku）](https://github.com/Mokkori-Tom/mokuroku) の取り決めで置いてある。操作は必ず `toji` で行い、ファイルを直接 grep・編集しない。

- 各フォルダの index.md に、中身が 1 行ずつ `- [名前](./パス) - 説明 +所属 @文脈 key:値` で書いてある。PDF など Markdown 以外も載る。frontmatter は任意。
- パイプ経由（Agent からの実行）では出力は常に JSON。エラーは `{"error": {"kind": ...}}`、終了コード 4 は使い方の誤り。
- フォルダの引数は省略できる（`$TOJI_BUNDLE`、なければカレントディレクトリ）。渡したフォルダがルートになる。
- オプションは推測しない。ここに無いことは `toji schema <command>` で確かめる。

## 調べる

```sh
toji show index                   # 最初に読む。ルートの目録。ここに出てくる +・@ が子のフォルダで使える記号
toji search 電力 上限              # index の行・タイトル・本文を探す。語は AND。かな/カナ・全角半角の揺れを吸収
toji search +職場NAS type:見積     # 記号は語として完全一致。Markdown 以外は "file": true と "path" 付きで出る
toji show 職場/見積の要点           # ページの本文。職場/index・log で目録と記録も読める
toji backlinks 職場/見積の要点      # このページへリンクしているページ
```

- 検索結果の `description`（index の行）/ `matches` は抜粋だけ。答える前に必ず `toji show <id>` で本文を読む。一覧だけで「無い」と判断しない。
- `list` / `search` / `graph` は JSON で最初の 50 件まで。`count` が総数、`truncated: true` なら残りがある。語や記号で絞り込む。

## 置く・書く

```sh
mv 届いた/見積書.pdf 資料/職場/                                                              # 資料はそのまま移すだけ
toji append 職場/index --body '- [見積書.pdf](./見積書.pdf) - B社の見積 +職場NAS @B社 type:見積'   # 目録に 1 行
toji append log --body '- 2026-12-17 <名前>(依頼:<人>) 見積書.pdf を 職場/ に置いた +職場NAS'      # したことを 1 行
toji new 職場/打ち合わせ --title "打ち合わせ" --index --body - <<'MD'                         # Markdown のページを作る
本文
MD
toji append 職場/打ち合わせ --section 関連 --body '- [見積書](./見積書.pdf)'                   # 既存ページに足す
toji replace 職場/index --old 'B社の見積' --new 'B社の見積（改訂）' --dry-run --diff          # 一部を直す。まず差分を見る
toji validate                     # 最後に必ず。エラーが 0 になるまで直す
```

- 行の `+` `@` は、親フォルダの index.md に出てくるものだけを使う。合う記号やフォルダが無いときは、勝手に足さずユーザーに聞く。`key:値` は自由。
- ほかのフォルダの資料へのリンクも行として書いてよい。ただし実物はそれが入っているフォルダの目録にも載せる。
- **削除しない（`rm` を使わない）。資料そのものを書き換えない。** 既存ページを上書きしない。`toji new` が `already exists` で止まったら、別の名前にするか追記でよいかをユーザーに聞く。
- 直してよいのは、自分がこのセッションで書いた部分と、ユーザーが直すように言った部分だけ。それ以外は `--dry-run --diff` の差分を見せてから聞く。
- `toji index` は行の無い資料に空の行を足すだけで、書いてある行は書き換えない。説明は自分で書く。全体に掛ける前に `--dry-run --diff` で見る。

## 点検する

```sh
toji validate                     # mokuroku/unlisted・no-index・missing・pair・symbol がエラー
toji validate --errors-only --id 職場   # 一部だけ。errors・valid・終了コードもその範囲だけ
toji graph                        # node_count, isolated（孤立ページ）など
```

`--okf` を付けると素の OKF バンドルとして読む（`validate --strict` と `lint` は常に OKF の検査）。ユーザーが OKF と言ったときだけ使う。

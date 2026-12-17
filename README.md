# toji

**toji** (綴じ, "binding") is a command-line tool for a folder kept as a [mokuroku](https://github.com/Mokkori-Tom/mokuroku) (目録, "catalog"): each folder's `index.md` lists everything in the folder, one line per item, whatever the file type, and that line holds the item's summary and tags. A person reads and writes it in the terminal; an AI agent does the same through JSON.

日本語のはじめかた: [docs/GETTING_STARTED.ja.md](docs/GETTING_STARTED.ja.md)

```
資料/index.md
- [職場/](./職場/index.md) - 職場の資料 +職場NAS @A社
- [取引先/](./取引先/index.md) - 取引先の窓口 @B社

資料/職場/index.md
- [見積書.pdf](./見積書.pdf) - B社の見積 +職場NAS @B社 type:見積 date:2026-12-10
- [見積の要点.md](./見積の要点.md) - 金額と比較 +職場NAS src:見積書.pdf
```

## The rules toji checks

- Every item in a folder has one line in that folder's `index.md`. Links to items elsewhere may be added too.
- A line is `- [name](./path) - summary` followed by symbols: `+project`, `@context`, `key:value`.
- Below the folder toji is pointed at, an `index.md` may only use the `+`/`@` symbols that occur in the parent folder's `index.md`. The folder toji is pointed at is the root, and its own `index.md` is free. `key:value` is always free.
- `log.md` records what was done, one list item per operation.
- Frontmatter is optional.

`toji validate` reports what breaks these as errors (`mokuroku/*`). It reads only `index.md` and `log.md`, never the items.

## Install

```bash
go install github.com/Mokkori-Tom/toji/cmd/toji@latest
# or: git clone https://github.com/Mokkori-Tom/toji.git && cd toji && make build   # ./bin/toji
# Termux: CGO_ENABLED=0 GOOS=android GOARCH=arm64 go build ./cmd/toji
```

The folder defaults to `$TOJI_BUNDLE`, else the current directory. Other settings: `TOJI_AUTHOR`, `TOJI_TEMPLATES`, `TOJI_PAGER`, `TOJI_OUTPUT` (the older `OKF_*` names still work).

## Use

```bash
toji show index                                  # the root's index.md
toji search +職場NAS type:見積                    # symbols match whole; files that are not pages are found too
toji search 総額                                  # text in index lines, titles and page bodies (Japanese-aware)
toji append 職場/index --body '- [見積書.pdf](./見積書.pdf) - B社の見積 +職場NAS'
toji append log --body '- 2026-12-17 tua 見積書.pdf を 職場/ に置いた +職場NAS'
toji index                                       # add empty lines for items that have none; never rewrites a line
toji validate                                    # each folder against its index.md
```

Other commands: `list`, `new`, `edit`, `replace`, `toc`, `backlinks`, `graph`, `completion`, `init`, `lint`, `schema`, `version`. Every command has `-h`.

On a terminal the output is plain text (pages are rendered, long ones paged); piped, it is JSON. `--json`/`--human` or `TOJI_OUTPUT` force a mode.

## OneDrive (cloud-only files)

Reading a OneDrive "online-only" file makes OneDrive download it. toji leaves such files unread (package `internal/cloud`): on WSL a file with a size but no blocks is asked about once per run through `powershell.exe` (attributes only, nothing is downloaded); on Windows the attribute is read directly. An empty file is never opened. `TOJI_CLOUD` chooses what is left unread:

- `pages` (default): cloud-only pages. They are still listed and found by their index line; `show` reads one when it is named.
- `all`: also cloud-only `index.md` and `log.md`; such a folder is not checked.
- `read`: nothing, as before.

## For agents

- `toji schema` describes every command, flag and output as JSON.
- Errors are `{"error": {"kind", "code", "reason", "message"}}` on stdout with a stable exit code: 0 success, 1 validation, 2 I/O, 3 internal, 4 usage.
- `list`, `search` and `graph` return at most 50 results in JSON (`--limit N`); `count` is the total.
- A Claude Code skill: [docs/claude-code/toji/SKILL.md](docs/claude-code/toji/SKILL.md) (`ln -s "$PWD/docs/claude-code/toji" ~/.claude/skills/toji`).

## OKF

toji began as a fork of [okfcli/okf](https://github.com/okfcli/okf), a validator for [Open Knowledge Format](https://github.com/GoogleCloudPlatform/knowledge-catalog/blob/main/okf/SPEC.md) bundles, and keeps all of it. `--okf` on any command reads the folder as plain OKF instead of a mokuroku; `validate --strict` and `lint` are always OKF checks, with stable rule IDs (`okf/<family>/<check>`) and SARIF output (`--format sarif`) for CI. To publish a bundle as a web site, see [okf-export](https://github.com/Mokkori-Tom/okf-export).

## License

Apache 2.0, as [okfcli/okf](https://github.com/okfcli/okf) and the upstream [Google knowledge-catalog](https://github.com/GoogleCloudPlatform/knowledge-catalog) repository.

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mokurokuBundle writes a small bundle kept by the mokuroku rules: items of
// any kind listed one per line, symbols taken from the parent index.md.
func mokurokuBundle(t *testing.T) string {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "index.md"), "# 資料\n\n職場と自宅の資料。\n\n- [職場/](./職場/index.md) - 職場の資料 +職場NAS\n- [r9700/](./r9700/index.md) - GPU の検証 +r9700 @検証\n")
	writeFile(t, filepath.Join(dir, "職場", "index.md"), "# 職場\n\n- [見積書.pdf](./見積書.pdf) - A社の見積 +職場NAS type:見積 date:2026-12-10 note:見積の要点.md\n- [見積の要点.md](./見積の要点.md) - 金額と比較 +職場NAS type:メモ src:見積書.pdf\n")
	writeFile(t, filepath.Join(dir, "職場", "見積書.pdf"), "pdf")
	writeFile(t, filepath.Join(dir, "職場", "見積の要点.md"), "---\ntype: Note\ndescription: frontmatter desc\n---\n\n# 見積の要点\n\n総額 120 万円。\n")
	writeFile(t, filepath.Join(dir, "r9700", "index.md"), "# r9700\n\n- [fan.csv](./fan.csv) - ファン実測 +r9700 @検証 type:実測\n")
	writeFile(t, filepath.Join(dir, "r9700", "fan.csv"), "a,b\n")
	writeFile(t, filepath.Join(dir, "log.md"), "# 記録\n\n## 2026-12-18 から（目録の書式）\n\n- 2026-12-16 claude(依頼:tua) 見積書.pdf を置いた +職場NAS https://example.com\n")
	return dir
}

func searchIDs(t *testing.T, args ...string) []string {
	t.Helper()
	out, code := runOKF(t, append([]string{"search", "--json"}, args...)...)
	if code != 0 {
		t.Fatalf("search %v: exit %d\n%s", args, code, out)
	}
	var r struct {
		Results []struct {
			ID   string `json:"id"`
			File bool   `json:"file"`
		} `json:"results"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, h := range r.Results {
		ids = append(ids, h.ID)
	}
	return ids
}

func TestE2E_Mokuroku(t *testing.T) {
	dir := mokurokuBundle(t)

	// A clean mokuroku validates without frontmatter findings.
	if out, code := runOKF(t, "validate", "--json", dir); code != 0 {
		t.Fatalf("clean mokuroku: exit %d\n%s", code, out)
	}

	// The index line is searched, items that are not pages included.
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{dir, "+職場NAS"}, "職場/見積の要点,職場/見積書.pdf"},
		{[]string{dir, "+職場nas", "type:見積"}, "職場/見積書.pdf"},
		{[]string{dir, "type:実"}, ""}, // a symbol matches whole, not as a substring
		{[]string{dir, "ファン"}, "r9700/fan.csv"},
		{[]string{dir, "総額"}, "職場/見積の要点"},
		{[]string{dir, "--tag", "r9700"}, "r9700/fan.csv"},
		{[]string{dir, "--type", "メモ"}, "職場/見積の要点"},
	} {
		if got := strings.Join(searchIDs(t, c.args...), ","); got != c.want {
			t.Errorf("search %v = %q, want %q", c.args[1:], got, c.want)
		}
	}

	// index keeps the lines as written, though the page has a description.
	before, _ := os.ReadFile(filepath.Join(dir, "職場", "index.md"))
	if out, code := runOKF(t, "index", "--json", dir); code != 0 {
		t.Fatalf("index: exit %d\n%s", code, out)
	}
	after, _ := os.ReadFile(filepath.Join(dir, "職場", "index.md"))
	if string(before) != string(after) {
		t.Errorf("index rewrote the lines:\n%s", after)
	}

	// What does not match its index is an error.
	writeFile(t, filepath.Join(dir, "職場", "新しい.txt"), "x")
	writeFile(t, filepath.Join(dir, "r9700", "old", "a.png"), "x")
	f, _ := os.OpenFile(filepath.Join(dir, "職場", "index.md"), os.O_APPEND|os.O_WRONLY, 0)
	_, _ = f.WriteString("- [消えた.pdf](./消えた.pdf) - x +家計 @検証 type:謎 note:無い.md\n")
	_ = f.Close()
	out, code := runOKF(t, "validate", "--json", dir)
	if code == 0 {
		t.Fatalf("broken mokuroku passed:\n%s", out)
	}
	for _, want := range []string{
		`"mokuroku/unlisted"`, `"職場/新しい.txt"`, `"r9700/old/"`, `"mokuroku/no-index"`,
		`"mokuroku/missing"`, `"mokuroku/pair"`, `+家計 is not in the parent index.md`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("validate output lacks %s:\n%s", want, out)
		}
	}
	if strings.Contains(out, "example.com") {
		t.Errorf("a URL in log.md was read as a symbol:\n%s", out)
	}
	if strings.Contains(out, "@検証 is not") {
		t.Errorf("@検証 is in the parent index.md, on another line:\n%s", out)
	}
	if strings.Contains(out, `"type:謎`) {
		t.Errorf("key:value is not limited:\n%s", out)
	}

	// A line without a link passes its symbols down too, but not a code block.
	writeFile(t, filepath.Join(dir, "index.md"), "# 資料\n\n記号: +職場NAS +r9700 @検証 +家計\n\n```\n+コード\n```\n\n- [職場/](./職場/index.md) - 職場の資料\n- [r9700/](./r9700/index.md) - GPU の検証\n")
	f, _ = os.OpenFile(filepath.Join(dir, "r9700", "index.md"), os.O_APPEND|os.O_WRONLY, 0)
	_, _ = f.WriteString("- [b.csv](./b.csv) - x +コード\n")
	_ = f.Close()
	writeFile(t, filepath.Join(dir, "r9700", "b.csv"), "x")
	out, _ = runOKF(t, "validate", "--json", dir)
	if strings.Contains(out, "+家計 is not") || strings.Contains(out, "+職場NAS is not") {
		t.Errorf("a symbol on a line without a link was not passed down:\n%s", out)
	}
	if !strings.Contains(out, "+コード is not") {
		t.Errorf("a symbol in a code block was passed down:\n%s", out)
	}

	// Read from 職場/, 職場 is the root and its lines are free.
	if out, _ := runOKF(t, "validate", "--json", filepath.Join(dir, "職場")); strings.Contains(out, "mokuroku/symbol") {
		t.Errorf("the root's own lines were limited:\n%s", out)
	}

	// index lists a folder that holds only files.
	if _, code := runOKF(t, "index", "--json", dir); code != 0 {
		t.Fatal("index failed")
	}
	if raw, err := os.ReadFile(filepath.Join(dir, "r9700", "old", "index.md")); err != nil || !strings.Contains(string(raw), "a.png") {
		t.Errorf("files-only folder not indexed: %q %v", raw, err)
	}
}

// With --okf the bundle is plain OKF, as before.
func TestE2E_NotMokuroku(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "index.md"), "# x\n\n- [a](./a.md) - 要点 +職場NAS\n")
	writeFile(t, filepath.Join(dir, "a.md"), "---\ntype: Note\ntitle: A\ndescription: fm\n---\n\nbody\n")
	writeFile(t, filepath.Join(dir, "b.pdf"), "x")
	if got := strings.Join(searchIDs(t, "--okf", dir, "+職場NAS"), ","); got != "" {
		t.Errorf("plain OKF searched index lines: %q", got)
	}
	if out, _ := runOKF(t, "index", "--okf", "--dry-run", "--diff", "--json", dir); !strings.Contains(out, "- fm") {
		t.Errorf("plain OKF index should take the description:\n%s", out)
	}
}

// Links to items elsewhere are allowed: they are checked to exist, but
// they do not stand in for the item's own line in its folder's index.md.
func TestE2E_MokurokuLinksElsewhere(t *testing.T) {
	dir := mokurokuBundle(t)
	f, _ := os.OpenFile(filepath.Join(dir, "index.md"), os.O_APPEND|os.O_WRONLY, 0)
	_, _ = f.WriteString("- [見積書（職場の中）](./職場/見積書.pdf) - 参照 +職場NAS\n")
	_ = f.Close()
	f, _ = os.OpenFile(filepath.Join(dir, "職場", "index.md"), os.O_APPEND|os.O_WRONLY, 0)
	_, _ = f.WriteString("- [ファンの実測](../r9700/fan.csv) - 参照 +r9700\n")
	_ = f.Close()
	if out, code := runOKF(t, "validate", "--json", dir); code != 0 {
		t.Fatalf("links elsewhere should be allowed: exit %d\n%s", code, out)
	}

	// A link from the root does not list the file in 職場/.
	writeFile(t, filepath.Join(dir, "職場", "追加.pdf"), "x")
	f, _ = os.OpenFile(filepath.Join(dir, "index.md"), os.O_APPEND|os.O_WRONLY, 0)
	_, _ = f.WriteString("- [追加](./職場/追加.pdf) - 参照\n")
	_ = f.Close()
	out, code := runOKF(t, "validate", "--json", dir)
	if code == 0 || !strings.Contains(out, `"職場/追加.pdf"`) || !strings.Contains(out, "mokuroku/unlisted") {
		t.Errorf("a link elsewhere listed the file:\n%s", out)
	}

	// A link to something that does not exist is still an error.
	f, _ = os.OpenFile(filepath.Join(dir, "職場", "index.md"), os.O_APPEND|os.O_WRONLY, 0)
	_, _ = f.WriteString("- [無い](../r9700/無い.csv) - 参照\n")
	_ = f.Close()
	if out, _ := runOKF(t, "validate", "--json", dir); !strings.Contains(out, "r9700/無い.csv, which does not exist") {
		t.Errorf("a broken link elsewhere passed:\n%s", out)
	}
}

//go:build unix

package cloud_test

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/Mokkori-Tom/toji/internal/bundle"
	"github.com/Mokkori-Tom/toji/internal/cloud"
	"github.com/Mokkori-Tom/toji/internal/mokuroku"
	"github.com/Mokkori-Tom/toji/internal/search"
	"github.com/Mokkori-Tom/toji/internal/show"
	"github.com/Mokkori-Tom/toji/internal/validate"
)

func write(t *testing.T, p, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// placeholder makes a file with a size and no blocks, as a cloud-only file
// looks from WSL, and makes it unreadable so that reading it fails the test.
func placeholder(t *testing.T, p string, size int64) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(size); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	var st syscall.Stat_t
	if err := syscall.Stat(p, &st); err != nil || st.Blocks != 0 {
		t.Skip("this filesystem does not make sparse files")
	}
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(p, 0o644) })
}

// vault is a mokuroku whose archive/ is held only in the cloud.
func vault(t *testing.T) string {
	if os.Geteuid() == 0 {
		t.Skip("root reads files whatever their mode")
	}
	t.Setenv("TOJI_CLOUD", "")
	root := t.TempDir()
	write(t, filepath.Join(root, "index.md"), "# root\nthe root\n- [notes/](./notes/index.md) - notes +a\n- [archive/](./archive/index.md) - old +a\n")
	write(t, filepath.Join(root, "notes", "index.md"), "# notes\nnotes\n- [local.md](./local.md) - total here +a\n")
	write(t, filepath.Join(root, "notes", "local.md"), "# local\ntotal\n")
	write(t, filepath.Join(root, "archive", "index.md"), "# archive\nold\n- [memo.md](./memo.md) - old memo total +a\n- [big.bin](./big.bin) - data\n")
	placeholder(t, filepath.Join(root, "archive", "memo.md"), 300)
	placeholder(t, filepath.Join(root, "archive", "big.bin"), 1<<20)
	return root
}

func TestCloudOnlyPagesAreNotRead(t *testing.T) {
	root := vault(t)
	defer cloud.Stub([]string{"archive/memo.md", "archive/big.bin"}, false)()

	b, err := bundle.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Unreadable) != 0 {
		t.Fatalf("a cloud-only file was read: %v", b.Unreadable)
	}
	memo := b.Get("archive/memo")
	if memo == nil || !memo.Offline {
		t.Fatalf("archive/memo should be an unread placeholder, got %+v", memo)
	}
	if got := cloud.For(root).Skipped(); got != 1 {
		t.Errorf("Skipped() = %d, want 1", got)
	}

	r := validate.ValidateWith(b, validate.Options{Mokuroku: true})
	if r.HasErrors() {
		t.Errorf("validate should pass, got %+v", r.Findings)
	}

	hits := search.Find(b, search.Filters{Text: "total", Mokuroku: true})
	ids := []string{}
	for _, h := range hits {
		ids = append(ids, h.Concept.ID)
	}
	if got := strings.Join(ids, ","); !strings.Contains(got, "archive/memo") || !strings.Contains(got, "notes/local") {
		t.Errorf("search should find both pages by their index lines, got %s", got)
	}
}

func TestShowReadsANamedCloudOnlyPage(t *testing.T) {
	root := vault(t)
	defer cloud.Stub([]string{"archive/memo.md"}, false)()
	b, err := bundle.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := show.Show(b, "archive/memo"); err == nil {
		t.Fatal("show should try to read the page it was asked for (it is unreadable here)")
	}
}

func TestSmallLocalFileWithNoBlocksIsRead(t *testing.T) {
	root := vault(t)
	// Windows says nothing is offline: a resident file in the MFT also
	// has no blocks, and must still be read.
	defer cloud.Stub(nil, false)()
	b, err := bundle.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Unreadable) == 0 {
		t.Fatal("archive/memo.md is not cloud-only and should have been read")
	}
}

func TestAskingWindowsFailsSafe(t *testing.T) {
	root := vault(t)
	defer cloud.Stub(nil, true)()
	b, err := bundle.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Unreadable) != 0 {
		t.Fatalf("with Windows not answering, a possible placeholder must not be read: %v", b.Unreadable)
	}
}

func TestReadModeReadsEverything(t *testing.T) {
	root := vault(t)
	defer cloud.Stub([]string{"archive/memo.md"}, false)()
	t.Setenv("TOJI_CLOUD", "read")
	b, err := bundle.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Unreadable) == 0 {
		t.Fatal("TOJI_CLOUD=read should read the cloud-only page")
	}
}

func TestAllModeLeavesCloudOnlyIndexesUnread(t *testing.T) {
	root := vault(t)
	idx := filepath.Join(root, "archive", "index.md")
	if err := os.Remove(idx); err != nil {
		t.Fatal(err)
	}
	placeholder(t, idx, 200)
	defer cloud.Stub([]string{"archive/index.md", "archive/memo.md", "archive/big.bin"}, false)()
	t.Setenv("TOJI_CLOUD", "all")

	found, err := mokuroku.Check(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 0 {
		t.Errorf("a folder whose index.md is cloud-only should be left unchecked, got %+v", found)
	}
	b, err := bundle.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Unreadable) != 0 {
		t.Fatalf("TOJI_CLOUD=all should not read a cloud-only index.md: %v", b.Unreadable)
	}
}

func TestEmptyFilesAreNotOpened(t *testing.T) {
	root := vault(t)
	defer cloud.Stub(nil, false)()
	for _, name := range []string{"empty.md", "index.md"} {
		dir := filepath.Join(root, "blank")
		write(t, filepath.Join(dir, name), "")
		p := filepath.Join(dir, name)
		if err := os.Chmod(p, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(p, 0o644) })
	}
	t.Setenv("TOJI_CLOUD", "read")
	b, err := bundle.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range b.Unreadable {
		if strings.HasPrefix(u.Path, "blank/") {
			t.Errorf("an empty file was opened: %v", u)
		}
	}
	if _, err := mokuroku.Check(root); err != nil {
		t.Fatal(err)
	}
}

package mokuroku

import (
	"reflect"
	"testing"
)

func TestSymbols(t *testing.T) {
	got := Symbols("ROCm 比較 depth 2 で +10.0%、採択率 0.8 +… C++ a@b.com +職場NAS @検証 +r9700 type:見積 https://x")
	want := []string{"+職場NAS", "@検証", "+r9700", "type:見積"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Symbols = %q, want %q", got, want)
	}
}

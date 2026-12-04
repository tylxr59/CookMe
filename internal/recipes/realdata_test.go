package recipes

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRealRecipesRoundTrip checks a folder of real recipes, when
// COOKME_TEST_RECIPES points at one, reads and writes back unchanged.
func TestRealRecipesRoundTrip(t *testing.T) {
	dir := os.Getenv("COOKME_TEST_RECIPES")
	if dir == "" {
		t.Skip("COOKME_TEST_RECIPES not set")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.md"))
	for _, f := range files {
		data, _ := os.ReadFile(f)
		r, err := Parse(strings.TrimSuffix(filepath.Base(f), ".md"), data)
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		// Files gain a final newline and drop an empty source link; nothing
		// else should change.
		want := strings.TrimRight(strings.Replace(string(data), "source_url: null\n", "", 1), "\n")
		if out := r.Markdown(); strings.TrimRight(string(out), "\n") != want {
			t.Errorf("%s changed:\n--- got\n%s\n--- want\n%s", f, out, data)
		}
	}
}

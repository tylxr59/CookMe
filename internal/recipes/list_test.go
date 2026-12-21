package recipes

import (
	"os"
	"path/filepath"
	"testing"
)

func TestListHandEditsAndOrder(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	write := func(slug, title string) {
		if err := os.WriteFile(filepath.Join(s.Dir, slug+".md"), []byte("# "+title+"\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want ...string) {
		list, err := s.List()
		if err != nil || len(list) != len(want) {
			t.Fatal(list, err)
		}
		for i, slug := range want {
			if list[i].Slug != slug {
				t.Fatal(i, slug, list[i])
			}
		}
	}
	write("b", "Æble")
	write("a", "æble")
	write("c", "Zest")
	check("c", "a", "b")
	write("b", "Bread")
	check("b", "c", "a")
	if err := os.Remove(filepath.Join(s.Dir, "a.md")); err != nil {
		t.Fatal(err)
	}
	write("d", "bread")
	check("b", "d", "c")
}

// A file that can't be read any more drops out of the list, as it would have
// before the list was cached.
func TestListDropsUnreadable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads anything")
	}
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(s.Dir, "a.md")
	os.WriteFile(p, []byte("# A\n"), 0o644)
	os.WriteFile(filepath.Join(s.Dir, "b.md"), []byte("# B\n"), 0o644)
	before, err := s.Listing()
	if err != nil || len(before.Recipes) != 2 {
		t.Fatal(before, err)
	}
	os.WriteFile(p, []byte("# A changed\n"), 0o644)
	os.Chmod(p, 0)
	t.Cleanup(func() { os.Chmod(p, 0o644) })
	after, err := s.Listing()
	if err != nil || len(after.Recipes) != 1 || after.Recipes[0].Slug != "b" || after.ETag == before.ETag {
		t.Fatalf("unreadable recipe still listed: %+v %v", after, err)
	}
}

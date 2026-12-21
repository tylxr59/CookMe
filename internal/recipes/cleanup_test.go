package recipes

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHandEditedPhotoReference(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(s.ImagesDir, "a.jpg")
	if err := os.WriteFile(p, []byte("photo"), 0644); err != nil {
		t.Fatal(err)
	}
	a, err := s.Create(Recipe{Title: "A", Image: "images/a.jpg"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(Recipe{Title: "B"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.Dir, "b.md"), []byte("---\nimage: images/a.jpg\n---\n# B\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(a.Slug, a.Version); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatal(err)
	}
	b, err := s.Get("b")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(b.Slug, b.Version); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

package recipes

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const sample = `---
title: "Weeknight Lasagna"
source_url: "https://example.com/lasagna"
image: "images/lasagna.jpg"
tags: ["dinner", "pasta", "Dinner"]
servings: 6
working_time: 25
waiting_time: 45
rating: 4
cuisine: italian
favorite_pan:
  - cast iron
  - sheet pan
---

# Weeknight Lasagna

Layers of pasta, ricotta, and sauce.
Soft-wrapped onto two lines.

A second paragraph.

## Ingredients

- 12 lasagna noodles
- 2 cups ricotta

### Sauce

- 1 jar marinara
* 1 lb sausage

## Directions

1. Boil the noodles.
2. Brown the sausage,
   then stir in the marinara.
3. Layer and bake.

### To serve

1. Rest 10 minutes.

## Notes

Freezes well.

- Thaw overnight.

## Wine pairing

Chianti, obviously.
`

func TestParse(t *testing.T) {
	r, err := Parse("weeknight-lasagna", []byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	want := Recipe{
		Slug:        "weeknight-lasagna",
		Title:       "Weeknight Lasagna",
		Description: "Layers of pasta, ricotta, and sauce. Soft-wrapped onto two lines.\n\nA second paragraph.",
		SourceURL:   "https://example.com/lasagna",
		Image:       "images/lasagna.jpg",
		Tags:        []string{"dinner", "pasta"},
		Servings:    "6",
		PrepTime:    25,
		CookTime:    45,
		Rating:      4,
		Ingredients: []Group{
			{Items: []string{"12 lasagna noodles", "2 cups ricotta"}},
			{Heading: "Sauce", Items: []string{"1 jar marinara", "1 lb sausage"}},
		},
		Directions: []Group{
			{Items: []string{"Boil the noodles.", "Brown the sausage,\nthen stir in the marinara.", "Layer and bake."}},
			{Heading: "To serve", Items: []string{"Rest 10 minutes."}},
		},
		Notes:    "Freezes well.\n\n- Thaw overnight.",
		Sections: []Section{{Heading: "Wine pairing", Body: "Chianti, obviously."}},
	}
	r.Version, r.extra = "", nil
	if !reflect.DeepEqual(r, want) {
		t.Fatalf("parsed:\n%#v\nwant:\n%#v", r, want)
	}
}

func TestMarkdownRoundTrip(t *testing.T) {
	r, err := Parse("weeknight-lasagna", []byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	out := r.Markdown()
	for _, keep := range []string{"cuisine: italian\n", "favorite_pan:\n", "    - cast iron\n", "## Wine pairing\n\nChianti, obviously.\n", "### Sauce\n", "2. Brown the sausage,\n   then stir in the marinara.\n"} {
		if !strings.Contains(string(out), keep) {
			t.Errorf("written file lost %q:\n%s", keep, out)
		}
	}
	again, err := Parse("weeknight-lasagna", out)
	if err != nil {
		t.Fatal(err)
	}
	if string(again.Markdown()) != string(out) {
		t.Fatal("writing twice isn't stable")
	}
	r.Version, again.Version = "", ""
	r.extra, again.extra = nil, nil
	if !reflect.DeepEqual(r, again) {
		t.Fatalf("round trip changed the recipe:\n%#v\n%#v", r, again)
	}
}

func TestParseLeniently(t *testing.T) {
	cases := map[string]func(Recipe) bool{
		// No frontmatter: the heading is the title.
		"# Toast\n\n## Ingredients\n\n- bread\n": func(r Recipe) bool {
			return r.Title == "Toast" && len(r.Ingredients) == 1
		},
		// No title at all: the slug stands in.
		"Just some text.": func(r Recipe) bool { return r.Title == "plain" && r.Description == "Just some text." },
		// keywords as a comma list, a null rating, and an out-of-range one.
		"---\nkeywords: quick, easy\nrating: null\n---\n": func(r Recipe) bool {
			return reflect.DeepEqual(r.Tags, []string{"quick", "easy"}) && r.Rating == 0
		},
		"---\nrating: 9\nservings: 4-6\n---\n":        func(r Recipe) bool { return r.Rating == MaxRating && r.Servings == "4-6" },
		"---\n---\n# Empty frontmatter\n":             func(r Recipe) bool { return r.Title == "Empty frontmatter" },
		"\ufeff---\r\ntitle: BOM and CRLF\r\n---\r\n": func(r Recipe) bool { return r.Title == "BOM and CRLF" },
		"## Instructions\n\nStir.\nServe.\n":          func(r Recipe) bool { return len(r.Directions) == 1 && len(r.Directions[0].Items) == 2 },
	}
	for input, ok := range cases {
		r, err := Parse("plain", []byte(input))
		if err != nil || !ok(r) {
			t.Errorf("Parse(%q) = %#v, %v", input, r, err)
		}
	}
	if _, err := Parse("broken", []byte("---\ntitle: [unclosed\n---\n")); err == nil {
		t.Error("accepted invalid YAML")
	}
}

func TestSlugify(t *testing.T) {
	for in, want := range map[string]string{
		"Tyler's Focaccia":       "tyler-s-focaccia",
		"  Crème brûlée!  ":      "cr-me-br-l-e",
		"!!!":                    "recipe",
		"One-Pot Mexican Rice":   "one-pot-mexican-rice",
		strings.Repeat("a", 100): strings.Repeat("a", 80),
	} {
		if got := Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

func openStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

var jpeg = append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0x10, 'J', 'F', 'I', 'F', 0}, make([]byte, 64)...)

func TestStoreLifecycle(t *testing.T) {
	s := openStore(t)
	first, err := s.Create(Recipe{Title: "Pancakes", Tags: []string{" breakfast "}, Ingredients: []Group{{Items: []string{"flour", " "}}}})
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Create(Recipe{Title: "Pancakes!"})
	if err != nil {
		t.Fatal(err)
	}
	if first.Slug != "pancakes" || second.Slug != "pancakes-2" {
		t.Fatalf("slugs %q, %q", first.Slug, second.Slug)
	}
	if !reflect.DeepEqual(first.Tags, []string{"breakfast"}) || len(first.Ingredients[0].Items) != 1 {
		t.Fatalf("not normalized: %#v", first)
	}

	// A stale version is refused; the current one works and keeps the slug.
	edited := first
	edited.Title = "Fluffy Pancakes"
	if _, err := s.Update("pancakes", edited, "stale"); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale update: %v", err)
	}
	updated, err := s.Update("pancakes", edited, first.Version)
	if err != nil || updated.Slug != "pancakes" || updated.Title != "Fluffy Pancakes" || updated.Version == first.Version {
		t.Fatalf("update: %#v %v", updated, err)
	}

	// Photos: a new name each time, and the old file is cleaned up.
	withPhoto, err := s.SetImage("pancakes", jpeg)
	if err != nil {
		t.Fatal(err)
	}
	firstPhoto := filepath.Join(s.ImagesDir, strings.TrimPrefix(withPhoto.Image, "images/"))
	if _, err := os.Stat(firstPhoto); err != nil {
		t.Fatalf("photo not saved: %v", err)
	}
	replaced, err := s.SetImage("pancakes", jpeg)
	if err != nil || replaced.Image == withPhoto.Image {
		t.Fatalf("replace photo: %#v %v", replaced, err)
	}
	if _, err := os.Stat(firstPhoto); !os.IsNotExist(err) {
		t.Fatal("old photo kept")
	}
	if _, err := s.SetImage("pancakes", []byte("not an image")); err == nil {
		t.Fatal("accepted a non-image")
	}

	// Deleting removes the file and its photo.
	if err := s.Delete("pancakes", replaced.Version); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get("pancakes"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted recipe still there: %v", err)
	}
	entries, _ := os.ReadDir(s.ImagesDir)
	if len(entries) != 0 {
		t.Fatalf("photos left behind: %v", entries)
	}
}

func TestStoreKeepsSharedAndOutsidePhotos(t *testing.T) {
	s := openStore(t)
	os.WriteFile(filepath.Join(s.ImagesDir, "shared.jpg"), jpeg, 0o644)
	a, _ := s.Create(Recipe{Title: "A", Image: "images/shared.jpg"})
	s.Create(Recipe{Title: "B", Image: "images/shared.jpg"})
	if err := s.Delete(a.Slug, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.ImagesDir, "shared.jpg")); err != nil {
		t.Fatal("deleted a photo another recipe uses")
	}
	if _, err := s.Create(Recipe{Title: "C", Image: "../cookme.db"}); err == nil {
		t.Fatal("accepted a photo path outside the images folder")
	}
	if _, err := s.Create(Recipe{Title: "D", Image: "https://example.com/d.jpg"}); err != nil {
		t.Fatalf("refused a web photo: %v", err)
	}
}

func TestStorePicksUpHandEditedFiles(t *testing.T) {
	s := openStore(t)
	path := filepath.Join(s.Dir, "toast.md")
	os.WriteFile(path, []byte("# Toast\n"), 0o644)
	os.WriteFile(filepath.Join(s.Dir, "notes.txt"), []byte("ignored"), 0o644)
	os.WriteFile(filepath.Join(s.Dir, ".hidden.md"), []byte("# Hidden"), 0o644)
	os.WriteFile(filepath.Join(s.Dir, "broken.md"), []byte("---\ntitle: [\n---\n"), 0o644)
	list, err := s.List()
	if err != nil || len(list) != 1 || list[0].Title != "Toast" {
		t.Fatalf("list: %#v %v", list, err)
	}
	os.WriteFile(path, []byte("# Better toast\n"), 0o644)
	os.Chtimes(path, time.Now().Add(time.Minute), time.Now().Add(time.Minute))
	if r, _ := s.Get("toast"); r.Title != "Better toast" {
		t.Fatalf("edit not picked up: %q", r.Title)
	}
	// A file whose frontmatter is broken can be fixed from the editor.
	if _, err := s.Update("broken", Recipe{Title: "Fixed"}, ""); err != nil {
		t.Fatalf("fixing a broken file: %v", err)
	}
	for _, slug := range []string{"../toast", ".hidden", "a/b", ""} {
		if _, err := s.Get(slug); !errors.Is(err, ErrNotFound) {
			t.Errorf("Get(%q) = %v", slug, err)
		}
	}
}

func TestValidation(t *testing.T) {
	s := openStore(t)
	for _, r := range []Recipe{
		{Title: "  "},
		{Title: strings.Repeat("x", 201)},
		{Title: "Bad link", SourceURL: "javascript:alert(1)"},
		{Title: "Bad rating", Rating: 7},
		{Title: "Bad time", PrepTime: -1},
	} {
		var v *ValidationError
		if _, err := s.Create(r); !errors.As(err, &v) {
			t.Errorf("Create(%q) = %v, want a validation error", r.Title, err)
		}
	}
}

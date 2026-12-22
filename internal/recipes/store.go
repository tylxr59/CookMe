package recipes

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

var (
	ErrNotFound = errors.New("recipe not found")
	ErrConflict = errors.New("recipe changed")
)

// ValidationError is a problem with a recipe that people can fix.
type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

func invalid(format string, args ...any) error {
	return &ValidationError{Message: fmt.Sprintf(format, args...)}
}

const (
	maxTitle     = 200
	maxText      = 20000
	maxItems     = 300
	MaxImageSize = 15 << 20
)

var (
	imagePattern = regexp.MustCompile(`^images/[A-Za-z0-9][A-Za-z0-9._-]{0,200}$`)
)

// ValidSlug reports whether a slug can name a recipe file: it matches
// ^[A-Za-z0-9][A-Za-z0-9._-]{0,150}$, without "..", not ending in ".md". It
// runs for every file on every list, so it doesn't use a regexp.
func ValidSlug(slug string) bool {
	if len(slug) == 0 || len(slug) > 151 || !alnum(slug[0]) {
		return false
	}
	for i := 1; i < len(slug); i++ {
		if c := slug[i]; !alnum(c) && c != '.' && c != '_' && c != '-' {
			return false
		}
	}
	return !strings.HasSuffix(slug, ".md") && !strings.Contains(slug, "..")
}

func alnum(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// Store keeps recipes as Markdown files in Dir and their photos in
// ImagesDir. Files can also be added or edited by hand while Grubmoire runs;
// each read picks up changes by modification time.
type Store struct {
	Dir       string
	ImagesDir string

	mu    sync.Mutex
	cache map[string]cached
	// listed is the last List result and its JSON, reused until a file is
	// added, removed, or re-read. dirty marks that it needs rebuilding.
	listed *Listing
	dirty  bool
	gen    uint64
}

// Listing is every recipe, sorted by title, with its JSON encoding and an
// ETag for it. It's shared between callers: don't change it.
type Listing struct {
	Recipes []Recipe
	JSON    []byte
	ETag    string
}

type cached struct {
	mod    time.Time
	size   int64
	recipe Recipe
	err    error
}

// Open creates the recipe and image folders if needed.
func Open(dataDir string) (*Store, error) {
	s := &Store{
		Dir:       filepath.Join(dataDir, "recipes"),
		ImagesDir: filepath.Join(dataDir, "images"),
		cache:     map[string]cached{},
	}
	for _, dir := range []string{s.Dir, s.ImagesDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// List returns every recipe, sorted by title. Files that can't be parsed
// are logged and skipped.
func (s *Store) List() ([]Recipe, error) {
	l, err := s.Listing()
	if err != nil {
		return nil, err
	}
	return slices.Clone(l.Recipes), nil
}

// Listing returns every recipe like List, with its JSON. Each call still
// checks every file for changes, but only re-sorts and re-encodes when one
// changed.
func (s *Store) Listing() (*Listing, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.list()
}

func (s *Store) list() (*Listing, error) {
	entries, err := readDir(s.Dir)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(entries))
	for _, e := range entries {
		name := e.Name()
		slug := strings.TrimSuffix(name, ".md")
		if e.IsDir() || !strings.HasSuffix(name, ".md") || !ValidSlug(slug) {
			continue
		}
		seen[slug] = true
		// load keeps the cache in step with the file, and marks the list
		// dirty when it changes.
		s.load(slug)
	}
	for slug := range s.cache {
		if !seen[slug] {
			delete(s.cache, slug)
			s.dirty = true
		}
	}
	if s.listed != nil && !s.dirty {
		return s.listed, nil
	}
	// The cache now holds exactly the files that are there and were read;
	// ones that don't parse are skipped.
	out := make([]Recipe, 0, len(s.cache))
	for _, c := range s.cache {
		if c.err == nil {
			out = append(out, c.recipe)
		}
	}
	keys := make([]string, len(out))
	for i := range out {
		keys[i] = strings.ToLower(out[i].Title)
	}
	sort.Stable(byTitle{out, keys})
	data, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	s.gen++
	s.listed = &Listing{Recipes: out, JSON: data, ETag: fmt.Sprintf(`"%s-%d"`, bootID, s.gen)}
	s.dirty = false
	return s.listed, nil
}

// readDir lists a folder without sorting it; List sorts by title anyway.
func readDir(dir string) ([]os.DirEntry, error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.ReadDir(-1)
}

// bootID keeps ETags from one run of Grubmoire from matching another's.
var bootID = func() string {
	b := make([]byte, 6)
	rand.Read(b)
	return hex.EncodeToString(b)
}()

// byTitle sorts recipes by lowercased title, then slug.
type byTitle struct {
	r    []Recipe
	keys []string
}

func (b byTitle) Len() int { return len(b.r) }
func (b byTitle) Less(i, j int) bool {
	if b.keys[i] != b.keys[j] {
		return b.keys[i] < b.keys[j]
	}
	return b.r[i].Slug < b.r[j].Slug
}
func (b byTitle) Swap(i, j int) {
	b.r[i], b.r[j] = b.r[j], b.r[i]
	b.keys[i], b.keys[j] = b.keys[j], b.keys[i]
}

// load returns a recipe, re-reading the file only when it changed.
func (s *Store) load(slug string) (Recipe, error) {
	p := s.path(slug)
	info, err := os.Stat(p)
	if errors.Is(err, fs.ErrNotExist) {
		s.forget(slug)
		return Recipe{}, ErrNotFound
	}
	if err != nil {
		s.forget(slug)
		return Recipe{}, err
	}
	if c, ok := s.cache[slug]; ok && c.mod.Equal(info.ModTime()) && c.size == info.Size() {
		return c.recipe, c.err
	}
	data, err := os.ReadFile(p)
	if err != nil {
		// Unreadable now (permissions, say): it drops out of the list
		// rather than showing what it used to say.
		s.forget(slug)
		return Recipe{}, err
	}
	r, err := Parse(slug, data)
	if err != nil {
		log.Printf("skipping recipes/%s.md: %v", slug, err)
	}
	s.cache[slug] = cached{mod: info.ModTime(), size: info.Size(), recipe: r, err: err}
	s.dirty = true
	return r, err
}

// forget drops a recipe from the cache, and so from the next list.
func (s *Store) forget(slug string) {
	if _, ok := s.cache[slug]; ok {
		delete(s.cache, slug)
		s.dirty = true
	}
}

func (s *Store) path(slug string) string { return filepath.Join(s.Dir, slug+".md") }

// Get returns one recipe.
func (s *Store) Get(slug string) (Recipe, error) {
	if !ValidSlug(slug) {
		return Recipe{}, ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load(slug)
}

// Raw returns a recipe's Markdown file.
func (s *Store) Raw(slug string) ([]byte, error) {
	if !ValidSlug(slug) {
		return nil, ErrNotFound
	}
	data, err := os.ReadFile(s.path(slug))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	return data, err
}

// Create saves a new recipe under a slug made from its title.
func (s *Store) Create(r Recipe) (Recipe, error) {
	if err := r.normalize(); err != nil {
		return Recipe{}, err
	}
	if !validImage(r.Image) {
		return Recipe{}, invalid("That image path isn't valid.")
	}
	r.extra = nil
	s.mu.Lock()
	defer s.mu.Unlock()
	base := Slugify(r.Title)
	r.Slug = base
	for i := 2; ; i++ {
		if _, err := os.Stat(s.path(r.Slug)); errors.Is(err, fs.ErrNotExist) {
			break
		}
		r.Slug = fmt.Sprintf("%s-%d", base, i)
	}
	return s.write(r)
}

// Update replaces a recipe. version must match the file's current version,
// unless it's empty. The slug, and so the URL, stays the same even if the
// title changes. Frontmatter keys and sections Grubmoire doesn't know about are
// kept.
func (s *Store) Update(slug string, r Recipe, version string) (Recipe, error) {
	if !ValidSlug(slug) {
		return Recipe{}, ErrNotFound
	}
	if err := r.normalize(); err != nil {
		return Recipe{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.load(slug)
	// A file whose frontmatter doesn't parse still has a version, and can be
	// fixed by saving it from the editor.
	if errors.Is(err, ErrNotFound) || (err != nil && current.Version == "") {
		return Recipe{}, err
	}
	if version != "" && version != current.Version {
		return Recipe{}, ErrConflict
	}
	if r.Image != current.Image && !validImage(r.Image) {
		return Recipe{}, invalid("That image path isn't valid.")
	}
	r.Slug = slug
	r.extra = current.extra
	saved, err := s.write(r)
	if err != nil {
		return Recipe{}, err
	}
	if current.Image != saved.Image {
		s.removeUnusedImage(current.Image)
	}
	return saved, nil
}

// Delete removes a recipe, and its photo if no other recipe uses it.
func (s *Store) Delete(slug, version string) error {
	if !ValidSlug(slug) {
		return ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.load(slug)
	if errors.Is(err, ErrNotFound) {
		return err
	}
	if version != "" && version != current.Version {
		return ErrConflict
	}
	if err := os.Remove(s.path(slug)); err != nil {
		return err
	}
	delete(s.cache, slug)
	s.dirty = true
	s.removeUnusedImage(current.Image)
	return nil
}

// SetImage stores a photo for a recipe and points the recipe at it. data
// must be a JPEG, PNG, WebP, GIF, or AVIF image.
func (s *Store) SetImage(slug string, data []byte) (Recipe, error) {
	ext, err := ImageExtension(data)
	if err != nil {
		return Recipe{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.load(slug)
	if err != nil {
		return Recipe{}, err
	}
	// A fresh name each time, so browsers never show a cached old photo.
	suffix := make([]byte, 3)
	rand.Read(suffix)
	name := fmt.Sprintf("%s-%s%s", Slugify(slug), hex.EncodeToString(suffix), ext)
	if err := writeAtomic(filepath.Join(s.ImagesDir, name), data); err != nil {
		return Recipe{}, err
	}
	old := r.Image
	r.Image = "images/" + name
	saved, err := s.write(r)
	if err != nil {
		os.Remove(filepath.Join(s.ImagesDir, name))
		return Recipe{}, err
	}
	s.removeUnusedImage(old)
	return saved, nil
}

// ImageExtension checks that data is an image browsers can show and returns
// the file extension to save it with.
func ImageExtension(data []byte) (string, error) {
	if len(data) > MaxImageSize {
		return "", invalid("That image is too large. The limit is 15 MB.")
	}
	if len(data) >= 12 && string(data[4:8]) == "ftyp" && (string(data[8:12]) == "avif" || string(data[8:12]) == "avis") {
		return ".avif", nil
	}
	switch http.DetectContentType(data) {
	case "image/jpeg":
		return ".jpg", nil
	case "image/png":
		return ".png", nil
	case "image/webp":
		return ".webp", nil
	case "image/gif":
		return ".gif", nil
	}
	return "", invalid("That file isn't a JPEG, PNG, WebP, GIF, or AVIF image.")
}

// removeUnusedImage deletes a photo in the images folder once no recipe
// refers to it. Photos stored elsewhere, or linked by URL, are left alone.
func (s *Store) removeUnusedImage(image string) {
	if !imagePattern.MatchString(image) {
		return
	}
	// Hand-edited files count too. Stop at the first recipe that uses the
	// photo, and keep it if any recipe can't be read.
	entries, err := readDir(s.Dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		slug, ok := strings.CutSuffix(e.Name(), ".md")
		if !ok || e.IsDir() || !ValidSlug(slug) {
			continue
		}
		if r, err := s.load(slug); err != nil || r.Image == image {
			return
		}
	}
	if err := os.Remove(filepath.Join(s.ImagesDir, path.Base(image))); err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("remove unused image %s: %v", image, err)
	}
}

func (s *Store) write(r Recipe) (Recipe, error) {
	data := r.Markdown()
	if err := writeAtomic(s.path(r.Slug), data); err != nil {
		return Recipe{}, err
	}
	delete(s.cache, r.Slug)
	s.dirty = true
	return s.load(r.Slug)
}

// writeAtomic replaces a file in one step, so a crash or a reader never
// sees half a recipe.
func writeAtomic(target string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(target), ".tmp-*")
	if errors.Is(err, fs.ErrPermission) {
		return fmt.Errorf("%w: Grubmoire runs as user %d:%d and can't write to %s. "+
			"Give that folder to this user, or set PUID and PGID to its owner", err, os.Getuid(), os.Getgid(), filepath.Dir(target))
	}
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), target)
}

// validImage accepts a photo in the images folder or a web address.
func validImage(image string) bool {
	return image == "" || imagePattern.MatchString(image) || isWebURL(image)
}

func isWebURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// normalize tidies a recipe from the editor or importer and checks it.
func (r *Recipe) normalize() error {
	r.Title = oneLine(r.Title)
	r.Description = strings.TrimSpace(strings.ReplaceAll(r.Description, "\r\n", "\n"))
	r.SourceURL = strings.TrimSpace(r.SourceURL)
	r.Image = strings.TrimSpace(r.Image)
	r.Servings = oneLine(r.Servings)
	r.Notes = strings.TrimSpace(strings.ReplaceAll(r.Notes, "\r\n", "\n"))
	r.Tags = cleanTags(r.Tags)
	r.Ingredients = cleanGroups(r.Ingredients, false)
	r.Directions = cleanGroups(r.Directions, true)
	sections := r.Sections[:0:0]
	for _, sec := range r.Sections {
		sec.Heading = oneLine(sec.Heading)
		sec.Body = strings.TrimSpace(strings.ReplaceAll(sec.Body, "\r\n", "\n"))
		if sec.Heading != "" && sectionKind(sec.Heading) == "" {
			sections = append(sections, sec)
		}
	}
	r.Sections = sections

	switch {
	case r.Title == "":
		return invalid("Give the recipe a title.")
	case utf8.RuneCountInString(r.Title) > maxTitle:
		return invalid("Keep the title under %d characters.", maxTitle)
	case len(r.Description) > maxText || len(r.Notes) > maxText:
		return invalid("The description or notes are too long.")
	case r.SourceURL != "" && !isWebURL(r.SourceURL):
		return invalid("The source link must start with http:// or https://.")
	case utf8.RuneCountInString(r.Servings) > 40:
		return invalid("Keep servings short, like 4 or 6-8.")
	case r.PrepTime < 0 || r.CookTime < 0 || r.PrepTime > 100000 || r.CookTime > 100000:
		return invalid("Times must be a number of minutes.")
	case r.Rating < 0 || r.Rating > MaxRating:
		return invalid("Ratings go from 0 to 6.")
	case len(r.Tags) > 50:
		return invalid("That's too many tags.")
	case countItems(r.Ingredients) > maxItems || countItems(r.Directions) > maxItems:
		return invalid("That's too many ingredients or steps.")
	}
	for _, t := range r.Tags {
		if utf8.RuneCountInString(t) > 40 {
			return invalid("Keep tags under 40 characters.")
		}
	}
	return nil
}

func cleanGroups(groups []Group, multiline bool) []Group {
	out := []Group{}
	for _, g := range groups {
		g.Heading = oneLine(g.Heading)
		items := []string{}
		for _, item := range g.Items {
			item = strings.ReplaceAll(item, "\r\n", "\n")
			if multiline {
				var lines []string
				for _, l := range strings.Split(item, "\n") {
					if l = oneLine(l); l != "" {
						lines = append(lines, l)
					}
				}
				item = strings.Join(lines, "\n")
			} else {
				item = oneLine(item)
			}
			if item != "" && len(item) <= maxText {
				items = append(items, item)
			}
		}
		if g.Heading == "" && len(items) == 0 {
			continue
		}
		g.Items = items
		out = append(out, g)
	}
	return out
}

func countItems(groups []Group) int {
	n := 0
	for _, g := range groups {
		n += len(g.Items) + 1
	}
	return n
}

// Count returns how many recipe files there are, for the setup wizard.
func (s *Store) Count() int {
	l, err := s.Listing()
	if err != nil {
		return 0
	}
	return len(l.Recipes)
}

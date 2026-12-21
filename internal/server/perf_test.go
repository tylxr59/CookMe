package server

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"image"
	stdjpeg "image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/tylxr59/cookme/internal/recipes"
)

var bootPattern = regexp.MustCompile(`(?s)<script type="application/json" id="boot">(.*?)</script>`)

func (h *harness) boot() map[string]any {
	h.t.Helper()
	body := h.status(h.client, "GET", "/", "", 200)
	m := bootPattern.FindStringSubmatch(body)
	var boot map[string]any
	if len(m) != 2 || json.Unmarshal([]byte(m[1]), &boot) != nil {
		h.t.Fatalf("no boot data in %s", body)
	}
	return boot
}

// The page's embedded data is the same as before the recipes were spliced in.
func TestBootData(t *testing.T) {
	h := newHarness(t)
	h.setup("name=Kitchen&access=open")
	// Characters that must not end the <script> element.
	if _, err := h.recipes.Create(recipes.Recipe{Title: "</script><b>& Soup", Description: "a\u2028b</script>"}); err != nil {
		t.Fatal(err)
	}
	body := h.status(h.client, "GET", "/", "", 200)
	if strings.Count(body, "</script>") != strings.Count(body, "<script") {
		t.Fatal("recipe text closed a script element")
	}
	boot := h.boot()
	list := boot["recipes"].([]any)
	if len(list) != 2 || list[0].(map[string]any)["title"] != "</script><b>& Soup" || list[0].(map[string]any)["description"] != "a\u2028b</script>" || list[1].(map[string]any)["slug"] != "toast" {
		t.Fatalf("recipes: %v", list)
	}
	for _, key := range []string{"site", "user", "protected", "private", "canEdit", "getme", "listETag", "version"} {
		if _, ok := boot[key]; !ok {
			t.Fatalf("boot is missing %s: %v", key, boot)
		}
	}
	if boot["site"].(map[string]any)["name"] != "Kitchen" || boot["canEdit"] != true {
		t.Fatalf("boot: %v", boot)
	}
}

// The list's ETag changes with every change, hand edits included, and an
// unchanged list is a 304.
func TestListETag(t *testing.T) {
	h := newHarness(t)
	h.setup("name=Kitchen&access=open")
	etag := h.boot()["listETag"].(string)
	if etag == "" {
		t.Fatal("no ETag")
	}
	list := func(want int) string {
		t.Helper()
		resp, body := h.do("GET", "/api/recipes", "", "If-None-Match", etag)
		if resp.StatusCode != want {
			t.Fatalf("got %d, want %d", resp.StatusCode, want)
		}
		if want == 304 {
			if body != "" {
				t.Fatalf("304 with a body: %q", body)
			}
			return etag
		}
		var data struct {
			Recipes []recipes.Recipe
			ETag    string
		}
		if err := json.Unmarshal([]byte(body), &data); err != nil || data.ETag == "" || data.ETag == etag {
			t.Fatalf("list: %v %+v", err, data)
		}
		return data.ETag
	}
	list(304)
	path := filepath.Join(h.recipes.Dir, "toast.md")
	later := time.Now().Add(time.Minute)

	// A hand edit.
	os.WriteFile(path, []byte("# Better toast\n"), 0o644)
	os.Chtimes(path, later, later)
	etag = list(200)
	list(304)
	// A rename.
	os.Rename(path, filepath.Join(h.recipes.Dir, "other.md"))
	etag = list(200)
	// A save from the browser.
	saved, err := h.recipes.Create(recipes.Recipe{Title: "Soup"})
	if err != nil {
		t.Fatal(err)
	}
	etag = list(200)
	// A deletion.
	h.recipes.Delete(saved.Slug, "")
	etag = list(200)
	// A weak validator from a compressing proxy still matches.
	resp, _ := h.do("GET", "/api/recipes", "", "If-None-Match", "W/"+etag)
	if resp.StatusCode != 304 {
		t.Fatalf("weak ETag: %d", resp.StatusCode)
	}
}

func TestCompression(t *testing.T) {
	h := newHarness(t)
	h.setup("name=Kitchen&access=open")
	for i := 0; i < 20; i++ {
		h.recipes.Create(recipes.Recipe{Title: "Soup", Description: strings.Repeat("Simmer gently. ", 20)})
	}
	app, _ := New(Options{Store: h.store, Recipes: h.recipes, DataDir: h.dir, Version: "test"})
	handler := app.Handler()
	get := func(path, encoding string, headers ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Accept-Encoding", encoding)
		for i := 0; i+1 < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	for _, path := range []string{"/", "/api/recipes", "/recipes/toast.md"} {
		plain := get(path, "")
		zipped := get(path, "gzip, br")
		refused := get(path, "gzip;q=0")
		if plain.Code != 200 || zipped.Code != 200 || plain.Header().Get("Content-Encoding") != "" || refused.Header().Get("Content-Encoding") != "" {
			t.Fatalf("%s: %d %d %v", path, plain.Code, zipped.Code, plain.Header())
		}
		if !strings.Contains(zipped.Header().Get("Vary"), "Accept-Encoding") {
			t.Fatalf("%s: no Vary", path)
		}
		if plain.Body.Len() < 1000 {
			continue // too small to bother
		}
		if zipped.Header().Get("Content-Encoding") != "gzip" || zipped.Header().Get("Content-Type") != plain.Header().Get("Content-Type") {
			t.Fatalf("%s not compressed: %v", path, zipped.Header())
		}
		z, err := gzip.NewReader(zipped.Body)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(z)
		if !bytes.Equal(data, plain.Body.Bytes()) {
			t.Fatalf("%s: gzipped body differs", path)
		}
	}
	// Photos are already compressed, and ranges are left alone.
	if w := get("/images/toast.jpg", "gzip"); w.Header().Get("Content-Encoding") != "" || !bytes.Equal(w.Body.Bytes(), jpeg) {
		t.Fatalf("image: %v", w.Header())
	}
	if w := get("/", "gzip", "Range", "bytes=0-10"); w.Header().Get("Content-Encoding") != "" {
		t.Fatal("range compressed")
	}
	r := httptest.NewRequest("HEAD", "/", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Body.Len() != 0 || w.Code != 200 {
		t.Fatalf("HEAD: %d %v", w.Code, w.Header())
	}
	// A 304 from the list keeps its strong ETag.
	etag := get("/api/recipes", "gzip").Header().Get("ETag")
	if w := get("/api/recipes", "gzip", "If-None-Match", etag); w.Code != http.StatusNotModified {
		t.Fatalf("revalidate: %d", w.Code)
	}
}

func TestCardSizedPhotos(t *testing.T) {
	h := newHarness(t)
	h.setup("name=Kitchen&access=open")
	big := image.NewRGBA(image.Rect(0, 0, 1200, 900))
	for i := range big.Pix {
		big.Pix[i] = uint8(i * 7 % 251)
	}
	var b bytes.Buffer
	stdjpeg.Encode(&b, big, &stdjpeg.Options{Quality: 95})
	os.WriteFile(filepath.Join(h.dir, "images", "big.jpg"), b.Bytes(), 0o644)

	get := func(path string) (*http.Response, []byte) {
		t.Helper()
		resp, body := h.do("GET", path, "")
		return resp, []byte(body)
	}
	resp, body := get("/images/big.jpg?w=400")
	cfg, err := stdjpeg.DecodeConfig(bytes.NewReader(body))
	if resp.StatusCode != 200 || err != nil || cfg.Width != 400 || cfg.Height != 300 || resp.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("card copy: %d %v %+v %v", resp.StatusCode, err, cfg, resp.Header)
	}
	if len(body) >= b.Len() {
		t.Fatal("card copy isn't smaller")
	}
	// Other widths, and photos too small to shrink, are the original.
	for _, path := range []string{"/images/big.jpg?w=401", "/images/big.jpg?w=abc", "/images/big.jpg"} {
		if _, body := get(path); !bytes.Equal(body, b.Bytes()) {
			t.Fatalf("%s isn't the original", path)
		}
	}
	if _, body := get("/images/toast.jpg?w=400"); !bytes.Equal(body, jpeg) {
		t.Fatal("tiny photo changed")
	}
	if resp, _ := get("/images/missing.jpg?w=400"); resp.StatusCode != 404 {
		t.Fatalf("missing: %d", resp.StatusCode)
	}
	// Copies live in the data folder's thumbs folder, not among the photos.
	if entries, _ := os.ReadDir(filepath.Join(h.dir, "images")); len(entries) != 2 {
		t.Fatalf("images folder: %v", entries)
	}
}

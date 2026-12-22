package server

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestStaticEncoding(t *testing.T) {
	s, err := New(Options{Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	get := func(path, encoding, tag string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Accept-Encoding", encoding)
		if tag != "" {
			r.Header.Set("If-None-Match", tag)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for _, name := range []string{"app.js?v=test", "styles.css?v=test", "util.js", "lucky.js", "theme.js?v=test"} {
		path := "/static/" + name
		raw := get(path, "br, gzip;q=0", "")
		zip := get(path, "br, GZIP;q=0.9", "")
		etag := zip.Header().Get("ETag")
		if raw.Header().Get("Content-Encoding") != "" || zip.Header().Get("Content-Encoding") != "gzip" || etag == "" || etag == raw.Header().Get("ETag") || zip.Header().Get("Vary") != "Accept-Encoding" || raw.Header().Get("Content-Type") != zip.Header().Get("Content-Type") {
			t.Fatal(name, raw.Header(), zip.Header())
		}
		z, err := gzip.NewReader(zip.Body)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(z)
		if err != nil || !bytes.Equal(data, raw.Body.Bytes()) {
			t.Fatal(name, err)
		}
		z.Close()
		again := get(path, "gzip", etag)
		if again.Code != 304 || again.Body.Len() != 0 || get(path, "", etag).Code != 200 {
			t.Fatal(name)
		}
	}
	// A range is of the plain file, even for a browser that accepts gzip.
	for _, rng := range []string{"bytes=0-10", "bytes=0-10, 20-30"} {
		r := httptest.NewRequest("GET", "/static/app.js", nil)
		r.Header.Set("Accept-Encoding", "gzip")
		r.Header.Set("Range", rng)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 206 || w.Header().Get("Content-Encoding") != "" {
			t.Fatalf("%s: %d %v", rng, w.Code, w.Header())
		}
	}
	// A failed precondition has no body, so it mustn't promise one.
	r := httptest.NewRequest("GET", "/static/app.js", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	r.Header.Set("If-Match", `"old"`)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 412 || w.Header().Get("Content-Length") != "" && w.Header().Get("Content-Length") != strconv.Itoa(w.Body.Len()) {
		t.Fatalf("If-Match: %d %v (%d bytes)", w.Code, w.Header(), w.Body.Len())
	}
}

func TestCookbookAppearance(t *testing.T) {
	h := newHarness(t)
	if body := h.status(h.client, "GET", "/setup", "", 200); !strings.Contains(body, `value="Grubmoire"`) {
		t.Fatal("missing default cookbook name")
	}
	h.setup("name=Family+Recipes&access=open")
	body := h.status(h.client, "GET", "/?recipe=toast", "", 200)
	for _, fragment := range []string{`data-default-theme="grove"`, `<span>Family Recipes</span>`, `data-mode="light"`, `data-mode="dark"`, `data-mode="hollow"`} {
		if !strings.Contains(body, fragment) {
			t.Errorf("missing %s", fragment)
		}
	}
	art := h.status(h.client, "GET", "/static/hollow.webp", "", 200)
	if !strings.HasPrefix(art, "RIFF") || !strings.Contains(art, "WEBP") {
		t.Error("Hollow artwork is missing from the embedded app")
	}
}

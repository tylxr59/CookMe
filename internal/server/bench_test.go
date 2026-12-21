package server

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/tylxr59/cookme/internal/recipes"
	"github.com/tylxr59/cookme/internal/store"
)

// benchServer builds a set-up, open cookbook with n recipes copied from the
// real sample data (COOKME_BENCH_SRC, default ../../data/recipes).
func benchServer(b *testing.B, n int) http.Handler {
	b.Helper()
	src := os.Getenv("COOKME_BENCH_SRC")
	if src == "" {
		src = "../../data/recipes"
	}
	files, _ := filepath.Glob(filepath.Join(src, "*.md"))
	if len(files) == 0 {
		b.Skip("no sample recipes")
	}
	dir := b.TempDir()
	os.MkdirAll(filepath.Join(dir, "recipes"), 0o755)
	for i := 0; i < n; i++ {
		data, _ := os.ReadFile(files[i%len(files)])
		data = bytes.Replace(data, []byte("title: \""), []byte(fmt.Sprintf("title: \"%05d ", i)), 1)
		os.WriteFile(filepath.Join(dir, "recipes", fmt.Sprintf("r%05d.md", i)), data, 0o644)
	}
	st, err := store.Open(filepath.Join(dir, "cookme.db"))
	if err != nil {
		b.Fatal(err)
	}
	st.SetSetting(b.Context(), store.SettingSetupComplete, "1")
	rs, _ := recipes.Open(dir)
	app, err := New(Options{Store: st, Recipes: rs, DataDir: dir, Version: "bench"})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { st.Close() })
	return app.Handler()
}

func benchGet(b *testing.B, h http.Handler, path string, gz bool) {
	req := httptest.NewRequest("GET", path, nil)
	if gz {
		req.Header.Set("Accept-Encoding", "gzip")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 200 {
		b.Fatalf("%s: %d", path, w.Code)
	}
	size := w.Body.Len()
	var zb bytes.Buffer
	zw := gzip.NewWriter(&zb)
	zw.Write(w.Body.Bytes())
	zw.Close()
	b.ReportAllocs()
	for b.Loop() {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
	}
	b.ReportMetric(float64(size), "resp-bytes")
	b.ReportMetric(float64(zb.Len()), "gzip-bytes")
}

var benchSizes = []int{32, 500, 2000}

func BenchmarkAppPage(b *testing.B) {
	for _, n := range benchSizes {
		b.Run(fmt.Sprint(n), func(b *testing.B) { benchGet(b, benchServer(b, n), "/", false) })
	}
}

func BenchmarkAPIList(b *testing.B) {
	for _, n := range benchSizes {
		b.Run(fmt.Sprint(n), func(b *testing.B) { benchGet(b, benchServer(b, n), "/api/recipes", false) })
	}
}

func BenchmarkAPIGet(b *testing.B) {
	for _, n := range benchSizes {
		b.Run(fmt.Sprint(n), func(b *testing.B) { benchGet(b, benchServer(b, n), "/api/recipes/r00001", false) })
	}
}

func BenchmarkAppPageGzip(b *testing.B) {
	for _, n := range benchSizes {
		b.Run(fmt.Sprint(n), func(b *testing.B) { benchGet(b, benchServer(b, n), "/", true) })
	}
}

func BenchmarkIdentify(b *testing.B) {
	dir := b.TempDir()
	st, _ := store.Open(filepath.Join(dir, "cookme.db"))
	defer st.Close()
	st.SetSetting(b.Context(), store.SettingSetupComplete, "1")
	rs, _ := recipes.Open(dir)
	app, _ := New(Options{Store: st, Recipes: rs, DataDir: dir, Version: "bench"})
	b.Run("Open", func(b *testing.B) {
		r := httptest.NewRequest("GET", "/", nil)
		b.ReportAllocs()
		for b.Loop() {
			app.identify(r)
		}
	})
	u, _ := st.CreateUser(b.Context(), "alice", "correcthorse", true)
	token, _, _ := st.CreateSession(b.Context(), u.ID)
	b.Run("SignedIn", func(b *testing.B) {
		r := httptest.NewRequest("GET", "/", nil)
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		info, _ := app.identify(r)
		if info.user == nil {
			b.Fatal("not signed in")
		}
		b.ReportAllocs()
		for b.Loop() {
			app.identify(r)
		}
	})
}

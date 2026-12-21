package recipes

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func benchStore(b *testing.B, n int) *Store {
	files, _ := filepath.Glob("../../data/recipes/*.md")
	if len(files) == 0 {
		b.Skip("no sample recipes")
	}
	dir := b.TempDir()
	s, _ := Open(dir)
	for i := 0; i < n; i++ {
		data, _ := os.ReadFile(files[i%len(files)])
		data = bytes.Replace(data, []byte("title: \""), []byte(fmt.Sprintf("title: \"%05d ", i)), 1)
		os.WriteFile(filepath.Join(s.Dir, fmt.Sprintf("r%05d.md", i)), data, 0o644)
	}
	return s
}

func BenchmarkListWarm(b *testing.B) {
	for _, n := range []int{32, 500, 2000, 10000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			s := benchStore(b, n)
			s.List()
			b.ReportAllocs()
			for b.Loop() {
				s.List()
			}
		})
	}
}

func BenchmarkListCold(b *testing.B) {
	for _, n := range []int{32, 500, 2000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			s := benchStore(b, n)
			b.ReportAllocs()
			for b.Loop() {
				s.cache = map[string]cached{}
				s.List()
			}
		})
	}
}

func BenchmarkGetWarm(b *testing.B) {
	s := benchStore(b, 500)
	s.Get("r00001")
	b.ReportAllocs()
	for b.Loop() {
		s.Get("r00001")
	}
}

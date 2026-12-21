package recipes

import (
	"regexp"
	"strings"
	"testing"
)

// The marker scanners strip exactly what these regexps did.
var (
	numberedLine = regexp.MustCompile(`^\d+[.)]\s+`)
	bulletLine   = regexp.MustCompile(`^[-*+]\s+`)
)

func checkMarkers(t *testing.T, s string) {
	if got, want := s[numberedMarker(s):], numberedLine.ReplaceAllString(s, ""); got != want {
		t.Fatalf("numbered %q: got %q, want %q", s, got, want)
	}
	if got, want := s[bulletMarker(s):], bulletLine.ReplaceAllString(s, ""); got != want {
		t.Fatalf("bullet %q: got %q, want %q", s, got, want)
	}
	if (numberedMarker(s) > 0) != numberedLine.MatchString(s) || (bulletMarker(s) > 0) != bulletLine.MatchString(s) {
		t.Fatalf("match %q", s)
	}
}

func TestMarkers(t *testing.T) {
	for _, s := range []string{"", "1", "1.", "1. ", "1. x", "12) x", "1.x", "-", "- ", "- x", "-x", "* x", "+\tx", "1.\v x",
		"1. - x", "- 1. x", "١. x", "x. y", "1.\u00a0x", "10.  \t x", "-\r\nx", "--- x", ".1 x"} {
		checkMarkers(t, s)
	}
}

func FuzzMarkers(f *testing.F) {
	for _, s := range []string{"1. x", "- y", "12)\tz", "*", "1.\v"} {
		f.Add(s)
	}
	f.Fuzz(checkMarkers)
}

var slugPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,150}$`)

func checkSlug(t *testing.T, s string) {
	want := slugPattern.MatchString(s) && !strings.HasSuffix(s, ".md") && !strings.Contains(s, "..")
	if ValidSlug(s) != want {
		t.Fatalf("ValidSlug(%q) = %v, want %v", s, !want, want)
	}
}

func TestValidSlugMatchesPattern(t *testing.T) {
	for _, s := range []string{"", "a", "-a", ".a", "a-b_c.d", "a..b", "a.md", "a/b", "é", "a\n", strings.Repeat("a", 151), strings.Repeat("a", 152), "A9"} {
		checkSlug(t, s)
	}
}

func FuzzValidSlug(f *testing.F) {
	for _, s := range []string{"toast", "a..b", "x.md", strings.Repeat("b", 151)} {
		f.Add(s)
	}
	f.Fuzz(checkSlug)
}

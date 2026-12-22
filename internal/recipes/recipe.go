// Package recipes reads and writes recipes stored as Markdown files with
// YAML frontmatter, one file per recipe:
//
//	---
//	title: "Marry Me Chicken"
//	source_url: "https://example.com/marry-me-chicken"
//	image: "images/marry-me-chicken.jpg"
//	tags: ["dinner", "chicken"]
//	servings: 6
//	working_time: 15
//	waiting_time: 20
//	rating: 4
//	---
//
//	# Marry Me Chicken
//
//	A short description.
//
//	## Ingredients
//
//	- 1.5 pound chicken breasts
//
//	### Sauce
//
//	- 0.5 cup chicken broth
//
//	## Directions
//
//	1. Preheat the oven.
//
//	## Notes
//
//	Anything else.
//
// Unknown frontmatter keys and other "##" sections are kept when a recipe is
// saved, so hand-written files survive being edited in the browser.
package recipes

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Group is a run of ingredients or steps, optionally under a "###" heading.
type Group struct {
	Heading string   `json:"heading,omitempty"`
	Items   []string `json:"items"`
}

// Section is a "##" section Grubmoire doesn't otherwise understand, kept as
// written.
type Section struct {
	Heading string `json:"heading"`
	Body    string `json:"body"`
}

// Recipe is one Markdown file. Times are in minutes. In the file, PrepTime is
// working_time and CookTime is waiting_time.
type Recipe struct {
	Slug        string    `json:"slug"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	SourceURL   string    `json:"source_url"`
	Image       string    `json:"image"`
	Tags        []string  `json:"tags"`
	Servings    string    `json:"servings"`
	PrepTime    int       `json:"prep_time"`
	CookTime    int       `json:"cook_time"`
	Rating      int       `json:"rating"`
	Ingredients []Group   `json:"ingredients"`
	Directions  []Group   `json:"directions"`
	Notes       string    `json:"notes"`
	Sections    []Section `json:"sections"`
	// Version identifies the file's content, so a save can detect that
	// someone else changed the recipe first.
	Version string `json:"version"`

	extra []*yaml.Node // unknown frontmatter, as key/value node pairs
}

// MaxRating is one above five stars: a 6 is a "rare special" favorite that
// glows gold in the lucky spinner.
const MaxRating = 6

// numberedMarker returns the length of a leading "1. " or "1) " marker, as
// the regexp ^\d+[.)]\s+ would match it, or 0.
func numberedMarker(s string) int {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == 0 || i == len(s) || (s[i] != '.' && s[i] != ')') {
		return 0
	}
	return spaceAfter(s, i+1)
}

// bulletMarker returns the length of a leading "- ", "* " or "+ " marker, as
// the regexp ^[-*+]\s+ would match it, or 0.
func bulletMarker(s string) int {
	if s == "" || (s[0] != '-' && s[0] != '*' && s[0] != '+') {
		return 0
	}
	return spaceAfter(s, 1)
}

// spaceAfter returns the end of the run of whitespace (RE2's \s: tab,
// newline, form feed, carriage return, space) starting at i, or 0 if there's
// none.
func spaceAfter(s string, i int) int {
	j := i
	for j < len(s) && (s[j] == ' ' || s[j] == '\t' || s[j] == '\n' || s[j] == '\f' || s[j] == '\r') {
		j++
	}
	if j == i {
		return 0
	}
	return j
}

// Parse reads a recipe file. It never fails on the body; malformed
// frontmatter is an error.
func Parse(slug string, data []byte) (Recipe, error) {
	r := Recipe{Slug: slug, Version: versionOf(data)}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.TrimPrefix(text, "\ufeff")
	body := text
	if strings.HasPrefix(text, "---\n") {
		closing := strings.Index(text[3:], "\n---")
		if closing < 0 {
			return r, fmt.Errorf("frontmatter has no closing ---")
		}
		closing += 3 // index of the newline before the closing ---
		front := ""
		if closing > 4 {
			front = text[4:closing]
		}
		body = text[closing+4:]
		if err := r.parseFrontmatter(front); err != nil {
			return r, err
		}
	}
	r.parseBody(body)
	if r.Title == "" {
		r.Title = slug
	}
	r.fillEmpty()
	return r, nil
}

// fillEmpty makes missing lists empty, so they're [] rather than null in
// JSON.
func (r *Recipe) fillEmpty() {
	if r.Tags == nil {
		r.Tags = []string{}
	}
	if r.Ingredients == nil {
		r.Ingredients = []Group{}
	}
	if r.Directions == nil {
		r.Directions = []Group{}
	}
	if r.Sections == nil {
		r.Sections = []Section{}
	}
}

func versionOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}

func (r *Recipe) parseFrontmatter(front string) error {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(front), &doc); err != nil {
		return fmt.Errorf("frontmatter: %w", err)
	}
	if len(doc.Content) == 0 {
		return nil
	}
	m := doc.Content[0]
	if m.Kind != yaml.MappingNode {
		return fmt.Errorf("frontmatter is not a set of key: value lines")
	}
	var keywords []string
	for i := 0; i+1 < len(m.Content); i += 2 {
		key, value := m.Content[i], m.Content[i+1]
		switch key.Value {
		case "title":
			r.Title = scalar(value)
		case "source_url", "source":
			r.SourceURL = scalar(value)
		case "image":
			r.Image = scalar(value)
		case "tags":
			r.Tags = stringList(value)
		case "keywords":
			keywords = stringList(value)
		case "servings", "yield":
			r.Servings = scalar(value)
		case "working_time", "prep_time":
			r.PrepTime = minutes(value)
		case "waiting_time", "cook_time":
			r.CookTime = minutes(value)
		case "rating":
			r.Rating = clampRating(number(value))
		default:
			r.extra = append(r.extra, key, value)
		}
	}
	if len(r.Tags) == 0 {
		r.Tags = keywords
	}
	r.Tags = cleanTags(r.Tags)
	return nil
}

func scalar(n *yaml.Node) string {
	if n.Kind != yaml.ScalarNode || n.Tag == "!!null" {
		return ""
	}
	return strings.TrimSpace(n.Value)
}

func stringList(n *yaml.Node) []string {
	switch n.Kind {
	case yaml.SequenceNode:
		out := make([]string, 0, len(n.Content))
		for _, c := range n.Content {
			if s := scalar(c); s != "" {
				out = append(out, s)
			}
		}
		return out
	case yaml.ScalarNode:
		var out []string
		for _, part := range strings.Split(scalar(n), ",") {
			if s := strings.TrimSpace(part); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func number(n *yaml.Node) float64 {
	f, err := strconv.ParseFloat(scalar(n), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return f
}

func minutes(n *yaml.Node) int {
	f := number(n)
	if f < 0 {
		return 0
	}
	return int(math.Round(f))
}

func clampRating(f float64) int {
	return int(math.Max(0, math.Min(MaxRating, math.Round(f))))
}

func cleanTags(tags []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, t := range tags {
		t = strings.Join(strings.Fields(t), " ")
		key := strings.ToLower(t)
		if t == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, t)
	}
	return out
}

// sectionKind maps a "##" heading to where its content goes.
func sectionKind(heading string) string {
	switch strings.ToLower(strings.TrimSpace(heading)) {
	case "ingredients", "ingredient list":
		return "ingredients"
	case "directions", "instructions", "method", "steps", "preparation":
		return "directions"
	case "notes", "note", "tips":
		return "notes"
	}
	return ""
}

func (r *Recipe) parseBody(body string) {
	kind := "description"
	var description, notes, extra []string
	var extraHeading string
	sawTitle := false
	prevBlank := true

	flushExtra := func() {
		if kind == "extra" {
			r.Sections = append(r.Sections, Section{Heading: extraHeading, Body: strings.TrimSpace(strings.Join(extra, "\n"))})
		}
		extra = nil
	}

	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "## "):
			flushExtra()
			heading := strings.TrimSpace(trimmed[3:])
			if k := sectionKind(heading); k != "" {
				kind = k
			} else {
				kind, extraHeading = "extra", heading
			}
			prevBlank = true
			continue
		case kind == "description" && !sawTitle && strings.HasPrefix(trimmed, "# "):
			sawTitle = true
			if r.Title == "" {
				r.Title = strings.TrimSpace(trimmed[2:])
			}
			continue
		}

		switch kind {
		case "description":
			description = append(description, trimmed)
		case "notes":
			notes = append(notes, strings.TrimRight(line, " \t"))
		case "extra":
			extra = append(extra, strings.TrimRight(line, " \t"))
		case "ingredients":
			r.Ingredients = addLine(r.Ingredients, line, false, prevBlank)
		case "directions":
			r.Directions = addLine(r.Directions, line, true, prevBlank)
		}
		prevBlank = trimmed == ""
	}
	flushExtra()
	r.Description = paragraphs(description)
	r.Notes = strings.TrimSpace(strings.Join(notes, "\n"))
}

// addLine adds one Markdown line to a list of groups. In directions, an
// indented line continues the step above it, so multi-line steps written
// by Markdown() read back the same.
func addLine(groups []Group, line string, steps, prevBlank bool) []Group {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return groups
	}
	if strings.HasPrefix(trimmed, "#") {
		heading := strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
		return append(groups, Group{Heading: heading, Items: []string{}})
	}
	if len(groups) == 0 {
		groups = append(groups, Group{Items: []string{}})
	}
	g := &groups[len(groups)-1]
	indented := line != strings.TrimLeft(line, " \t")
	marked := numberedMarker(trimmed) > 0 || bulletMarker(trimmed) > 0
	if steps && indented && !marked && !prevBlank && len(g.Items) > 0 {
		g.Items[len(g.Items)-1] += "\n" + trimmed
		return groups
	}
	item := trimmed[numberedMarker(trimmed):]
	item = item[bulletMarker(item):]
	item = strings.TrimPrefix(strings.TrimPrefix(item, "[ ] "), "[x] ")
	if item = strings.TrimSpace(item); item != "" {
		g.Items = append(g.Items, item)
	}
	return groups
}

// paragraphs joins soft-wrapped lines and keeps blank-line paragraph breaks.
func paragraphs(lines []string) string {
	var out []string
	var current []string
	flush := func() {
		if len(current) > 0 {
			out = append(out, strings.Join(current, " "))
			current = nil
		}
	}
	for _, l := range lines {
		if l == "" {
			flush()
			continue
		}
		current = append(current, l)
	}
	flush()
	return strings.Join(out, "\n\n")
}

// Markdown renders the recipe as a file.
func (r *Recipe) Markdown() []byte {
	var b bytes.Buffer
	b.WriteString("---\n")
	fmt.Fprintf(&b, "title: %s\n", quote(r.Title))
	if r.SourceURL != "" {
		fmt.Fprintf(&b, "source_url: %s\n", quote(r.SourceURL))
	}
	if r.Image != "" {
		fmt.Fprintf(&b, "image: %s\n", quote(r.Image))
	}
	tags := make([]string, len(r.Tags))
	for i, t := range r.Tags {
		tags[i] = quote(t)
	}
	fmt.Fprintf(&b, "tags: [%s]\n", strings.Join(tags, ", "))
	if r.Servings != "" {
		if _, err := strconv.ParseFloat(r.Servings, 64); err == nil {
			fmt.Fprintf(&b, "servings: %s\n", r.Servings)
		} else {
			fmt.Fprintf(&b, "servings: %s\n", quote(r.Servings))
		}
	}
	fmt.Fprintf(&b, "working_time: %d\n", r.PrepTime)
	fmt.Fprintf(&b, "waiting_time: %d\n", r.CookTime)
	if r.Rating > 0 {
		fmt.Fprintf(&b, "rating: %d\n", r.Rating)
	} else {
		b.WriteString("rating: null\n")
	}
	if len(r.extra) > 0 {
		extra := &yaml.Node{Kind: yaml.MappingNode, Content: r.extra}
		if out, err := yaml.Marshal(extra); err == nil {
			b.Write(out)
		}
	}
	b.WriteString("---\n\n")

	fmt.Fprintf(&b, "# %s\n", oneLine(r.Title))
	if r.Description != "" {
		fmt.Fprintf(&b, "\n%s\n", r.Description)
	}
	if hasItems(r.Ingredients) {
		b.WriteString("\n## Ingredients\n")
		writeGroups(&b, r.Ingredients, false)
	}
	if hasItems(r.Directions) {
		b.WriteString("\n## Directions\n")
		writeGroups(&b, r.Directions, true)
	}
	if r.Notes != "" {
		fmt.Fprintf(&b, "\n## Notes\n\n%s\n", r.Notes)
	}
	for _, s := range r.Sections {
		fmt.Fprintf(&b, "\n## %s\n", oneLine(s.Heading))
		if s.Body != "" {
			fmt.Fprintf(&b, "\n%s\n", s.Body)
		}
	}
	return b.Bytes()
}

func hasItems(groups []Group) bool {
	for _, g := range groups {
		if len(g.Items) > 0 || g.Heading != "" {
			return true
		}
	}
	return false
}

func writeGroups(b *bytes.Buffer, groups []Group, numbered bool) {
	for _, g := range groups {
		if g.Heading != "" {
			fmt.Fprintf(b, "\n### %s\n", oneLine(g.Heading))
		}
		if len(g.Items) == 0 {
			continue
		}
		b.WriteString("\n")
		for i, item := range g.Items {
			lines := strings.Split(item, "\n")
			if numbered {
				prefix := strconv.Itoa(i+1) + ". "
				fmt.Fprintf(b, "%s%s\n", prefix, lines[0])
				for _, l := range lines[1:] {
					fmt.Fprintf(b, "%s%s\n", strings.Repeat(" ", len(prefix)), l)
				}
			} else {
				fmt.Fprintf(b, "- %s\n", strings.Join(lines, " "))
			}
		}
	}
}

// quote writes a YAML double-quoted string. JSON strings are valid YAML.
func quote(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.Encode(s)
	return strings.TrimSuffix(b.String(), "\n")
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// Slugify turns a title into a file name stem, like "tyler-s-focaccia".
func Slugify(title string) string {
	var b strings.Builder
	dash := false
	for _, c := range strings.ToLower(title) {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			b.WriteRune(c)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	slug := strings.Trim(b.String(), "-")
	if len(slug) > 80 {
		slug = strings.Trim(slug[:80], "-")
	}
	if slug == "" {
		slug = "recipe"
	}
	return slug
}

// AllTags returns every tag in use, sorted.
func AllTags(list []Recipe) []string {
	seen := map[string]string{}
	for _, r := range list {
		for _, t := range r.Tags {
			if _, ok := seen[strings.ToLower(t)]; !ok {
				seen[strings.ToLower(t)] = t
			}
		}
	}
	out := make([]string, 0, len(seen))
	for _, t := range seen {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

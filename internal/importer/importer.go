// Package importer turns a recipe web page into a Grubmoire recipe. It reads the
// schema.org Recipe data (JSON-LD) that most recipe sites embed for search
// engines, so it needs no per-site rules.
package importer

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	nethtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/tylxr59/cookme/internal/netmsg"
	"github.com/tylxr59/cookme/internal/recipes"
)

// Error is a failure worth showing to people as is.
type Error struct{ Message string }

func (e *Error) Error() string { return e.Message }

const maxPage = 8 << 20

// userAgents are tried in order when a site refuses a request. Sites
// disagree: some bot filters only let browsers through, others block
// anything that claims to be a browser but doesn't act like one.
var userAgents = []string{
	"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36",
	"Mozilla/5.0 (compatible; Grubmoire/1.0; +https://github.com/tylxr59/Grubmoire)",
}

// Draft is an imported recipe that hasn't been saved yet. ImageURL is the
// photo to download when it is.
type Draft struct {
	Recipe   recipes.Recipe `json:"recipe"`
	ImageURL string         `json:"image_url"`
}

// Client fetches pages and photos. The zero value is ready to use.
type Client struct {
	HTTP *http.Client
}

func (c *Client) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return defaultClient
}

// defaultClient speaks HTTP/1.1: some large recipe sites' bot filters refuse
// Go's HTTP/2 client but accept the same request over HTTP/1.1.
var defaultClient = &http.Client{
	Timeout: 25 * time.Second,
	Transport: &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		TLSNextProto:        map[string]func(string, *tls.Conn) http.RoundTripper{},
		TLSHandshakeTimeout: 10 * time.Second,
		IdleConnTimeout:     30 * time.Second,
	},
}

// Import fetches a page and reads the recipe on it.
func (c *Client) Import(ctx context.Context, rawURL string) (Draft, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return Draft{}, &Error{"Enter the recipe's web address, starting with https://."}
	}
	page, final, err := c.get(ctx, u.String(), maxPage, "text/html,application/xhtml+xml;q=0.9,*/*;q=0.8")
	if err != nil {
		return Draft{}, err
	}
	return Parse(final, page)
}

// Image downloads a recipe photo and checks it's an image.
func (c *Client) Image(ctx context.Context, rawURL string) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, &Error{"That photo address isn't valid."}
	}
	data, _, err := c.get(ctx, u.String(), recipes.MaxImageSize, "image/avif,image/webp,image/*;q=0.9,*/*;q=0.5")
	if err != nil {
		return nil, err
	}
	if _, err := recipes.ImageExtension(data); err != nil {
		return nil, err
	}
	return data, nil
}

func (c *Client) get(ctx context.Context, target string, limit int64, accept string) ([]byte, string, error) {
	var err error
	for _, agent := range userAgents {
		var data []byte
		var final string
		var status int
		data, final, status, err = c.fetch(ctx, target, limit, accept, agent)
		if err == nil || (status != http.StatusForbidden && status != http.StatusTooManyRequests && status != http.StatusServiceUnavailable) {
			return data, final, err
		}
	}
	return nil, "", err
}

func (c *Client) fetch(ctx context.Context, target string, limit int64, accept, agent string) ([]byte, string, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, "", 0, &Error{"That address isn't valid."}
	}
	req.Header.Set("User-Agent", agent)
	req.Header.Set("Accept", accept)
	req.Header.Set("Accept-Language", "en-US,en;q=0.8")
	resp, err := c.client().Do(req)
	if err != nil {
		return nil, "", 0, &Error{netmsg.Describe(err, req.URL.Host, "Check the address, and that Grubmoire's server can reach the internet.")}
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable:
		return nil, "", resp.StatusCode, &Error{req.URL.Host + " refused to share the page with Grubmoire. Some sites block apps; add this one by hand instead."}
	case resp.StatusCode >= 400:
		return nil, "", resp.StatusCode, &Error{fmt.Sprintf("%s answered with an error (%d). Check the address.", req.URL.Host, resp.StatusCode)}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, "", resp.StatusCode, &Error{"The download from " + req.URL.Host + " was interrupted. Try again."}
	}
	if int64(len(data)) > limit {
		return nil, "", resp.StatusCode, &Error{"That download is too large."}
	}
	return data, resp.Request.URL.String(), resp.StatusCode, nil
}

// Parse reads the recipe from a page's HTML. pageURL resolves relative
// photo links and becomes the recipe's source link.
func Parse(pageURL string, page []byte) (Draft, error) {
	doc, err := nethtml.Parse(bytes.NewReader(page))
	if err != nil {
		return Draft{}, &Error{"That page couldn't be read."}
	}
	var blocks []string
	var walk func(*nethtml.Node)
	walk = func(n *nethtml.Node) {
		if n.Type == nethtml.ElementNode && n.DataAtom == atom.Script && strings.Contains(strings.ToLower(attr(n, "type")), "ld+json") {
			var b strings.Builder
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				b.WriteString(c.Data)
			}
			blocks = append(blocks, b.String())
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)

	for _, block := range blocks {
		var data any
		if json.Unmarshal([]byte(strings.TrimSpace(block)), &data) != nil {
			continue
		}
		if node := findRecipe(data, 0); node != nil {
			return fromSchema(pageURL, node), nil
		}
	}
	return Draft{}, &Error{"Couldn't find a recipe on that page. Grubmoire reads the recipe details most sites publish for search engines, and this page doesn't have them."}
}

func attr(n *nethtml.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// findRecipe looks through JSON-LD for an object whose @type is Recipe,
// including inside @graph lists and nested objects.
func findRecipe(v any, depth int) map[string]any {
	if depth > 8 {
		return nil
	}
	switch t := v.(type) {
	case []any:
		for _, item := range t {
			if r := findRecipe(item, depth+1); r != nil {
				return r
			}
		}
	case map[string]any:
		if isType(t["@type"], "Recipe") {
			return t
		}
		for _, key := range []string{"@graph", "mainEntity", "mainEntityOfPage", "itemListElement", "item"} {
			if r := findRecipe(t[key], depth+1); r != nil {
				return r
			}
		}
	}
	return nil
}

func isType(v any, want string) bool {
	switch t := v.(type) {
	case string:
		return strings.EqualFold(t, want) || strings.EqualFold(t, "http://schema.org/"+want) || strings.EqualFold(t, "https://schema.org/"+want)
	case []any:
		for _, item := range t {
			if isType(item, want) {
				return true
			}
		}
	}
	return false
}

func fromSchema(pageURL string, n map[string]any) Draft {
	r := recipes.Recipe{
		Title:       clean(str(n["name"])),
		Description: clean(str(n["description"])),
		SourceURL:   pageURL,
		Servings:    servings(n["recipeYield"]),
	}
	if r.Title == "" {
		r.Title = clean(str(n["headline"]))
	}
	var ingredients []string
	for _, item := range list(n["recipeIngredient"]) {
		if s := clean(str(item)); s != "" {
			ingredients = append(ingredients, s)
		}
	}
	if len(ingredients) == 0 {
		for _, item := range list(n["ingredients"]) {
			if s := clean(str(item)); s != "" {
				ingredients = append(ingredients, s)
			}
		}
	}
	if len(ingredients) > 0 {
		r.Ingredients = []recipes.Group{{Items: ingredients}}
	}
	r.Directions = instructions(n["recipeInstructions"])

	prep, cook, total := duration(n["prepTime"]), duration(n["cookTime"]), duration(n["totalTime"])
	if cook == 0 && total > prep {
		cook = total - prep
	}
	r.PrepTime, r.CookTime = prep, cook

	var tags []string
	for _, key := range []string{"recipeCuisine", "recipeCategory", "keywords"} {
		for _, item := range list(n[key]) {
			for _, t := range strings.Split(str(item), ",") {
				if t = strings.ToLower(clean(t)); t != "" && len(t) <= 40 {
					tags = append(tags, t)
				}
			}
		}
	}
	if len(tags) > 12 {
		tags = tags[:12]
	}
	r.Tags = tags

	image := ""
	if u, err := url.Parse(pageURL); err == nil {
		if ref, err := url.Parse(imageURL(n["image"])); err == nil && imageURL(n["image"]) != "" {
			image = u.ResolveReference(ref).String()
		}
	}
	return Draft{Recipe: r, ImageURL: image}
}

func instructions(v any) []recipes.Group {
	var groups []recipes.Group
	current := func() *recipes.Group {
		if len(groups) == 0 {
			groups = append(groups, recipes.Group{})
		}
		return &groups[len(groups)-1]
	}
	var add func(v any, depth int)
	add = func(v any, depth int) {
		if depth > 4 {
			return
		}
		switch t := v.(type) {
		case string:
			// A single block of text: one step per line.
			for _, line := range strings.Split(stripTags(t, "\n"), "\n") {
				if s := clean(line); s != "" {
					g := current()
					g.Items = append(g.Items, s)
				}
			}
		case []any:
			for _, item := range t {
				add(item, depth+1)
			}
		case map[string]any:
			if isType(t["@type"], "HowToSection") {
				groups = append(groups, recipes.Group{Heading: clean(str(t["name"]))})
				add(t["itemListElement"], depth+1)
				return
			}
			if items, ok := t["itemListElement"]; ok {
				add(items, depth+1)
				return
			}
			text := clean(str(t["text"]))
			if text == "" {
				text = clean(str(t["name"]))
			}
			if text != "" {
				g := current()
				g.Items = append(g.Items, text)
			}
		}
	}
	add(v, 0)
	out := groups[:0]
	for _, g := range groups {
		if len(g.Items) > 0 {
			out = append(out, g)
		}
	}
	return out
}

func str(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case map[string]any:
		if s, ok := t["name"].(string); ok {
			return s
		}
		if s, ok := t["@value"].(string); ok {
			return s
		}
	case []any:
		if len(t) > 0 {
			return str(t[0])
		}
	}
	return ""
}

func list(v any) []any {
	switch t := v.(type) {
	case nil:
		return nil
	case []any:
		return t
	}
	return []any{v}
}

var (
	tagPattern   = regexp.MustCompile(`<[^>]*>`)
	breakPattern = regexp.MustCompile(`(?i)<br\s*/?>|</p>|</li>`)
	yieldNumber  = regexp.MustCompile(`\d+(?:\.\d+)?(?:\s*[-–]\s*\d+(?:\.\d+)?)?`)
	isoDuration  = regexp.MustCompile(`(?i)^P(?:(\d+(?:\.\d+)?)D)?(?:T(?:(\d+(?:\.\d+)?)H)?(?:(\d+(?:\.\d+)?)M)?(?:(\d+(?:\.\d+)?)S)?)?$`)
)

func stripTags(s, br string) string {
	s = breakPattern.ReplaceAllString(s, br)
	return tagPattern.ReplaceAllString(s, " ")
}

// clean turns a schema.org text value (which may hold HTML or entities)
// into one line of plain text.
func clean(s string) string {
	s = html.UnescapeString(stripTags(html.UnescapeString(s), " "))
	s = strings.ReplaceAll(s, "\u00a0", " ")
	return strings.Join(strings.Fields(s), " ")
}

func servings(v any) string {
	var fallback string
	for _, item := range list(v) {
		s := clean(str(item))
		if m := yieldNumber.FindString(s); m != "" {
			return strings.ReplaceAll(strings.ReplaceAll(m, " ", ""), "–", "-")
		}
		if fallback == "" {
			fallback = s
		}
	}
	if len([]rune(fallback)) > 40 {
		return ""
	}
	return fallback
}

// duration converts an ISO 8601 duration like PT1H30M to minutes.
func duration(v any) int {
	m := isoDuration.FindStringSubmatch(strings.TrimSpace(str(v)))
	if m == nil {
		return 0
	}
	f := func(s string) float64 {
		n, _ := strconv.ParseFloat(s, 64)
		return n
	}
	minutes := f(m[1])*24*60 + f(m[2])*60 + f(m[3]) + f(m[4])/60
	if minutes < 0 || minutes > 100000 {
		return 0
	}
	return int(minutes + 0.5)
}

func imageURL(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case []any:
		for _, item := range t {
			if u := imageURL(item); u != "" {
				return u
			}
		}
	case map[string]any:
		if u := imageURL(t["url"]); u != "" {
			return u
		}
		return imageURL(t["contentUrl"])
	}
	return ""
}

package importer

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/tylxr59/cookme/internal/recipes"
)

// A page shaped like many recipe sites: the recipe sits in an @graph next to
// other schema.org objects, with HTML in its text and a sectioned method.
const page = `<!doctype html><html><head>
<script type="application/ld+json">{"@context":"https://schema.org","@type":"WebSite","name":"Example"}</script>
<script type="application/ld+json">
{"@context":"https://schema.org","@graph":[
  {"@type":"Organization","name":"Example Kitchen"},
  {"@type":["Recipe","NewsArticle"],
   "name":"Garlic &amp; Herb Focaccia",
   "description":"<p>Crispy, airy, and <b>very</b> garlicky.</p>",
   "image":[{"@type":"ImageObject","url":"/photos/focaccia.jpg"}],
   "recipeYield":["8","8 slices"],
   "prepTime":"PT20M","totalTime":"PT2H5M",
   "recipeCuisine":"Italian","recipeCategory":["Bread","Side"],"keywords":"focaccia, bread, no-knead",
   "recipeIngredient":["500 g flour","10&nbsp;g salt"," 415 ml water "],
   "recipeInstructions":[
     {"@type":"HowToSection","name":"Dough","itemListElement":[
       {"@type":"HowToStep","text":"Mix everything."},
       {"@type":"HowToStep","text":"Rest <i>30 minutes</i>."}]},
     {"@type":"HowToSection","name":"Bake","itemListElement":[
       {"@type":"HowToStep","name":"Bake until golden."}]}
   ]}
]}
</script></head><body></body></html>`

func TestParse(t *testing.T) {
	draft, err := Parse("https://example.com/recipes/focaccia", []byte(page))
	if err != nil {
		t.Fatal(err)
	}
	r := draft.Recipe
	if r.Title != "Garlic & Herb Focaccia" || r.Description != "Crispy, airy, and very garlicky." {
		t.Errorf("text: %q / %q", r.Title, r.Description)
	}
	if r.Servings != "8" || r.PrepTime != 20 || r.CookTime != 105 {
		t.Errorf("numbers: %q %d %d", r.Servings, r.PrepTime, r.CookTime)
	}
	if r.SourceURL != "https://example.com/recipes/focaccia" || draft.ImageURL != "https://example.com/photos/focaccia.jpg" {
		t.Errorf("links: %q %q", r.SourceURL, draft.ImageURL)
	}
	if want := []string{"italian", "bread", "side", "focaccia", "bread", "no-knead"}; !reflect.DeepEqual(r.Tags, want) {
		t.Errorf("tags: %q", r.Tags)
	}
	if want := []recipes.Group{{Items: []string{"500 g flour", "10 g salt", "415 ml water"}}}; !reflect.DeepEqual(r.Ingredients, want) {
		t.Errorf("ingredients: %#v", r.Ingredients)
	}
	want := []recipes.Group{
		{Heading: "Dough", Items: []string{"Mix everything.", "Rest 30 minutes ."}},
		{Heading: "Bake", Items: []string{"Bake until golden."}},
	}
	if !reflect.DeepEqual(r.Directions, want) {
		t.Errorf("directions: %#v", r.Directions)
	}
}

func TestParseVariants(t *testing.T) {
	// Instructions as one block of text, yield as a number, a bare @type.
	html := `<script type="application/ld+json">[{"@type":"Recipe","name":"Toast",
		"recipeYield":2,"cookTime":"P0DT0H5M","image":"https://cdn.example.com/toast.jpg",
		"recipeInstructions":"Toast the bread.<br>Butter it.\nEat."}]</script>`
	draft, err := Parse("https://example.com/toast", []byte(html))
	if err != nil {
		t.Fatal(err)
	}
	r := draft.Recipe
	if r.Servings != "2" || r.CookTime != 5 || draft.ImageURL != "https://cdn.example.com/toast.jpg" {
		t.Errorf("got %#v %q", r, draft.ImageURL)
	}
	if want := []string{"Toast the bread.", "Butter it.", "Eat."}; len(r.Directions) != 1 || !reflect.DeepEqual(r.Directions[0].Items, want) {
		t.Errorf("directions: %#v", r.Directions)
	}

	var e *Error
	if _, err := Parse("https://example.com", []byte(`<p>No recipe here</p><script type="application/ld+json">{oops</script>`)); !errors.As(err, &e) {
		t.Errorf("page without a recipe: %v", err)
	}
}

func TestDurationsAndYields(t *testing.T) {
	for in, want := range map[any]int{"PT1H30M": 90, "PT45M": 45, "P1D": 1440, "PT90S": 2, "pt10m": 10, "20 minutes": 0, nil: 0} {
		if got := duration(in); got != want {
			t.Errorf("duration(%v) = %d, want %d", in, got, want)
		}
	}
	for in, want := range map[string]string{"4 servings": "4", "Makes 6–8": "6-8", "one loaf": "one loaf"} {
		if got := servings(in); got != want {
			t.Errorf("servings(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestImportFallsBackToAnotherUserAgent(t *testing.T) {
	var agents []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		agents = append(agents, r.UserAgent())
		if strings.Contains(r.UserAgent(), "Chrome") {
			http.Error(w, "no bots", http.StatusForbidden)
			return
		}
		w.Write([]byte(page))
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client()}
	draft, err := c.Import(context.Background(), srv.URL+"/focaccia")
	if err != nil || draft.Recipe.Title == "" {
		t.Fatalf("import: %v", err)
	}
	if len(agents) != 2 {
		t.Fatalf("tried %d user agents", len(agents))
	}
	if _, err := c.Import(context.Background(), "ftp://example.com"); err == nil {
		t.Fatal("accepted a non-web address")
	}
}

func TestImage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/photo.png" {
			w.Write([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"))
			return
		}
		w.Write([]byte("<html>not a photo</html>"))
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client()}
	if _, err := c.Image(context.Background(), srv.URL+"/photo.png"); err != nil {
		t.Fatalf("png: %v", err)
	}
	if _, err := c.Image(context.Background(), srv.URL+"/page"); err == nil {
		t.Fatal("accepted HTML as a photo")
	}
}

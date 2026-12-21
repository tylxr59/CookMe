package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/tylxr59/cookme/internal/importer"
	"github.com/tylxr59/cookme/internal/recipes"
)

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		if err == io.EOF {
			return apiError(400, "bad_request", "The request body is empty.")
		}
		return err
	}
	return nil
}

// listRecipes answers with every recipe. The browser polls it with the ETag
// it has, so an unchanged list is a 304 with no body.
func (s *Server) listRecipes(w http.ResponseWriter, r *http.Request) error {
	l, err := s.Recipes.Listing()
	if err != nil {
		return err
	}
	h := w.Header()
	h.Set("ETag", l.ETag)
	h.Set("Cache-Control", "no-store")
	if etagMatch(r.Header.Get("If-None-Match"), l.ETag) {
		w.WriteHeader(http.StatusNotModified)
		return nil
	}
	etag, _ := json.Marshal(l.ETag)
	h.Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"recipes":`))
	w.Write(l.JSON)
	w.Write([]byte(`,"etag":`))
	w.Write(etag)
	w.Write([]byte("}\n"))
	return nil
}

func etagMatch(header, etag string) bool {
	for _, t := range strings.Split(header, ",") {
		t = strings.TrimSpace(t)
		if t == "*" || strings.TrimPrefix(t, "W/") == etag {
			return true
		}
	}
	return false
}

func (s *Server) getRecipe(w http.ResponseWriter, r *http.Request) error {
	recipe, err := s.Recipes.Get(r.PathValue("slug"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"recipe": recipe})
	return nil
}

// recipeInput is a recipe from the editor. ImageURL, set by an import, is a
// photo to download once the recipe is saved.
type recipeInput struct {
	recipes.Recipe
	ImageURL string `json:"image_url"`
}

func (s *Server) createRecipe(w http.ResponseWriter, r *http.Request) error {
	var in recipeInput
	if err := decode(r, &in); err != nil {
		return err
	}
	in.Image = ""
	saved, err := s.Recipes.Create(in.Recipe)
	if err != nil {
		return err
	}
	resp := map[string]any{"recipe": saved}
	if in.ImageURL != "" {
		if withPhoto, err := s.downloadPhoto(r.Context(), saved.Slug, in.ImageURL); err != nil {
			resp["warning"] = "The recipe is saved, but its photo couldn't be downloaded: " + userMessage(err)
		} else {
			resp["recipe"] = withPhoto
		}
	}
	writeJSON(w, http.StatusCreated, resp)
	return nil
}

func (s *Server) downloadPhoto(ctx context.Context, slug, url string) (recipes.Recipe, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	data, err := s.Importer.Image(ctx, url)
	if err != nil {
		return recipes.Recipe{}, err
	}
	return s.Recipes.SetImage(slug, data)
}

// userMessage returns an error's message if it's meant for people.
func userMessage(err error) string {
	var invalid *recipes.ValidationError
	var importErr *importer.Error
	switch {
	case errors.As(err, &invalid):
		return invalid.Message
	case errors.As(err, &importErr):
		return importErr.Message
	}
	log.Printf("photo download: %v", err)
	return "something went wrong."
}

func (s *Server) updateRecipe(w http.ResponseWriter, r *http.Request) error {
	var in recipeInput
	if err := decode(r, &in); err != nil {
		return err
	}
	saved, err := s.Recipes.Update(r.PathValue("slug"), in.Recipe, in.Version)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"recipe": saved})
	return nil
}

func (s *Server) deleteRecipe(w http.ResponseWriter, r *http.Request) error {
	if err := s.Recipes.Delete(r.PathValue("slug"), r.URL.Query().Get("version")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// putImage replaces a recipe's photo with the request body.
func (s *Server) putImage(w http.ResponseWriter, r *http.Request) error {
	data, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return apiError(400, "bad_request", "Choose a photo to upload.")
	}
	saved, err := s.Recipes.SetImage(r.PathValue("slug"), data)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"recipe": saved})
	return nil
}

func (s *Server) deleteImage(w http.ResponseWriter, r *http.Request) error {
	slug := r.PathValue("slug")
	recipe, err := s.Recipes.Get(slug)
	if err != nil {
		return err
	}
	recipe.Image = ""
	saved, err := s.Recipes.Update(slug, recipe, recipe.Version)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"recipe": saved})
	return nil
}

func (s *Server) importRecipe(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		URL string `json:"url"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	draft, err := s.Importer.Import(r.Context(), in.URL)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, draft)
	return nil
}

func (s *Server) sendToGetme(w http.ResponseWriter, r *http.Request) error {
	info := infoFrom(r.Context())
	if info.getmeURL == "" {
		return apiError(409, "getme_not_connected", "Connect getme in Settings first.")
	}
	var in struct {
		Items []string `json:"items"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	if len(in.Items) > 500 {
		return apiError(422, "validation", "That's too many items at once.")
	}
	list, err := s.getme(info.state).Add(r.Context(), in.Items)
	if err != nil {
		log.Printf("getme: %v", err)
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"list": list, "added": countNonEmpty(in.Items)})
	return nil
}

func countNonEmpty(items []string) int {
	n := 0
	for _, item := range items {
		for _, c := range item {
			if c != ' ' && c != '\t' && c != '\n' {
				n++
				break
			}
		}
	}
	return n
}

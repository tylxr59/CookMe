package server

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"net/http"
	"strings"
	"time"
)

// textAsset is a static text file, compressed once at startup. Modules that
// app.js imports have no ?v= query, so they're revalidated by ETag.
type textAsset struct {
	plain, compressed       []byte
	plainTag, compressedTag string
}

func textAssets(root fs.FS) (map[string]textAsset, error) {
	entries, err := fs.ReadDir(root, ".")
	if err != nil {
		return nil, err
	}
	assets := make(map[string]textAsset)
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !(strings.HasSuffix(name, ".js") || strings.HasSuffix(name, ".css") || strings.HasSuffix(name, ".svg")) {
			continue
		}
		data, err := fs.ReadFile(root, name)
		if err != nil {
			return nil, err
		}
		var buf bytes.Buffer
		z := gzip.NewWriter(&buf)
		if _, err := z.Write(data); err != nil {
			return nil, err
		}
		if err := z.Close(); err != nil {
			return nil, err
		}
		assets["/static/"+name] = textAsset{data, buf.Bytes(), fmt.Sprintf(`"%x"`, sha256.Sum256(data)), fmt.Sprintf(`"%x"`, sha256.Sum256(buf.Bytes()))}
	}
	return assets, nil
}

func (a textAsset) serve(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	body, tag := a.plain, a.plainTag
	// Ranges are offsets into the plain file, so they get the plain file.
	if r.Header.Get("Range") == "" && acceptsGzip(r.Header.Values("Accept-Encoding")) {
		body, tag = a.compressed, a.compressedTag
		h.Set("Content-Encoding", "gzip")
	}
	h.Set("ETag", tag)
	http.ServeContent(w, r, r.URL.Path, time.Time{}, bytes.NewReader(body))
}

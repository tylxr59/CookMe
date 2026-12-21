package server

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"strconv"
	"sync"
)

// pageCache keeps rendered cookbook pages, plain and gzipped, for the
// current recipe list. A page differs only by the list and a little
// per-visitor data, so there are a few of them at most.
type pageCache struct {
	mu    sync.Mutex
	etag  string
	pages map[string]*cachedPage
}

// maxCachedPages bounds the cache. Each signed-in person has their own page
// (it names them), and each page holds the whole list, so keep a few.
const maxCachedPages = 8

type cachedPage struct {
	plain, gzipped []byte
}

func (c *pageCache) get(etag, key string, build func() ([]byte, error)) (*cachedPage, error) {
	c.mu.Lock()
	if c.etag == etag {
		if p, ok := c.pages[key]; ok {
			c.mu.Unlock()
			return p, nil
		}
	}
	c.mu.Unlock()

	plain, err := build()
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	z, _ := gzip.NewWriterLevel(&buf, gzip.DefaultCompression)
	z.Write(plain)
	if err := z.Close(); err != nil {
		return nil, err
	}
	p := &cachedPage{plain: plain, gzipped: buf.Bytes()}

	c.mu.Lock()
	defer c.mu.Unlock()
	// Each request looks pages up by the ETag of the list it read, so a page
	// for an older list is never served for a newer one.
	if c.etag != etag || len(c.pages) >= maxCachedPages {
		c.etag = etag
		c.pages = map[string]*cachedPage{}
	}
	c.pages[key] = p
	return p, nil
}

func (p *cachedPage) serve(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	body := p.plain
	if r.Header.Get("Range") == "" && acceptsGzip(r.Header.Values("Accept-Encoding")) {
		body = p.gzipped
		h.Set("Content-Encoding", "gzip")
	}
	h.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		w.Write(body)
	}
}

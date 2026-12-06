package core

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"
)

func underPath(uri, pattern string) bool {
	pattern = strings.Trim(pattern, "/")
	if p, ok := strings.CutSuffix(pattern, "/*"); ok {
		return uri == p || strings.HasPrefix(uri, p+"/")
	}
	return uri == pattern
}

type mount struct {
	pattern string
	handler http.Handler
}

// Mount memasang http.Handler biasa (webhook, XML-RPC, trackback) di luar
// session, CSRF, dan layout. pattern "xmlrpc" atau "webhook/*".
func (a *App) Mount(pattern string, h http.Handler) {
	a.mounts = append(a.mounts, mount{pattern, h})
}

func (a *App) mounted(uri string) http.Handler {
	for _, m := range a.mounts {
		if underPath(uri, m.pattern) {
			return m.handler
		}
	}
	return nil
}

// csrfExcluded = $config['csrf_exclude_uris'].
func (a *App) csrfExcluded(uri string) bool {
	return slices.ContainsFunc(a.CSRFExclude, func(p string) bool { return underPath(uri, p) })
}

type page struct {
	Type string `json:"t"`
	Body []byte `json:"b"`
}

// CacheOutput = $this->output->cache(). Hanya untuk halaman publik: yang disimpan
// cuma respons GET 200 tanpa query string, untuk pengunjung tanpa data session,
// dan tidak berisi token CSRF.
func CacheOutput(ttl time.Duration, h Handler) Handler {
	return func(c *Context) {
		store := c.App.Cache
		if store == nil || c.R.Method != "GET" || c.R.URL.RawQuery != "" || !c.Session.Anonymous() {
			h(c)
			return
		}
		key := "output:" + c.Path
		if b, ok := store.Get(key); ok {
			var p page
			if json.Unmarshal(b, &p) == nil {
				c.Header("Content-Type", p.Type)
				c.body.Write(p.Body)
				return
			}
		}
		h(c)
		token := c.Session.Userdata("_csrf")
		if c.status != 200 || c.redirect != "" || c.stream != nil || !c.Session.Anonymous() ||
			(token != "" && strings.Contains(c.body.String(), token)) {
			return
		}
		kind := c.W.Header().Get("Content-Type")
		if kind == "" {
			kind = "text/html; charset=utf-8"
		}
		if b, err := json.Marshal(page{kind, c.body.Bytes()}); err == nil {
			_ = store.Save(key, b, ttl) // gagal menyimpan cache tidak menggagalkan halaman
		}
	}
}

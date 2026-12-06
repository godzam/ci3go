package application_test

import (
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/godzam/ci3go/system/core"
	"github.com/godzam/ci3go/system/libraries"
)

func TestMountExcludeAndOutputCache(t *testing.T) {
	a, _, base := serve(t)
	a.Mount("xmlrpc", libraries.RPCServer{"halo": func([]any) (any, error) { return "hai", nil }})
	a.CSRFExclude = []string{"hook/*"}
	count := 0
	a.Controller("hook", map[string]core.Handler{"terima": func(c *core.Context) { c.Write("diterima " + c.Post("x")) }})
	a.Controller("publik", map[string]core.Handler{"index": core.CacheOutput(time.Minute, func(c *core.Context) {
		count++
		c.Write(strings.Repeat("x", count))
	})})
	b := newBrowser(t, base)
	out, err := libraries.RPCCall(t.Context(), base+"/xmlrpc", "halo")
	if err != nil || out != "hai" {
		t.Fatal(out, err)
	}
	b.want("POST", "/hook/terima", url.Values{"x": {"1"}}, 200, "diterima 1")
	b.want("POST", "/publik", url.Values{}, 403, "CSRF")
	for range 3 {
		b.want("GET", "/publik", nil, 200, "x")
	}
	if count != 1 {
		t.Fatal("tidak di-cache:", count)
	}
	b.want("GET", "/publik?a=1", nil, 200, "xx")
	b.login("admin@x.id", "rahasia123")
	b.want("GET", "/publik", nil, 200, "xxx")
	if count != 3 {
		t.Fatal("pengguna login mendapat cache:", count)
	}
}

// Kolom waktu dari database (time.Time) harus tampil sebagai tanggal.
func TestDatesShown(t *testing.T) {
	_, _, base := serve(t)
	b := newBrowser(t, base)
	b.login("admin@x.id", "rahasia123")
	body := b.want("GET", "/admin/audit", nil, 200, "login")
	if !regexp.MustCompile(`<td class="text-nowrap">\d{4}-\d\d-\d\d \d\d:\d\d:\d\d`).MatchString(body) {
		t.Fatal("waktu audit tidak tampil:", body)
	}
}

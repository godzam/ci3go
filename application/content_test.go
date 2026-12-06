package application_test

import (
	"net/url"
	"strings"
	"testing"

	"github.com/godzam/ci3go/application"
	db "github.com/godzam/ci3go/system/database"
)

func TestSanitizer(t *testing.T) {
	link := func(u string) string {
		if strings.HasPrefix(u, "javascript") {
			return ""
		}
		return u
	}
	for _, bad := range []string{`<script>alert(1)</script>`, `<img src=x onerror=alert(1)>`, `<p onclick="x()">a</p>`,
		`<a href="javascript:alert(1)">x</a>`, `<svg><script>alert(1)</script></svg>`, `<math><mtext><table><mglyph><style><img src=x onerror=alert(1)>`,
		`<noscript><p title="</noscript><img src=x onerror=alert(1)>">`, `<!--<img src=x onerror=alert(1)>-->`, `<iframe srcdoc="<script>"></iframe>`} {
		out := strings.ToLower(application.SanitizeHTML(bad, link))
		for _, w := range []string{"<script", "onerror=", "onclick", "javascript:", "<img", "<iframe", "<svg", "<!--"} {
			if strings.Contains(out, w) && !strings.Contains(out, "&lt;") {
				t.Fatalf("%q -> %q", bad, out)
			}
		}
	}
	if got := application.SanitizeHTML(`<div><b>tebal</b> <a href="https://x.id" target="_blank">x</a></div>`, link); got != `<b>tebal</b> <a href="https://x.id" rel="noopener noreferrer">x</a>` {
		t.Fatal(got)
	}
}

func TestMenusAndPages(t *testing.T) {
	_, d, base := serve(t)
	admin := newBrowser(t, base)
	admin.login("admin@x.id", "rahasia123")

	page := url.Values{"title": {"Tentang Kami"}, "status": {"draft"}, "count": {"0"}, "op": {"add"}, "add_type": {"text"}}
	admin.post("/admin/pages/create", "/admin/pages/create", page, 200, `name="s0_body"`)
	page = url.Values{"title": {"Tentang Kami"}, "status": {"draft"}, "count": {"2"}, "op": {"save"},
		"s0_type": {"text"}, "s0_body": {"Halo <b>dunia</b><script>x()</script>\n\nParagraf dua"},
		"s1_type": {"hero"}, "s1_heading": {"<i>Judul</i>"}, "s1_button_label": {"Klik"}, "s1_button_url": {"javascript:alert(1)"}}
	admin.post("/admin/pages/create", "/admin/pages/create", page, 200, "page/tentang-kami")
	guest := newBrowser(t, base)
	guest.want("GET", "/page/tentang-kami", nil, 404, "tidak ditemukan")
	admin.want("GET", "/page/tentang-kami", nil, 200, "Pratinjau draf")
	page.Set("status", "published")
	page.Set("slug", "tentang-kami")
	admin.post("/admin/pages/edit/1", "/admin/pages/edit/1", page, 200, "published")
	body := guest.want("GET", "/page/tentang-kami", nil, 200, "Halo <b>dunia</b>")
	if strings.Contains(body, "x()") || strings.Contains(body, `href="javascript`) || !strings.Contains(body, "&lt;i&gt;Judul") || !strings.Contains(body, "<p>Paragraf dua</p>") {
		t.Fatal(body)
	}
	// halaman buatan PHP dengan settings kosong berbentuk []
	_, err := d.Insert("pages", db.Row{"slug": "php", "title": "Dari PHP", "status": "published",
		"sections": `[{"type":"cta","settings":[]},{"type":"features","settings":{"items":"Satu | Dua"}}]`})
	must(t, err)
	guest.want("GET", "/page/php", nil, 200, "Satu")

	// tanpa izin pages.html tidak bisa menambah HTML mentah
	must(t, application.CreateUser(d, "Editor", "e@x.id", "rahasia123", "admin"))
	editor := newBrowser(t, base)
	editor.login("e@x.id", "rahasia123")
	editor.post("/admin/pages/create", "/admin/pages/create", url.Values{"title": {"H"}, "count": {"1"}, "s0_type": {"html"}, "s0_html": {"<script>1</script>"}}, 422, "pages.html")

	menu := func(v url.Values, status int, contains string) {
		v.Set("is_active", "1")
		admin.post("/admin/menus/create", "/admin/menus/create", v, status, contains)
	}
	menu(url.Values{"type": {"link"}, "label": {"Jahat"}, "url": {"javascript:alert(1)"}}, 422, "Alamat tidak valid")
	menu(url.Values{"type": {"dropdown"}, "label": {"Info"}}, 200, "Menu disimpan")
	menu(url.Values{"type": {"link"}, "label": {"Tentang"}, "url": {"page/tentang-kami"}, "parent_id": {"1"}}, 200, "Menu disimpan")
	menu(url.Values{"type": {"link"}, "label": {"Rahasia"}, "url": {"admin/roles"}, "permission": {"roles.view"}}, 200, "Menu disimpan")
	admin.want("GET", "/dashboard", nil, 200, "/page/tentang-kami")
	admin.post("/admin/menus", "/admin/menus/reorder", url.Values{"id": {"3"}, "move": {"up"}}, 200, "Rahasia")
	r, err := d.Where("id", 3).Row("menus")
	must(t, err)
	if r.Int("position") != 1 {
		t.Fatal(r)
	}
	admin.post("/admin/menus", "/admin/menus/reorder", url.Values{"order": {"[[1,0]]"}}, 422, "tidak lengkap")
	admin.post("/admin/menus/edit/1", "/admin/menus/edit/1", url.Values{"type": {"dropdown"}, "label": {"Info"}, "parent_id": {"2"}}, 422, "Induk tidak valid")
	admin.post("/admin/menus", "/admin/menus/delete/1", nil, 200, "Tentang")
	r, err = d.Where("id", 2).Row("menus")
	must(t, err)
	if r.Int("parent_id") != 0 {
		t.Fatal("anak tidak naik", r)
	}
	admin.post("/admin/pages", "/admin/pages/delete/1", nil, 200, "Halaman")
}

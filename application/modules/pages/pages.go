package pages

import (
	"encoding/json"
	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/system/core"
	db "github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/helpers"
	"html/template"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	maxSections = 40
	maxValue    = 20000
)

type SectionField struct{ Name, Label, Type, Help string }

type SectionType struct {
	Key, Label string
	Fields     []SectionField
}

// sectionTypes = App\Page\SectionTypes.
var sectionTypes = []SectionType{
	{"hero", "Hero (judul + tombol)", []SectionField{{"heading", "Judul", "text", ""}, {"subheading", "Deskripsi", "textarea", ""},
		{"button_label", "Teks tombol", "text", "Kosongkan bila tanpa tombol."}, {"button_url", "Tautan tombol", "text", "mis. register, page/tentang, https://..."},
		{"background", "Warna latar (#rrggbb)", "text", ""}}},
	{"text", "Blok teks", []SectionField{{"heading", "Judul", "text", ""}, {"body", "Isi", "textarea", "Baris kosong memisahkan paragraf. Tautan, tebal, daftar, dan subjudul HTML dipertahankan."}}},
	{"features", "Fitur (kartu)", []SectionField{{"heading", "Judul", "text", ""}, {"items", "Kartu", "textarea", "Satu kartu per baris: Judul | Deskripsi"}}},
	{"cta", "Ajakan (CTA)", []SectionField{{"heading", "Judul", "text", ""}, {"text", "Teks", "textarea", ""}, {"button_label", "Teks tombol", "text", ""},
		{"button_url", "Tautan tombol", "text", ""}, {"background", "Warna latar (#rrggbb)", "text", ""}}},
	{"image", "Gambar", []SectionField{{"url", "URL atau path gambar", "text", "mis. uploads/hero.jpg atau https://..."}, {"alt", "Teks alternatif", "text", ""}, {"caption", "Keterangan", "text", ""}}},
	{"html", "HTML bebas", []SectionField{{"html", "HTML", "textarea", "Ditampilkan apa adanya. Butuh izin pages.html."}}},
}

func sectionType(key string) *SectionType {
	for i := range sectionTypes {
		if sectionTypes[i].Key == key {
			return &sectionTypes[i]
		}
	}
	return nil
}

type Section struct {
	Type     string            `json:"type"`
	Settings map[string]string `json:"settings"`
}

func normalizeSection(kind string, values map[string]string) (Section, bool) {
	t := sectionType(kind)
	if t == nil {
		return Section{}, false
	}
	s := Section{kind, map[string]string{}}
	for _, f := range t.Fields {
		v := strings.TrimSpace(strings.ReplaceAll(values[f.Name], "\r\n", "\n"))
		if utf8.RuneCountInString(v) > maxValue {
			v = string([]rune(v)[:maxValue])
		}
		if v != "" {
			s.Settings[f.Name] = v
		}
	}
	return s, true
}

// decodeSections menerima JSON buatan PHP, termasuk "settings": [] untuk kosong.
func decodeSections(raw string) []Section {
	var list []struct {
		Type     string          `json:"type"`
		Settings json.RawMessage `json:"settings"`
	}
	if json.Unmarshal([]byte(raw), &list) != nil {
		return nil
	}
	var out []Section
	for _, s := range list {
		var m map[string]any
		values := map[string]string{}
		if json.Unmarshal(s.Settings, &m) == nil {
			for k, v := range m {
				switch x := v.(type) {
				case string:
					values[k] = x
				case float64, bool:
					values[k] = db.Row{"v": x}.String("v")
				}
			}
		}
		if n, ok := normalizeSection(s.Type, values); ok && len(out) < maxSections {
			out = append(out, n)
		}
	}
	return out
}

var (
	hexColorRe  = regexp.MustCompile(`^#[0-9a-fA-F]{3,8}$`)
	paragraphRe = regexp.MustCompile(`\s*\n\s*\n\s*`)
)

func renderSection(s Section, link func(string) string) string {
	e := template.HTMLEscapeString
	v := s.Settings
	when := func(k, before, after string) string {
		if v[k] == "" {
			return ""
		}
		return before + strings.ReplaceAll(e(v[k]), "\n", "<br>\n") + after
	}
	button := func(class string) string {
		href := link(v["button_url"])
		if v["button_label"] == "" || href == "" {
			return ""
		}
		return `<a href="` + e(href) + `" class="` + class + `" rel="noopener noreferrer">` + e(v["button_label"]) + `</a>`
	}
	background := func(fallback string) string {
		if hexColorRe.MatchString(v["background"]) {
			return "background:" + v["background"]
		}
		return fallback
	}
	switch s.Type {
	case "hero":
		style := background("")
		if style != "" {
			style = ` style="` + style + `"`
		}
		return `<section class="page-hero py-5"` + style + `><div class="container py-4">` + when("heading", `<h1 class="display-5 fw-bold mb-3">`, "</h1>") +
			when("subheading", `<p class="lead mb-4">`, "</p>") + button("btn btn-primary") + "</div></section>"
	case "text":
		body := ""
		if v["body"] != "" {
			body = `<div class="page-body"><p>` + paragraphRe.ReplaceAllString(application.SanitizeHTML(v["body"], link), "</p>\n<p>") + "</p></div>"
		}
		return `<section class="py-5"><div class="container">` + when("heading", `<h2 class="h3 mb-3">`, "</h2>") + body + "</div></section>"
	case "features":
		cards := ""
		for _, line := range strings.Split(v["items"], "\n") {
			if line = strings.TrimSpace(line); line == "" {
				continue
			}
			title, text, _ := strings.Cut(line, "|")
			cards += `<div class="col-12 col-md-6 col-lg-4"><div class="card h-100"><div class="card-body"><h3 class="h6 card-title mb-2">` + e(strings.TrimSpace(title)) + "</h3>"
			if text = strings.TrimSpace(text); text != "" {
				cards += `<p class="card-text small text-body-secondary mb-0">` + e(text) + "</p>"
			}
			cards += "</div></div></div>"
		}
		if cards != "" {
			cards = `<div class="row g-3">` + cards + "</div>"
		}
		return `<section class="py-5 bg-body-tertiary"><div class="container">` + when("heading", `<h2 class="h3 mb-4">`, "</h2>") + cards + "</div></section>"
	case "cta":
		return `<section class="py-5" style="` + background("background:var(--bs-primary)") + `;color:#fff"><div class="container py-2">` +
			when("heading", `<h2 class="h3 mb-2">`, "</h2>") + when("text", `<p class="mb-4 opacity-75">`, "</p>") + button("btn btn-light") + "</div></section>"
	case "image":
		src := link(v["url"])
		if src == "" {
			return ""
		}
		img := `<img src="` + e(src) + `" alt="` + e(v["alt"]) + `" class="img-fluid rounded" loading="lazy">`
		if v["caption"] != "" {
			img = `<figure class="mb-0">` + img + `<figcaption class="small text-body-secondary mt-2">` + e(v["caption"]) + "</figcaption></figure>"
		}
		return `<section class="py-4"><div class="container">` + img + "</div></section>"
	case "html": // hanya bisa ditulis pemegang izin pages.html
		return v["html"]
	}
	return ""
}

var slugCleanRe = regexp.MustCompile(`[^a-z0-9]+`)

func pageSlug(s string) string {
	s = strings.Trim(slugCleanRe.ReplaceAllString(strings.ToLower(s), "-"), "-")
	return strings.TrimRight(s[:min(len(s), 150)], "-")
}

func slugTaken(c *core.Context, slug string, id any) bool {
	q := c.DB.Where("slug", slug)
	if id != nil {
		q.Where("id !=", id)
	}
	n, err := q.CountAllResults("pages")
	c.Check(err)
	return n > 0
}

func pagesIndex(c *core.Context) {
	l := application.NewList(c, c.DB.From("pages").Select("id", "slug", "title", "status", "updated_at"), "admin/pages",
		[]string{"title", "slug"}, []string{"id", "title", "slug", "status", "updated_at"}, "id", "desc")
	c.View("pages/index", map[string]any{"Title": "Halaman", "L": l, "CanCreate": application.Can(c, "pages.create"), "CanEdit": application.Can(c, "pages.edit"), "CanDelete": application.Can(c, "pages.delete")})
}

type sectionForm struct {
	I      int
	Type   SectionType
	Values map[string]string
}

// pageForm: penyusun halaman tanpa JavaScript. Tombol "op" menambah, memindah,
// atau membuang bagian tanpa menyimpan; "simpan" menyimpan.
func pageForm(c *core.Context) {
	var row db.Row
	creating := c.Arg(0) == ""
	if !creating {
		r, err := c.DB.Where("id", c.Arg(0)).Row("pages")
		c.Check(err)
		if r == nil {
			c.Abort(404, "Halaman tidak ditemukan.")
			return
		}
		row = r
	}
	values := map[string]string{"title": "", "slug": "", "status": "draft", "meta_description": ""}
	var sections []Section
	if row != nil {
		for k := range values {
			values[k] = row.String(k)
		}
		sections = decodeSections(row.String("sections"))
	}
	var errs []string
	if c.IsPost() {
		for k := range values {
			values[k] = strings.TrimSpace(c.Post(k))
		}
		if values["status"] != "published" {
			values["status"] = "draft"
		}
		sections = nil
		count, _ := strconv.Atoi(c.Post("count"))
		for i := range min(max(count, 0), maxSections) {
			prefix := "s" + strconv.Itoa(i) + "_"
			input := map[string]string{}
			if t := sectionType(c.Post(prefix + "type")); t != nil {
				for _, f := range t.Fields {
					input[f.Name] = c.Post(prefix + f.Name)
				}
				s, _ := normalizeSection(t.Key, input)
				sections = append(sections, s)
			}
		}
		op, arg, _ := strings.Cut(c.Post("op"), ":")
		i, err := strconv.Atoi(arg)
		valid := err == nil && i >= 0 && i < len(sections)
		switch op {
		case "add":
			if s, ok := normalizeSection(c.Post("add_type"), nil); ok && len(sections) < maxSections {
				sections = append(sections, s)
			}
		case "remove":
			if valid {
				sections = slices.Delete(sections, i, i+1)
			}
		case "up":
			if valid && i > 0 {
				sections[i-1], sections[i] = sections[i], sections[i-1]
			}
		case "down":
			if valid && i < len(sections)-1 {
				sections[i+1], sections[i] = sections[i], sections[i+1]
			}
		default:
			errs = savePage(c, row, values, sections)
			if errs == nil {
				c.Session.SetFlashdata("success", "Halaman disimpan.")
				c.Redirect("admin/pages")
				return
			}
			c.Status(422)
		}
	}
	var forms []sectionForm
	for i, s := range sections {
		forms = append(forms, sectionForm{i, *sectionType(s.Type), s.Settings})
	}
	title := "Buat halaman"
	if !creating {
		title = "Ubah halaman"
	}
	c.View("pages/form", map[string]any{"Title": title, "P": values, "Sections": forms, "Count": len(forms), "Types": sectionTypes, "Errors": errs})
}

func savePage(c *core.Context, row db.Row, values map[string]string, sections []Section) []string {
	var errs []string
	if values["title"] == "" || utf8.RuneCountInString(values["title"]) > 190 {
		errs = append(errs, "Judul wajib diisi (maks. 190).")
	}
	if utf8.RuneCountInString(values["meta_description"]) > 300 {
		errs = append(errs, "Deskripsi maksimal 300 karakter.")
	}
	if len(sections) == 0 {
		errs = append(errs, "Tambahkan minimal satu bagian.")
	}
	if !application.Can(c, "pages.html") {
		old := map[string]int{}
		if row != nil {
			for _, s := range decodeSections(row.String("sections")) {
				if s.Type == "html" {
					old[s.Settings["html"]]++
				}
			}
		}
		for _, s := range sections {
			if s.Type != "html" {
				continue
			}
			if old[s.Settings["html"]] == 0 {
				errs = append(errs, "Blok HTML bebas hanya boleh ditambah atau diubah pemegang izin pages.html.")
				break
			}
			old[s.Settings["html"]]--
		}
	}
	var id any
	if row != nil {
		id = row["id"]
	}
	slug := pageSlug(values["slug"])
	if len(errs) == 0 && slug == "" {
		base := pageSlug(values["title"])
		if base == "" {
			base = "halaman"
		}
		slug = base
		for n := 2; slugTaken(c, slug, id); n++ {
			slug = base[:min(len(base), 140)] + "-" + strconv.Itoa(n)
		}
	}
	if len(errs) == 0 && slugTaken(c, slug, id) {
		errs = append(errs, "Alamat itu sudah dipakai halaman lain.")
	}
	if len(errs) > 0 {
		return errs
	}
	b, err := json.Marshal(sections)
	c.Check(err)
	data := db.Row{"title": values["title"], "slug": slug, "status": values["status"], "meta_description": values["meta_description"],
		"sections": string(b), "updated_at": helpers.Now()}
	log := func(r db.Row) map[string]any {
		return map[string]any{"title": r.String("title"), "slug": r.String("slug"), "status": r.String("status"), "sections": r.String("sections")}
	}
	if row == nil {
		data["created_at"] = helpers.Now()
		n, err := c.DB.New().InsertReturning("pages", data, "id")
		c.Check(err)
		application.LogCreate(c, "pages", strconv.FormatInt(n, 10), values["title"], log(data))
	} else {
		_, err := c.DB.Where("id", id).Update("pages", data)
		c.Check(err)
		application.LogUpdate(c, "pages", row.String("id"), values["title"], log(row), log(data))
	}
	return nil
}

func pageDelete(c *core.Context) {
	if !application.MustPost(c) {
		return
	}
	r, err := c.DB.Where("id", c.Arg(0)).Row("pages")
	c.Check(err)
	if r == nil {
		c.Abort(404, "Halaman tidak ditemukan.")
		return
	}
	_, err = c.DB.Where("id", r["id"]).Delete("pages")
	c.Check(err)
	application.LogDelete(c, "pages", r.String("id"), r.String("title"), map[string]any{"title": r.String("title"), "slug": r.String("slug")})
	c.Redirect("admin/pages")
}

// pageView = /page/{slug}.
func pageView(c *core.Context) {
	r, err := c.DB.Where("slug", c.Arg(0)).Row("pages")
	c.Check(err)
	preview := r != nil && r.String("status") != "published"
	if r == nil || (preview && !application.Can(c, "pages.edit")) {
		c.Abort(404, "Halaman tidak ditemukan.")
		return
	}
	if preview {
		c.Header("Cache-Control", "private, no-store")
	}
	var out strings.Builder
	for _, s := range decodeSections(r.String("sections")) {
		out.WriteString(renderSection(s, func(u string) string { return application.ResolveLink(u, c.SiteURL) }))
	}
	edit := ""
	if application.Can(c, "pages.edit") {
		edit = c.SiteURL("admin/pages/edit/" + r.String("id"))
	}
	c.Layout = "public"
	c.View("pages/view", map[string]any{"Title": r.String("title"), "MetaDescription": r.String("meta_description"),
		"Content": template.HTML(out.String()), "Preview": preview, "Edit": edit})
}

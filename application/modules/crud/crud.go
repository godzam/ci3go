package crud

import (
	"encoding/json"
	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/system/core"
	db "github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/helpers"
	"math"
	"mime/multipart"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// moduleFor memeriksa modul, izin, dan apakah aksinya tersedia. Mengembalikan nil bila sudah ditolak.
func moduleFor(c *core.Context, action string) *CrudModule {
	for _, m := range Modules(c) {
		if m.Slug != c.Arg(0) {
			continue
		}
		if (action != "view" && action != "export" && !m.has(action)) || (action == "export" && len(m.Export) == 0) {
			break
		}
		if !application.Can(c, m.Slug+".view") || !application.Can(c, m.Slug+"."+action) {
			c.Abort(403, "Anda tidak punya izin untuk halaman ini.")
			return nil
		}
		if why := m.Unsupported(); why != "" && action != "view" && action != "export" {
			c.Abort(501, "Modul ini hanya baca di Go: "+why+".")
			return nil
		}
		return &m
	}
	c.Abort(404, "Modul tidak ditemukan.")
	return nil
}

func tableAllowed(o *Options) bool {
	return identRule.MatchString(o.Table) && identRule.MatchString(o.ValueColumn) && identRule.MatchString(o.LabelColumn) &&
		!slices.Contains(secretTables, o.Table) && !secretColumns.MatchString(o.ValueColumn+" "+o.LabelColumn)
}

// choices mengembalikan pilihan untuk dropdown (maks. 1000 baris untuk tabel).
func choices(c *core.Context, f CrudField) []Option {
	if f.Options == nil {
		return nil
	}
	if f.Options.Mode != "table" {
		return f.Options.Items
	}
	if !tableAllowed(f.Options) {
		return nil
	}
	rows, err := c.DB.From(f.Options.Table).Select(f.Options.ValueColumn+" AS v", f.Options.LabelColumn+" AS l").
		OrderBy(f.Options.LabelColumn).Limit(1000).Get()
	c.Check(err)
	var out []Option
	for _, r := range rows {
		out = append(out, Option{r.String("v"), r.String("l")})
	}
	return out
}

// labels memetakan nilai pilihan ke labelnya, hanya untuk nilai yang diminta.
func labels(c *core.Context, f CrudField, values []string) map[string]string {
	out := map[string]string{}
	if f.Options == nil || len(values) == 0 {
		return out
	}
	if f.Options.Mode != "table" {
		for _, o := range f.Options.Items {
			out[o.Value] = o.Label
		}
		return out
	}
	if !tableAllowed(f.Options) {
		return out
	}
	rows, err := c.DB.From(f.Options.Table).Select(f.Options.ValueColumn+" AS v", f.Options.LabelColumn+" AS l").
		WhereIn(f.Options.ValueColumn, values).Get()
	if err != nil { // nilai lama yang tidak cocok dengan tipe kolom
		return out
	}
	for _, r := range rows {
		out[r.String("v")] = r.String("l")
	}
	return out
}

func selected(f CrudField, v string) []string {
	if v == "" {
		return nil
	}
	if f.Type != "multiselect" {
		return []string{v}
	}
	var list []string
	if json.Unmarshal([]byte(v), &list) != nil {
		return []string{v}
	}
	return list
}

func labelsForRows(c *core.Context, fields []CrudField, rows []db.Row) map[string]map[string]string {
	out := map[string]map[string]string{}
	for _, f := range fields {
		if !HasOptions(f.Type) {
			continue
		}
		var values []string
		for _, r := range rows {
			for _, v := range selected(f, r.String(f.Name)) {
				if !slices.Contains(values, v) {
					values = append(values, v)
				}
			}
		}
		out[f.Name] = labels(c, f, values)
	}
	return out
}

// display mengubah nilai tersimpan menjadi teks yang dibaca orang.
func display(f CrudField, v string, names map[string]string) string {
	switch {
	case f.Type == "password":
		return ""
	case f.Type == "date" && len(v) > 10:
		return v[:10]
	case HasOptions(f.Type):
		var out []string
		for _, x := range selected(f, v) {
			if n, ok := names[x]; ok {
				x = n
			}
			out = append(out, x)
		}
		return strings.Join(out, ", ")
	case IsUpload(f.Type) && v != "":
		return v[strings.LastIndexByte(v, '/')+1:]
	}
	return v
}

type cell struct{ Text, Image, Link string }

type line struct {
	ID    string
	Cells []cell
}

func searchColumns(m *CrudModule) []string {
	var out []string
	for _, f := range m.Fields {
		if f.Search && searchable(f.Type) {
			out = append(out, f.Name)
		}
	}
	return out
}

type head struct{ Label, Sort string }

func crudIndex(c *core.Context) {
	m := moduleFor(c, "view")
	if m == nil {
		return
	}
	var shown []CrudField
	var heads []head
	cols, sortable := []string{"id"}, []string{"id"}
	for _, f := range m.Fields {
		if !f.List || f.Type == "password" {
			continue
		}
		h := head{Label: f.Label}
		if !IsUpload(f.Type) && f.Type != "multiselect" {
			h.Sort, sortable = f.Name, append(sortable, f.Name)
		}
		shown, heads, cols = append(shown, f), append(heads, h), append(cols, f.Name)
	}
	l := application.NewList(c, c.DB.From(m.Table).Select(cols...), "admin/c/"+m.Slug, searchColumns(m), sortable, "id", "desc")
	names := labelsForRows(c, shown, l.Rows)
	var rows []line
	for _, r := range l.Rows {
		row := line{ID: r.String("id")}
		for _, f := range shown {
			v := r.String(f.Name)
			x := cell{Text: display(f, v, names[f.Name])}
			if IsUpload(f.Type) && storedPathRe.MatchString(v) {
				x.Link = c.SiteURL("uploads/" + v)
				if f.Type == "image" {
					x.Image = x.Link
				}
			}
			row.Cells = append(row.Cells, x)
		}
		rows = append(rows, row)
	}
	ok := m.Unsupported() == ""
	var exports []string
	if application.Can(c, m.Slug+".export") {
		exports = m.Export
	}
	c.View("crud/index", map[string]any{"Title": m.Title, "M": m, "L": l, "Heads": heads, "Rows": rows, "Why": m.Unsupported(),
		"Create": ok && m.has("create") && application.Can(c, m.Slug+".create"), "Edit": ok && m.has("edit") && application.Can(c, m.Slug+".edit"),
		"Delete": ok && m.has("delete") && application.Can(c, m.Slug+".delete"), "Exports": exports,
		"ExportQuery": exportQuery(l.Search)})
}

var (
	wholeRe   = regexp.MustCompile(`^-?\d{1,18}$`)
	decimalRe = regexp.MustCompile(`^-?\d{1,13}(\.\d{1,2})?$`)
	controlRe = regexp.MustCompile(`[\x00-\x08\x0b\x0c\x0e-\x1f]`)
)

// checkValue memvalidasi satu field bukan upload. Nilai nil disimpan sebagai NULL.
func checkValue(c *core.Context, m *CrudModule, f CrudField, raw []string, creating bool) (any, string) {
	required := f.Label + " wajib diisi."
	if f.Type == "multiselect" {
		var values []string
		for _, v := range raw {
			if v != "" && !slices.Contains(values, v) {
				values = append(values, v)
			}
		}
		if len(values) == 0 {
			if f.Required {
				return nil, required
			}
			return nil, ""
		}
		known := labels(c, f, values)
		for _, v := range values {
			if _, ok := known[v]; !ok {
				return nil, f.Label + " berisi pilihan yang tidak valid."
			}
		}
		b, err := json.Marshal(values)
		c.Check(err)
		return string(b), ""
	}
	v := ""
	if len(raw) > 0 {
		v = raw[0]
	}
	if f.Type == "password" {
		if v == "" {
			if creating && f.Required {
				return nil, required
			}
			return nil, ""
		}
		if n := max(f.MinLength, 4); utf8.RuneCountInString(v) < n {
			return nil, f.Label + " minimal " + strconv.Itoa(n) + " karakter."
		}
		if len(v) > 72 {
			return nil, f.Label + " maksimal 72 byte."
		}
		hash, err := helpers.PasswordHash(v)
		c.Check(err)
		return hash, ""
	}
	v = strings.TrimSpace(strings.ReplaceAll(v, "\r\n", "\n"))
	if v == "" {
		if f.Required {
			return nil, required
		}
		return nil, ""
	}
	if !utf8.ValidString(v) || controlRe.MatchString(v) {
		return nil, f.Label + " berisi karakter yang tidak diizinkan."
	}
	var out any = v
	switch f.Type {
	case "text", "textarea":
		limit := f.MaxLength
		if limit == 0 {
			limit = 255
		}
		if utf8.RuneCountInString(v) > limit {
			return nil, f.Label + " maksimal " + strconv.Itoa(limit) + " karakter."
		}
	case "email":
		if utf8.RuneCountInString(v) > 190 || !helpers.ValidEmail(v) {
			return nil, f.Label + " bukan email yang valid."
		}
	case "number":
		re := decimalRe
		if f.Integer {
			re = wholeRe
		}
		n, err := strconv.ParseFloat(v, 64)
		if !re.MatchString(v) || err != nil || math.IsInf(n, 0) {
			if f.Integer {
				return nil, f.Label + " harus bilangan bulat."
			}
			return nil, f.Label + " harus angka dengan maksimal 2 desimal."
		}
		if f.Min != nil && n < *f.Min {
			return nil, f.Label + " minimal " + strconv.FormatFloat(*f.Min, 'f', -1, 64) + "."
		}
		if f.Max != nil && n > *f.Max {
			return nil, f.Label + " maksimal " + strconv.FormatFloat(*f.Max, 'f', -1, 64) + "."
		}
		if f.Integer {
			whole, err := strconv.ParseInt(v, 10, 64)
			c.Check(err)
			out = whole
		}
	case "date":
		if _, err := time.Parse("2006-01-02", v); err != nil {
			return nil, f.Label + " bukan tanggal yang valid."
		}
	case "select", "radio":
		if _, ok := labels(c, f, []string{v})[v]; !ok {
			return nil, f.Label + " bukan pilihan yang valid."
		}
	}
	if why := applyRules(m, f, v, c.Post); why != "" {
		return nil, why
	}
	return out, ""
}

type input struct {
	F                    CrudField
	Value, File, FileURL string
	Accept, Hint         string
	Choices              []Option
	Selected             map[string]bool
}

func formInput(c *core.Context, f CrudField, record db.Row) input {
	in := input{F: f, Choices: choices(c, f), Selected: map[string]bool{}}
	stored := record.String(f.Name)
	current := selected(f, stored)
	if c.IsPost() {
		current = c.PostAll(f.Name)
	}
	for _, v := range current {
		in.Selected[v] = true
	}
	if len(current) > 0 && f.Type != "password" {
		in.Value = current[0]
	}
	if f.Type == "date" && len(in.Value) > 10 {
		in.Value = in.Value[:10]
	}
	if IsUpload(f.Type) && f.Upload != nil {
		in.Value = ""
		if storedPathRe.MatchString(stored) {
			in.File, in.FileURL = display(f, stored, nil), c.SiteURL("uploads/"+stored)
		}
		in.Accept = "." + strings.Join(f.Upload.Types, ",.")
		in.Hint = strings.Join(f.Upload.Types, ", ") + " · maks. " + sizeLabel(f.Upload.MaxKB)
	}
	return in
}

func uploaded(c *core.Context, name string) *multipart.FileHeader {
	if c.R.MultipartForm == nil {
		return nil
	}
	if h := c.R.MultipartForm.File[name]; len(h) > 0 && h[0].Filename != "" {
		return h[0]
	}
	return nil
}

// auditValues menyalin baris untuk audit; password tidak pernah dicatat.
func auditValues(m *CrudModule, r db.Row) map[string]any {
	out := map[string]any{}
	for _, f := range m.Fields {
		v, ok := r[f.Name]
		if !ok {
			continue
		}
		s := db.Row{"v": v}.String("v")
		if f.Type == "password" && s != "" {
			s = application.Hidden
		}
		out[f.Name] = s
	}
	return out
}

// saveRecord memvalidasi kiriman form, menyimpan file lalu baris data.
// Mengembalikan daftar kesalahan; kosong berarti tersimpan.
func saveRecord(c *core.Context, m *CrudModule, id string, record db.Row) []string {
	var errs []string
	data := db.Row{}
	files := map[string]*multipart.FileHeader{}
	var obsolete []string
	for _, f := range m.Fields {
		if IsUpload(f.Type) {
			old, h := record.String(f.Name), uploaded(c, f.Name)
			remove := c.Post(f.Name+"__remove") != ""
			switch {
			case h != nil:
				files[f.Name] = h
				if old != "" {
					obsolete = append(obsolete, old)
				}
			case f.Required && (old == "" || remove):
				errs = append(errs, f.Label+" wajib diunggah.")
			case remove && old != "":
				data[f.Name] = nil
				obsolete = append(obsolete, old)
			}
			continue
		}
		v, why := checkValue(c, m, f, c.PostAll(f.Name), id == "")
		if why != "" {
			errs = append(errs, why)
			continue
		}
		if f.Type == "password" && v == nil && id != "" {
			continue // kosong saat mengubah = password lama tetap
		}
		if f.Unique && v != nil {
			q := c.DB.Where(f.Name, v)
			if id != "" {
				q.Where("id !=", id)
			}
			n, err := q.CountAllResults(m.Table)
			c.Check(err)
			if n > 0 {
				errs = append(errs, f.Label+" sudah dipakai.")
			}
		}
		data[f.Name] = v
	}
	if len(errs) > 0 {
		return errs
	}
	var stored []string
	saved := false
	defer func() { // bersihkan file baru bila penyimpanan gagal
		if !saved {
			removeFiles(c, stored)
		}
	}()
	for _, f := range m.Fields {
		if h := files[f.Name]; h != nil {
			path, err := storeUpload(c.App.UploadPath, h, f, m.Slug)
			if err != nil {
				return []string{err.Error()}
			}
			stored = append(stored, path)
			data[f.Name] = path
		}
	}
	data["updated_at"] = helpers.Now()
	if id == "" {
		data["created_at"] = helpers.Now()
		n, err := c.DB.New().InsertReturning(m.Table, data, "id")
		c.Check(err)
		saved = true
		application.LogCreate(c, m.Slug, strconv.FormatInt(n, 10), m.Title, auditValues(m, data))
		return nil
	}
	_, err := c.DB.Where("id", id).Update(m.Table, data)
	c.Check(err)
	saved = true
	removeFiles(c, obsolete)
	before, after := auditValues(m, record), auditValues(m, data)
	for k := range before {
		if _, changed := after[k]; !changed {
			delete(before, k)
		}
	}
	for _, f := range m.Fields { // password baru tetap tercatat sebagai perubahan
		if f.Type == "password" && data[f.Name] != nil {
			before[f.Name], after[f.Name] = "(lama)", "(baru)"
		}
	}
	application.LogUpdate(c, m.Slug, id, m.Title, before, after)
	return nil
}

func removeFiles(c *core.Context, paths []string) {
	for _, p := range paths {
		if err := removeUpload(c.App.UploadPath, p); err != nil {
			c.Session.SetFlashdata("error", "Sebagian file lama gagal dihapus.")
		}
	}
}

func findRecord(c *core.Context, m *CrudModule, id string) db.Row {
	// Kolom ditulis satu per satu: "SELECT *" membuat PostgreSQL menolak rencana
	// query yang tersimpan setelah modul diberi kolom baru.
	cols := []string{"id"}
	for _, f := range m.Fields {
		cols = append(cols, f.Name)
	}
	r, err := c.DB.From(m.Table).Select(cols...).Where("id", id).Row()
	c.Check(err)
	if r == nil {
		c.Abort(404, "Data tidak ditemukan.")
	}
	return r
}

func crudForm(c *core.Context) {
	id, action := c.Arg(1), "create"
	if id != "" {
		action = "edit"
	}
	m := moduleFor(c, action)
	if m == nil {
		return
	}
	record := db.Row{}
	if id != "" {
		if record = findRecord(c, m, id); record == nil {
			return
		}
	}
	var errs []string
	if c.IsPost() {
		if errs = saveRecord(c, m, id, record); len(errs) == 0 {
			c.Session.SetFlashdata("success", "Data disimpan.")
			c.Redirect("admin/c/" + m.Slug)
			return
		}
		c.Status(422)
	}
	var inputs []input
	multi := false
	for _, f := range m.Fields {
		inputs = append(inputs, formInput(c, f, record))
		multi = multi || IsUpload(f.Type)
	}
	title := "Tambah " + m.Title
	if id != "" {
		title = "Ubah " + m.Title
	}
	c.View("crud/form", map[string]any{"Title": title, "M": m, "Inputs": inputs, "Errors": errs, "Multipart": multi, "Editing": id != ""})
}

func crudDelete(c *core.Context) {
	if !application.MustPost(c) {
		return
	}
	m := moduleFor(c, "delete")
	if m == nil {
		return
	}
	record := findRecord(c, m, c.Arg(1))
	if record == nil {
		return
	}
	_, err := c.DB.Where("id", c.Arg(1)).Delete(m.Table)
	c.Check(err)
	var files []string
	for _, f := range m.Fields {
		if IsUpload(f.Type) {
			files = append(files, record.String(f.Name))
		}
	}
	application.LogDelete(c, m.Slug, c.Arg(1), m.Title, auditValues(m, record))
	c.Session.SetFlashdata("success", "Data dihapus.")
	removeFiles(c, files)
	c.Redirect("admin/c/" + m.Slug)
}

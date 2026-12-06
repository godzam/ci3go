package codegen

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"text/template"
	"time"

	"github.com/godzam/ci3go/application/modules/crud"
)

// Field = satu kolom beserta turunan yang dibutuhkan template.
type Field struct {
	crud.CrudField
	Go       string        // NamaLengkap
	GoType   string        // string, int64, *int64, float64, *float64, []string
	Validate string        // aturan form_validation (untuk tipe yang memakainya)
	Opts     []crud.Option // pilihan statis
	TableOpt *crud.Options // pilihan dari tabel
	Sortable bool
	Upload   *crud.UploadSpec
	Width    int // lebar kolom export
	IsInt    bool
}

func (f Field) Kind() string { return f.Type }
func (f Field) IsText() bool { return f.Type == "text" || f.Type == "textarea" }
func (f Field) IsFile() bool { return f.Type == "image" || f.Type == "file" }
func (f Field) HasChoices() bool {
	return f.Type == "select" || f.Type == "radio" || f.Type == "multiselect"
}
func (f Field) Ptr() bool { return strings.HasPrefix(f.GoType, "*") }

type Perm struct{ Key, Label string }

// Data = semua yang dipakai template.
type Data struct {
	Mod                                 string // path module Go aplikasi (go.mod)
	Pkg, Slug, Title, Table, Icon, Type string
	Version                             int64
	Fields                              []Field
	List                                []Field // kolom di tabel daftar
	Search, Sort                        []string
	Create, Edit, Delete                bool
	Exports                             []string
	Perms                               []Perm
	Callbacks                           []string // aturan terdaftar yang dibuatkan callback
	Notes                               []string
	HasUpload, HasMulti, HasPassword    bool
	HasDate, HasChoices, HasTableOpts   bool
	HasInt, HasFloat                    bool
}

func (d *Data) Has(a string) bool {
	switch a {
	case "create":
		return d.Create
	case "edit":
		return d.Edit
	case "delete":
		return d.Delete
	}
	return false
}

func newData(m crud.CrudModule, o Options) *Data {
	d := &Data{Mod: o.ModulePath, Pkg: m.Slug, Slug: m.Slug, Title: m.Title, Table: m.Table, Icon: m.Icon, Type: goName(m.Slug), Exports: m.Export,
		Version: versionOf(o.Now)}
	has := func(a string) bool { return m.Actions == nil || slices.Contains(m.Actions, a) }
	d.Create, d.Edit, d.Delete = has("create"), has("edit"), has("delete")
	if d.Type == "" {
		d.Type = "Item"
	}
	d.Sort = []string{"id"}
	notes := map[string]bool{}
	for _, f := range m.Fields {
		x := Field{CrudField: f, Go: goName(f.Name), GoType: "string", Upload: f.Upload, Width: 22}
		switch f.Type {
		case "textarea":
			x.Width = 40
		case "number":
			x.Width, x.IsInt = 14, f.Integer
			base := "float64"
			if f.Integer {
				base, d.HasInt = "int64", true
			} else {
				d.HasFloat = true
			}
			if !f.Required {
				base = "*" + base
			}
			x.GoType = base
		case "multiselect":
			x.GoType, d.HasMulti = "[]string", true
		case "password":
			d.HasPassword = true
		case "date":
			d.HasDate = true
		case "image", "file":
			d.HasUpload = true
		}
		if f.Options != nil && f.Options.Mode == "table" {
			x.TableOpt, d.HasTableOpts = f.Options, true
		} else if f.Options != nil {
			x.Opts = f.Options.Items
		}
		if x.HasChoices() {
			d.HasChoices = true
		}
		x.Sortable = f.List && !crud.IsUpload(f.Type) && f.Type != "multiselect" && f.Type != "password"
		x.Validate = rules(f, d, notes)
		d.Fields = append(d.Fields, x)
		if f.List && f.Type != "password" {
			d.List = append(d.List, x)
			if x.Sortable {
				d.Sort = append(d.Sort, f.Name)
			}
			if f.Search {
				d.Search = append(d.Search, f.Name)
			}
		}
	}
	d.Perms = []Perm{{"view", "Melihat " + m.Title}}
	if d.Create {
		d.Perms = append(d.Perms, Perm{"create", "Menambah " + m.Title})
	}
	if d.Edit {
		d.Perms = append(d.Perms, Perm{"edit", "Mengubah " + m.Title})
	}
	if d.Delete {
		d.Perms = append(d.Perms, Perm{"delete", "Menghapus " + m.Title})
	}
	if len(m.Export) > 0 {
		d.Perms = append(d.Perms, Perm{"export", "Mengekspor " + m.Title})
	}
	for n := range notes {
		if strings.HasPrefix(n, "cb:") {
			d.Callbacks = append(d.Callbacks, n[3:])
		} else {
			d.Notes = append(d.Notes, n)
		}
	}
	slices.Sort(d.Callbacks)
	slices.Sort(d.Notes)
	return d
}

func versionOf(t time.Time) int64 {
	n, _ := strconv.ParseInt(t.Format("20060102150405"), 10, 64)
	return n
}

// callbackRules = aturan terdaftar di versi dinamis yang punya padanan kode.
var callbackRules = map[string]bool{"phone_id": true, "starts_with": true, "not_in_past": true}

// rules menerjemahkan definisi kolom menjadi string aturan form_validation CI3.
// Tipe yang divalidasi dengan kode khusus (pilihan, upload, password, multiselect) dikosongkan.
func rules(f crud.CrudField, d *Data, notes map[string]bool) string {
	var r []string
	add := func(s ...string) { r = append(r, s...) }
	if f.Type == "password" || f.Type == "multiselect" || crud.IsUpload(f.Type) {
		return ""
	}
	add("trim")
	if f.Required {
		add("required")
	}
	switch f.Type {
	case "text", "textarea":
		add("max_length[" + strconv.Itoa(max(f.MaxLength, 1)) + "]")
	case "email":
		add("max_length[190]", "valid_email")
	case "number":
		if f.Integer {
			add(`regex_match[/^-?\d{1,18}$/]`)
		} else {
			add(`regex_match[/^-?\d{1,13}(\.\d{1,2})?$/]`)
		}
		if f.Min != nil {
			add("greater_than_equal_to[" + strconv.FormatFloat(*f.Min, 'f', -1, 64) + "]")
		}
		if f.Max != nil {
			add("less_than_equal_to[" + strconv.FormatFloat(*f.Max, 'f', -1, 64) + "]")
		}
	case "date":
		add("callback_valid_date")
	case "select", "radio":
		add("callback_choice_" + f.Name)
	}
	for _, x := range f.Rules {
		switch {
		case x.Rule == "regex":
			add("regex_match[" + x.Param + "]")
		case callbackRules[x.Rule]:
			notes["cb:"+x.Rule] = true
			if x.Param != "" {
				add("callback_" + x.Rule + "[" + x.Param + "]")
			} else {
				add("callback_" + x.Rule)
			}
		case func() bool { _, ok := crud.BuiltinRules[x.Rule]; return ok }():
			if x.Param != "" {
				add(x.Rule + "[" + x.Param + "]")
			} else {
				add(x.Rule)
			}
		default:
			notes["cb:"+x.Rule] = true
			notes[fmt.Sprintf("Kolom %s memakai aturan %q yang terdaftar di aplikasi Anda: isi fungsinya di controller.go (cari TODO).", f.Name, x.Rule)] = true
			add("callback_" + x.Rule)
		}
		if x.Message != "" {
			notes[fmt.Sprintf("Pesan kustom aturan %s pada kolom %s tidak dibawa; pesan bawaan dipakai.", x.Rule, f.Name)] = true
		}
	}
	return strings.Join(r, "|")
}

// Sample = nilai contoh yang lolos validasi untuk tes (n=0 tambah, n=1 ubah).
func (f Field) Sample(n int) string {
	switch f.Type {
	case "email":
		return fmt.Sprintf("tes%d@example.test", n)
	case "date":
		return []string{"2099-01-15", "2099-02-20"}[n]
	case "number":
		lo, hi := 1.0, 100.0
		if f.Min != nil {
			lo = *f.Min
		}
		if f.Max != nil {
			hi = *f.Max
		}
		v := min(max(lo+float64(n)*1, lo), hi)
		if f.Integer {
			return strconv.FormatInt(int64(v), 10)
		}
		return strconv.FormatFloat(v, 'f', 2, 64)
	case "password":
		return "rahasia-contoh-123"
	case "select", "radio", "multiselect":
		if len(f.Opts) > 0 {
			return f.Opts[min(n, len(f.Opts)-1)].Value
		}
		return ""
	}
	base := "Contoh " + f.Label + " " + strconv.Itoa(n+1)
	limit := f.MaxLength
	if limit == 0 {
		limit = 255
	}
	for _, x := range f.Rules {
		switch x.Rule {
		case "alpha":
			base = []string{"Alfa", "Beta"}[n]
		case "alpha_numeric":
			base = []string{"Alfa1", "Beta2"}[n]
		case "alpha_dash":
			base = []string{"alfa-1", "beta_2"}[n]
		case "alpha_numeric_spaces":
			base = []string{"Alfa 1", "Beta 2"}[n]
		case "numeric", "integer", "is_natural", "is_natural_no_zero":
			base = []string{"12345", "23456"}[n]
		case "decimal":
			base = []string{"123.45", "234.56"}[n]
		case "valid_url":
			base = []string{"https://example.test/a", "https://example.test/b"}[n]
		case "valid_ip":
			base = []string{"10.0.0.1", "10.0.0.2"}[n]
		case "phone_id":
			base = []string{"081234567890", "081234567891"}[n]
		case "starts_with":
			base = x.Param + strconv.Itoa(n+1)
		}
	}
	if len(base) > limit {
		base = base[:limit]
	}
	return base
}

var funcs = template.FuncMap{
	"num":       func(p *float64) string { return strconv.FormatFloat(*p, 'f', -1, 64) },
	"q":         strconv.Quote,
	"lower":     strings.ToLower,
	"join":      strings.Join,
	"bt":        func(s string) string { return "`" + s + "`" },
	"inc":       func(i int) int { return i + 1 },
	"icon":      func(s string) string { return s },
	"hasExport": func(d *Data, f string) bool { return slices.Contains(d.Exports, f) },
	"known":     func(name string) bool { return callbackRules[name] },
	"upload": func(f Field) crud.UploadSpec {
		if f.Upload == nil {
			return crud.UploadSpec{MaxKB: 2048, Types: []string{"jpg", "png"}, MaxWidth: 1600, Quality: 82}
		}
		return *f.Upload
	},
	"types": func(f Field) string {
		if f.Upload == nil {
			return ""
		}
		return strings.Join(f.Upload.Types, ", ")
	},
	"goStrings": func(s []string) string {
		var b strings.Builder
		b.WriteString("[]string{")
		for i, x := range s {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(strconv.Quote(x))
		}
		b.WriteString("}")
		return b.String()
	},
}

package generator

import (
	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/application/modules/crud"
	"github.com/godzam/ci3go/system/core"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const blankRules = 2

type genField struct {
	I                     int
	F                     crud.CrudField
	Locked                bool // kolom lama: nama dan tipe tidak bisa diubah
	Open                  bool
	Rules                 []crud.Rule
	Items, UploadTypes    string
	Min, Max              string
	MaxKB, Width, Quality int
	O                     crud.Options
}

type ruleChoice struct{ Key, Label string }

func ruleChoices() []ruleChoice {
	var out []ruleChoice
	for _, k := range slices.Sorted(maps.Keys(crud.BuiltinRules)) {
		out = append(out, ruleChoice{k, k})
	}
	for _, k := range slices.Sorted(maps.Keys(crud.RegisteredRules)) {
		out = append(out, ruleChoice{k, crud.RegisteredRules[k].Label})
	}
	return out
}

func newField() crud.CrudField { return crud.CrudField{Type: "text", List: true} }

func atoi(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return n
}

// readBuilder membaca kiriman form generator menjadi definisi modul.
func readBuilder(c *core.Context) (crud.CrudModule, []string) {
	var errs []string
	m := crud.CrudModule{Slug: strings.TrimSpace(c.Post("slug")), Table: strings.TrimSpace(c.Post("table")),
		Title: c.Post("title"), Icon: strings.TrimSpace(c.Post("icon")),
		Actions: append([]string{}, c.PostAll("actions")...), Export: append([]string{}, c.PostAll("export")...)}
	for i := range min(max(atoi(c.Post("count")), 0), crud.MaxFields) {
		p := "f" + strconv.Itoa(i) + "_"
		get := func(k string) string { return strings.TrimSpace(c.Post(p + k)) }
		f := crud.CrudField{Name: get("name"), Label: get("label"), Type: get("type"), Help: get("help"),
			Required: get("required") != "", Unique: get("unique") != "", List: get("list") != "",
			MaxLength: atoi(get("maxlength")), Integer: get("integer") != "", MinLength: atoi(get("min_length"))}
		for _, bound := range []struct {
			key string
			to  **float64
		}{{"min", &f.Min}, {"max", &f.Max}} {
			if v := get(bound.key); v != "" && f.Type == "number" {
				n, err := strconv.ParseFloat(v, 64)
				if err != nil {
					errs = append(errs, f.Name+": "+bound.key+" harus angka.")
					continue
				}
				*bound.to = &n
			}
		}
		if crud.HasOptions(f.Type) {
			o := &crud.Options{Mode: get("mode"), Table: get("table"), ValueColumn: get("value_column"), LabelColumn: get("label_column")}
			for _, l := range strings.Split(c.Post(p+"items"), "\n") {
				value, label, found := strings.Cut(strings.TrimSpace(l), "|")
				if !found {
					label = value
				}
				if value != "" || label != "" {
					o.Items = append(o.Items, crud.Option{Value: strings.TrimSpace(value), Label: strings.TrimSpace(label)})
				}
			}
			f.Options = o
		}
		if crud.IsUpload(f.Type) {
			u := &crud.UploadSpec{MaxKB: atoi(get("max_kb")), Quality: atoi(get("quality")), MaxWidth: atoi(get("max_width")),
				Types: strings.FieldsFunc(get("types"), func(r rune) bool { return r == ',' || r == ' ' })}
			if f.Type == "image" && get("max_width") == "" {
				u.MaxWidth = 1600
			}
			f.Upload = u
		}
		for j := range min(atoi(get("rules")), crud.MaxRules+blankRules) {
			r := "r" + strconv.Itoa(j) + "_"
			if rule := get(r + "rule"); rule != "" {
				f.Rules = append(f.Rules, crud.Rule{Rule: rule, Param: get(r + "param"), Message: get(r + "message")})
			}
		}
		m.Fields = append(m.Fields, f)
	}
	return m, errs
}

// applyBuilderOp menjalankan tombol tambah/buang/geser kolom. false = simpan.
func applyBuilderOp(m *crud.CrudModule, old *crud.CrudModule, op string) bool {
	kind, arg, _ := strings.Cut(op, ":")
	i := atoi(arg)
	valid := i >= 0 && i < len(m.Fields)
	switch kind {
	case "add":
		if len(m.Fields) < crud.MaxFields {
			m.Fields = append(m.Fields, newField())
		}
	case "remove":
		locked := valid && old != nil && slices.ContainsFunc(old.Fields, func(f crud.CrudField) bool { return f.Name == m.Fields[i].Name })
		if valid && !locked {
			m.Fields = slices.Delete(m.Fields, i, i+1)
		}
	case "up", "down":
		j := i - 1
		if kind == "down" {
			j = i + 1
		}
		if valid && j >= 0 && j < len(m.Fields) {
			m.Fields[i], m.Fields[j] = m.Fields[j], m.Fields[i]
		}
	default:
		return false
	}
	return true
}

func builderView(c *core.Context, m crud.CrudModule, old *crud.CrudModule, errs []string) {
	var fields []genField
	for i, f := range m.Fields {
		g := genField{I: i, F: f, MaxKB: 0, Width: 1600, Quality: 80, O: crud.Options{Mode: "static"}}
		if old != nil {
			g.Locked = slices.ContainsFunc(old.Fields, func(o crud.CrudField) bool { return o.Name == f.Name })
		}
		g.Open = old == nil || !g.Locked
		g.Rules = append(append([]crud.Rule{}, f.Rules...), make([]crud.Rule, blankRules)...)
		if f.Options != nil {
			g.O = *f.Options
			var lines []string
			for _, o := range f.Options.Items {
				if o.Value == o.Label {
					lines = append(lines, o.Value)
				} else {
					lines = append(lines, o.Value+"|"+o.Label)
				}
			}
			g.Items = strings.Join(lines, "\n")
		}
		if u := f.Upload; u != nil {
			g.MaxKB, g.UploadTypes = u.MaxKB, strings.Join(u.Types, ", ")
			if f.Type == "image" {
				g.Width, g.Quality = u.MaxWidth, u.Quality
			}
		}
		if f.Min != nil {
			g.Min = strconv.FormatFloat(*f.Min, 'f', -1, 64)
		}
		if f.Max != nil {
			g.Max = strconv.FormatFloat(*f.Max, 'f', -1, 64)
		}
		fields = append(fields, g)
	}
	has := func(list []string, v string) bool { return slices.Contains(list, v) }
	checks := map[string]bool{}
	for _, v := range []string{"create", "edit", "delete"} {
		checks[v] = has(m.Actions, v)
	}
	for _, v := range crud.ExportFormats {
		checks[v] = has(m.Export, v)
	}
	title := "Modul baru"
	if old != nil {
		title = "Ubah modul " + old.Title
	}
	c.View("generator/form", map[string]any{"Title": title, "M": m, "Fields": fields, "Editing": old != nil, "Checks": checks,
		"Types": crud.FieldTypes, "RuleChoices": ruleChoices(), "Errors": errs})
}

func builder(c *core.Context, old *crud.CrudModule) {
	if !c.IsPost() {
		if old != nil {
			builderView(c, *old, old, nil)
			return
		}
		builderView(c, crud.CrudModule{Icon: "bi-table", Actions: []string{"create", "edit", "delete"}, Export: []string{"csv", "xlsx", "pdf"},
			Fields: []crud.CrudField{newField()}}, nil, nil)
		return
	}
	m, errs := readBuilder(c)
	if applyBuilderOp(&m, old, c.Post("op")) {
		builderView(c, m, old, nil)
		return
	}
	m.Fields = slices.DeleteFunc(m.Fields, func(f crud.CrudField) bool { return f.Name == "" && f.Label == "" })
	if len(errs) == 0 {
		candidate := cloneModule(m)
		errs = crud.CheckModule(c.DB, &candidate, old)
	}
	if len(errs) == 0 {
		var err error
		if old == nil {
			err = crud.CreateModule(c.DB, cloneModule(m))
		} else {
			err = crud.UpdateModule(c.DB, *old, cloneModule(m))
		}
		if err != nil {
			errs = []string{err.Error()}
		}
	}
	if len(errs) > 0 {
		c.Status(422)
		if old != nil {
			m.Slug, m.Table = old.Slug, old.Table
		}
		builderView(c, m, old, errs)
		return
	}
	slug := m.Slug
	if old != nil {
		slug = old.Slug
	}
	var names []string
	for _, f := range m.Fields {
		names = append(names, f.Name+":"+f.Type)
	}
	if old == nil {
		application.LogCreate(c, "module", slug, m.Title, map[string]any{"fields": names, "export": m.Export})
	} else {
		var before []string
		for _, f := range old.Fields {
			before = append(before, f.Name+":"+f.Type)
		}
		application.LogUpdate(c, "module", slug, m.Title, map[string]any{"title": old.Title, "fields": before}, map[string]any{"title": m.Title, "fields": names})
	}
	c.Session.SetFlashdata("success", "Modul disimpan.")
	c.Redirect("admin/c/" + slug)
}

// cloneModule menyalin definisi agar perapian tidak mengubah isi form asal.
func cloneModule(m crud.CrudModule) crud.CrudModule {
	m.Actions, m.Export = slices.Clone(m.Actions), slices.Clone(m.Export)
	m.Fields = slices.Clone(m.Fields)
	for i, f := range m.Fields {
		f.Rules = slices.Clone(f.Rules)
		if f.Options != nil {
			o := *f.Options
			o.Items = slices.Clone(o.Items)
			f.Options = &o
		}
		if f.Upload != nil {
			u := *f.Upload
			u.Types = slices.Clone(u.Types)
			f.Upload = &u
		}
		m.Fields[i] = f
	}
	return m
}

func generator(c *core.Context) {
	mods := crud.Modules(c)
	c.View("generator/index", map[string]any{"Title": "CRUD generator", "Modules": mods, "CanCode": canWriteCode(c),
		"Written": writtenCode(mods), "CodeDir": CodeDir})
}

func generatorCreate(c *core.Context) { builder(c, nil) }

func foundModule(c *core.Context) *crud.CrudModule {
	for _, m := range crud.Modules(c) {
		if m.Slug == c.Arg(0) {
			return &m
		}
	}
	c.Abort(404, "Modul tidak ditemukan.")
	return nil
}

func generatorEdit(c *core.Context) {
	old := foundModule(c)
	if old == nil {
		return
	}
	if why := old.Unsupported(); why != "" {
		c.Abort(501, "Modul ini tidak bisa diubah di Go: "+why+".")
		return
	}
	builder(c, old)
}

// generatorDelete menghapus modul beserta tabel dan file unggahannya; konfirmasi dengan mengetik key.
func generatorDelete(c *core.Context) {
	if !application.MustPost(c) {
		return
	}
	m := foundModule(c)
	if m == nil {
		return
	}
	if c.Post("confirm") != m.Slug {
		c.Session.SetFlashdata("error", "Ketik key modul untuk konfirmasi hapus.")
		c.Redirect("admin/generator")
		return
	}
	c.Check(crud.DeleteModule(c.DB, *m))
	if err := os.RemoveAll(filepath.Join(c.App.UploadPath, "crud", m.Slug)); err != nil {
		c.Session.SetFlashdata("error", "Modul dihapus, tetapi file unggahannya gagal dibersihkan.")
	}
	application.LogDelete(c, "module", m.Slug, m.Title, map[string]any{"table": m.Table})
	c.Session.SetFlashdata("success", "Modul dihapus.")
	c.Redirect("admin/generator")
}

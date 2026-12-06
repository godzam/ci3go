package crud

import (
	"encoding/json"
	"errors"
	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/system/core"
	db "github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/helpers"
	"github.com/godzam/ci3go/system/libraries"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Format JSON definisi sama dengan App\Crud\Definition di versi PHP, sehingga
// modul yang dibuat di satu aplikasi bisa dipakai di aplikasi lainnya.
type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type Options struct {
	Mode        string   `json:"mode"`
	Items       []Option `json:"items,omitempty"`
	Table       string   `json:"table,omitempty"`
	ValueColumn string   `json:"value_column,omitempty"`
	LabelColumn string   `json:"label_column,omitempty"`
}

type UploadSpec struct {
	MaxKB    int      `json:"max_kb"`
	Types    []string `json:"types"`
	MaxWidth int      `json:"max_width"`
	Quality  int      `json:"quality,omitempty"`
}

type Rule struct {
	Rule    string `json:"rule"`
	Param   string `json:"param"`
	Message string `json:"message"`
}

type CrudField struct {
	Name      string      `json:"name"`
	Label     string      `json:"label"`
	Type      string      `json:"type"`
	Required  bool        `json:"required"`
	Unique    bool        `json:"unique"`
	List      bool        `json:"list"`
	Help      string      `json:"help"`
	MaxLength int         `json:"maxlength,omitempty"`
	Integer   bool        `json:"integer,omitempty"`
	Min       *float64    `json:"min,omitempty"`
	Max       *float64    `json:"max,omitempty"`
	MinLength int         `json:"min_length,omitempty"`
	Options   *Options    `json:"options,omitempty"`
	Upload    *UploadSpec `json:"upload,omitempty"`
	Rules     []Rule      `json:"rules"`
	Search    bool        `json:"search"`
}

// MarshalJSON menulis kunci yang sama persis dengan versi PHP untuk tiap tipe.
func (f CrudField) MarshalJSON() ([]byte, error) {
	rules := f.Rules
	if rules == nil {
		rules = []Rule{}
	}
	m := map[string]any{"name": f.Name, "label": f.Label, "type": f.Type, "required": f.Required,
		"unique": f.Unique, "list": f.List, "help": f.Help, "rules": rules, "search": f.Search}
	switch f.Type {
	case "text", "textarea":
		m["maxlength"] = f.MaxLength
	case "number":
		m["integer"], m["min"], m["max"] = f.Integer, f.Min, f.Max
	case "password":
		m["min_length"] = f.MinLength
	}
	if f.Options != nil {
		m["options"] = f.Options
	}
	if f.Upload != nil {
		m["upload"] = f.Upload
	}
	return json.Marshal(m)
}

type CrudModule struct {
	Slug    string      `json:"slug"`
	Table   string      `json:"table"`
	Title   string      `json:"title"`
	Icon    string      `json:"icon"`
	Actions []string    `json:"actions"`
	Export  []string    `json:"export"`
	Fields  []CrudField `json:"fields"`
}

const (
	MaxFields  = 40
	maxOptions = 100
	MaxRules   = 10
)

var (
	slugRule       = regexp.MustCompile(`^[a-z][a-z0-9_]{1,29}$`)
	tableRule      = regexp.MustCompile(`^[a-z][a-z0-9_]{1,59}$`)
	identRule      = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	columnRule     = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
	iconRule       = regexp.MustCompile(`^bi-[a-z0-9-]{1,60}$`)
	extRule        = regexp.MustCompile(`^[a-z0-9]{1,10}$`)
	reservedSlugs  = strings.Fields("users roles settings generator dashboard auth login logout register admin crud security audit example console health welcome api assets uploads system menus pages page install")
	reservedTables = strings.Fields("users roles role_permissions settings migrations ci_sessions ci3go_store crud_modules login_locks audit_logs user_tokens menus pages")
	secretTables   = strings.Fields("settings migrations ci_sessions ci3go_store login_locks audit_logs user_tokens")
	secretColumns  = regexp.MustCompile(`(?i)(pass|secret|token|hash|google_sub|api_?key)`)
	FieldTypes     = strings.Fields("text textarea number email date password select radio multiselect image file")
	columnTypes    = strings.Fields("id created_at updated_at csrf_token")
	ExportFormats  = strings.Fields("csv pdf xlsx")
	imageExts      = strings.Fields("jpg jpeg png webp gif")
	dangerousExts  = libraries.DangerousExts
)

func HasOptions(t string) bool { return t == "select" || t == "radio" || t == "multiselect" }

func IsUpload(t string) bool { return t == "image" || t == "file" }

func searchable(t string) bool {
	return slices.Contains([]string{"text", "textarea", "number", "email", "date"}, t)
}

func (m CrudModule) has(action string) bool {
	return m.Actions == nil || slices.Contains(m.Actions, action)
}

func (m CrudModule) permissions() []string {
	out := []string{m.Slug + ".view"}
	for _, a := range []string{"create", "edit", "delete"} {
		if m.has(a) {
			out = append(out, m.Slug+"."+a)
		}
	}
	if len(m.Export) > 0 {
		out = append(out, m.Slug+".export")
	}
	return out
}

// Unsupported menjelaskan fitur modul (mis. aturan khusus yang hanya ada di
// PHP) yang belum didaftarkan di Go; modul seperti itu hanya bisa dibaca.
func (m CrudModule) Unsupported() string {
	for _, f := range m.Fields {
		if !slices.Contains(FieldTypes, f.Type) {
			return "kolom " + f.Label + " bertipe " + f.Type
		}
		for _, r := range f.Rules {
			if !knownRule(r) {
				return `kolom ` + f.Label + ` memakai aturan "` + r.Rule + `" yang belum didaftarkan di Go (application.RegisterRule)`
			}
		}
		if IsUpload(f.Type) && f.Upload == nil {
			return "kolom " + f.Label + " tanpa pengaturan upload"
		}
	}
	return ""
}

func Modules(c *core.Context) []CrudModule {
	if m, ok := c.Cache["modules"].([]CrudModule); ok {
		return m
	}
	rows, err := c.DB.New().OrderBy("id").Get("crud_modules")
	if err != nil {
		return nil
	}
	var out []CrudModule
	for _, r := range rows {
		var m CrudModule
		if json.Unmarshal([]byte(r.String("definition")), &m) != nil || !slugRule.MatchString(m.Slug) ||
			m.Slug != r.String("slug") || slices.Contains(reservedTables, m.Table) || !tableRule.MatchString(m.Table) {
			continue
		}
		out = append(out, m)
	}
	application.CacheSet(c, "modules", out)
	return out
}

func visibleModules(c *core.Context) []CrudModule {
	var out []CrudModule
	for _, m := range Modules(c) {
		if application.Can(c, m.Slug+".view") {
			out = append(out, m)
		}
	}
	return out
}

func column(f CrudField) db.Field {
	out := db.Field{Name: f.Name, Type: "VARCHAR", Constraint: "255", Null: true}
	switch f.Type {
	case "textarea", "multiselect":
		out.Type, out.Constraint = "TEXT", ""
	case "number":
		if f.Integer {
			out.Type, out.Constraint = "BIGINT", ""
		} else {
			out.Type, out.Constraint = "DECIMAL", "15,2"
		}
	case "date":
		out.Type, out.Constraint = "DATE", ""
	case "email", "select", "radio":
		out.Constraint = "190"
	}
	return out
}

func hasControl(s string) bool { return strings.IndexFunc(s, unicode.IsControl) >= 0 }

func checkOptions(d *db.DB, f *CrudField) []string {
	o := f.Options
	if o == nil {
		return []string{f.Name + ": butuh pilihan."}
	}
	if o.Mode == "table" {
		if !identRule.MatchString(o.Table) || !identRule.MatchString(o.ValueColumn) || !identRule.MatchString(o.LabelColumn) {
			return []string{f.Name + ": nama tabel/kolom pilihan tidak valid."}
		}
		if slices.Contains(secretTables, o.Table) || secretColumns.MatchString(o.ValueColumn+" "+o.LabelColumn) {
			return []string{f.Name + ": tabel atau kolom itu tidak boleh dijadikan pilihan."}
		}
		if !d.FieldExists(o.ValueColumn, o.Table) || !d.FieldExists(o.LabelColumn, o.Table) {
			return []string{f.Name + ": tabel atau kolom pilihan tidak ditemukan."}
		}
		o.Items = nil
		return nil
	}
	o.Mode, o.Table, o.ValueColumn, o.LabelColumn = "static", "", "", ""
	seen := map[string]bool{}
	var items []Option
	for _, i := range o.Items {
		v, l := strings.TrimSpace(i.Value), strings.TrimSpace(i.Label)
		if v == "" && l == "" {
			continue
		}
		if v == "" {
			v = l
		}
		if l == "" {
			l = v
		}
		if utf8.RuneCountInString(v) > 100 || utf8.RuneCountInString(l) > 100 || hasControl(v+l) || seen[v] {
			return []string{f.Name + ": pilihan harus unik dan maksimal 100 karakter."}
		}
		seen[v] = true
		items = append(items, Option{v, l})
	}
	o.Items = items
	if len(items) == 0 || len(items) > maxOptions {
		return []string{f.Name + ": isi 1 sampai 100 pilihan."}
	}
	return nil
}

func checkUploadSpec(f *CrudField) []string {
	image := f.Type == "image"
	if f.Upload == nil {
		f.Upload = &UploadSpec{}
		if image {
			f.Upload.MaxWidth = 1600
		}
	}
	u := f.Upload
	var errs []string
	if u.MaxKB == 0 {
		u.MaxKB = 5120
		if image {
			u.MaxKB = 2048
		}
	}
	if u.MaxKB < 1 || u.MaxKB > 51200 {
		errs = append(errs, f.Name+": ukuran maksimum 1 sampai 51200 KB.")
	}
	if len(u.Types) == 0 {
		u.Types = strings.Fields("pdf doc docx xls xlsx csv txt zip")
		if image {
			u.Types = strings.Fields("jpg jpeg png webp")
		}
	}
	var clean []string
	for _, e := range u.Types {
		e = strings.TrimLeft(strings.ToLower(strings.TrimSpace(e)), ".")
		switch {
		case e == "":
			continue
		case !extRule.MatchString(e):
			errs = append(errs, f.Name+": ekstensi hanya huruf/angka.")
		case slices.Contains(dangerousExts, e):
			errs = append(errs, f.Name+": ."+e+" bisa menjalankan kode dan tidak diizinkan.")
		case image && !slices.Contains(imageExts, e):
			errs = append(errs, f.Name+": gambar hanya "+strings.Join(imageExts, ", ")+".")
		}
		if !slices.Contains(clean, e) {
			clean = append(clean, e)
		}
	}
	u.Types = clean
	if len(clean) == 0 {
		errs = append(errs, f.Name+": izinkan minimal satu jenis file.")
	}
	if !image {
		u.MaxWidth, u.Quality = 0, 0
		return errs
	}
	if u.MaxWidth != 0 && (u.MaxWidth < 100 || u.MaxWidth > 8000) {
		errs = append(errs, f.Name+": lebar maksimum 100-8000 px (0 = asli).")
	}
	if u.Quality == 0 {
		u.Quality = 80
	}
	if u.Quality < 30 || u.Quality > 100 {
		errs = append(errs, f.Name+": kualitas 30-100.")
	}
	return errs
}

// checkModule merapikan definisi dan mengembalikan daftar kesalahan.
// old != nil berarti mengubah modul yang sudah ada.
// CheckSpec memeriksa definisi yang akan dijadikan kode Go: aturannya sama dengan
// modul baru, tetapi tabelnya boleh sudah ada (mis. dari modul dinamis yang dilepas).
func CheckSpec(d *db.DB, m *CrudModule) []string {
	var errs []string
	if m.Table == "" {
		m.Table = m.Slug
	}
	if !slugRule.MatchString(m.Slug) || slices.Contains(reservedSlugs, m.Slug) || slices.Contains(application.BuiltinPermissions(), m.Slug+".view") {
		errs = append(errs, "Key modul tidak valid atau bentrok dengan modul bawaan (2-30 huruf kecil, angka, _).")
	}
	if !tableRule.MatchString(m.Table) || slices.Contains(reservedTables, m.Table) {
		errs = append(errs, "Nama tabel tidak valid.")
	}
	old := *m
	return append(errs, CheckModule(d, m, &old)...)
}

func CheckModule(d *db.DB, m *CrudModule, old *CrudModule) []string {
	var errs []string
	if old == nil {
		if m.Table == "" {
			m.Table = m.Slug
		}
		if !slugRule.MatchString(m.Slug) || slices.Contains(reservedSlugs, m.Slug) || slices.Contains(application.BuiltinPermissions(), m.Slug+".view") {
			errs = append(errs, "Key modul tidak valid atau sudah dipakai (2-30 huruf kecil, angka, _).")
		} else if n, err := d.Where("slug", m.Slug).CountAllResults("crud_modules"); err != nil || n > 0 {
			errs = append(errs, "Key modul sudah dipakai.")
		}
		if !tableRule.MatchString(m.Table) || slices.Contains(reservedTables, m.Table) || d.TableExists(m.Table) {
			errs = append(errs, "Nama tabel tidak valid atau sudah ada.")
		}
	} else {
		m.Slug, m.Table = old.Slug, old.Table
	}
	m.Title = strings.TrimSpace(m.Title)
	if m.Title == "" || utf8.RuneCountInString(m.Title) > 60 {
		errs = append(errs, "Judul wajib diisi (maks. 60).")
	}
	if m.Icon == "" {
		m.Icon = "bi-table"
	}
	if !iconRule.MatchString(m.Icon) {
		errs = append(errs, "Ikon harus kelas Bootstrap Icons, mis. bi-box-seam.")
	}
	if m.Actions == nil {
		m.Actions = []string{"create", "edit", "delete"}
	}
	m.Actions = slices.DeleteFunc(m.Actions, func(a string) bool { return a != "create" && a != "edit" && a != "delete" })
	export := []string{}
	for _, f := range ExportFormats {
		if slices.Contains(m.Export, f) {
			export = append(export, f)
		}
	}
	m.Export = export
	if len(m.Fields) == 0 || len(m.Fields) > MaxFields {
		errs = append(errs, "Isi 1 sampai 40 kolom.")
	}
	previous := map[string]CrudField{}
	if old != nil {
		for _, f := range old.Fields {
			previous[f.Name] = f
		}
	}
	var names []string
	for _, f := range m.Fields {
		names = append(names, f.Name)
	}
	seen := map[string]bool{}
	for i := range m.Fields {
		f := &m.Fields[i]
		was, existed := previous[f.Name]
		if !columnRule.MatchString(f.Name) || (!existed && slices.Contains(columnTypes, f.Name)) {
			errs = append(errs, `Nama kolom tidak valid: "`+f.Name+`".`)
		}
		if seen[f.Name] {
			errs = append(errs, "Nama kolom ganda: "+f.Name+".")
		}
		seen[f.Name] = true
		if !slices.Contains(FieldTypes, f.Type) {
			errs = append(errs, f.Name+": tipe input tidak dikenal.")
			continue
		}
		if existed && was.Type != f.Type {
			errs = append(errs, f.Name+": tipe kolom lama tidak bisa diubah.")
		}
		f.Label = strings.TrimSpace(f.Label)
		if f.Label == "" {
			f.Label = helpers.Humanize(f.Name)
		}
		if utf8.RuneCountInString(f.Label) > 60 {
			errs = append(errs, f.Name+": label maksimal 60.")
		}
		if utf8.RuneCountInString(f.Help) > 200 {
			f.Help = string([]rune(f.Help)[:200])
		}
		f.Unique = f.Unique && (f.Type == "text" || f.Type == "number" || f.Type == "email")
		f.List = f.List && f.Type != "password"
		f.Search = f.List && searchable(f.Type)
		if f.Type == "text" || f.Type == "textarea" {
			limit := 255
			if f.Type == "textarea" {
				limit = 10000
			}
			if f.MaxLength < 1 || f.MaxLength > limit {
				f.MaxLength = limit
			}
		} else {
			f.MaxLength = 0
		}
		if f.Type == "number" {
			if existed && was.Integer != f.Integer {
				errs = append(errs, f.Name+": bulat/desimal tidak bisa diubah.")
			}
			if f.Min != nil && f.Max != nil && *f.Min > *f.Max {
				errs = append(errs, f.Name+": minimum lebih besar dari maksimum.")
			}
		} else {
			f.Integer, f.Min, f.Max = false, nil, nil
		}
		if f.Type == "password" {
			if f.MinLength == 0 {
				f.MinLength = 8
			}
			f.MinLength = min(max(f.MinLength, 4), 64)
		} else {
			f.MinLength = 0
		}
		if HasOptions(f.Type) {
			errs = append(errs, checkOptions(d, f)...)
		} else {
			f.Options = nil
		}
		if IsUpload(f.Type) {
			errs = append(errs, checkUploadSpec(f)...)
		} else {
			f.Upload = nil
		}
		rules, e := checkRules(*f, names)
		f.Rules = rules
		errs = append(errs, e...)
	}
	if old != nil {
		for _, f := range old.Fields {
			if !seen[f.Name] {
				errs = append(errs, `Kolom lama "`+f.Name+`" tidak bisa dibuang (datanya akan hilang).`)
			}
		}
	}
	return errs
}

func grantModule(tx *db.DB, permissions []string) error {
	return application.Grant(tx, "admin", permissions...)
}

func definitionRow(m CrudModule) (db.Row, error) {
	b, err := json.Marshal(m)
	return db.Row{"title": m.Title, "icon": m.Icon, "definition": string(b), "updated_at": helpers.Now()}, err
}

// CreateModule membuat tabel, menyimpan definisi, dan memberi izin ke role admin.
func CreateModule(d *db.DB, m CrudModule) error {
	if errs := CheckModule(d, &m, nil); len(errs) > 0 {
		return errors.New(strings.Join(errs, " "))
	}
	fields := []db.Field{application.ID()}
	for _, f := range m.Fields {
		fields = append(fields, column(f))
	}
	row, err := definitionRow(m)
	if err != nil {
		return err
	}
	if err := d.CreateTable(m.Table, append(fields, application.Date("created_at"), application.Date("updated_at")), "id"); err != nil {
		return err
	}
	row["slug"], row["table_name"], row["created_at"] = m.Slug, m.Table, helpers.Now()
	err = d.Transaction(func(tx *db.DB) error {
		if _, err := tx.Insert("crud_modules", row); err != nil {
			return err
		}
		return grantModule(tx, m.permissions())
	})
	if err != nil {
		return errors.Join(err, d.DropTable(m.Table))
	}
	return nil
}

// UpdateModule menambah kolom baru dan menyelaraskan izin.
func UpdateModule(d *db.DB, old, m CrudModule) error {
	if errs := CheckModule(d, &m, &old); len(errs) > 0 {
		return errors.New(strings.Join(errs, " "))
	}
	known := map[string]bool{}
	for _, f := range old.Fields {
		known[f.Name] = true
	}
	for _, f := range m.Fields {
		if !known[f.Name] && !d.FieldExists(f.Name, m.Table) {
			if err := d.AddColumn(m.Table, column(f)); err != nil {
				return errors.New("Kolom " + strconv.Quote(f.Name) + " gagal ditambahkan: " + err.Error())
			}
		}
	}
	row, err := definitionRow(m)
	if err != nil {
		return err
	}
	return d.Transaction(func(tx *db.DB) error {
		if _, err := tx.Where("slug", m.Slug).Update("crud_modules", row); err != nil {
			return err
		}
		before, after := old.permissions(), m.permissions()
		for _, p := range before {
			if !slices.Contains(after, p) {
				if _, err := tx.Where("permission", p).Delete("role_permissions"); err != nil {
					return err
				}
			}
		}
		return grantModule(tx, slices.DeleteFunc(after, func(p string) bool { return slices.Contains(before, p) }))
	})
}

// DeleteModule menghapus tabel (beserta datanya), izin, dan definisi.
func DeleteModule(d *db.DB, m CrudModule) error {
	if slices.Contains(reservedTables, m.Table) {
		return errors.New("tabel sistem tidak bisa dihapus")
	}
	if err := d.DropTable(m.Table); err != nil {
		return err
	}
	return d.Transaction(func(tx *db.DB) error {
		for _, a := range []string{"view", "create", "edit", "delete", "export"} {
			if _, err := tx.Where("permission", m.Slug+"."+a).Delete("role_permissions"); err != nil {
				return err
			}
		}
		_, err := tx.Where("slug", m.Slug).Delete("crud_modules")
		return err
	})
}

// Load membaca definisi modul dinamis dari database; nil bila tidak ada.
func Load(d *db.DB, slug string) (*CrudModule, error) {
	r, err := d.Where("slug", slug).Row("crud_modules")
	if err != nil || r == nil {
		return nil, err
	}
	var m CrudModule
	if err := json.Unmarshal([]byte(r.String("definition")), &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// Release melepas definisi dinamis tanpa menyentuh tabel, izin, dan datanya.
// Dipakai setelah modul dijadikan kode Go, supaya tidak ada dua modul sama.
func Release(d *db.DB, slug string) error {
	_, err := d.Where("slug", slug).Delete("crud_modules")
	return err
}

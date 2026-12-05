package application

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/godzam/ci3go/system/core"
	db "github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/helpers"
	"github.com/godzam/ci3go/system/libraries"
)

// Format JSON definisi sama dengan App\Crud\Definition di versi PHP.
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

type CrudField struct {
	Name      string            `json:"name"`
	Label     string            `json:"label"`
	Type      string            `json:"type"`
	Required  bool              `json:"required"`
	Unique    bool              `json:"unique"`
	List      bool              `json:"list"`
	Help      string            `json:"help"`
	MaxLength int               `json:"maxlength,omitempty"`
	Integer   bool              `json:"integer,omitempty"`
	Min       *float64          `json:"min,omitempty"`
	Max       *float64          `json:"max,omitempty"`
	MinLength int               `json:"min_length,omitempty"`
	Options   *Options          `json:"options,omitempty"`
	Rules     []json.RawMessage `json:"rules"`
	Search    bool              `json:"search"`
}

type Module struct {
	Slug    string      `json:"slug"`
	Table   string      `json:"table"`
	Title   string      `json:"title"`
	Icon    string      `json:"icon"`
	Actions []string    `json:"actions"`
	Export  []string    `json:"export"`
	Fields  []CrudField `json:"fields"`
}

var (
	slugRule       = regexp.MustCompile(`^[a-z][a-z0-9_]{1,29}$`)
	columnRule     = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
	reservedSlugs  = strings.Fields("users roles settings generator dashboard auth login logout register admin crud security audit example console health welcome api assets uploads system")
	reservedTables = strings.Fields("users roles role_permissions settings migrations ci_sessions ci3go_store crud_modules login_locks audit_logs user_tokens menus pages")
	fieldTypes     = strings.Fields("text textarea number email date password select radio multiselect")
	columnTypes    = []string{"id", "created_at", "updated_at"}
)

func (m Module) has(action string) bool {
	return m.Actions == nil || slices.Contains(m.Actions, action)
}

func (m Module) permissions() []string {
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

// Unsupported menjelaskan fitur modul PHP yang belum ada di Go; modul seperti itu hanya bisa dibaca.
func (m Module) Unsupported() string {
	for _, f := range m.Fields {
		if !slices.Contains(fieldTypes, f.Type) {
			return "kolom " + f.Label + " bertipe " + f.Type
		}
		if len(f.Rules) > 0 {
			return "kolom " + f.Label + " memakai aturan validasi tambahan"
		}
	}
	return ""
}

func modules(c *core.Context) []Module {
	rows, err := c.DB.New().OrderBy("id").Get("crud_modules")
	if err != nil {
		return nil
	}
	var out []Module
	for _, r := range rows {
		var m Module
		if json.Unmarshal([]byte(r.String("definition")), &m) != nil || !slugRule.MatchString(m.Slug) ||
			m.Slug != r.String("slug") || slices.Contains(reservedSlugs, m.Slug) || slices.Contains(reservedTables, m.Table) {
			continue
		}
		out = append(out, m)
	}
	return out
}

func visibleModules(c *core.Context) []Module {
	var out []Module
	for _, m := range modules(c) {
		if Can(c, m.Slug+".view") {
			out = append(out, m)
		}
	}
	return out
}

// moduleFor memeriksa modul, izin, dan apakah aksinya tersedia. Mengembalikan nil bila sudah ditolak.
func moduleFor(c *core.Context, action string) *Module {
	for _, m := range modules(c) {
		if m.Slug != c.Arg(0) {
			continue
		}
		if (action != "view" && action != "export" && !m.has(action)) || (action == "export" && !slices.Contains(m.Export, "csv")) {
			break
		}
		if !Can(c, m.Slug+".view") || !Can(c, m.Slug+"."+action) {
			c.Abort(403, "Anda tidak punya izin untuk halaman ini.")
			return nil
		}
		if why := m.Unsupported(); why != "" && action != "view" && action != "export" {
			c.Abort(501, "Belum didukung di Go: "+why+". Kelola modul ini lewat aplikasi PHP.")
			return nil
		}
		return &m
	}
	c.Abort(404, "Modul tidak ditemukan.")
	return nil
}

func display(f CrudField, r db.Row) string {
	v := r.String(f.Name)
	switch f.Type {
	case "password":
		return ""
	case "date":
		if len(v) > 10 {
			v = v[:10]
		}
	case "multiselect":
		var list []string
		if json.Unmarshal([]byte(v), &list) == nil {
			v = strings.Join(list, ", ")
		}
	}
	return v
}

type line struct {
	ID    string
	Cells []string
}

func records(c *core.Context, m *Module, limit, offset int) ([]string, []line, int64) {
	var heads []string
	var shown []CrudField
	cols := []string{"id"}
	for _, f := range m.Fields {
		if f.List && f.Type != "password" {
			shown, heads, cols = append(shown, f), append(heads, f.Label), append(cols, f.Name)
		}
	}
	q := c.DB.From(m.Table).Select(cols...)
	if s := c.Get("q"); s != "" {
		var search []string
		for _, f := range shown {
			if f.Search && (f.Type == "text" || f.Type == "textarea" || f.Type == "email") {
				search = append(search, f.Name)
			}
		}
		if len(search) > 0 {
			q.GroupStart()
			for i, name := range search {
				if i == 0 {
					q.Like(name, s)
				} else {
					q.OrLike(name, s)
				}
			}
			q.GroupEnd()
		}
	}
	total, err := q.CountAllResults()
	c.Check(err)
	rows, err := q.OrderBy("id", "desc").Limit(limit, offset).Get()
	c.Check(err)
	out := []line{}
	for _, r := range rows {
		l := line{ID: r.String("id")}
		for _, f := range shown {
			l.Cells = append(l.Cells, display(f, r))
		}
		out = append(out, l)
	}
	return heads, out, total
}

func crudIndex(c *core.Context) {
	m := moduleFor(c, "view")
	if m == nil {
		return
	}
	page, _ := strconv.Atoi(c.Get("page"))
	page = min(max(page, 1), 1_000_000)
	heads, rows, total := records(c, m, perPage, (page-1)*perPage)
	ok := m.Unsupported() == ""
	c.View("crud/index", map[string]any{"M": m, "Heads": heads, "Rows": rows, "Why": m.Unsupported(),
		"Create": ok && m.has("create") && Can(c, m.Slug+".create"), "Edit": ok && m.has("edit") && Can(c, m.Slug+".edit"),
		"Delete": ok && m.has("delete") && Can(c, m.Slug+".delete"), "CSV": slices.Contains(m.Export, "csv") && Can(c, m.Slug+".export"),
		"Pages": htmlSafe(libraries.Pagination(c.SiteURL("admin/c/"+m.Slug), int(total), perPage, page))})
}

func choices(c *core.Context, f CrudField) []Option {
	if f.Options == nil {
		return nil
	}
	if f.Options.Mode != "table" {
		return f.Options.Items
	}
	if slices.Contains(reservedTables, f.Options.Table) && f.Options.Table != "users" && f.Options.Table != "roles" {
		return nil
	}
	if strings.Contains(f.Options.ValueColumn+f.Options.LabelColumn, "password") {
		return nil
	}
	rows, err := c.DB.From(f.Options.Table).Select(f.Options.ValueColumn+" AS v", f.Options.LabelColumn+" AS l").
		OrderBy(f.Options.LabelColumn).Limit(500).Get()
	c.Check(err)
	var out []Option
	for _, r := range rows {
		out = append(out, Option{r.String("v"), r.String("l")})
	}
	return out
}

// checkValue memvalidasi satu field; nilai nil disimpan sebagai NULL.
func checkValue(f CrudField, raw []string, allowed []Option) (any, string) {
	has := func(v string) bool { return slices.ContainsFunc(allowed, func(o Option) bool { return o.Value == v }) }
	if f.Type == "multiselect" {
		for _, v := range raw {
			if !has(v) {
				return nil, "berisi pilihan yang tidak valid."
			}
		}
		if len(raw) == 0 {
			if f.Required {
				return nil, "wajib diisi."
			}
			return nil, ""
		}
		b, err := json.Marshal(raw)
		if err != nil {
			return nil, "tidak valid."
		}
		return string(b), ""
	}
	v := ""
	if len(raw) > 0 {
		v = raw[0]
	}
	if f.Type != "password" {
		v = strings.TrimSpace(v)
	}
	if v == "" {
		if f.Required {
			return nil, "wajib diisi."
		}
		return nil, ""
	}
	switch f.Type {
	case "text", "textarea":
		limit := f.MaxLength
		if limit == 0 {
			limit = 255
		}
		if utf8.RuneCountInString(v) > limit {
			return nil, "terlalu panjang."
		}
	case "email":
		check := libraries.NewValidation(nil, func(string) string { return v }).SetRules("e", "e", "valid_email|max_length[190]")
		if ok, err := check.Run(); err != nil || !ok {
			return nil, "bukan email yang valid."
		}
	case "number":
		n, err := strconv.ParseFloat(v, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || math.Abs(n) >= 1e13 || (f.Integer && n != math.Trunc(n)) {
			return nil, "bukan angka yang valid."
		}
		if (f.Min != nil && n < *f.Min) || (f.Max != nil && n > *f.Max) {
			return nil, "di luar batas."
		}
		if f.Integer {
			return int64(n), ""
		}
	case "date":
		if _, err := time.Parse("2006-01-02", v); err != nil {
			return nil, "bukan tanggal yang valid."
		}
	case "select", "radio":
		if !has(v) {
			return nil, "bukan pilihan yang valid."
		}
	case "password":
		if utf8.RuneCountInString(v) < max(f.MinLength, 4) || len(v) > 72 {
			return nil, "panjang password tidak sesuai."
		}
		h, err := helpers.PasswordHash(v)
		if err != nil {
			return nil, "tidak bisa diproses."
		}
		return h, ""
	}
	return v, ""
}

type input struct {
	F        CrudField
	Value    string
	Choices  []Option
	Selected map[string]bool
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
		r, err := c.DB.Where("id", id).Row(m.Table)
		c.Check(err)
		if r == nil {
			c.Abort(404, "Data tidak ditemukan.")
			return
		}
		record = r
	}
	var inputs []input
	var errs []string
	data := db.Row{}
	for _, f := range m.Fields {
		allowed := choices(c, f)
		in := input{F: f, Choices: allowed, Selected: map[string]bool{}}
		current := []string{display(f, record)}
		if f.Type == "multiselect" {
			current = nil
			_ = json.Unmarshal([]byte(record.String(f.Name)), &current) // kosong = tidak ada pilihan
		}
		if c.IsPost() {
			current = c.R.PostForm[f.Name]
			keep := id != "" && f.Type == "password" && strings.Join(current, "") == ""
			if !keep {
				v, msg := checkValue(f, current, allowed)
				if msg == "" && f.Unique && v != nil {
					q := c.DB.Where(f.Name, v)
					if id != "" {
						q.Where("id !=", id)
					}
					n, err := q.CountAllResults(m.Table)
					c.Check(err)
					if n > 0 {
						msg = "sudah dipakai."
					}
				}
				if msg != "" {
					errs = append(errs, f.Label+" "+msg)
				}
				data[f.Name] = v
			}
		}
		for _, v := range current {
			in.Selected[v] = true
		}
		if len(current) > 0 && f.Type != "password" {
			in.Value = current[0]
		}
		inputs = append(inputs, in)
	}
	if c.IsPost() && len(errs) == 0 {
		data["updated_at"] = helpers.Now()
		if id == "" {
			data["created_at"] = helpers.Now()
			n, err := c.DB.New().InsertReturning(m.Table, data, "id")
			c.Check(err)
			audit(c, "create", m.Slug, strconv.FormatInt(n, 10), m.Title)
		} else {
			_, err := c.DB.Where("id", id).Update(m.Table, data)
			c.Check(err)
			audit(c, "update", m.Slug, id, m.Title)
		}
		c.Session.SetFlashdata("success", "Data disimpan.")
		c.Redirect("admin/c/" + m.Slug)
		return
	}
	if len(errs) > 0 {
		c.Status(422)
	}
	c.View("crud/form", map[string]any{"M": m, "Inputs": inputs, "Errors": errs})
}

func crudDelete(c *core.Context) {
	if !c.IsPost() {
		c.Abort(405, "Gunakan POST.")
		return
	}
	m := moduleFor(c, "delete")
	if m == nil {
		return
	}
	_, err := c.DB.Where("id", c.Arg(1)).Delete(m.Table)
	c.Check(err)
	audit(c, "delete", m.Slug, c.Arg(1), m.Title)
	c.Redirect("admin/c/" + m.Slug)
}

// safeCell mencegah sel dijalankan sebagai rumus oleh spreadsheet.
func safeCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		if _, err := strconv.ParseFloat(s, 64); err != nil {
			return "'" + s
		}
	}
	return s
}

func crudExport(c *core.Context) {
	m := moduleFor(c, "export")
	if m == nil {
		return
	}
	heads, rows, _ := records(c, m, 5000, 0)
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	write := func(cells []string) {
		safe := make([]string, len(cells))
		for i, v := range cells {
			safe[i] = safeCell(v)
		}
		c.Check(w.Write(safe))
	}
	write(heads)
	for _, r := range rows {
		write(r.Cells)
	}
	w.Flush()
	c.Check(w.Error())
	c.W.Header().Set("Content-Type", "text/csv; charset=utf-8")
	c.W.Header().Set("Content-Disposition", `attachment; filename="`+m.Slug+`.csv"`)
	c.Write(b.String())
}

func superOnly(next core.Handler) core.Handler {
	return requireLogin(func(c *core.Context) {
		if currentUser(c).String("role") != "super_admin" {
			c.Abort(403, "Khusus super admin.")
			return
		}
		next(c)
	})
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

// CreateModule membuat tabel, menyimpan definisi, dan memberi izin ke role admin.
func CreateModule(d *db.DB, m Module) error {
	if !slugRule.MatchString(m.Slug) || slices.Contains(reservedSlugs, m.Slug) || slices.Contains(Permissions, m.Slug+".view") {
		return errors.New("Key modul tidak valid atau sudah dipakai.")
	}
	if !slugRule.MatchString(m.Table) || slices.Contains(reservedTables, m.Table) || d.TableExists(m.Table) {
		return errors.New("Nama tabel tidak valid atau sudah ada.")
	}
	if strings.TrimSpace(m.Title) == "" || utf8.RuneCountInString(m.Title) > 60 || len(m.Fields) == 0 || len(m.Fields) > 40 {
		return errors.New("Judul (maks. 60) dan minimal satu kolom wajib diisi.")
	}
	n, err := d.Where("slug", m.Slug).CountAllResults("crud_modules")
	if err != nil {
		return err
	}
	if n > 0 {
		return errors.New("Key modul sudah dipakai.")
	}
	fields := []db.Field{id()}
	seen := map[string]bool{}
	for _, f := range m.Fields {
		if !columnRule.MatchString(f.Name) || slices.Contains(columnTypes, f.Name) || seen[f.Name] ||
			!slices.Contains(fieldTypes, f.Type) || f.Label == "" || utf8.RuneCountInString(f.Label) > 60 {
			return errors.New("Kolom tidak valid: " + f.Name)
		}
		if (f.Type == "select" || f.Type == "radio" || f.Type == "multiselect") && (f.Options == nil || len(f.Options.Items) == 0) {
			return errors.New("Kolom " + f.Name + " butuh pilihan.")
		}
		seen[f.Name] = true
		fields = append(fields, column(f))
	}
	definition, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err := d.CreateTable(m.Table, append(fields, date("created_at"), date("updated_at")), "id"); err != nil {
		return err
	}
	err = d.Transaction(func(tx *db.DB) error {
		if _, err := tx.Insert("crud_modules", db.Row{"slug": m.Slug, "table_name": m.Table, "title": m.Title, "icon": m.Icon,
			"definition": string(definition), "created_at": helpers.Now(), "updated_at": helpers.Now()}); err != nil {
			return err
		}
		admin, err := tx.Where("slug", "admin").Row("roles")
		if err != nil || admin == nil {
			return err
		}
		for _, p := range m.permissions() {
			if _, err := tx.Insert("role_permissions", db.Row{"role_id": admin["id"], "permission": p}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return errors.Join(err, d.DropTable(m.Table))
	}
	return nil
}

const builderRows = 8

func generator(c *core.Context) {
	var message string
	if c.IsPost() {
		m := Module{Slug: strings.TrimSpace(c.Post("slug")), Title: strings.TrimSpace(c.Post("title")), Icon: "bi-table",
			Actions: []string{"create", "edit", "delete"}, Export: []string{}}
		m.Table = m.Slug
		if c.Post("csv") != "" {
			m.Export = []string{"csv"}
		}
		for i := range builderRows {
			n := strconv.Itoa(i)
			name := strings.TrimSpace(c.Post("name" + n))
			if name == "" {
				continue
			}
			f := CrudField{Name: name, Label: strings.TrimSpace(c.Post("label" + n)), Type: c.Post("type" + n),
				Required: c.Post("required"+n) != "", List: c.Post("list"+n) != "" && c.Post("type"+n) != "password",
				Rules: []json.RawMessage{}}
			if f.Label == "" {
				f.Label = helpers.Humanize(name)
			}
			f.Unique = c.Post("unique"+n) != "" && (f.Type == "text" || f.Type == "number" || f.Type == "email")
			f.Search = f.List && slices.Contains([]string{"text", "textarea", "number", "email", "date"}, f.Type)
			switch f.Type {
			case "text":
				f.MaxLength = 255
			case "textarea":
				f.MaxLength = 10000
			case "password":
				f.MinLength = 8
			case "select", "radio", "multiselect":
				f.Options = &Options{Mode: "static"}
				for _, o := range strings.Split(c.Post("options"+n), ",") {
					if o = strings.TrimSpace(o); o != "" {
						f.Options.Items = append(f.Options.Items, Option{o, o})
					}
				}
			}
			m.Fields = append(m.Fields, f)
		}
		if err := CreateModule(c.DB, m); err != nil {
			message = err.Error()
			c.Status(422)
		} else {
			audit(c, "create", "generator", m.Slug, m.Title)
			c.Session.SetFlashdata("success", "Modul dibuat.")
			c.Redirect("admin/c/" + m.Slug)
			return
		}
	}
	rows := make([]int, builderRows)
	for i := range rows {
		rows[i] = i
	}
	c.View("generator/index", map[string]any{"Message": message, "Fields": rows, "Types": fieldTypes, "Modules": modules(c)})
}

// generatorDelete menghapus modul beserta tabelnya; harus dikonfirmasi dengan mengetik key.
func generatorDelete(c *core.Context) {
	if !c.IsPost() || c.Post("confirm") != c.Arg(0) {
		c.Abort(422, "Ketik key modul untuk konfirmasi hapus.")
		return
	}
	for _, m := range modules(c) {
		if m.Slug != c.Arg(0) {
			continue
		}
		if why := m.Unsupported(); why != "" {
			c.Abort(501, "Hapus modul ini lewat aplikasi PHP: "+why)
			return
		}
		c.Check(c.DB.DropTable(m.Table))
		_, err := c.DB.New().WhereIn("permission", []string{m.Slug + ".view", m.Slug + ".create", m.Slug + ".edit", m.Slug + ".delete", m.Slug + ".export"}).Delete("role_permissions")
		c.Check(err)
		_, err = c.DB.Where("slug", m.Slug).Delete("crud_modules")
		c.Check(err)
		audit(c, "delete", "generator", m.Slug, m.Title)
		c.Redirect("admin/generator")
		return
	}
	c.Abort(404, "Modul tidak ditemukan.")
}

// Package codegen menulis modul CRUD sebagai kode Go lengkap: model, controller,
// view, migrasi, izin RBAC, menu, dan tes, di application/modules/<slug>/.
//
// Hasilnya kode biasa: boleh diedit, dipindah ke aplikasi lain, atau dihapus
// dengan menghapus foldernya. Definisi masukannya sama dengan modul dinamis
// (crud.CrudModule, format JSON yang sama dengan versi PHP).
package codegen

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"text/template"
	"time"
	"unicode"

	"github.com/godzam/ci3go/application/modules/crud"
)

//go:embed templates/*.tmpl
var templates embed.FS

// Marker ada di baris pertama module.go hasil generator; tanpanya folder tidak
// akan ditimpa dan tidak ikut didaftarkan otomatis.
const Marker = "// ci3go:generated"

// Options mengatur penulisan.
type Options struct {
	Dir   string    // folder application/modules
	Force bool      // timpa modul hasil generator yang sudah ada
	Now   time.Time // dipakai untuk nomor versi migrasi (default: sekarang)
	// ModulePath = path module di go.mod (default: dibaca dari go.mod di atas Dir).
	ModulePath string
}

// Result = berkas yang ditulis dan catatan yang perlu dibaca pengguna.
type Result struct {
	Pkg   string
	Files []string
	Notes []string
}

var goKeywords = strings.Fields("break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var")

// Problems memeriksa hal yang khusus untuk kode Go: nama package/identifier,
// bentrok dengan modul lain, dan berkas yang akan tertimpa.
func Problems(m crud.CrudModule, o Options) []string {
	var errs []string
	if slices.Contains(goKeywords, m.Slug) || slices.Contains(goKeywords, "go"+m.Slug) {
		errs = append(errs, "Key \""+m.Slug+"\" kata kunci Go; pilih nama lain.")
	}
	if strings.Contains(m.Slug, "__") || strings.HasSuffix(m.Slug, "_") {
		errs = append(errs, "Key modul tidak boleh berakhir atau berisi dua garis bawah berurutan.")
	}
	if slices.Contains(strings.Fields("modules application codegen apptest core database helpers libraries session cache"), m.Slug) {
		errs = append(errs, "Key \""+m.Slug+"\" bentrok dengan nama package lain.")
	}
	seen := map[string]string{}
	for _, f := range m.Fields {
		g := goName(f.Name)
		if other, ok := seen[g]; ok {
			errs = append(errs, "Kolom "+f.Name+" dan "+other+" menjadi identifier Go yang sama ("+g+").")
		}
		seen[g] = f.Name
	}
	if mod := filepath.Join(o.Dir, m.Slug, "module.go"); fileExists(mod) {
		if !isGenerated(mod) {
			errs = append(errs, "Folder "+filepath.ToSlash(filepath.Join(o.Dir, m.Slug))+" sudah ada dan bukan hasil generator; tidak ditimpa.")
		} else if !o.Force {
			errs = append(errs, "Modul "+m.Slug+" sudah pernah ditulis; centang \"timpa\" untuk menulis ulang (perubahan manual akan hilang).")
		}
	} else if dirExists(filepath.Join(o.Dir, m.Slug)) {
		errs = append(errs, "Folder "+filepath.ToSlash(filepath.Join(o.Dir, m.Slug))+" sudah ada dan bukan modul hasil generator.")
	}
	return errs
}

func fileExists(p string) bool { st, err := os.Stat(p); return err == nil && !st.IsDir() }
func dirExists(p string) bool  { st, err := os.Stat(p); return err == nil && st.IsDir() }

func isGenerated(path string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	first, _, _ := strings.Cut(string(b), "\n")
	return strings.HasPrefix(first, Marker)
}

// Generate menulis modul ke Options.Dir/<slug>. Definisi harus sudah lolos
// crud.CheckSpec. Setelah itu panggil Registry agar modul ikut dikompilasi.
func Generate(m crud.CrudModule, o Options) (*Result, error) {
	if errs := Problems(m, o); len(errs) > 0 {
		return nil, errors.New(strings.Join(errs, " "))
	}
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	if o.ModulePath == "" {
		mod, err := ModulePath(o.Dir)
		if err != nil {
			return nil, err
		}
		o.ModulePath = mod
	}
	d := newData(m, o)
	files := map[string]string{
		"module.go":         "module.go.tmpl",
		"model.go":          "model.go.tmpl",
		"controller.go":     "controller.go.tmpl",
		"views/index.html":  "index.html.tmpl",
		"views/form.html":   "form.html.tmpl",
		m.Slug + "_test.go": "test.go.tmpl",
	}
	out := map[string][]byte{}
	for name, tpl := range files {
		src, err := render(tpl, d)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if strings.HasSuffix(name, ".go") {
			if src, err = tidy(name, src); err != nil {
				return nil, err
			}
		}
		out[name] = src
	}
	root := filepath.Join(o.Dir, m.Slug)
	if err := os.MkdirAll(filepath.Join(root, "views"), 0o755); err != nil {
		return nil, err
	}
	res := &Result{Pkg: m.Slug, Notes: d.Notes}
	var names []string
	for n := range out {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(n)), out[n], 0o644); err != nil {
			return nil, err
		}
		res.Files = append(res.Files, filepath.ToSlash(filepath.Join(root, n)))
	}
	return res, nil
}

func render(name string, d *Data) ([]byte, error) {
	t, err := template.New(name).Delims("<%", "%>").Funcs(funcs).ParseFS(templates, "templates/"+name)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	if err := t.ExecuteTemplate(&b, name, d); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// tidy membuang import yang tidak terpakai lalu memformat seperti gofmt.
func tidy(name string, src []byte) ([]byte, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("%s: kode hasil template tidak valid: %w\n%s", name, err, numbered(src))
	}
	used := map[string]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		if s, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := s.X.(*ast.Ident); ok {
				used[id.Name] = true
			}
		}
		return true
	})
	lines := strings.Split(string(src), "\n")
	var drop []int
	for _, im := range f.Imports {
		path, _ := strconv.Unquote(im.Path.Value)
		local := path[strings.LastIndex(path, "/")+1:]
		if im.Name != nil {
			local = im.Name.Name
		}
		if !used[local] {
			drop = append(drop, fset.Position(im.Pos()).Line-1)
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(drop)))
	for _, i := range drop {
		lines = append(lines[:i], lines[i+1:]...)
	}
	out, err := format.Source([]byte(strings.Join(lines, "\n")))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return out, nil
}

func numbered(src []byte) string {
	var b strings.Builder
	for i, l := range strings.Split(string(src), "\n") {
		fmt.Fprintf(&b, "%4d  %s\n", i+1, l)
	}
	return b.String()
}

// goName mengubah nama kolom menjadi identifier Go: nama_lengkap -> NamaLengkap.
func goName(s string) string {
	var b strings.Builder
	for _, p := range strings.Split(s, "_") {
		if p == "" {
			continue
		}
		switch p {
		case "id":
			b.WriteString("ID")
		case "url":
			b.WriteString("URL")
		default:
			r := []rune(p)
			r[0] = unicode.ToUpper(r[0])
			b.WriteString(string(r))
		}
	}
	return b.String()
}

// ModulePath membaca path module dari go.mod terdekat di atas dir.
func ModulePath(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for p := abs; ; p = filepath.Dir(p) {
		if b, err := os.ReadFile(filepath.Join(p, "go.mod")); err == nil {
			for _, l := range strings.Split(string(b), "\n") {
				if rest, ok := strings.CutPrefix(strings.TrimSpace(l), "module "); ok {
					return strings.Trim(strings.TrimSpace(rest), `"`), nil
				}
			}
			return "", errors.New("go.mod tanpa baris module")
		}
		if filepath.Dir(p) == p {
			return "", errors.New("go.mod tidak ditemukan di atas " + dir)
		}
	}
}

// Registry menulis ulang <dir>/generated.go: daftar semua folder modul hasil
// generator, supaya ikut dikompilasi dan dijalankan.
func Registry(dir string) error {
	mod, err := ModulePath(dir)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var pkgs []string
	for _, e := range entries {
		if e.IsDir() && isGenerated(filepath.Join(dir, e.Name(), "module.go")) {
			pkgs = append(pkgs, e.Name())
		}
	}
	sort.Strings(pkgs)
	var b strings.Builder
	b.WriteString("// Code generated by ci3go make:crud; DO NOT EDIT.\n\npackage modules\n\n")
	b.WriteString("import (\n\t\"" + mod + "/application\"\n")
	for _, p := range pkgs {
		b.WriteString("\t\"" + mod + "/application/modules/" + p + "\"\n")
	}
	b.WriteString(")\n\n// generated = modul hasil generator kode (make:crud). Ditulis ulang otomatis.\nfunc generated() []application.Module {\n")
	if len(pkgs) == 0 {
		b.WriteString("\treturn nil\n}\n")
	} else {
		b.WriteString("\treturn []application.Module{\n")
		for _, p := range pkgs {
			b.WriteString("\t\t" + p + ".Module(),\n")
		}
		b.WriteString("\t}\n}\n")
	}
	src, err := format.Source([]byte(b.String()))
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "generated.go"), src, 0o644)
}

// Remove menghapus folder modul hasil generator (hanya bila bertanda generator).
func Remove(dir, slug string) error {
	if !isGenerated(filepath.Join(dir, slug, "module.go")) {
		return errors.New("bukan modul hasil generator: " + slug)
	}
	if err := os.RemoveAll(filepath.Join(dir, slug)); err != nil {
		return err
	}
	return Registry(dir)
}

// Exists menyatakan apakah dir/<slug> sudah berisi modul hasil generator.
func Exists(dir, slug string) bool { return isGenerated(filepath.Join(dir, slug, "module.go")) }

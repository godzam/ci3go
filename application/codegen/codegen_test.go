package codegen_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/godzam/ci3go/application/codegen"
	"github.com/godzam/ci3go/application/modules/crud"
)

func f(name, label, typ string) crud.CrudField {
	return crud.CrudField{Name: name, Label: label, Type: typ, List: true}
}

// sink = modul dengan semua tipe kolom, aturan, dan aksi.
func sink() crud.CrudModule {
	min, max := 1.0, 500.0
	judul := f("judul", "Judul", "text")
	judul.Required, judul.Unique, judul.MaxLength = true, true, 120
	judul.Rules = []crud.Rule{{Rule: "min_length", Param: "3"}}
	harga := f("harga", "Harga", "number")
	harga.Required, harga.Min, harga.Max = true, &min, &max
	stok := f("stok", "Stok", "number")
	stok.Integer = true
	kategori := f("kategori", "Kategori", "select")
	kategori.Required = true
	kategori.Options = &crud.Options{Mode: "static", Items: []crud.Option{{Value: "a", Label: "Alfa"}, {Value: "b", Label: "Beta"}}}
	status := f("status", "Status", "radio")
	status.Options = &crud.Options{Mode: "static", Items: []crud.Option{{Value: "baru", Label: "Baru"}, {Value: "lama", Label: "Lama"}}}
	tag := f("tag", "Tag", "multiselect")
	tag.Options = &crud.Options{Mode: "static", Items: []crud.Option{{Value: "x", Label: "X"}, {Value: "y", Label: "Y"}}}
	telp := f("telp", "Telepon", "text")
	telp.Rules = []crud.Rule{{Rule: "phone_id"}}
	terbit := f("terbit", "Terbit", "date")
	terbit.Rules = []crud.Rule{{Rule: "not_in_past"}}
	cover := f("cover", "Cover", "image")
	cover.Upload = &crud.UploadSpec{MaxKB: 512, Types: []string{"jpg", "png"}, MaxWidth: 800, Quality: 80}
	berkas := f("berkas", "Berkas", "file")
	berkas.Upload = &crud.UploadSpec{MaxKB: 512, Types: []string{"pdf", "txt"}}
	pw := f("kunci", "Kunci", "password")
	pw.Required, pw.MinLength = true, 8
	mail := f("surel", "Surel", "email")
	catatan := f("catatan", "Catatan", "textarea")
	catatan.MaxLength = 500
	return crud.CrudModule{Slug: "zgensink", Table: "zgen_sink", Title: "Sink", Icon: "bi-box", Actions: []string{"create", "edit", "delete"},
		Export: []string{"csv", "xlsx", "pdf"},
		Fields: []crud.CrudField{judul, harga, stok, kategori, status, tag, telp, terbit, cover, berkas, pw, mail, catatan}}
}

func repo(t *testing.T) string {
	t.Helper()
	wd, _ := os.Getwd()
	return filepath.Join(wd, "..", "..")
}

func TestGenerateCompilesAndPasses(t *testing.T) {
	if testing.Short() {
		t.Skip("mengompilasi seluruh repo")
	}
	root := repo(t)
	dir := filepath.Join(root, "application", "modules")
	m := sink()
	if errs := crud.CheckSpec(nil, &m); len(errs) > 0 {
		t.Fatal(errs)
	}
	t.Cleanup(func() { _ = codegen.Remove(dir, m.Slug) })
	res, err := codegen.Generate(m, codegen.Options{Dir: dir, Force: true, Now: time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Files) != 6 {
		t.Fatalf("berkas: %v", res.Files)
	}
	// Registry sengaja tidak dipanggil: tes memakai file bersama (generated.go) yang ikut
	// dikompilasi paket lain bila `go test ./...` jalan paralel. Registry diuji terpisah.
	for _, args := range [][]string{{"vet", "./application/modules/" + m.Slug + "/"}, {"test", "-count=1", "./application/modules/" + m.Slug + "/"}} {
		cmd := exec.Command("go", args...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err != nil {
			src, _ := os.ReadFile(filepath.Join(dir, m.Slug, "controller.go"))
			t.Fatalf("go %s: %v\n%s\n%s", strings.Join(args, " "), err, out, firstLines(string(src), 0))
		}
	}
}

func firstLines(s string, n int) string {
	if n <= 0 {
		return ""
	}
	l := strings.Split(s, "\n")
	return strings.Join(l[:min(n, len(l))], "\n")
}

func TestProblems(t *testing.T) {
	m := sink()
	m.Slug = "type"
	if len(codegen.Problems(m, codegen.Options{Dir: t.TempDir()})) == 0 {
		t.Fatal("kata kunci Go harus ditolak")
	}
	m.Slug = "zgensink"
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "zgensink"), 0o755); err != nil {
		t.Fatal(err)
	}
	if len(codegen.Problems(m, codegen.Options{Dir: dir})) == 0 {
		t.Fatal("folder yang bukan hasil generator tidak boleh ditimpa")
	}
}

func TestRegistry(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "..", "go.mod"), []byte("module example.test/app\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := sink()
	if _, err := codegen.Generate(m, codegen.Options{Dir: dir}); err != nil {
		t.Fatal(err)
	}
	if err := codegen.Registry(dir); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "generated.go"))
	for _, want := range []string{`"example.test/app/application/modules/zgensink"`, "zgensink.Module(),"} {
		if !strings.Contains(string(b), want) {
			t.Fatalf("generated.go tanpa %s:\n%s", want, b)
		}
	}
	if !codegen.Exists(dir, m.Slug) {
		t.Fatal("Exists")
	}
	if err := codegen.Remove(dir, m.Slug); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(filepath.Join(dir, "generated.go"))
	if !strings.Contains(string(b), "return nil") {
		t.Fatalf("setelah Remove: %s", b)
	}
}

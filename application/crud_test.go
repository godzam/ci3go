package application_test

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"encoding/xml"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/godzam/ci3go/application/modules/crud"
	db "github.com/godzam/ci3go/system/database"
)

// upload mengirim form multipart; files: nama field -> {nama file, isi}.
func (b *browser) upload(page, path string, form url.Values, files map[string][2]string, status int, contains string) string {
	b.t.Helper()
	_, body := b.do("GET", page, nil)
	m := tokenRe.FindStringSubmatch(body)
	if m == nil {
		b.t.Fatalf("tidak ada token di %s: %s", page, body)
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	must(b.t, w.WriteField("csrf_token", m[1]))
	for k, vs := range form {
		for _, v := range vs {
			must(b.t, w.WriteField(k, v))
		}
	}
	for field, f := range files {
		part, err := w.CreateFormFile(field, f[0])
		must(b.t, err)
		_, err = part.Write([]byte(f[1]))
		must(b.t, err)
	}
	must(b.t, w.Close())
	req, _ := http.NewRequest("POST", b.url+path, &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	res, err := b.cl.Do(req)
	must(b.t, err)
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	if res.StatusCode != status || !strings.Contains(string(out), contains) {
		b.t.Fatalf("POST %s: dapat %d, mau %d (%q): %s", path, res.StatusCode, status, contains, out)
	}
	return string(out)
}

func picture(t *testing.T, format string, w, h int) string {
	var b bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	if format == "jpg" {
		must(t, jpeg.Encode(&b, img, nil))
	} else {
		must(t, png.Encode(&b, img))
	}
	return b.String()
}

func barangForm() url.Values {
	f := url.Values{"slug": {"barang"}, "title": {"Barang <1>"}, "icon": {"bi-box"}, "actions": {"create", "edit", "delete"},
		"export": {"csv", "xlsx", "pdf"}, "count": {"9"}, "op": {"save"}}
	field := func(i, name, kind string, extra ...string) {
		p := "f" + i + "_"
		f.Set(p+"name", name)
		f.Set(p+"type", kind)
		f.Set(p+"list", "1")
		for k := 0; k < len(extra); k += 2 {
			f.Set(p+extra[k], extra[k+1])
		}
	}
	field("0", "nama", "text", "required", "1", "unique", "1", "rules", "1", "r0_rule", "starts_with", "r0_param", "BRG")
	field("1", "stok", "number", "integer", "1", "min", "0", "max", "999")
	field("2", "foto", "image", "max_width", "200")
	field("3", "berkas", "file", "types", "txt, pdf")
	field("4", "pemilik", "select", "mode", "table", "table", "roles", "value_column", "id", "label_column", "name")
	field("5", "telepon", "text", "rules", "1", "r0_rule", "phone_id", "r0_message", "Nomor {field} salah")
	field("6", "sandi", "password")
	field("7", "tag", "multiselect", "items", "a|Merah\nb|Biru")
	field("8", "ulang", "text", "rules", "1", "r0_rule", "matches", "r0_param", "nama")
	return f
}

func TestCRUD(t *testing.T) {
	a, d, base := serve(t)
	admin := newBrowser(t, base)
	admin.login("admin@x.id", "rahasia123")

	// Tombol tambah kolom tidak menyimpan apa pun.
	admin.post("/admin/generator/create", "/admin/generator/create", url.Values{"count": {"1"}, "f0_name": {"x"}, "f0_type": {"text"}, "op": {"add"}}, 200, `name="f1_name"`)

	bad := barangForm()
	bad.Set("f3_types", "php")
	admin.post("/admin/generator/create", "/admin/generator/create", bad, 422, "tidak diizinkan")
	bad = barangForm()
	bad.Set("f4_label_column", "password")
	bad.Set("f4_table", "users")
	admin.post("/admin/generator/create", "/admin/generator/create", bad, 422, "tidak boleh")
	bad = barangForm()
	bad.Set("slug", "users")
	admin.post("/admin/generator/create", "/admin/generator/create", bad, 422, "tidak valid")
	admin.post("/admin/generator/create", "/admin/generator/create", barangForm(), 200, "Modul disimpan")
	admin.want("GET", "/admin/generator/edit/barang", nil, 200, `value="starts_with" selected`)

	form := "/admin/c/barang/form"
	admin.want("GET", form, nil, 200, `enctype="multipart/form-data"`)
	good := url.Values{"nama": {"BRG =satu"}, "stok": {"5"}, "pemilik": {"1"}, "telepon": {"0812-3456-7890"},
		"sandi": {"rahasia-sekali"}, "tag": {"a", "b"}, "ulang": {"BRG =satu"}}
	with := func(k, v string) url.Values {
		c := url.Values{}
		for x, y := range good {
			c[x] = y
		}
		c.Set(k, v)
		return c
	}
	admin.upload(form, form, with("nama", "salah"), nil, 422, "harus diawali BRG")
	admin.upload(form, form, with("telepon", "123"), nil, 422, "Nomor Telepon salah")
	admin.upload(form, form, with("stok", "1000"), nil, 422, "maksimal 999")
	admin.upload(form, form, with("stok", "1.5"), nil, 422, "bilangan bulat")
	admin.upload(form, form, with("pemilik", "abc"), nil, 422, "pilihan yang valid")
	admin.upload(form, form, with("ulang", "beda"), nil, 422, "harus sama dengan Nama")
	admin.upload(form, form, with("sandi", "abc"), nil, 422, "minimal 8")
	admin.upload(form, form, good, map[string][2]string{"foto": {"a.php", "<?php"}}, 422, "harus salah satu")
	admin.upload(form, form, good, map[string][2]string{"foto": {"a.png", "bukan gambar"}}, 422, "bukan gambar")
	admin.upload(form, form, good, map[string][2]string{"foto": {"a.png", picture(t, "jpg", 10, 10)}}, 422, "bukan gambar")
	admin.upload(form, form, good, map[string][2]string{"berkas": {"a.txt", "halo <?php system(1);"}}, 422, "berisi kode")
	if left := uploadedFiles(a.UploadPath); len(left) != 0 {
		t.Fatalf("file tersisa dari kiriman gagal: %v", left)
	}
	body := admin.upload(form, form, good, map[string][2]string{"foto": {"Foto.PNG", picture(t, "png", 800, 400)}, "berkas": {"a.txt", "halo"}}, 200, "Data disimpan")
	if !strings.Contains(body, "Merah, Biru") || !strings.Contains(body, "Super admin") || strings.Contains(body, "rahasia-sekali") {
		t.Fatalf("tabel data: %s", body)
	}
	row, err := d.Where("id", 1).Row("barang")
	must(t, err)
	photo, doc := row.String("foto"), row.String("berkas")
	if !regexp.MustCompile(`^crud/barang/[a-f0-9]{32}\.png$`).MatchString(photo) || !strings.HasPrefix(row.String("sandi"), "$2") || row.String("tag") != `["a","b"]` {
		t.Fatalf("baris: %v", row)
	}
	f, err := os.Open(filepath.Join(a.UploadPath, photo))
	must(t, err)
	cfg, _, err := image.DecodeConfig(f)
	must(t, err)
	must(t, f.Close())
	if cfg.Width != 200 || cfg.Height != 100 {
		t.Fatalf("gambar tidak dikecilkan: %+v", cfg)
	}
	admin.want("GET", "/uploads/"+doc, nil, 200, "halo")
	if got := admin.last.Header.Get("Content-Disposition"); !strings.HasPrefix(got, "attachment") {
		t.Fatalf("file bukan gambar harus diunduh: %q", got)
	}
	admin.upload(form, form, good, nil, 422, "sudah dipakai")

	// Ubah: password kosong dipertahankan, file diganti dan dihapus.
	edit := "/admin/c/barang/form/1"
	admin.want("GET", edit, nil, 200, "foto__remove")
	change := with("sandi", "")
	change.Set("foto__remove", "1")
	admin.upload(edit, edit, change, map[string][2]string{"berkas": {"b.txt", "baru"}}, 200, "Data disimpan")
	after, err := d.Where("id", 1).Row("barang")
	must(t, err)
	if after.String("sandi") != row.String("sandi") || after.String("foto") != "" || after.String("berkas") == doc {
		t.Fatalf("setelah ubah: %v", after)
	}
	if left := uploadedFiles(a.UploadPath); len(left) != 1 {
		t.Fatalf("file lama harus terhapus: %v", left)
	}
	admin.want("GET", "/admin/c/barang?q=satu&sort=stok&dir=asc", nil, 200, "BRG =satu")
	admin.want("GET", "/admin/c/barang?q=5", nil, 200, "BRG =satu")
	admin.want("GET", "/admin/c/barang?q=tidakada", nil, 200, "Tidak ada data")

	csv := admin.want("GET", "/admin/c/barang/export/csv", nil, 200, "Super admin")
	if !strings.HasPrefix(csv, "\uFEFFID,") || strings.Contains(csv, "$2") || !strings.Contains(csv, `"Merah, Biru"`) {
		t.Fatalf("csv: %q", csv)
	}
	x := admin.want("GET", "/admin/c/barang/export/xlsx?search=satu", nil, 200, "PK")
	z, err := zip.NewReader(strings.NewReader(x), int64(len(x)))
	must(t, err)
	sheet := ""
	for _, e := range z.File {
		r, err := e.Open()
		must(t, err)
		b, err := io.ReadAll(r)
		must(t, err)
		must(t, wellFormed(b))
		if e.Name == "xl/worksheets/sheet1.xml" {
			sheet = string(b)
		}
	}
	if !strings.Contains(sheet, "BRG =satu") || !strings.Contains(sheet, `<c r="C2"><v>5</v></c>`) {
		t.Fatalf("xlsx: %s", sheet)
	}
	pdf := admin.want("GET", "/admin/c/barang/export/pdf", nil, 200, "%PDF-1.4")
	start := strings.Index(pdf, "stream\n") + len("stream\n")
	zr, err := zlib.NewReader(strings.NewReader(pdf[start:]))
	must(t, err)
	content, err := io.ReadAll(zr)
	must(t, err)
	if !strings.Contains(string(content), "Barang <1>") || !strings.Contains(string(content), "BRG =satu") {
		t.Fatalf("pdf: %s", content)
	}
	if dir := os.Getenv("EXPORT_SAMPLE_DIR"); dir != "" {
		must(t, os.WriteFile(filepath.Join(dir, "barang.pdf"), []byte(pdf), 0o644))
		must(t, os.WriteFile(filepath.Join(dir, "barang.xlsx"), []byte(x), 0o644))
	}
	t.Setenv("EXPORT_MAX_ROWS_PDF", "1")
	admin.upload(form, form, url.Values{"nama": {"BRG dua"}, "ulang": {"BRG dua"}}, nil, 200, "Data disimpan")
	admin.want("GET", "/admin/c/barang/export/pdf", nil, 200, "Data terlalu banyak")
	n, err := d.Where("action", "export").CountAllResults("audit_logs")
	must(t, err)
	if n != 3 {
		t.Fatalf("audit export: %d", n)
	}
	leak, err := d.New().Like("changes", "$2").CountAllResults("audit_logs")
	must(t, err)
	if leak != 0 {
		t.Fatal("hash password masuk audit")
	}

	// Ubah modul: kolom baru ditambah, kolom lama tidak boleh dibuang/diganti.
	changed := barangForm()
	changed.Set("count", "10")
	changed.Set("f9_name", "catatan")
	changed.Set("f9_type", "textarea")
	changed.Set("f9_list", "1")
	changed.Del("export")
	changed.Add("export", "csv")
	wrong := url.Values{}
	for k, v := range changed {
		wrong[k] = v
	}
	wrong.Set("f1_type", "text")
	admin.post("/admin/generator/edit/barang", "/admin/generator/edit/barang", wrong, 422, "tidak bisa diubah")
	wrong.Set("f1_type", "number")
	wrong.Set("f1_name", "")
	wrong.Set("f1_label", "")
	admin.post("/admin/generator/edit/barang", "/admin/generator/edit/barang", wrong, 422, "tidak bisa dibuang")
	admin.post("/admin/generator/edit/barang", "/admin/generator/edit/barang", changed, 200, "Modul disimpan")
	if !d.FieldExists("catatan", "barang") {
		t.Fatal("kolom baru tidak dibuat")
	}
	admin.want("GET", "/admin/c/barang/export/pdf", nil, 404, "tidak tersedia")

	// Pengguna tanpa izin.
	user := newBrowser(t, base)
	user.post("/register", "/register", url.Values{"name": {"Budi"}, "email": {"budi@x.id"}, "password": {"password99"}, "password_confirm": {"password99"}}, 200, "Halo, Budi")
	user.want("GET", "/admin/c/barang", nil, 403, "izin")
	user.want("GET", "/admin/c/barang/export/csv", nil, 403, "izin")

	admin.post("/admin/c/barang", "/admin/c/barang/delete/1", nil, 200, "Data dihapus")
	if left := uploadedFiles(a.UploadPath); len(left) != 0 {
		t.Fatalf("file data terhapus masih ada: %v", left)
	}
	admin.upload(form, form, url.Values{"nama": {"BRG tiga"}, "ulang": {"BRG tiga"}}, map[string][2]string{"berkas": {"c.txt", "x"}}, 200, "Data disimpan")
	admin.post("/admin/generator", "/admin/generator/delete/barang", url.Values{"confirm": {"salah"}}, 200, "Ketik key")
	admin.post("/admin/generator", "/admin/generator/delete/barang", url.Values{"confirm": {"barang"}}, 200, "Modul dihapus")
	if d.TableExists("barang") || len(uploadedFiles(a.UploadPath)) != 0 {
		t.Fatal("modul belum bersih")
	}
	left, err := d.New().Like("permission", "barang.").CountAllResults("role_permissions")
	must(t, err)
	if left != 0 {
		t.Fatal("izin modul masih ada")
	}
}

// Definisi yang ditulis aplikasi PHP harus terbaca.
func TestPHPDefinition(t *testing.T) {
	_, d, base := serve(t)
	admin := newBrowser(t, base)
	admin.login("admin@x.id", "rahasia123")
	must(t, d.CreateTable("buku", []db.Field{{Name: "id", Type: "INT", Constraint: "11", Unsigned: true, AutoInc: true}, {Name: "isbn", Type: "VARCHAR", Constraint: "255", Null: true},
		{Name: "harga", Type: "DECIMAL", Constraint: "15,2", Null: true}, {Name: "created_at", Type: "VARCHAR", Constraint: "30", Null: true},
		{Name: "updated_at", Type: "VARCHAR", Constraint: "30", Null: true}}, "id"))
	definition := `{"slug":"buku","table":"buku","title":"Buku","icon":"bi-book","actions":["create","edit","delete"],"export":["csv"],"fields":[
{"name":"isbn","label":"ISBN","type":"text","required":true,"unique":false,"list":true,"help":"","maxlength":20,"rules":[{"rule":"regex","param":"/^[0-9-]+$/","message":""}],"search":true},
{"name":"harga","label":"Harga","type":"number","required":false,"unique":false,"list":true,"help":"","integer":false,"min":null,"max":null,"rules":[],"search":true}]}`
	_, err := d.Insert("crud_modules", db.Row{"slug": "buku", "table_name": "buku", "title": "Buku", "icon": "bi-book", "definition": definition})
	must(t, err)
	admin.post("/admin/c/buku/form", "/admin/c/buku/form", url.Values{"isbn": {"abc"}}, 422, "Format ISBN")
	admin.post("/admin/c/buku/form", "/admin/c/buku/form", url.Values{"isbn": {"978-1"}, "harga": {"12.50"}}, 200, "978-1")
	_, err = d.Where("slug", "buku").Update("crud_modules", db.Row{"definition": strings.Replace(definition, `"rule":"regex"`, `"rule":"aturan_khusus_php"`, 1)})
	must(t, err)
	admin.want("GET", "/admin/c/buku", nil, 200, "Hanya baca")
	admin.want("GET", "/admin/c/buku/form", nil, 501, "aturan_khusus_php")
}

func uploadedFiles(root string) []string {
	var out []string
	_ = filepath.WalkDir(root, func(p string, e os.DirEntry, err error) error { // folder bisa belum ada
		if err == nil && !e.IsDir() {
			out = append(out, p)
		}
		return nil
	})
	return out
}

func wellFormed(b []byte) error {
	d := xml.NewDecoder(bytes.NewReader(b))
	for {
		if _, err := d.Token(); err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
	}
}

// TestWriteCode: tombol "Tulis kode Go" menulis modul Go lengkap dari definisi dinamis,
// dan "Lepas definisi" ditolak sebelum modul Go ikut ter-build.
func TestWriteCode(t *testing.T) {
	wd, _ := os.Getwd()
	_, d, base := serve(t)
	admin := newBrowser(t, base)
	admin.login("admin@x.id", "rahasia123")
	m := crud.CrudModule{Slug: "zwebcode", Table: "zweb_code", Title: "Web Code", Icon: "bi-box", Actions: []string{"create", "edit", "delete"}, Export: []string{"csv"},
		Fields: []crud.CrudField{{Name: "judul", Label: "Judul", Type: "text", Required: true, List: true}}}
	if err := crud.CreateModule(d, m); err != nil {
		t.Fatal(err)
	}

	// Dari folder tanpa source (seperti image Docker) penulisan ditolak.
	admin.post("/admin/generator", "/admin/generator/code/zwebcode", nil, 200, "hanya bisa dari mesin pengembang")

	// Dari "akar source code" (kerangka sementara, agar file registry asli tidak disentuh): kode tertulis.
	skel := t.TempDir()
	modDir := filepath.Join(skel, "application", "modules")
	for path, body := range map[string]string{"go.mod": "module github.com/godzam/ci3go\n", "application/modules/generated.go": "package modules\n"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(skel, path)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(skel, path), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chdir(skel); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })
	admin.post("/admin/generator", "/admin/generator/code/zwebcode", nil, 200, "Kode modul Web Code ditulis")
	for _, f := range []string{"module.go", "model.go", "controller.go", "views/index.html", "views/form.html", "zwebcode_test.go"} {
		if _, err := os.Stat(filepath.Join(modDir, "zwebcode", f)); err != nil {
			t.Fatal(err)
		}
	}
	admin.want("GET", "/admin/generator", nil, 200, "Tulis ulang kode Go")
	admin.post("/admin/generator", "/admin/generator/release/zwebcode", nil, 200, "belum ikut ter-build")
	if mm, err := crud.Load(d, "zwebcode"); err != nil || mm == nil {
		t.Fatalf("definisi tidak boleh hilang: %v %v", mm, err)
	}
}

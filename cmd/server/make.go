package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/godzam/ci3go/application/codegen"
	"github.com/godzam/ci3go/application/modules/crud"
	"github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/helpers"
)

const makeHelp = `make:crud  tulis modul CRUD sebagai kode Go (model, controller, view, migrasi, RBAC, tes)

  server make:crud buku --title=Buku --fields="judul:text*!,penulis:text,harga:number*,terbit:date,sampul:image"
  server make:crud buku --spec=buku.json         definisi JSON (format sama dengan generator web/PHP)
  server make:crud buku --from-db [--release]    ubah modul dinamis yang sudah ada menjadi kode
  server make:crud buku --remove                 hapus folder modul hasil generator

Format --fields (dipisah koma): nama:tipe dengan penanda  * wajib   ! unik   - sembunyikan dari daftar
  tipe: text textarea number int email date password select radio multiselect image file
  pilihan:  kategori:select*=a|b|c   atau   =a:Label A|b:Label B
Opsi: --title --table --icon --export=csv,xlsx,pdf --actions=create,edit,delete --dir=application/modules --force
Setelah ditulis: go build ./... lalu server migrate.`

func parseFields(spec string) ([]crud.CrudField, error) {
	var out []crud.CrudField
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		head, opts, _ := strings.Cut(part, "=")
		name, typ, ok := strings.Cut(head, ":")
		if !ok {
			return nil, fmt.Errorf("kolom %q: tulis nama:tipe", part)
		}
		f := crud.CrudField{Name: strings.TrimSpace(name), List: true}
		for {
			switch {
			case strings.HasSuffix(typ, "*"):
				f.Required, typ = true, strings.TrimSuffix(typ, "*")
				continue
			case strings.HasSuffix(typ, "!"):
				f.Unique, typ = true, strings.TrimSuffix(typ, "!")
				continue
			case strings.HasSuffix(typ, "-"):
				f.List, typ = false, strings.TrimSuffix(typ, "-")
				continue
			}
			break
		}
		f.Type = strings.TrimSpace(typ)
		if f.Type == "int" {
			f.Type, f.Integer = "number", true
		}
		switch f.Type {
		case "select", "radio", "multiselect":
			o := &crud.Options{Mode: "static"}
			for _, item := range strings.Split(opts, "|") {
				if item = strings.TrimSpace(item); item == "" {
					continue
				}
				v, l, has := strings.Cut(item, ":")
				if !has {
					l = v
				}
				o.Items = append(o.Items, crud.Option{Value: v, Label: l})
			}
			if len(o.Items) == 0 {
				return nil, fmt.Errorf("kolom %s: tulis pilihannya, mis. %s:%s=a|b|c", f.Name, f.Name, f.Type)
			}
			f.Options = o
		case "image":
			f.Upload = &crud.UploadSpec{MaxKB: 2048, Types: []string{"jpg", "jpeg", "png", "webp"}, MaxWidth: 1600, Quality: 82}
		case "file":
			f.Upload = &crud.UploadSpec{MaxKB: 5120, Types: strings.Fields("pdf doc docx xls xlsx txt csv")}
		}
		out = append(out, f)
	}
	return out, nil
}

// makeCRUD = server make:crud. d hanya dipakai untuk --from-db dan validasi pilihan dari tabel.
func makeCRUD(args []string, d *database.DB, out io.Writer) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(out, makeHelp)
		return nil
	}
	slug := ""
	if !strings.HasPrefix(args[0], "-") {
		slug, args = args[0], args[1:]
	}
	fs := flag.NewFlagSet("make:crud", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	title := fs.String("title", "", "")
	table := fs.String("table", "", "")
	icon := fs.String("icon", "bi-table", "")
	fields := fs.String("fields", "", "")
	spec := fs.String("spec", "", "")
	dir := fs.String("dir", "application/modules", "")
	export := fs.String("export", "csv,xlsx,pdf", "")
	actions := fs.String("actions", "create,edit,delete", "")
	fromDB := fs.Bool("from-db", false, "")
	release := fs.Bool("release", false, "")
	remove := fs.Bool("remove", false, "")
	force := fs.Bool("force", false, "")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("%w\n\n%s", err, makeHelp)
	}
	if *remove {
		if slug == "" {
			return errors.New("sebut key modulnya: server make:crud buku --remove")
		}
		if err := codegen.Remove(*dir, slug); err != nil {
			return err
		}
		fmt.Fprintf(out, "Folder %s dihapus; tabel dan datanya tidak disentuh.\n", filepath.ToSlash(filepath.Join(*dir, slug)))
		return nil
	}
	var m crud.CrudModule
	switch {
	case *spec != "":
		b, err := os.ReadFile(*spec)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(b, &m); err != nil {
			return fmt.Errorf("%s: %w", *spec, err)
		}
		if slug != "" {
			m.Slug = slug
		}
	case *fromDB:
		if d == nil || slug == "" {
			return errors.New("--from-db butuh key modul dan database yang tersambung")
		}
		found, err := crud.Load(d, slug)
		if err != nil {
			return err
		}
		if found == nil {
			return fmt.Errorf("modul dinamis %q tidak ditemukan", slug)
		}
		m = *found
	case *fields != "":
		fl, err := parseFields(*fields)
		if err != nil {
			return err
		}
		m = crud.CrudModule{Slug: slug, Table: *table, Title: *title, Icon: *icon, Fields: fl,
			Actions: strings.Split(*actions, ","), Export: strings.Split(*export, ",")}
		if m.Title == "" {
			m.Title = helpers.Humanize(slug)
		}
	default:
		return errors.New("isi --fields, --spec, atau --from-db\n\n" + makeHelp)
	}
	if errs := crud.CheckSpec(d, &m); len(errs) > 0 {
		return errors.New(strings.Join(errs, "\n"))
	}
	res, err := codegen.Generate(m, codegen.Options{Dir: *dir, Force: *force})
	if err != nil {
		return err
	}
	if err := codegen.Registry(*dir); err != nil {
		return err
	}
	fmt.Fprintf(out, "Modul %q ditulis (%d berkas):\n", m.Slug, len(res.Files))
	for _, f := range res.Files {
		fmt.Fprintln(out, "  "+f)
	}
	for _, n := range res.Notes {
		fmt.Fprintln(out, "Catatan: "+n)
	}
	if *release && d != nil {
		if err := crud.Release(d, m.Slug); err != nil {
			return err
		}
		fmt.Fprintln(out, "Definisi dinamis dilepas (tabel, izin, dan data tetap).")
	}
	fmt.Fprintln(out, "\nLangkah berikutnya:\n  go build ./... && go test ./"+filepath.ToSlash(filepath.Join(*dir, m.Slug))+"/\n  server migrate   (membuat tabel dan memberi izin ke role admin)")
	return nil
}

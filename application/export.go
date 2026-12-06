package application

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/godzam/ci3go/system/core"
	db "github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/libraries"
)

// ExportTypes = format export dan Content-Type-nya.
var ExportTypes = map[string]string{
	"csv":  "text/csv; charset=UTF-8",
	"xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	"pdf":  "application/pdf",
}

// ExportLimit = batas baris per format; bisa diubah lewat EXPORT_MAX_ROWS_CSV/XLSX/PDF.
func ExportLimit(format string) int {
	def := map[string][2]int{"csv": {1_000_000, 20_000_000}, "xlsx": {250_000, 1_048_575}, "pdf": {2000, 20_000}}[format]
	if n, err := strconv.Atoi(os.Getenv("EXPORT_MAX_ROWS_" + strings.ToUpper(format))); err == nil && n > 0 {
		return min(n, def[1])
	}
	return def[0]
}

const exportTimeLimit = 5 * time.Minute

// Satu export per pengguna dalam satu waktu.
var exporting sync.Map

func exportLock(user string) bool {
	now := time.Now()
	old, loaded := exporting.LoadOrStore(user, now)
	if !loaded {
		return true
	}
	return now.Sub(old.(time.Time)) > exportTimeLimit && exporting.CompareAndSwap(user, old, now)
}

// ExportSpec menjelaskan data yang diekspor. Pemeriksaan izin dilakukan pemanggil.
type ExportSpec struct {
	Slug, Title, Search string
	Formats             []string // format yang boleh
	Back                string   // halaman tujuan bila gagal
	Heads               []string
	Widths              []int
	Total               func() (int64, error)
	// Each memanggil push untuk tiap baris (maksimal limit baris).
	Each func(limit int, push func([]any) error) (int, error)
}

// Export menayangkan data sebagai CSV, XLSX, atau PDF secara streaming,
// dengan batas baris, satu export per pengguna, dan catatan audit.
func Export(c *core.Context, format string, s ExportSpec) {
	if !slices.Contains(s.Formats, format) || ExportTypes[format] == "" {
		c.Abort(404, "Format export tidak tersedia.")
		return
	}
	limit := ExportLimit(format)
	total, err := s.Total()
	c.Check(err)
	if total > int64(limit) {
		c.Session.SetFlashdata("error", fmt.Sprintf("Data terlalu banyak untuk satu file %s (batas %d). Persempit dengan pencarian.", strings.ToUpper(format), limit))
		c.Redirect(s.Back)
		return
	}
	user := "guest"
	if me := CurrentUser(c); me != nil {
		user = me.String("id")
	}
	if !exportLock(user) {
		c.Session.SetFlashdata("error", "Export Anda yang lain masih berjalan. Tunggu sampai selesai.")
		c.Redirect(s.Back)
		return
	}
	sheet := libraries.Sheet{Title: s.Title, Search: s.Search, Heads: s.Heads, Widths: s.Widths,
		Each: func(push func([]any) error) (int, error) { return s.Each(limit, push) }}
	name := s.Slug + "-" + time.Now().Format("20060102-150405") + "." + format
	c.Header("Content-Type", ExportTypes[format])
	c.Header("Content-Disposition", `attachment; filename="`+name+`"`)
	c.Header("Cache-Control", "private, no-store")
	c.Stream(func(w io.Writer) error {
		defer exporting.Delete(user)
		out := bufio.NewWriterSize(w, 64<<10)
		var n int
		var err error
		switch format {
		case "csv":
			n, err = libraries.WriteCSV(out, sheet)
		case "xlsx":
			n, err = libraries.WriteXLSX(out, sheet)
		default:
			n, err = libraries.WritePDF(out, sheet)
		}
		if err == nil {
			err = out.Flush()
		}
		if err != nil {
			return err
		}
		LogEvent(c, "export", s.Slug, "", s.Title, map[string]any{"format": format, "rows": n, "search": s.Search})
		return nil
	})
}

// ExportRows membuat ExportSpec.Each dari satu query: dibaca per 1000 baris
// urut id (keyset) agar memori tetap kecil. query harus menyertakan kolom id.
func ExportRows(query func() *db.Query, cells func(r db.Row) []any) func(limit int, push func([]any) error) (int, error) {
	return func(limit int, push func([]any) error) (int, error) {
		total, last := 0, int64(0)
		for total < limit {
			rows, err := query().Where("id >", last).OrderBy("id", "asc").Limit(min(1000, limit-total)).Get()
			if err != nil || len(rows) == 0 {
				return total, err
			}
			for _, r := range rows {
				if err := push(cells(r)); err != nil {
					return total, err
				}
				total, last = total+1, r.Int("id")
			}
		}
		return total, nil
	}
}

// Nullable menyimpan teks kosong sebagai NULL.
func Nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

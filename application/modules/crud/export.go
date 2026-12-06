package crud

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/system/core"
	db "github.com/godzam/ci3go/system/database"
)

func exportQuery(search string) string {
	if search == "" {
		return ""
	}
	return "?" + url.Values{"search": {search}}.Encode()
}

// exportCell mengubah nilai menjadi sel: int64/float64 untuk angka, selain itu teks.
func exportCell(f CrudField, v string, names map[string]string) any {
	if f.Type == "number" && v != "" {
		digits := strings.TrimPrefix(v, "-")
		if len(digits) > 1 && digits[0] == '0' && digits[1] != '.' {
			return v
		}
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			if len(digits) <= 15 { // Excel hanya menyimpan 15 digit
				return n
			}
			return v
		}
		if n, err := strconv.ParseFloat(v, 64); err == nil {
			return n
		}
	}
	return display(f, v, names)
}

type exportJob struct {
	c      *core.Context
	m      *CrudModule
	fields []CrudField
	search string
}

func (j exportJob) query() *db.Query {
	cols := []string{"id"}
	for _, f := range j.fields {
		cols = append(cols, f.Name)
	}
	q := j.c.DB.From(j.m.Table).Select(append(cols, "created_at")...)
	if names := searchColumns(j.m); j.search != "" && len(names) > 0 {
		q.GroupStart()
		for i, f := range names {
			if i == 0 {
				q.Like(f, j.search)
			} else {
				q.OrLike(f, j.search)
			}
		}
		q.GroupEnd()
	}
	return q
}

// each membaca data per 1000 baris (urut id) agar memori tetap kecil.
func (j exportJob) each(limit int, push func([]any) error) (int, error) {
	total, last := 0, int64(0)
	for total < limit {
		rows, err := j.query().Where("id >", last).OrderBy("id", "asc").Limit(min(1000, limit-total)).Get()
		if err != nil || len(rows) == 0 {
			return total, err
		}
		names := labelsForRows(j.c, j.fields, rows)
		for _, r := range rows {
			id, err := strconv.ParseInt(r.String("id"), 10, 64)
			if err != nil {
				return total, err
			}
			line := []any{id}
			for _, f := range j.fields {
				line = append(line, exportCell(f, r.String(f.Name), names[f.Name]))
			}
			if err := push(append(line, r.String("created_at"))); err != nil {
				return total, err
			}
			total, last = total+1, id
		}
	}
	return total, nil
}

func (j exportJob) heads() (labels []string, widths []int) {
	labels, widths = []string{"ID"}, []int{8}
	for _, f := range j.fields {
		w := 22
		switch f.Type {
		case "textarea":
			w = 40
		case "number":
			w = 14
		}
		labels, widths = append(labels, f.Label), append(widths, w)
	}
	return append(labels, "Created"), append(widths, 19)
}

func crudExport(c *core.Context) {
	m := moduleFor(c, "export")
	if m == nil {
		return
	}
	format := c.Arg(1)
	if format == "" {
		format = m.Export[0]
	}
	job := exportJob{c: c, m: m, search: strings.TrimSpace(c.Get("search"))}
	for _, f := range m.Fields {
		if f.Type != "password" {
			job.fields = append(job.fields, f)
		}
	}
	heads, widths := job.heads()
	application.Export(c, format, application.ExportSpec{Slug: m.Slug, Title: m.Title, Search: job.search, Formats: m.Export,
		Back: "admin/c/" + m.Slug, Heads: heads, Widths: widths,
		Total: func() (int64, error) { return job.query().CountAllResults() }, Each: job.each})
}

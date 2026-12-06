package libraries

import (
	"fmt"
	"html"
	"html/template"
	"strings"
	"time"

	"github.com/godzam/ci3go/system/helpers"
)

var monthNames = []string{"Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}
var dayNames = []string{"Minggu", "Senin", "Selasa", "Rabu", "Kamis", "Jumat", "Sabtu"}

// Calendar = library calendar CI3.
type Calendar struct {
	StartDay     time.Weekday
	ShowNextPrev bool
	BaseURL      string // tautan bulan sebelumnya/berikutnya: BaseURL/tahun/bulan
	Months, Days []string
	Class        string
}

// Generate membuat tabel satu bulan; data memetakan tanggal ke URL.
func (c Calendar) Generate(year, month int, data map[int]string) template.HTML {
	first := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC)
	year, month = first.Year(), int(first.Month())
	months, days, class := c.Months, c.Days, c.Class
	if len(months) != 12 {
		months = monthNames
	}
	if len(days) != 7 {
		days = dayNames
	}
	if class == "" {
		class = "table table-bordered text-center calendar"
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<table class="%s"><thead><tr><th colspan="7">`, html.EscapeString(class))
	link := func(t time.Time, label string) {
		fmt.Fprintf(&b, "%s ", helpers.Anchor(fmt.Sprintf("%s/%d/%d", strings.TrimRight(c.BaseURL, "/"), t.Year(), int(t.Month())), label))
	}
	if c.ShowNextPrev {
		link(first.AddDate(0, -1, 0), "«")
	}
	fmt.Fprintf(&b, "%s %d ", html.EscapeString(months[month-1]), year)
	if c.ShowNextPrev {
		link(first.AddDate(0, 1, 0), "»")
	}
	b.WriteString("</th></tr><tr>")
	for i := range 7 {
		d := []rune(days[(int(c.StartDay)+i)%7])
		fmt.Fprintf(&b, "<th>%s</th>", html.EscapeString(string(d[:min(3, len(d))])))
	}
	b.WriteString("</tr></thead><tbody><tr>")
	column := (int(first.Weekday()) - int(c.StartDay) + 7) % 7
	b.WriteString(strings.Repeat("<td></td>", column))
	for day := 1; day <= helpers.DaysInMonth(month, year); day++ {
		if column == 7 {
			b.WriteString("</tr><tr>")
			column = 0
		}
		if u, ok := data[day]; ok {
			fmt.Fprintf(&b, "<td>%s</td>", helpers.Anchor(u, fmt.Sprint(day)))
		} else {
			fmt.Fprintf(&b, "<td>%d</td>", day)
		}
		column++
	}
	b.WriteString(strings.Repeat("<td></td>", 7-column) + "</tr></tbody></table>")
	return template.HTML(b.String())
}

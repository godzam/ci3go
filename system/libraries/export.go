package libraries

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"encoding/csv"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// Sheet = tabel yang diekspor ke CSV, XLSX, atau PDF. Each membaca baris satu per
// satu (angka sebagai int64/float64, selain itu teks) agar memori tetap kecil.
type Sheet struct {
	Title, Search string
	Heads         []string
	Widths        []int // lebar relatif kolom (untuk XLSX/PDF)
	Each          func(push func([]any) error) (int, error)
}

func cellText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return fmt.Sprint(v)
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

func WriteCSV(w io.Writer, job Sheet) (int, error) {
	if _, err := io.WriteString(w, "\uFEFF"); err != nil {
		return 0, err
	}
	out := csv.NewWriter(w)
	out.UseCRLF = true
	write := func(cells []any) error {
		s := make([]string, len(cells))
		for i, v := range cells {
			s[i] = safeCell(cellText(v))
		}
		return out.Write(s)
	}
	labels := job.Heads
	head := make([]any, len(labels))
	for i, l := range labels {
		head[i] = l
	}
	if err := write(head); err != nil {
		return 0, err
	}
	n, err := job.Each(write)
	if err != nil {
		return n, err
	}
	out.Flush()
	return n, out.Error()
}

func columnName(i int) string {
	s := ""
	for i++; i > 0; i = (i - 1) / 26 {
		s = string(rune('A'+(i-1)%26)) + s
	}
	return s
}

func xmlText(s string) string {
	var b bytes.Buffer
	s = strings.Map(func(r rune) rune {
		if r < 32 && r != '\n' && r != '\t' || r == 0xFFFE || r == 0xFFFF {
			return -1
		}
		return r
	}, s)
	if err := xml.EscapeText(&b, []byte(s)); err != nil {
		return ""
	}
	return b.String()
}

const xlsxMain = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"

const xlsxRel = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"

func WriteXLSX(w io.Writer, job Sheet) (int, error) {
	z := zip.NewWriter(w)
	labels, widths := job.Heads, job.Widths
	title := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`[]:*?/\'`, r) {
			return ' '
		}
		return r
	}, job.Title)
	if r := []rune(title); len(r) > 31 {
		title = string(r[:31])
	}
	if strings.TrimSpace(title) == "" {
		title = "Data"
	}
	parts := [][2]string{
		{"[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/><Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/></Types>`},
		{"_rels/.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="` + xlsxRel + `/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		{"xl/workbook.xml", `<workbook xmlns="` + xlsxMain + `" xmlns:r="` + xlsxRel + `"><sheets><sheet name="` + xmlText(title) + `" sheetId="1" r:id="rId1"/></sheets></workbook>`},
		{"xl/_rels/workbook.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="` + xlsxRel + `/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="` + xlsxRel + `/styles" Target="styles.xml"/></Relationships>`},
		{"xl/styles.xml", `<styleSheet xmlns="` + xlsxMain + `"><fonts count="2"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><name val="Calibri"/></font></fonts><fills count="3"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill><fill><patternFill patternType="solid"><fgColor rgb="FFE9ECEF"/></patternFill></fill></fills><borders count="1"><border/></borders><cellStyleXfs count="1"><xf/></cellStyleXfs><cellXfs count="2"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/><xf numFmtId="0" fontId="1" fillId="2" borderId="0" xfId="0" applyFont="1" applyFill="1"/></cellXfs><cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles></styleSheet>`},
	}
	for _, p := range parts {
		f, err := z.Create(p[0])
		if err != nil {
			return 0, err
		}
		if _, err := io.WriteString(f, xml.Header+p[1]); err != nil {
			return 0, err
		}
	}
	sheet, err := z.Create("xl/worksheets/sheet1.xml")
	if err != nil {
		return 0, err
	}
	var b strings.Builder
	b.WriteString(xml.Header + `<worksheet xmlns="` + xlsxMain + `"><sheetViews><sheetView workbookViewId="0"><pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews><cols>`)
	for i, n := range widths {
		fmt.Fprintf(&b, `<col min="%d" max="%d" width="%d" customWidth="1"/>`, i+1, i+1, n)
	}
	b.WriteString(`</cols><sheetData>`)
	row := 0
	write := func(cells []any, style string) error {
		row++
		fmt.Fprintf(&b, `<row r="%d">`, row)
		for i, v := range cells {
			ref := columnName(i) + strconv.Itoa(row)
			switch x := v.(type) {
			case int64, float64:
				fmt.Fprintf(&b, `<c r="%s"%s><v>%s</v></c>`, ref, style, cellText(x))
			default:
				s := cellText(x)
				if r := []rune(s); len(r) > 32767 {
					s = string(r[:32767])
				}
				fmt.Fprintf(&b, `<c r="%s"%s t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, ref, style, xmlText(s))
			}
		}
		b.WriteString(`</row>`)
		_, err := io.WriteString(sheet, b.String())
		b.Reset()
		return err
	}
	head := make([]any, len(labels))
	for i, l := range labels {
		head[i] = l
	}
	if err := write(head, ` s="1"`); err != nil {
		return 0, err
	}
	n, err := job.Each(func(cells []any) error { return write(cells, "") })
	if err != nil {
		return n, err
	}
	if _, err := fmt.Fprintf(sheet, `</sheetData><autoFilter ref="A1:%s%d"/></worksheet>`, columnName(len(labels)-1), n+1); err != nil {
		return n, err
	}
	return n, z.Close()
}

// Lebar karakter Helvetica (per 1000) untuk ASCII 32..126.
var helvetica = []int{278, 278, 355, 556, 556, 889, 667, 191, 333, 333, 389, 584, 278, 333, 278, 278,
	556, 556, 556, 556, 556, 556, 556, 556, 556, 556, 278, 278, 584, 584, 584, 556, 1015,
	667, 667, 722, 722, 667, 611, 778, 722, 278, 500, 667, 556, 833, 722, 778, 667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611,
	278, 278, 278, 469, 556, 333,
	556, 556, 500, 556, 556, 278, 556, 556, 222, 222, 500, 222, 833, 556, 556, 556, 556, 333, 500, 278, 556, 500, 722, 500, 500, 500,
	334, 260, 334, 584}

var winAnsi = map[rune]byte{'€': 0x80, '…': 0x85, '‘': 0x91, '’': 0x92, '“': 0x93, '”': 0x94, '•': 0x95, '–': 0x96, '—': 0x97, '™': 0x99}

// latin mengubah teks ke WinAnsiEncoding; karakter di luar itu menjadi "?".
func latin(s string) []byte {
	var out []byte
	for _, r := range s {
		switch {
		case r == '\n':
			out = append(out, '\n')
		case r == '\t':
			out = append(out, ' ')
		case r >= 32 && r < 127 || r >= 160 && r < 256:
			out = append(out, byte(r))
		case winAnsi[r] != 0:
			out = append(out, winAnsi[r])
		case r >= 32:
			out = append(out, '?')
		}
	}
	return out
}

func charWidth(b byte) int {
	if b >= 32 && b < 127 {
		return helvetica[b-32]
	}
	return 600
}

// wrap memotong teks menjadi baris selebar maksimum width poin.
func wrap(s []byte, width, size float64, maxLines int) [][]byte {
	limit := int(width / size * 1000)
	var out [][]byte
	for _, para := range bytes.Split(s, []byte("\n")) {
		for {
			used, cut, space := 0, len(para), -1
			for i, ch := range para {
				used += charWidth(ch)
				if used > limit && i > 0 {
					cut = i
					break
				}
				if ch == ' ' {
					space = i
				}
			}
			if cut < len(para) && space > 0 {
				cut = space
			}
			out = append(out, para[:cut])
			para = bytes.TrimLeft(para[cut:], " ")
			if len(para) == 0 || len(out) >= maxLines {
				break
			}
		}
		if len(out) >= maxLines {
			break
		}
	}
	return out
}

func pdfString(b []byte) string {
	return "(" + strings.NewReplacer(`\`, `\\`, "(", `\(`, ")", `\)`, "\r", " ").Replace(string(b)) + ")"
}

const (
	pageW, pageH = 842.0, 595.0 // A4 mendatar
	marginX      = 24.0
	marginY      = 28.0
	fontSize     = 8.0
	leading      = 10.0
)

// WritePDF membuat tabel sederhana dengan judul; kepala tabel diulang tiap halaman.
func WritePDF(w io.Writer, job Sheet) (int, error) {
	labels, widths := job.Heads, job.Widths
	sum := 0
	for _, n := range widths {
		sum += n
	}
	cols := make([]float64, len(widths))
	for i, n := range widths {
		cols[i] = (pageW - 2*marginX) * float64(n) / float64(sum)
	}
	var pages []string
	var page strings.Builder
	y := 0.0
	text := func(x, y, size float64, font string, b []byte) {
		fmt.Fprintf(&page, "BT /%s %.0f Tf %.2f %.2f Td %s Tj ET\n", font, size, x, y, pdfString(b))
	}
	drawRow := func(cells []string, header bool) {
		wrapped := make([][][]byte, len(cells))
		lines := 1
		for i, s := range cells {
			wrapped[i] = wrap(latin(s), cols[i]-8, fontSize, 40)
			lines = max(lines, len(wrapped[i]))
		}
		h := float64(lines)*leading + 4
		x := marginX
		font := "F1"
		if header {
			font = "F2"
			fmt.Fprintf(&page, "0.914 0.925 0.937 rg %.2f %.2f %.2f %.2f re f 0 g\n", marginX, y-h, pageW-2*marginX, h)
		}
		for i := range cells {
			fmt.Fprintf(&page, "0.808 0.831 0.855 RG 0.5 w %.2f %.2f %.2f %.2f re S\n", x, y-h, cols[i], h)
			for n, l := range wrapped[i] {
				text(x+4, y-float64(n+1)*leading, fontSize, font, l)
			}
			x += cols[i]
		}
		y -= h
	}
	height := func(cells []string) float64 {
		lines := 1
		for i, s := range cells {
			lines = max(lines, len(wrap(latin(s), cols[i]-8, fontSize, 40)))
		}
		return float64(lines)*leading + 4
	}
	newPage := func() {
		if page.Len() > 0 {
			pages = append(pages, page.String())
			page.Reset()
		}
		y = pageH - marginY
		if len(pages) == 0 {
			text(marginX, y-12, 14, "F2", latin(job.Title))
			sub := "Diekspor " + time.Now().Format("2006-01-02 15:04") + " · semua data"
			if job.Search != "" {
				sub = "Diekspor " + time.Now().Format("2006-01-02 15:04") + " · pencarian: " + job.Search
			}
			text(marginX, y-26, fontSize, "F1", latin(sub))
			y -= 36
		}
		drawRow(labels, true)
	}
	newPage()
	n, err := job.Each(func(cells []any) error {
		s := make([]string, len(cells))
		for i, v := range cells {
			s[i] = cellText(v)
		}
		if y-height(s) < marginY {
			newPage()
		}
		drawRow(s, false)
		return nil
	})
	if err != nil {
		return n, err
	}
	pages = append(pages, page.String())
	return n, writePDFFile(w, pages)
}

func writePDFFile(w io.Writer, pages []string) error {
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	var offsets []int
	object := func(body string) {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(offsets), body)
	}
	// 1 katalog, 2 daftar halaman, 3-4 font, lalu pasangan halaman + isi.
	var kids []string
	for i := range pages {
		kids = append(kids, fmt.Sprintf("%d 0 R", 5+i*2))
	}
	object("<< /Type /Catalog /Pages 2 0 R >>")
	object(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(pages)))
	object("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>")
	object("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>")
	for i, content := range pages {
		footer := fmt.Sprintf("BT /F1 8 Tf %.2f 14 Td (%d / %d) Tj ET\n", pageW-marginX-30, i+1, len(pages))
		object(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.0f %.0f] /Resources << /Font << /F1 3 0 R /F2 4 0 R >> >> /Contents %d 0 R >>", pageW, pageH, 6+i*2))
		var z bytes.Buffer
		zw := zlib.NewWriter(&z)
		if _, err := io.WriteString(zw, content+footer); err != nil {
			return err
		}
		if err := zw.Close(); err != nil {
			return err
		}
		object(fmt.Sprintf("<< /Length %d /Filter /FlateDecode >>\nstream\n%s\nendstream", z.Len(), z.String()))
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, o := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	_, err := w.Write(b.Bytes())
	return err
}

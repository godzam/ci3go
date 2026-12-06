package helpers

import (
	"fmt"
	"html"
	"html/template"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// text helper

// WordCensor mengganti kata terlarang dengan replacement (kosong = tanda #).
func WordCensor(s string, banned []string, replacement string) string {
	for _, w := range banned {
		if w == "" {
			continue
		}
		pattern := `(?i)\b` + strings.ReplaceAll(regexp.QuoteMeta(w), `\*`, `\w*`) + `\b`
		s = regexp.MustCompile(pattern).ReplaceAllStringFunc(s, func(m string) string {
			if replacement != "" {
				return replacement
			}
			return strings.Repeat("#", utf8.RuneCountInString(m))
		})
	}
	return s
}

// HighlightPhrase menandai frasa dengan <mark>; teks lain di-escape.
func HighlightPhrase(s, phrase string) template.HTML {
	if phrase == "" {
		return template.HTML(html.EscapeString(s))
	}
	re := regexp.MustCompile(`(?i)` + regexp.QuoteMeta(phrase))
	var b strings.Builder
	last := 0
	for _, m := range re.FindAllStringIndex(s, -1) {
		b.WriteString(html.EscapeString(s[last:m[0]]))
		b.WriteString("<mark>" + html.EscapeString(s[m[0]:m[1]]) + "</mark>")
		last = m[1]
	}
	b.WriteString(html.EscapeString(s[last:]))
	return template.HTML(b.String())
}

// Ellipsize memotong di posisi 0 (awal) .. 1 (akhir), mis. 0.5 = tengah.
func Ellipsize(s string, length int, position float64) string {
	r := []rune(strings.TrimSpace(StripTags(s)))
	if len(r) <= length || length <= 0 {
		return string(r)
	}
	position = min(max(position, 0), 1)
	start := int(float64(length) * position)
	return string(r[:start]) + "…" + string(r[len(r)-(length-start):])
}

// WordWrap membungkus teks pada kolom tertentu.
func WordWrap(s string, width int) string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		cur := ""
		for _, w := range strings.Fields(line) {
			if cur != "" && utf8.RuneCountInString(cur)+1+utf8.RuneCountInString(w) > width {
				out, cur = append(out, cur), ""
			}
			if cur != "" {
				cur += " "
			}
			cur += w
		}
		out = append(out, cur)
	}
	return strings.Join(out, "\n")
}

func ASCIIToEntities(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r > unicode.MaxASCII {
			b.WriteString("&#" + strconv.Itoa(int(r)) + ";")
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// typography helper

var blankLines = regexp.MustCompile(`\n{2,}`)

// AutoTypography mengubah teks biasa menjadi paragraf HTML (teks di-escape).
func AutoTypography(s string) template.HTML {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if s == "" {
		return ""
	}
	var b strings.Builder
	for _, p := range blankLines.Split(s, -1) {
		b.WriteString("<p>" + strings.ReplaceAll(html.EscapeString(p), "\n", "<br>\n") + "</p>\n")
	}
	return template.HTML(b.String())
}

var preBlock = regexp.MustCompile(`(?is)<pre.*?</pre>`)

// NL2BrExceptPre menambah <br> di luar blok <pre>. Hanya untuk HTML yang sudah aman.
func NL2BrExceptPre(s string) string {
	br := func(x string) string { return strings.ReplaceAll(x, "\n", "<br>\n") }
	var b strings.Builder
	last := 0
	for _, m := range preBlock.FindAllStringIndex(s, -1) {
		b.WriteString(br(s[last:m[0]]) + s[m[0]:m[1]])
		last = m[1]
	}
	b.WriteString(br(s[last:]))
	return b.String()
}

func EntityDecode(s string) string { return html.UnescapeString(s) }

// xml helper

func XMLConvert(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;", "-", "&#45;").Replace(s)
}

// smiley helper (gambar CI3 diganti emoji)

var smileys = strings.NewReplacer(":-)", "🙂", ":)", "🙂", ":-D", "😃", ":-(", "🙁", ":(", "🙁", ";-)", "😉", ";)", "😉",
	":-P", "😛", ":-O", "😮", ":'(", "😢", "<3", "❤️")

func ParseSmileys(s string) string { return smileys.Replace(s) }

// inflector helper (bahasa Inggris, seperti CI3)

var uncountable = map[string]bool{"equipment": true, "information": true, "rice": true, "money": true, "species": true, "series": true, "fish": true, "sheep": true, "news": true, "data": true}

var irregular = map[string]string{"person": "people", "man": "men", "child": "children", "woman": "women", "tooth": "teeth", "foot": "feet", "mouse": "mice"}

func IsCountable(w string) bool { return !uncountable[strings.ToLower(w)] }

func Plural(w string) string {
	l := strings.ToLower(w)
	if !IsCountable(l) {
		return w
	}
	if p, ok := irregular[l]; ok {
		return p
	}
	switch {
	case strings.HasSuffix(l, "y") && len(l) > 1 && !strings.ContainsRune("aeiou", rune(l[len(l)-2])):
		return w[:len(w)-1] + "ies"
	case strings.HasSuffix(l, "s"), strings.HasSuffix(l, "x"), strings.HasSuffix(l, "z"), strings.HasSuffix(l, "ch"), strings.HasSuffix(l, "sh"):
		return w + "es"
	}
	return w + "s"
}

func Singular(w string) string {
	l := strings.ToLower(w)
	if !IsCountable(l) {
		return w
	}
	for s, p := range irregular {
		if l == p {
			return s
		}
	}
	switch {
	case strings.HasSuffix(l, "ies"):
		return w[:len(w)-3] + "y"
	case strings.HasSuffix(l, "sses"), strings.HasSuffix(l, "xes"), strings.HasSuffix(l, "ches"), strings.HasSuffix(l, "shes"), strings.HasSuffix(l, "uses"):
		return w[:len(w)-2]
	case strings.HasSuffix(l, "s") && !strings.HasSuffix(l, "ss"):
		return w[:len(w)-1]
	}
	return w
}

func Ordinal(n int) string {
	suffix := "th"
	if n%100 < 11 || n%100 > 13 {
		switch n % 10 {
		case 1:
			suffix = "st"
		case 2:
			suffix = "nd"
		case 3:
			suffix = "rd"
		}
	}
	return fmt.Sprintf("%d%s", n, suffix)
}

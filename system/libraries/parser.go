package libraries

import (
	"fmt"
	"html"
	"html/template"
	"os"
	"regexp"
	"strings"
)

// Parser = library parser CI3: {nama} dan pasangan {daftar}...{/daftar}.
// Nilai di-escape, kecuali bertipe template.HTML. Untuk view biasa pakai html/template.
type Parser struct{ Left, Right string }

var pairName = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

func (p Parser) delims() (string, string) {
	if p.Left == "" || p.Right == "" {
		return "{", "}"
	}
	return p.Left, p.Right
}

func (p Parser) ParseString(text string, data map[string]any) string {
	left, right := p.delims()
	var singles []string
	lists := map[string][]map[string]any{}
	for name, v := range data {
		switch x := v.(type) {
		case []map[string]any:
			if pairName.MatchString(name) {
				lists[name] = x
			}
		case nil:
			singles = append(singles, left+name+right, "")
		case template.HTML:
			singles = append(singles, left+name+right, string(x))
		default:
			singles = append(singles, left+name+right, html.EscapeString(fmt.Sprint(x)))
		}
	}
	// Teks asli diurai tepat sekali: hasil sisipan tidak pernah dibaca lagi sebagai tag.
	replace := strings.NewReplacer(singles...).Replace
	var b strings.Builder
	for {
		start, end, found := len(text), 0, ""
		var inner string
		for name := range lists {
			open, closing := left+name+right, left+"/"+name+right
			i := strings.Index(text, open)
			if i < 0 || i >= start {
				continue
			}
			if n := strings.Index(text[i+len(open):], closing); n >= 0 {
				start, found = i, name
				inner = text[i+len(open) : i+len(open)+n]
				end = i + len(open) + n + len(closing)
			}
		}
		if found == "" {
			b.WriteString(replace(text))
			return b.String()
		}
		b.WriteString(replace(text[:start]))
		for _, row := range lists[found] {
			b.WriteString(p.ParseString(inner, row))
		}
		text = text[end:]
	}
}

func (p Parser) Parse(path string, data map[string]any) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return p.ParseString(string(b), data), nil
}

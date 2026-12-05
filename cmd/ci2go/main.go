// Command ci2go membuat DRAF kode Go dari proyek CodeIgniter 3.
//
//	go run ./cmd/ci2go -src /path/proyek-ci3 -out draf
//
// Alat ini hanya membaca file PHP, tidak menjalankannya.
package main

import (
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	classRe  = regexp.MustCompile(`(?m)^\s*(?:final\s+|abstract\s+)?class\s+(\w+)(?:\s+extends\s+(\w+))?`)
	methodRe = regexp.MustCompile(`(?m)^\s*(?:(public|private|protected)\s+)?(?:static\s+)?function\s+(\w+)\s*\(`)
	routeRe  = regexp.MustCompile(`(?m)^\s*\$route\[\s*'([^']+)'\s*\]\s*=\s*'([^']*)'\s*;`)

	viewRules = []struct {
		re  *regexp.Regexp
		new string
	}{
		{regexp.MustCompile(`<\?(?:=|php\s+echo)\s*(?:html_escape|htmlspecialchars|e)\(\s*\$(\w+)->(\w+)[^()]*\)\s*;?\s*\?>`), `{{index $$${1} "${2}"}}`},
		{regexp.MustCompile(`<\?(?:=|php\s+echo)\s*(?:html_escape|htmlspecialchars|e)\(\s*\$(\w+)\s*\)\s*;?\s*\?>`), `{{.${1}}}`},
		{regexp.MustCompile(`<\?(?:=|php\s+echo)\s*(?:site_url|base_url)\(\s*'([^']*)'\s*\)\s*;?\s*\?>`), `{{site_url "${1}"}}`},
		{regexp.MustCompile(`<\?php\s+foreach\s*\(\s*\$(\w+)\s+as\s+\$(\w+)\s*\)\s*:\s*\?>`), `{{range $$${2} := .${1}}}`},
		{regexp.MustCompile(`<\?php\s+if\s*\(\s*\$(\w+)\s*\)\s*:\s*\?>`), `{{if .${1}}}`},
		{regexp.MustCompile(`<\?php\s+else\s*:\s*\?>`), `{{else}}`},
		{regexp.MustCompile(`<\?php\s+end(?:if|foreach)\s*;?\s*\?>`), `{{end}}`},
	}
	phpRe = regexp.MustCompile(`(?s)<\?(?:php|=).*?(?:\?>|\z)`)
)

// ConvertView mengubah pola sederhana; PHP lain ditandai TODO untuk dikerjakan manual.
func ConvertView(src string) (string, int) {
	for _, r := range viewRules {
		src = r.re.ReplaceAllString(src, r.new)
	}
	todo := 0
	src = phpRe.ReplaceAllStringFunc(src, func(s string) string {
		if regexp.MustCompile(`^<\?php\s+(defined|/\*)[^;]*;\s*\?>$`).MatchString(s) {
			return ""
		}
		todo++
		s = strings.NewReplacer("*/", "* /", "{{", "{ {", "}}", "} }").Replace(s)
		return "{{/* TODO PHP: " + s + " */}}"
	})
	return src, todo
}

func exported(s string) string {
	var b strings.Builder
	for _, p := range strings.Split(s, "_") {
		if p != "" {
			b.WriteString(strings.ToUpper(p[:1]) + p[1:])
		}
	}
	return b.String()
}

func comment(s string) string {
	return "// " + strings.ReplaceAll(strings.ReplaceAll(s, "\r", ""), "\n", "\n// ")
}

// ConvertClass membuat stub handler; isi PHP asli disertakan sebagai komentar.
func ConvertClass(src, prefix string) (string, int) {
	cls := classRe.FindStringSubmatch(src)
	if cls == nil {
		return "", 0
	}
	var b strings.Builder
	var entries []string
	b.WriteString("package draft\n\nimport \"github.com/godzam/ci3go/system/core\"\n\n")
	found := methodRe.FindAllStringSubmatchIndex(src, -1)
	for i, m := range found {
		end := len(src)
		if i+1 < len(found) {
			end = found[i+1][0]
		}
		vis := ""
		if m[2] >= 0 {
			vis = src[m[2]:m[3]]
		}
		name := src[m[4]:m[5]]
		fn := prefix + exported(name)
		public := (vis == "" || vis == "public") && !strings.HasPrefix(name, "_")
		if !public {
			fn += "Internal"
		} else {
			entries = append(entries, fmt.Sprintf("\t%q: %s,\n", name, fn))
		}
		fmt.Fprintf(&b, "// %s: pindahkan dari %s::%s\n%s\nfunc %s(c *core.Context) {\n\tc.Abort(501, \"belum dimigrasi\")\n}\n\n",
			fn, cls[1], name, comment(strings.TrimSpace(src[m[0]:end])), fn)
	}
	fmt.Fprintf(&b, "// Tambahkan pemeriksaan login/izin sebelum dipakai.\nvar %sMethods = core.Methods{\n%s}\n", prefix, strings.Join(entries, ""))
	return b.String(), len(found)
}

func main() {
	src := flag.String("src", "", "folder proyek CI3")
	out := flag.String("out", "draf", "folder hasil (harus belum ada)")
	flag.Parse()
	app := filepath.Join(*src, "application")
	if *src == "" {
		log.Fatal("-src wajib diisi")
	}
	if _, err := os.Stat(app); err != nil {
		log.Fatal("folder application/ tidak ditemukan")
	}
	if _, err := os.Stat(*out); err == nil {
		log.Fatal("folder hasil sudah ada")
	}
	write := func(p, s string) {
		p = filepath.Join(*out, p)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			log.Fatal(err)
		}
	}
	var classes, methods, views, todos, routes int
	var report, routeCode strings.Builder
	err := filepath.WalkDir(app, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(app, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if d.Name() == "third_party" || d.Name() == "cache" || d.Name() == "logs" {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !strings.HasSuffix(rel, ".php") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		code, slash := string(b), "/"+rel
		base := strings.TrimSuffix(rel, ".php")
		flat := strings.ReplaceAll(base, "/", "_")
		switch {
		case strings.Contains(slash, "/views/"):
			v, n := ConvertView(code)
			views, todos = views+1, todos+n
			write("views/"+base+".html", v)
			fmt.Fprintf(&report, "- view %s: %d blok PHP perlu manual\n", rel, n)
		case strings.Contains(slash, "/controllers/") || strings.Contains(slash, "/models/") || strings.Contains(slash, "/libraries/"):
			if s, n := ConvertClass(code, exported(flat)); s != "" {
				classes, methods = classes+1, methods+n
				write("go/"+flat+".go", s)
				fmt.Fprintf(&report, "- %s: %d method (stub)\n", rel, n)
			}
		case strings.HasSuffix(slash, "/config/routes.php"):
			for _, m := range routeRe.FindAllStringSubmatch(code, -1) {
				if m[1] == "404_override" || m[1] == "translate_uri_dashes" {
					continue
				}
				fmt.Fprintf(&routeCode, "\ta.Route(%q, %q)\n", m[1], m[2])
				routes++
			}
		}
		return nil
	})
	if err != nil {
		log.Fatal(err)
	}
	write("go/routes.go", "package draft\n\nimport \"github.com/godzam/ci3go/system/core\"\n\nfunc Routes(a *core.App) {\n"+routeCode.String()+"}\n")
	sum := fmt.Sprintf("# Laporan ci2go\n\nKelas: %d, method: %d (semua masih stub), route: %d, view: %d, blok PHP manual: %d\n\n", classes, methods, routes, views, todos)
	write("LAPORAN.md", sum+report.String())
	fmt.Print(sum)
}

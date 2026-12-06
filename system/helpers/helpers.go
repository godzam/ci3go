// Package helpers = padanan helper CI3 yang paling sering dipakai.
package helpers

import (
	"fmt"
	"html"
	"html/template"
	"net/mail"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

var (
	slugRe  = regexp.MustCompile(`[^a-z0-9]+`)
	tagRe   = regexp.MustCompile(`(?s)<[^>]*>`)
	spaceRe = regexp.MustCompile(`[\s_]+`)
)

// url helper
func URLTitle(s, sep string) string {
	if sep == "" {
		sep = "-"
	}
	return strings.ReplaceAll(strings.Trim(slugRe.ReplaceAllString(strings.ToLower(s), "-"), "-"), "-", sep)
}

// text & string helper
func CharacterLimiter(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n])) + "…"
}
func WordLimiter(s string, n int) string {
	w := strings.Fields(s)
	if len(w) <= n {
		return s
	}
	return strings.Join(w[:n], " ") + "…"
}
func ReduceMultiples(s string, c string) string {
	for c != "" && strings.Contains(s, c+c) {
		s = strings.ReplaceAll(s, c+c, c)
	}
	return s
}

// security helper
func HTMLEscape(s string) string { return html.EscapeString(s) }
func StripTags(s string) string  { return tagRe.ReplaceAllString(s, "") }
func SanitizeFilename(s string) string {
	return strings.TrimLeft(filepath.Base(strings.ReplaceAll(s, `\`, "/")), ".")
}
func PasswordVerify(pw, hash string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) == nil
}

// PasswordHash kompatibel dengan password_hash() PHP (bcrypt $2y$).
func PasswordHash(pw string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return "$2y$" + string(b[4:]), nil
}

// array helper
func Element[K comparable, V any](k K, m map[K]V, def V) V {
	if v, ok := m[k]; ok {
		return v
	}
	return def
}

// number helper
func ByteFormat(n int64) string {
	u := []string{"Bytes", "KB", "MB", "GB", "TB"}
	f, i := float64(n), 0
	for f >= 1024 && i < len(u)-1 {
		f, i = f/1024, i+1
	}
	if i == 0 {
		return fmt.Sprintf("%d Bytes", n)
	}
	return fmt.Sprintf("%.1f %s", f, u[i])
}

// date helper
const MySQL = "2006-01-02 15:04:05"

func Now() string { return time.Now().Format(MySQL) }

var bulan = []string{"Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}

func TanggalIndo(t time.Time) string {
	return fmt.Sprintf("%d %s %d", t.Day(), bulan[t.Month()-1], t.Year())
}

// inflector helper
func Humanize(s string) string {
	w := strings.Fields(spaceRe.ReplaceAllString(s, " "))
	for i, v := range w {
		r, n := utf8.DecodeRuneInString(v)
		w[i] = string(unicode.ToUpper(r)) + v[n:]
	}
	return strings.Join(w, " ")
}
func Underscore(s string) string {
	return spaceRe.ReplaceAllString(strings.ToLower(strings.TrimSpace(s)), "_")
}
func Camelize(s string) string {
	p := strings.Fields(strings.ReplaceAll(strings.ToLower(s), "_", " "))
	for i := 1; i < len(p); i++ {
		p[i] = Humanize(p[i])
	}
	return strings.Join(p, "")
}

// FuncMap membuat helper tersedia di view.
func FuncMap() template.FuncMap {
	return template.FuncMap{
		"url_title": URLTitle, "character_limiter": CharacterLimiter, "word_limiter": WordLimiter,
		"byte_format": ByteFormat, "humanize": Humanize, "strip_tags": StripTags,
		"highlight_phrase": HighlightPhrase, "ellipsize": Ellipsize, "auto_typography": AutoTypography, "auto_link": AutoLink,
		"alternator": Alternator, "plural": Plural, "singular": Singular, "ordinal": Ordinal, "timespan": Timespan,
	}
}

// ValidEmail = valid_email().
func ValidEmail(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s && len(s) <= 254
}

package application

import (
	"encoding/base64"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/godzam/ci3go/system/helpers"
)

// RuleDef = satu aturan di config/crud_rules.php. Param: none | text | number | length.
// Check mengembalikan "" bila lolos, atau pesan ({field} dan {param} diganti).
type RuleDef struct {
	Label, Param string
	Types        []string
	Check        func(value, param string, input func(string) string) string
}

var registeredRules = map[string]RuleDef{}

// RegisterRule mendaftarkan aturan buatan aplikasi. Panggil sebelum server jalan.
func RegisterRule(name string, def RuleDef) { registeredRules[name] = def }

var phoneSepRe = regexp.MustCompile(`[\s\-().]`)
var phoneRe = regexp.MustCompile(`^(\+62|62|0)8[1-9][0-9]{6,10}$`)

func init() {
	test := func(ok bool, message string) string {
		if ok {
			return ""
		}
		return message
	}
	RegisterRule("phone_id", RuleDef{"Nomor HP Indonesia", "none", []string{"text"}, func(v, _ string, _ func(string) string) string {
		return test(phoneRe.MatchString(phoneSepRe.ReplaceAllString(v, "")), "{field} harus nomor HP Indonesia, mis. 0812-3456-7890.")
	}})
	RegisterRule("starts_with", RuleDef{"Diawali dengan ...", "text", []string{"text"}, func(v, p string, _ func(string) string) string {
		return test(strings.HasPrefix(v, p), "{field} harus diawali {param}.")
	}})
	RegisterRule("not_in_past", RuleDef{"Tanggal hari ini atau sesudahnya", "none", []string{"date"}, func(v, _ string, _ func(string) string) string {
		today := time.Now().Format("2006-01-02")
		return test(v >= today, "{field} tidak boleh sebelum hari ini ("+today+").")
	}})
}

var (
	ruleTypes    = []string{"text", "textarea", "number", "email", "date"}
	textOnly     = []string{"text", "textarea"}
	textOrNumber = []string{"text", "textarea", "number"}
)

type builtinRule struct {
	param string
	types []string
}

var builtinRules = map[string]builtinRule{
	"min_length": {"length", textOnly}, "max_length": {"length", textOnly}, "exact_length": {"length", textOnly},
	"alpha": {"none", textOnly}, "alpha_numeric": {"none", textOnly}, "alpha_numeric_spaces": {"none", textOnly}, "alpha_dash": {"none", textOnly},
	"numeric": {"none", textOnly}, "integer": {"none", textOnly}, "decimal": {"none", textOnly},
	"is_natural": {"none", textOrNumber}, "is_natural_no_zero": {"none", textOrNumber},
	"greater_than": {"number", []string{"number"}}, "greater_than_equal_to": {"number", []string{"number"}},
	"less_than": {"number", []string{"number"}}, "less_than_equal_to": {"number", []string{"number"}},
	"valid_url": {"none", textOnly}, "valid_emails": {"none", textOnly}, "valid_ip": {"none", textOnly}, "valid_base64": {"none", textOnly},
	"matches": {"field", ruleTypes}, "differs": {"field", ruleTypes}, "regex": {"regex", ruleTypes},
}

var patterns = map[string]*regexp.Regexp{
	"alpha": regexp.MustCompile(`^[a-zA-Z]+$`), "alpha_numeric": regexp.MustCompile(`^[a-zA-Z0-9]+$`),
	"alpha_numeric_spaces": regexp.MustCompile(`^[a-zA-Z0-9 ]+$`), "alpha_dash": regexp.MustCompile(`^[a-zA-Z0-9_-]+$`),
	"numeric": regexp.MustCompile(`^[\-+]?[0-9]*\.?[0-9]+$`), "integer": regexp.MustCompile(`^[\-+]?[0-9]+$`),
	"decimal": regexp.MustCompile(`^[\-+]?[0-9]+\.[0-9]+$`), "is_natural": regexp.MustCompile(`^[0-9]+$`),
	"is_natural_no_zero": regexp.MustCompile(`^[0-9]*[1-9][0-9]*$`),
}

// phpRegex menerjemahkan pola berpembatas gaya PHP ("/^a+$/i") ke RE2.
func phpRegex(p string) (*regexp.Regexp, bool) {
	if len(p) < 3 || len(p) > 300 {
		return nil, false
	}
	open := p[0]
	closer, ok := map[byte]byte{'/': '/', '#': '#', '~': '~', '!': '!', '%': '%', '@': '@', '(': ')', '{': '}', '[': ']'}[open]
	end := strings.LastIndexByte(p, closer)
	if !ok || end < 1 {
		return nil, false
	}
	flags := ""
	for _, f := range p[end+1:] {
		switch f {
		case 'i', 'm', 's':
			flags += string(f)
		case 'u', 'D':
		default:
			return nil, false
		}
	}
	body := strings.ReplaceAll(p[1:end], `\`+string(open), string(open))
	if flags != "" {
		body = "(?" + flags + ")" + body
	}
	re, err := regexp.Compile(body)
	return re, err == nil
}

func knownRule(r Rule) bool {
	if r.Rule == "regex" {
		_, ok := phpRegex(r.Param)
		return ok
	}
	_, builtin := builtinRules[r.Rule]
	_, custom := registeredRules[r.Rule]
	return builtin || custom
}

func checkRules(f CrudField, names []string) ([]Rule, []string) {
	out := []Rule{}
	if !slices.Contains(ruleTypes, f.Type) {
		return out, nil
	}
	var errs []string
	seen := map[string]bool{}
	for _, r := range f.Rules {
		r.Rule, r.Param, r.Message = strings.TrimSpace(r.Rule), strings.TrimSpace(r.Param), strings.TrimSpace(r.Message)
		if r.Rule == "" && r.Param == "" && r.Message == "" {
			continue
		}
		var param string
		var types []string
		if b, ok := builtinRules[r.Rule]; ok {
			param, types = b.param, b.types
		} else if c, ok := registeredRules[r.Rule]; ok {
			param, types = c.Param, c.Types
		}
		if !slices.Contains(types, f.Type) {
			errs = append(errs, f.Name+": aturan "+strconv.Quote(r.Rule)+" tidak cocok untuk tipe ini.")
			continue
		}
		ok := true
		switch param {
		case "none":
			r.Param = ""
		case "length":
			n, err := strconv.Atoi(r.Param)
			ok = err == nil && n >= 0 && n <= 10000
		case "number":
			_, err := strconv.ParseFloat(r.Param, 64)
			ok = err == nil
		case "field":
			ok = r.Param != f.Name && slices.Contains(names, r.Param)
		case "regex":
			_, ok = phpRegex(r.Param)
		default:
			ok = r.Param != "" && utf8.RuneCountInString(r.Param) <= 200
		}
		if !ok {
			errs = append(errs, f.Name+": parameter aturan "+r.Rule+" tidak valid.")
		}
		if utf8.RuneCountInString(r.Message) > 200 || hasControl(r.Message) || seen[r.Rule+"\x00"+r.Param] {
			errs = append(errs, f.Name+": aturan "+r.Rule+" ganda atau pesannya terlalu panjang.")
		}
		seen[r.Rule+"\x00"+r.Param] = true
		out = append(out, r)
	}
	if len(out) > maxRules {
		errs = append(errs, f.Name+": maksimal 10 aturan.")
	}
	return out, errs
}

func builtinPasses(rule, v, param string) bool {
	n, _ := strconv.Atoi(param)
	length := utf8.RuneCountInString(v)
	compare := func(f func(a, b float64) bool) bool {
		a, err1 := strconv.ParseFloat(v, 64)
		b, err2 := strconv.ParseFloat(param, 64)
		return err1 == nil && err2 == nil && f(a, b)
	}
	switch rule {
	case "min_length":
		return length >= n
	case "max_length":
		return length <= n
	case "exact_length":
		return length == n
	case "greater_than":
		return compare(func(a, b float64) bool { return a > b })
	case "greater_than_equal_to":
		return compare(func(a, b float64) bool { return a >= b })
	case "less_than":
		return compare(func(a, b float64) bool { return a < b })
	case "less_than_equal_to":
		return compare(func(a, b float64) bool { return a <= b })
	case "valid_url":
		if !strings.Contains(v, "://") {
			v = "http://" + v
		}
		u, err := url.ParseRequestURI(v)
		return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && !strings.ContainsAny(v, " <>\"")
	case "valid_emails":
		for _, e := range strings.Split(v, ",") {
			if !helpers.ValidEmail(strings.TrimSpace(e)) {
				return false
			}
		}
		return true
	case "valid_ip":
		return net.ParseIP(v) != nil
	case "valid_base64":
		b, err := base64.StdEncoding.DecodeString(v)
		return err == nil && base64.StdEncoding.EncodeToString(b) == v
	}
	re := patterns[rule]
	return re != nil && re.MatchString(v)
}

// applyRules mengembalikan pesan kegagalan pertama, atau "".
func applyRules(m *Module, f CrudField, v string, input func(string) string) string {
	for _, r := range f.Rules {
		shown, message := r.Param, f.Label+" tidak sesuai aturan "+r.Rule+"."
		failed := false
		switch {
		case r.Rule == "regex":
			re, ok := phpRegex(r.Param)
			failed, message = !ok || !re.MatchString(v), "Format "+f.Label+" tidak sesuai."
		case r.Rule == "matches" || r.Rule == "differs":
			same := v == strings.TrimSpace(input(r.Param))
			failed = same != (r.Rule == "matches")
			for _, o := range m.Fields {
				if o.Name == r.Param {
					shown = o.Label
				}
			}
			message = f.Label + map[string]string{"matches": " harus sama dengan ", "differs": " harus berbeda dari "}[r.Rule] + shown + "."
		default:
			if _, ok := builtinRules[r.Rule]; ok {
				failed = !builtinPasses(r.Rule, v, r.Param)
			} else if c, ok := registeredRules[r.Rule]; ok {
				if why := c.Check(v, r.Param, input); why != "" {
					failed, message = true, why
				}
			} else {
				failed = true
			}
		}
		if failed {
			if r.Message != "" {
				message = r.Message
			}
			return strings.NewReplacer("{field}", f.Label, "{param}", shown).Replace(message)
		}
	}
	return ""
}

// Package libraries = system/libraries CI3.
package libraries

import (
	"encoding/base64"
	"fmt"
	"net"
	"net/mail"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/helpers"
)

type rule struct{ field, label, rules string }

// FormValidation = form_validation CI3 dengan sintaks aturan yang sama.
type FormValidation struct {
	DB        *database.DB
	Input     func(string) string
	rules     []rule
	callbacks map[string]Callback
	Errors    map[string]string
	Values    map[string]string
}

// Callback = aturan callback_xxx. Kembalikan pesan (tanpa label) bila gagal.
type Callback func(value, param string) string

// SetCallback mendaftarkan aturan yang dipakai sebagai callback_name atau callback_name[param].
func (v *FormValidation) SetCallback(name string, fn Callback) *FormValidation {
	if v.callbacks == nil {
		v.callbacks = map[string]Callback{}
	}
	v.callbacks[strings.TrimPrefix(name, "callback_")] = fn
	return v
}

// splitRules memecah "a|b[x|y]" tanpa memotong isi kurung siku.
func splitRules(s string) []string {
	var out []string
	depth, last := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '[':
			depth++
		case ']':
			depth = max(depth-1, 0)
		case '|':
			if depth == 0 {
				out, last = append(out, s[last:i]), i+1
			}
		}
	}
	return append(out, s[last:])
}

// prep = aturan yang mengubah nilai, bukan memeriksa.
var prep = map[string]func(string) string{
	"trim": strings.TrimSpace, "strtolower": strings.ToLower, "strtoupper": strings.ToUpper,
	"prep_url": helpers.PrepURL, "strip_image_tags": helpers.StripImageTags, "encode_php_tags": helpers.EncodePHPTags,
}

func NewValidation(db *database.DB, input func(string) string) *FormValidation {
	return &FormValidation{DB: db, Input: input}
}

func (v *FormValidation) SetRules(field, label, rules string) *FormValidation {
	v.rules = append(v.rules, rule{field, label, rules})
	return v
}

var (
	alpha   = regexp.MustCompile(`^[a-zA-Z]+$`)
	alnum   = regexp.MustCompile(`^[a-zA-Z0-9]+$`)
	dash    = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
	integer = regexp.MustCompile(`^[+-]?[0-9]+$`)
	numeric = regexp.MustCompile(`^[+-]?[0-9]*\.?[0-9]+$`)
	natural = regexp.MustCompile(`^[0-9]+$`)

	alnumSpace = regexp.MustCompile(`^[a-zA-Z0-9 ]+$`)
	decimal    = regexp.MustCompile(`^[+-]?[0-9]+\.[0-9]+$`)
)

func (v *FormValidation) Run() (bool, error) {
	v.Errors, v.Values = map[string]string{}, map[string]string{}
	for _, r := range v.rules {
		val := v.Input(r.field)
		list := splitRules(r.rules)
		for _, item := range list {
			if f := prep[item]; f != nil {
				val = f(val)
			}
		}
		v.Values[r.field] = val
		required := false
		for _, item := range list {
			required = required || item == "required"
		}
		for _, item := range list {
			name, param, _ := strings.Cut(item, "[")
			param = strings.TrimSuffix(param, "]")
			custom := strings.HasPrefix(name, "callback_")
			if prep[name] != nil || name == "" || (val == "" && !required && name != "matches" && !custom) {
				continue
			}
			msg, err := v.check(name, param, val)
			if err != nil {
				return false, err
			}
			if msg != "" {
				v.Errors[r.field] = r.label + " " + msg
				break
			}
		}
	}
	return len(v.Errors) == 0, nil
}

func (v *FormValidation) check(name, param, val string) (string, error) {
	n, _ := strconv.Atoi(param)
	length := utf8.RuneCountInString(val)
	fail := func(ok bool, msg string) (string, error) {
		if ok {
			return "", nil
		}
		return msg, nil
	}
	if custom, ok := strings.CutPrefix(name, "callback_"); ok {
		f := v.callbacks[custom]
		if f == nil {
			return "", fmt.Errorf("callback %q belum didaftarkan", custom)
		}
		return f(val, param), nil
	}
	validEmail := func(s string) bool {
		a, err := mail.ParseAddress(s)
		return err == nil && a.Address == s
	}
	switch name {
	case "required":
		return fail(val != "", "wajib diisi.")
	case "min_length":
		return fail(length >= n, "minimal "+param+" karakter.")
	case "max_length":
		return fail(length <= n, "maksimal "+param+" karakter.")
	case "exact_length":
		return fail(length == n, "harus "+param+" karakter.")
	case "valid_email":
		return fail(validEmail(val), "bukan email yang valid.")
	case "valid_emails":
		for _, e := range strings.Split(val, ",") {
			if !validEmail(strings.TrimSpace(e)) {
				return "berisi email yang tidak valid.", nil
			}
		}
		return "", nil
	case "valid_base64":
		_, err := base64.StdEncoding.DecodeString(val)
		return fail(err == nil, "bukan base64 yang valid.")
	case "alpha_numeric_spaces":
		return fail(alnumSpace.MatchString(val), "hanya boleh huruf, angka, dan spasi.")
	case "decimal":
		return fail(decimal.MatchString(val), "harus angka desimal.")
	case "is_natural_no_zero":
		return fail(natural.MatchString(val) && strings.Trim(val, "0") != "", "harus bilangan asli bukan nol.")
	case "greater_than_equal_to", "less_than_equal_to":
		x, e1 := strconv.ParseFloat(val, 64)
		y, e2 := strconv.ParseFloat(param, 64)
		if name == "greater_than_equal_to" {
			return fail(e1 == nil && e2 == nil && x >= y, "minimal "+param+".")
		}
		return fail(e1 == nil && e2 == nil && x <= y, "maksimal "+param+".")
	case "differs":
		return fail(val != v.Input(param), "harus berbeda dari "+param+".")
	case "regex_match":
		re, ok := helpers.PHPRegex(param)
		if !ok {
			return "", fmt.Errorf("regex_match[%s]: pola tidak didukung RE2", param)
		}
		return fail(re.MatchString(val), "formatnya tidak sesuai.")
	case "valid_url":
		u, err := url.ParseRequestURI(val)
		return fail(err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "", "bukan URL yang valid.")
	case "valid_ip":
		return fail(net.ParseIP(val) != nil, "bukan IP yang valid.")
	case "alpha":
		return fail(alpha.MatchString(val), "hanya boleh huruf.")
	case "alpha_numeric":
		return fail(alnum.MatchString(val), "hanya boleh huruf dan angka.")
	case "alpha_dash":
		return fail(dash.MatchString(val), "hanya boleh huruf, angka, _ dan -.")
	case "integer":
		return fail(integer.MatchString(val), "harus bilangan bulat.")
	case "numeric":
		return fail(numeric.MatchString(val), "harus angka.")
	case "is_natural":
		return fail(natural.MatchString(val), "harus bilangan asli.")
	case "greater_than", "less_than":
		x, e1 := strconv.ParseFloat(val, 64)
		y, e2 := strconv.ParseFloat(param, 64)
		if name == "greater_than" {
			return fail(e1 == nil && e2 == nil && x > y, "harus lebih dari "+param+".")
		}
		return fail(e1 == nil && e2 == nil && x < y, "harus kurang dari "+param+".")
	case "in_list":
		for _, o := range strings.Split(param, ",") {
			if strings.TrimSpace(o) == val {
				return "", nil
			}
		}
		return "bukan pilihan yang valid.", nil
	case "matches":
		return fail(val == v.Input(param), "tidak sama dengan "+param+".")
	case "is_unique":
		table, col, ok := strings.Cut(param, ".")
		if !ok || v.DB == nil {
			return "", fmt.Errorf("is_unique[%s] tidak valid", param)
		}
		c, err := v.DB.Where(col, val).CountAllResults(table)
		if err != nil {
			return "", err
		}
		return fail(c == 0, "sudah dipakai.")
	}
	return "", fmt.Errorf("aturan validasi %q belum didukung", name)
}

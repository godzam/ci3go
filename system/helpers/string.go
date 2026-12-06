package helpers

import (
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"encoding/hex"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

// string helper

func randomIndex(n int) int {
	i, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		panic(err) // sumber acak sistem rusak
	}
	return int(i.Int64())
}

// RandomString = random_string(): alnum, numeric, nozero, alpha, basic, unique/md5, sha1.
func RandomString(kind string, n int) string {
	pool := ""
	switch kind {
	case "numeric":
		pool = "0123456789"
	case "nozero":
		pool = "123456789"
	case "alpha":
		pool = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	case "unique", "md5", "encrypt", "sha1":
		b := []byte(RandomString("alnum", 32))
		if kind == "sha1" || kind == "encrypt" {
			s := sha1.Sum(b)
			return hex.EncodeToString(s[:])
		}
		s := md5.Sum(b)
		return hex.EncodeToString(s[:])
	case "basic":
		return strconv.Itoa(randomIndex(1 << 30))
	default:
		pool = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	}
	b := make([]byte, max(n, 0))
	for i := range b {
		b[i] = pool[randomIndex(len(pool))]
	}
	return string(b)
}

// Alternator mengembalikan nilai bergantian untuk indeks i (mis. warna baris).
func Alternator(i int, values ...string) string {
	if len(values) == 0 {
		return ""
	}
	return values[((i%len(values))+len(values))%len(values)]
}

// IncrementString: "file" -> "file_1" -> "file_2".
func IncrementString(s, sep string, first int) string {
	if sep == "" {
		sep = "_"
	}
	if m := regexp.MustCompile(`^(.+)` + regexp.QuoteMeta(sep) + `([0-9]+)$`).FindStringSubmatch(s); m != nil {
		n, err := strconv.Atoi(m[2])
		if err == nil {
			return m[1] + sep + strconv.Itoa(n+1)
		}
	}
	return s + sep + strconv.Itoa(max(first, 1))
}

func Repeater(s string, n int) string { return strings.Repeat(s, max(n, 0)) }
func TrimSlashes(s string) string     { return strings.Trim(s, "/") }
func StripSlashes(s string) string    { return strings.ReplaceAll(s, `\`, "") }
func StripQuotes(s string) string     { return strings.NewReplacer(`"`, "", `'`, "").Replace(s) }
func QuotesToEntities(s string) string {
	return strings.NewReplacer(`"`, "&quot;", `'`, "&#39;").Replace(s)
}

var doubleSlash = regexp.MustCompile(`(^|[^:])//+`)

func ReduceDoubleSlashes(s string) string { return doubleSlash.ReplaceAllString(s, "$1/") }

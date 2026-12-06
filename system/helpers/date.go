package helpers

import (
	"fmt"
	"strings"
	"time"
)

// date helper (lanjutan)

func DaysInMonth(month, year int) int {
	return time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// Timespan = timespan() dalam bahasa Indonesia, mis. "2 hari, 3 jam".
func Timespan(from, to time.Time, units int) string {
	s := int64(to.Sub(from).Seconds())
	if s < 0 {
		s = -s
	}
	if units <= 0 {
		units = 7
	}
	var out []string
	for _, u := range []struct {
		n    int64
		name string
	}{{31536000, "tahun"}, {2592000, "bulan"}, {604800, "minggu"}, {86400, "hari"}, {3600, "jam"}, {60, "menit"}, {1, "detik"}} {
		if x := s / u.n; x > 0 && len(out) < units {
			out = append(out, fmt.Sprintf("%d %s", x, u.name))
			s -= x * u.n
		}
	}
	if len(out) == 0 {
		return "0 detik"
	}
	return strings.Join(out, ", ")
}

// NiceDate mengubah teks tanggal umum ke layout Go.
func NiceDate(s, layout string) (string, error) {
	for _, f := range []string{MySQL, "2006-01-02", time.RFC3339, "20060102", "02-01-2006", "02/01/2006"} {
		if t, err := time.ParseInLocation(f, strings.TrimSpace(s), time.Local); err == nil {
			return t.Format(layout), nil
		}
	}
	return "", fmt.Errorf("tanggal tidak dikenali: %q", s)
}

// array helper (lanjutan)

func RandomElement[T any](items []T) (T, bool) {
	var zero T
	if len(items) == 0 {
		return zero, false
	}
	return items[randomIndex(len(items))], true
}

func Elements[K comparable, V any](keys []K, m map[K]V, def V) map[K]V {
	out := map[K]V{}
	for _, k := range keys {
		out[k] = Element(k, m, def)
	}
	return out
}

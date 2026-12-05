package application

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/godzam/ci3go/system/core"
	db "github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/helpers"
)

// Setting = satu field config/app_settings.php. Nama key sama dengan versi PHP.
type Setting struct {
	Name, Label, Type, Default string
	Min, Max                   int
	Options                    []string
}

var settingSchema = []Setting{
	{Name: "app_name", Label: "Nama aplikasi", Type: "text", Default: "My App"},
	{Name: "footer_text", Label: "Teks footer", Type: "text"},
	{Name: "theme_primary", Label: "Warna utama", Type: "color", Default: "#0d6efd"},
	{Name: "theme_mode", Label: "Mode warna", Type: "select", Default: "auto", Options: []string{"auto", "light", "dark"}},
	{Name: "lock_max_attempts", Label: "Password salah sebelum diblokir", Type: "number", Default: "5", Min: 1, Max: 100},
	{Name: "lock_minutes", Label: "Lama blokir (menit)", Type: "number", Default: "60", Min: 1, Max: 1440},
	{Name: "lock_strikes", Label: "Blokir beruntun sebelum blokir panjang", Type: "number", Default: "3", Min: 1, Max: 20},
	{Name: "lock_long_hours", Label: "Lama blokir panjang (jam)", Type: "number", Default: "24", Min: 1, Max: 720},
}

var colorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func (s Setting) valid(v string) bool {
	switch s.Type {
	case "color":
		return colorRe.MatchString(v)
	case "number":
		n, err := strconv.Atoi(v)
		return err == nil && n >= s.Min && n <= s.Max
	case "select":
		for _, o := range s.Options {
			if o == v {
				return true
			}
		}
		return false
	}
	return len(v) <= 255 && (s.Name != "app_name" || strings.TrimSpace(v) != "")
}

// loadSettings: nilai tersimpan menimpa default; nilai rusak atau tabel hilang = default.
func loadSettings(c *core.Context) map[string]string {
	out := map[string]string{}
	for _, s := range settingSchema {
		out[s.Name] = s.Default
	}
	rows, err := c.DB.Get("settings")
	if err != nil {
		return out
	}
	for _, r := range rows {
		for _, s := range settingSchema {
			if s.Name == r.String("name") && s.valid(r.String("value")) {
				out[s.Name] = r.String("value")
			}
		}
	}
	return out
}

func lockPolicy(c *core.Context) LockPolicy {
	v := loadSettings(c)
	n := func(k string) int { i, _ := strconv.Atoi(v[k]); return i }
	return LockPolicy{n("lock_max_attempts"), n("lock_strikes"),
		time.Duration(n("lock_minutes")) * time.Minute, time.Duration(n("lock_long_hours")) * time.Hour}
}

func shared(c *core.Context) map[string]any {
	v := loadSettings(c)
	return map[string]any{"AppName": v["app_name"], "Footer": v["footer_text"], "Primary": v["theme_primary"], "Mode": v["theme_mode"]}
}

func settingsPage(c *core.Context) {
	values, errs := loadSettings(c), []string{}
	if c.IsPost() {
		for _, s := range settingSchema {
			values[s.Name] = strings.TrimSpace(c.Post(s.Name))
			if !s.valid(values[s.Name]) {
				errs = append(errs, s.Label+" tidak valid.")
			}
		}
		if len(errs) == 0 {
			c.Check(c.DB.Transaction(func(tx *db.DB) error {
				for _, s := range settingSchema {
					n, err := tx.Where("name", s.Name).CountAllResults("settings")
					if err != nil {
						return err
					}
					row := db.Row{"value": values[s.Name], "updated_at": helpers.Now()}
					if n > 0 {
						_, err = tx.Where("name", s.Name).Update("settings", row)
					} else {
						row["name"] = s.Name
						_, err = tx.Insert("settings", row)
					}
					if err != nil {
						return err
					}
				}
				return nil
			}))
			audit(c, "update", "settings", "", "pengaturan")
			c.Session.SetFlashdata("success", "Pengaturan disimpan.")
			c.Redirect("admin/settings")
			return
		}
		c.Status(422)
	}
	c.View("admin/settings", map[string]any{"Schema": settingSchema, "Values": values, "Errors": errs})
}

func example(c *core.Context) {
	c.View("example/index", map[string]any{"Items": []string{
		"HMVC modules live under application/modules/<name>/",
		"Each module has its own controllers/, models/, views/",
		"This page is now served by Go",
	}})
}

package application

import (
	"net/mail"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/godzam/ci3go/system/core"
	db "github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/helpers"
)

// Setting = satu field config/app_settings.php. Nama key sama dengan versi PHP.
type Setting struct {
	Name, Label, Type, Default, Help, Env string
	Min, Max                              int
	Options, Requires                     []string
}

type SettingGroup struct {
	Key, Label, Icon string
	Fields           []Setting
}

func text(n, l, def string) Setting { return Setting{Name: n, Label: l, Type: "text", Default: def} }
func area(n, l, def string) Setting {
	return Setting{Name: n, Label: l, Type: "textarea", Default: def}
}
func color(n, l, def string) Setting { return Setting{Name: n, Label: l, Type: "color", Default: def} }
func toggle(n, l string, def bool) Setting {
	d := "0"
	if def {
		d = "1"
	}
	return Setting{Name: n, Label: l, Type: "switch", Default: d}
}
func pick(n, l, def string, o ...string) Setting {
	return Setting{Name: n, Label: l, Type: "select", Default: def, Options: o}
}
func number(n, l string, def, lo, hi int) Setting {
	return Setting{Name: n, Label: l, Type: "number", Default: strconv.Itoa(def), Min: lo, Max: hi}
}
func (s Setting) requires(r ...string) Setting { s.Requires = r; return s }
func (s Setting) help(h string) Setting        { s.Help = h; return s }
func (s Setting) env(e string) Setting         { s.Env = e; return s }
func secret(n, l, env string) Setting {
	return Setting{Name: n, Label: l, Type: "password", Env: env, Help: "Kosongkan untuk mempertahankan nilai sekarang."}
}

var settingGroups = []SettingGroup{
	{"general", "Umum", "bi-sliders", []Setting{
		text("app_name", "Nama aplikasi", "My App"), text("app_tagline", "Tagline", "Built with ci3go"),
		text("app_logo", "URL logo", ""), text("footer_text", "Teks footer", "")}},
	{"auth", "Halaman login", "bi-box-arrow-in-right", []Setting{
		text("auth_headline", "Judul", "Semua yang Anda butuhkan, di satu tempat."),
		text("auth_subtext", "Deskripsi", "Masuk untuk mengelola pengguna, role, dan data."),
		area("auth_points", "Sorotan (satu per baris, maks. 5)", "Hak akses per role di setiap modul\nTerang, gelap, dan ramah HP"),
		text("auth_image", "Gambar latar", "")}},
	{"accounts", "Akun & email", "bi-envelope-check", []Setting{
		toggle("email_verification_enabled", "Wajib verifikasi email", false),
		toggle("password_reset_enabled", `Aktifkan "Lupa password?"`, false),
		text("email_from_name", "Nama pengirim", ""), text("email_from_address", "Alamat pengirim", ""),
		toggle("google_enabled", "Masuk dengan Google", false).requires("google_client_id", "google_client_secret").help("Redirect URI: alamat-situs/google/callback"),
		text("google_client_id", "Google client ID", "").env("GOOGLE_CLIENT_ID"),
		secret("google_client_secret", "Google client secret", "GOOGLE_CLIENT_SECRET")}},
	{"appearance", "Tampilan", "bi-palette", []Setting{
		color("theme_primary", "Warna utama", "#0d6efd"), color("theme_secondary", "Warna kedua", "#6c757d"),
		pick("theme_mode", "Mode warna", "auto", "auto", "light", "dark"), toggle("theme_allow_toggle", "Pengunjung boleh ganti terang/gelap", true),
		pick("theme_radius", "Sudut", "md", "none", "sm", "md", "lg"), pick("theme_font", "Font", "system", "system", "serif", "mono")}},
	{"layout", "Tata letak", "bi-layout-sidebar", []Setting{
		toggle("layout_fluid", "Konten selebar layar", false), pick("layout_sidebar", "Sidebar admin", "expanded", "expanded", "compact"),
		pick("layout_navbar", "Gaya navbar", "default", "default", "primary")}},
	{"security", "Keamanan", "bi-shield-check", []Setting{
		toggle("turnstile_enabled", "Lindungi form dengan Cloudflare Turnstile", false).requires("turnstile_site_key", "turnstile_secret_key"),
		text("turnstile_site_key", "Turnstile site key", "").env("TURNSTILE_SITE_KEY"),
		secret("turnstile_secret_key", "Turnstile secret key", "TURNSTILE_SECRET_KEY"),
		toggle("turnstile_on_login", "Wajib di form login", true), toggle("turnstile_on_register", "Wajib di form daftar", true),
		toggle("turnstile_on_forgot", "Wajib di form lupa password", true),
		pick("turnstile_theme", "Tema widget", "auto", "auto", "light", "dark"),
		pick("turnstile_size", "Ukuran widget", "normal", "normal", "flexible", "compact"),
		number("lock_max_attempts", "Password salah sebelum diblokir", 5, 1, 100), number("lock_minutes", "Lama blokir (menit)", 60, 1, 1440),
		number("lock_strikes", "Blokir beruntun sebelum blokir panjang", 3, 1, 20), number("lock_long_hours", "Lama blokir panjang (jam)", 24, 1, 720),
		number("audit_retention_days", "Simpan audit log (hari, 0 = selamanya)", 0, 0, 3650)}},
}

var (
	colorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	pathRe  = regexp.MustCompile(`^[\w\-./:%?=&~+@#]*$`)
)

func (s Setting) def() string {
	if s.Env != "" {
		if v := os.Getenv(s.Env); v != "" {
			return v
		}
	}
	return s.Default
}

func (s Setting) problem(v string) string {
	ok := true
	switch s.Type {
	case "color":
		ok = colorRe.MatchString(v)
	case "number":
		n, err := strconv.Atoi(v)
		ok = err == nil && n >= s.Min && n <= s.Max
	case "select":
		ok = slices.Contains(s.Options, v)
	case "switch":
		ok = v == "0" || v == "1"
	case "textarea":
		ok = utf8.RuneCountInString(v) <= 2000
	default:
		ok = utf8.RuneCountInString(v) <= 500 && !strings.ContainsAny(v, "\r\n")
	}
	switch s.Name {
	case "app_name":
		ok = ok && strings.TrimSpace(v) != ""
	case "app_logo", "auth_image":
		ok = ok && pathRe.MatchString(v) && !strings.HasPrefix(strings.ToLower(v), "javascript:")
	case "email_from_address":
		if v != "" {
			a, err := mail.ParseAddress(v)
			ok = ok && err == nil && a.Address == v
		}
	}
	if !ok {
		return s.Label + " tidak valid."
	}
	return ""
}

// loadSettings: nilai tersimpan menimpa default; nilai rusak atau tabel hilang = default.
func loadSettings(c *core.Context) map[string]string {
	if v, ok := c.Cache["settings"].(map[string]string); ok {
		return v
	}
	out := map[string]string{}
	var all []Setting
	for _, g := range settingGroups {
		all = append(all, g.Fields...)
	}
	for _, s := range all {
		out[s.Name] = s.def()
	}
	if c.DB == nil { // belum terpasang: pakai nilai bawaan
		return out
	}
	if rows, err := c.DB.Get("settings"); err == nil {
		stored := map[string]string{}
		for _, r := range rows {
			stored[r.String("name")] = r.String("value")
		}
		for _, s := range all {
			if v, ok := stored[s.Name]; ok && s.problem(v) == "" && (s.Type != "password" || v != "") {
				out[s.Name] = v
			}
		}
	}
	cacheSet(c, "settings", out)
	return out
}

func cacheSet(c *core.Context, k string, v any) {
	if c.Cache == nil {
		c.Cache = map[string]any{}
	}
	c.Cache[k] = v
}

func setting(c *core.Context, k string) string { return loadSettings(c)[k] }
func on(c *core.Context, k string) bool        { return setting(c, k) == "1" }

func lockPolicy(c *core.Context) LockPolicy {
	n := func(k string) int { i, _ := strconv.Atoi(setting(c, k)); return i }
	return LockPolicy{n("lock_max_attempts"), n("lock_strikes"),
		time.Duration(n("lock_minutes")) * time.Minute, time.Duration(n("lock_long_hours")) * time.Hour}
}

func saveSettings(c *core.Context, values map[string]string) {
	c.Check(c.DB.Transaction(func(tx *db.DB) error {
		for name, value := range values {
			n, err := tx.Where("name", name).CountAllResults("settings")
			if err != nil {
				return err
			}
			row := db.Row{"value": value, "updated_at": helpers.Now()}
			if n > 0 {
				_, err = tx.Where("name", name).Update("settings", row)
			} else {
				row["name"] = name
				_, err = tx.Insert("settings", row)
			}
			if err != nil {
				return err
			}
		}
		return nil
	}))
	delete(c.Cache, "settings")
}

func settingsPage(c *core.Context) {
	old := loadSettings(c)
	values := map[string]string{}
	for k, v := range old {
		values[k] = v
	}
	var errs []string
	if c.IsPost() {
		save := map[string]string{}
		for _, g := range settingGroups {
			for _, s := range g.Fields {
				v := strings.TrimSpace(c.Post(s.Name))
				if _, sent := c.R.PostForm[s.Name]; !sent && s.Type != "switch" {
					continue // field yang tidak dikirim tidak diubah
				}
				switch s.Type {
				case "switch":
					if v != "" {
						v = "1"
					} else {
						v = "0"
					}
				case "textarea":
					v = strings.ReplaceAll(v, "\r\n", "\n")
				case "password":
					if v == "" {
						continue
					}
				}
				if p := s.problem(v); p != "" {
					errs = append(errs, p)
				}
				values[s.Name], save[s.Name] = v, v
			}
		}
		for _, g := range settingGroups {
			for _, s := range g.Fields {
				if s.Type == "switch" && values[s.Name] == "1" {
					for _, r := range s.Requires {
						if values[r] == "" {
							errs = append(errs, s.Label+": lengkapi dulu "+r+".")
						}
					}
				}
			}
		}
		if len(errs) == 0 {
			saveSettings(c, save)
			logUpdate(c, "settings", "", "pengaturan", toAny(old, save), toAny(save, save))
			c.Session.SetFlashdata("success", "Pengaturan disimpan.")
			c.Redirect("admin/settings")
			return
		}
		c.Status(422)
	}
	// nilai rahasia tidak pernah dikirim ke browser
	shown, isSet := map[string]string{}, map[string]bool{}
	for _, g := range settingGroups {
		for _, s := range g.Fields {
			if s.Type == "password" {
				isSet[s.Name] = values[s.Name] != ""
			} else {
				shown[s.Name] = values[s.Name]
			}
		}
	}
	c.View("admin/settings", map[string]any{"Title": "Pengaturan", "Groups": settingGroups, "Values": shown, "IsSet": isSet, "Errors": errs})
}

func settingsReset(c *core.Context) {
	if !post(c) {
		return
	}
	for _, g := range settingGroups {
		if g.Key != c.Post("group") {
			continue
		}
		var names []string
		for _, s := range g.Fields {
			names = append(names, s.Name)
		}
		_, err := c.DB.New().WhereIn("name", names).Delete("settings")
		c.Check(err)
		logEvent(c, "reset", "settings", "", g.Label, nil)
		c.Session.SetFlashdata("success", g.Label+" dikembalikan ke bawaan.")
		c.Redirect("admin/settings")
		return
	}
	c.Abort(404, "Grup tidak ditemukan.")
}

func toAny(m, keys map[string]string) map[string]any {
	out := map[string]any{}
	for k := range keys {
		out[k] = m[k]
	}
	return out
}

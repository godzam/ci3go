package application

import (
	"github.com/godzam/ci3go/system/core"
	db "github.com/godzam/ci3go/system/database"
	"io/fs"
	"slices"
	"sort"
	"sync"
)

// Module = satu fitur utuh yang hidup di package-nya sendiri
// (application/modules/<nama>): controller, model, view, rute, izin RBAC,
// menu, dan migrasinya. Salin foldernya ke aplikasi lain, daftarkan di
// application/modules/modules.go, selesai. Setara modul HMVC CI3.
type Module struct {
	// Name = nama modul sekaligus awalan view: c.View("<Name>/index").
	Name string
	// Order mengatur urutan rute, menu, dan izin (kecil lebih dulu).
	Order int
	// Controllers = application/modules/<Name>/controllers: "modul/controller" => method publik.
	Controllers map[string]core.Methods
	// Routes = pasangan {pola, target} seperti config/routes.php. Pola yang
	// lebih khusus ditulis lebih dulu.
	Routes [][2]string
	// Permissions = izin tetap modul; PermFunc untuk izin dinamis (mis. modul CRUD dari database).
	Permissions []PermGroup
	PermFunc    func(c *core.Context) []PermGroup
	// Menu = item sidebar tetap; MenuFunc = item dinamis yang ditaruh setelah semua item tetap.
	Menu     []MenuItem
	MenuFunc func(c *core.Context) []MenuItem
	// Migrations memakai nomor versi yang berbagi database dengan aplikasi PHP.
	Migrations []db.Migration
	// Views = isi folder views/ modul (go:embed). Disalin ke application/views/<Name>/ untuk menimpanya.
	Views fs.FS
	// Init dipanggil sekali saat Register: pasang hook, route khusus, fungsi template.
	Init func(a *core.App)
}

var (
	registryMu sync.Mutex
	registry   []Module
	extra      []PermGroup
)

// Use mendaftarkan modul. Modul bernama sama menggantikan yang lama.
func Use(modules ...Module) {
	registryMu.Lock()
	defer registryMu.Unlock()
	for _, m := range modules {
		registry = slices.DeleteFunc(registry, func(x Module) bool { return x.Name == m.Name })
		registry = append(registry, m)
	}
	sort.SliceStable(registry, func(i, j int) bool { return registry[i].Order < registry[j].Order })
}

// Modules mengembalikan modul terdaftar menurut Order.
func Modules() []Module {
	registryMu.Lock()
	defer registryMu.Unlock()
	return slices.Clone(registry)
}

// Reset mengosongkan registri (dipakai tes).
func Reset() {
	registryMu.Lock()
	registry, extra = nil, nil
	registryMu.Unlock()
}

// Register = config/routes.php + daftar controller seluruh modul terdaftar.
func Register(a *core.App) {
	a.Shared = shared
	a.ErrorPage = errorPage
	a.AddViews("", kernelViews())
	for _, m := range Modules() {
		if m.Views != nil {
			a.AddViews(m.Name, m.Views)
		}
		if m.Init != nil {
			m.Init(a)
		}
		for name, methods := range m.Controllers {
			a.Controller(name, methods)
		}
		for _, r := range m.Routes {
			a.Route(r[0], r[1])
		}
	}
}

// AllMigrations = migrasi inti ditambah migrasi tiap modul, urut versi.
func AllMigrations() []db.Migration {
	out := slices.Clone(Migrations)
	for _, m := range Modules() {
		out = append(out, m.Migrations...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out
}

// Migrate = "php index.php console migrate".
func Migrate(d *db.DB) error { return d.Migrate(AllMigrations()) }

// BuiltinPermissions = izin tetap semua modul (tanpa modul CRUD dinamis).
func BuiltinPermissions() []string {
	var out []string
	for _, m := range Modules() {
		for _, g := range m.Permissions {
			for _, p := range g.Perms {
				out = append(out, p.Key)
			}
		}
	}
	for _, g := range extraGroups() {
		for _, p := range g.Perms {
			out = append(out, p.Key)
		}
	}
	return out
}

func extraGroups() []PermGroup {
	registryMu.Lock()
	defer registryMu.Unlock()
	return slices.Clone(extra)
}

// AddPermissionGroup mendaftarkan izin milik kode aplikasi Anda yang bukan modul.
func AddPermissionGroup(key, label string, pairs ...string) {
	registryMu.Lock()
	extra = append(extra, Group(key, label, pairs...))
	registryMu.Unlock()
}

// MenuOf mengembalikan item menu milik satu modul yang boleh dilihat pengguna.
func MenuOf(c *core.Context, module string) []MenuItem {
	for _, m := range Modules() {
		if m.Name == module {
			items := slices.Clone(m.Menu)
			if m.MenuFunc != nil {
				items = append(items, m.MenuFunc(c)...)
			}
			var links []MenuItem
			for _, it := range visibleMenu(c, items) {
				if it.Section == "" {
					links = append(links, it)
				}
			}
			return links
		}
	}
	return nil
}

// HasModule menyatakan apakah modul dengan nama itu ikut ter-build dan terdaftar.
func HasModule(name string) bool {
	return slices.ContainsFunc(Modules(), func(m Module) bool { return m.Name == name })
}

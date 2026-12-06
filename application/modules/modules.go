// Package modules = application/modules CI3 (HMVC): satu package per fitur.
// Menambah modul: salin foldernya ke sini, impor, dan tambahkan ke All().
// Menghapus modul: hapus barisnya (dan foldernya bila tak dipakai lagi).
package modules

import (
	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/application/modules/audit"
	"github.com/godzam/ci3go/application/modules/auth"
	"github.com/godzam/ci3go/application/modules/crud"
	"github.com/godzam/ci3go/application/modules/dashboard"
	"github.com/godzam/ci3go/application/modules/example"
	"github.com/godzam/ci3go/application/modules/generator"
	"github.com/godzam/ci3go/application/modules/health"
	"github.com/godzam/ci3go/application/modules/install"
	"github.com/godzam/ci3go/application/modules/menus"
	"github.com/godzam/ci3go/application/modules/pages"
	"github.com/godzam/ci3go/application/modules/roles"
	"github.com/godzam/ci3go/application/modules/security"
	"github.com/godzam/ci3go/application/modules/settings"
	"github.com/godzam/ci3go/application/modules/users"
	"github.com/godzam/ci3go/application/modules/welcome"
)

// All = modul yang aktif di aplikasi ini. Tambahkan modul buatan Anda di sini
// (modul hasil generator ditambahkan otomatis lewat generated.go).
func All() []application.Module {
	return append([]application.Module{
		install.Module(), welcome.Module(), health.Module(), auth.Module(), dashboard.Module(),
		users.Module(), roles.Module(), pages.Module(), menus.Module(), settings.Module(),
		security.Module(), audit.Module(), crud.Module(), generator.Module(), example.Module(),
	}, generated()...)
}

// Register mendaftarkan semua modul ke kernel, lalu memasang rute dan controller ke app.
func Register() { application.Use(All()...) }

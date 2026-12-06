package application

import (
	"errors"
	"github.com/godzam/ci3go/system/core"
	"os"
	"strconv"
)

// InstallerEnabled: aktif saat pengembangan, atau bila INSTALLER_ENABLED=true.
func InstallerEnabled(a *core.App) bool {
	if v, err := strconv.ParseBool(os.Getenv("INSTALLER_ENABLED")); err == nil {
		return v
	}
	return !a.Production
}

func Writable(dir string) bool {
	if os.MkdirAll(dir, 0o755) != nil {
		return false
	}
	f, err := os.CreateTemp(dir, ".cek-*")
	if err != nil {
		return false
	}
	name := f.Name()
	return errors.Join(f.Close(), os.Remove(name)) == nil
}

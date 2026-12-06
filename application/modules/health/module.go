package health

import (
	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/system/core"
)

// Module mendaftarkan fitur health ke kernel (lihat application.Module).
func Module() application.Module {
	return application.Module{
		Name:        "health",
		Order:       6,
		Controllers: map[string]core.Methods{"health": {"index": health, "ready": ready}},
		Routes:      [][2]string{{"health/ready", "health/ready"}},
	}
}

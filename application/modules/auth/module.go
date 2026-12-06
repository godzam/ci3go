package auth

import (
	"embed"
	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/system/core"
)

//go:embed views
var viewFS embed.FS

// Module mendaftarkan fitur auth ke kernel (lihat application.Module).
func Module() application.Module {
	return application.Module{
		Name:  "auth",
		Order: 10,
		Controllers: map[string]core.Methods{
			"auth/auth":        {"login": login, "register": register, "logout": logout},
			"auth/account":     {"forgot": forgot, "reset": reset, "verify": verifyEmail, "resend": resend},
			"auth/google_auth": {"login": googleLogin, "callback": googleCallback},
		},
		Routes: [][2]string{
			{"login", "auth/auth/login"}, {"register", "auth/auth/register"}, {"logout", "auth/auth/logout"},
			{"forgot-password", "auth/account/forgot"}, {"reset-password/([a-f0-9]{64})", "auth/account/reset/$1"},
			{"verify-email/([a-f0-9]{64})", "auth/account/verify/$1"}, {"resend-verification", "auth/account/resend"},
			{"google/login", "auth/google_auth/login"}, {"google/callback", "auth/google_auth/callback"},
		},
		Views: application.ViewsOf(viewFS),
	}
}

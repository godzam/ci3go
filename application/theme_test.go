package application

import (
	"strings"
	"testing"
)

func TestPalette(t *testing.T) {
	css := palette("primary", "#0d6efd", false)
	for _, want := range []string{"--bs-primary:#0d6efd;", "--bs-primary-rgb:13, 110, 253;", "--bs-primary-bg-subtle:#cfe2ff;",
		"--app-primary-hover:#0b5ed7;", "--app-primary-contrast:#ffffff;", "--app-primary-hover-contrast:#ffffff;", "--bs-link-color:#0d6efd;"} {
		if !strings.Contains(css, want) {
			t.Errorf("tidak ada %q di %s", want, css)
		}
	}
	if light := palette("secondary", "#ffee00", false); !strings.Contains(light, "--app-secondary-contrast:#000000;") {
		t.Error("teks di atas warna terang harus hitam:", light)
	}
}

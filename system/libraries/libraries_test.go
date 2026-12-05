package libraries

import (
	"testing"

	"github.com/godzam/ci3go/system/helpers"
)

func TestLibraries(t *testing.T) {
	v := NewValidation(nil, func(k string) string { return map[string]string{"email": " bukan ", "age": ""}[k] }).
		SetRules("email", "Email", "trim|required|valid_email").SetRules("age", "Umur", "integer")
	ok, err := v.Run()
	if ok || err != nil || len(v.Errors) != 1 {
		t.Fatal(ok, err, v.Errors)
	}
	e, err := NewEncryption("0123456789012345678901234567890123")
	if err != nil {
		t.Fatal(err)
	}
	c, _ := e.Encrypt("halo")
	if p, err := e.Decrypt(c); err != nil || p != "halo" {
		t.Fatal(p, err)
	}
	h, _ := helpers.PasswordHash("abc12345")
	if h[:4] != "$2y$" || !helpers.PasswordVerify("abc12345", h) {
		t.Fatal(h)
	}
}

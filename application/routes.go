package application

import (
	"github.com/godzam/ci3go/system/core"
	"html/template"
	"regexp"
	"strings"
)

func htmlSafe(s string) template.HTML { return template.HTML(s) }

var imageRe = regexp.MustCompile(`^[\w\-./:%?=&~+@#]+$`)

func authImage(c *core.Context) template.HTMLAttr {
	v := SettingValue(c, "auth_image")
	if v == "" || !imageRe.MatchString(v) {
		return ""
	}
	if !strings.HasPrefix(v, "http") && !strings.HasPrefix(v, "/") {
		v = c.SiteURL(v)
	}
	return template.HTMLAttr(`style="background-image:url('` + template.HTMLEscapeString(v) + `')"`)
}

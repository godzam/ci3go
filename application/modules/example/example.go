package example

import (
	"github.com/godzam/ci3go/system/core"
)

func example(c *core.Context) {
	c.Layout = "public"
	c.View("example/index", map[string]any{"Title": "HMVC", "Items": []string{"Modul example", "Controller", "View"}})
}

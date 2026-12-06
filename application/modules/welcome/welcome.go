package welcome

import (
	"github.com/godzam/ci3go/system/core"
)

func welcome(c *core.Context) {
	c.Layout = "public"
	c.View("welcome/index", map[string]any{})
}

package application

import (
	"github.com/godzam/ci3go/system/helpers"
)

// SanitizeHTML = App\Page\Html::sanitize.
func SanitizeHTML(input string, link func(string) string) string {
	return helpers.SanitizeHTML(input, link)
}

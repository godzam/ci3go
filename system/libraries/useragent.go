package libraries

import (
	"net/http"
	"regexp"
	"strings"
)

// UserAgent = library user_agent CI3.
type UserAgent struct {
	String, Platform, Browser, Version, Mobile, Robot string
	Referrer                                          string
	Languages                                         []string
}

type pattern struct{ key, name string }

var platforms = []pattern{{"windows nt 10", "Windows 10/11"}, {"windows nt 6.3", "Windows 8.1"}, {"windows nt 6.1", "Windows 7"}, {"windows", "Windows"},
	{"android", "Android"}, {"iphone", "iOS"}, {"ipad", "iOS"}, {"mac os x", "Mac OS X"}, {"cros", "ChromeOS"}, {"linux", "Linux"}}

// Urutan penting: Edge dan Opera juga menyebut Chrome, Chrome menyebut Safari.
var browsers = []pattern{{"edg", "Edge"}, {"opr", "Opera"}, {"samsungbrowser", "Samsung Internet"}, {"ucbrowser", "UC Browser"},
	{"firefox", "Firefox"}, {"fxios", "Firefox"}, {"crios", "Chrome"}, {"chrome", "Chrome"}, {"version", "Safari"}, {"msie", "Internet Explorer"}, {"trident", "Internet Explorer"}}

var robots = []pattern{{"googlebot", "Googlebot"}, {"bingbot", "Bing"}, {"duckduckbot", "DuckDuckBot"}, {"yandex", "Yandex"}, {"baiduspider", "Baidu"},
	{"facebookexternalhit", "Facebook"}, {"twitterbot", "Twitter"}, {"whatsapp", "WhatsApp"}, {"telegrambot", "Telegram"}, {"crawler", "Crawler"}, {"spider", "Spider"}, {"bot", "Bot"}}

var mobiles = []pattern{{"iphone", "iPhone"}, {"ipad", "iPad"}, {"ipod", "iPod"}, {"android", "Android"}, {"windows phone", "Windows Phone"},
	{"blackberry", "BlackBerry"}, {"opera mini", "Opera Mini"}, {"mobile", "Mobile"}}

func find(s string, list []pattern) string {
	for _, p := range list {
		if strings.Contains(s, p.key) {
			return p.name
		}
	}
	return ""
}

func ParseUserAgent(r *http.Request) UserAgent {
	u := UserAgent{String: r.UserAgent(), Referrer: r.Referer()}
	l := strings.ToLower(u.String)
	u.Platform, u.Robot = find(l, platforms), find(l, robots)
	if u.Robot == "" {
		u.Mobile = find(l, mobiles)
		for _, b := range browsers {
			if m := regexp.MustCompile(regexp.QuoteMeta(b.key) + `[a-z]*[ /:]?([0-9][0-9.]*)`).FindStringSubmatch(l); m != nil {
				u.Browser, u.Version = b.name, m[1]
				break
			}
		}
	}
	for _, part := range strings.Split(r.Header.Get("Accept-Language"), ",") {
		if code, _, _ := strings.Cut(strings.TrimSpace(part), ";"); code != "" {
			u.Languages = append(u.Languages, strings.ToLower(code))
		}
	}
	return u
}

func (u UserAgent) IsMobile() bool  { return u.Mobile != "" }
func (u UserAgent) IsRobot() bool   { return u.Robot != "" }
func (u UserAgent) IsBrowser() bool { return u.Browser != "" }
func (u UserAgent) IsReferral(host string) bool {
	return u.Referrer != "" && !strings.Contains(u.Referrer, "://"+host)
}

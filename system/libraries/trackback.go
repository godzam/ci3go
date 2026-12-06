package libraries

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Trackback = library trackback CI3.
type Trackback struct{ URL, Title, Excerpt, BlogName string }

// SendTrackback mengirim trackback ke alamat ping.
func SendTrackback(ctx context.Context, ping string, t Trackback) error {
	form := url.Values{"url": {t.URL}, "title": {t.Title}, "excerpt": {t.Excerpt}, "blog_name": {t.BlogName}, "charset": {"utf-8"}}
	req, err := http.NewRequestWithContext(ctx, "POST", ping, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var out struct {
		Error   *int   `xml:"error"`
		Message string `xml:"message"`
	}
	if err := xml.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&out); err != nil {
		return fmt.Errorf("trackback: respons tidak valid: %w", err)
	}
	if out.Error == nil || *out.Error != 0 {
		return errors.New("trackback ditolak: " + out.Message)
	}
	return nil
}

// ReceiveTrackback membaca trackback masuk (rute tanpa CSRF).
func ReceiveTrackback(r *http.Request) (Trackback, error) {
	t := Trackback{URL: r.PostFormValue("url"), Title: r.PostFormValue("title"), Excerpt: r.PostFormValue("excerpt"), BlogName: r.PostFormValue("blog_name")}
	u, err := url.Parse(t.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return t, errors.New("url trackback tidak valid")
	}
	return t, nil
}

// TrackbackResponse = send_success()/send_error().
func TrackbackResponse(err error) string {
	if err == nil {
		return xml.Header + "<response><error>0</error></response>"
	}
	return xml.Header + "<response><error>1</error><message>" + rpcEscape(err.Error()) + "</message></response>"
}

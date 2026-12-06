package application

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"github.com/godzam/ci3go/system/core"
	db "github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/helpers"
	"github.com/godzam/ci3go/system/libraries"
	"log"
	"net/url"
	"os"
	"strings"
	"time"
)

func TokenHash(t string) string {
	s := sha256.Sum256([]byte(t))
	return hex.EncodeToString(s[:])
}

func RandomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func IssueToken(c *core.Context, userID any, kind string, ttl time.Duration) string {
	plain := RandomHex(32)
	c.Check(c.DB.Transaction(func(tx *db.DB) error {
		if _, err := tx.Where("user_id", userID).Where("type", kind).Where("used_at", nil).Delete("user_tokens"); err != nil {
			return err
		}
		_, err := tx.Insert("user_tokens", db.Row{"user_id": userID, "type": kind, "token_hash": TokenHash(plain),
			"expires_at": time.Now().Add(ttl).Format(helpers.MySQL), "created_at": helpers.Now()})
		return err
	}))
	return plain
}

func FindToken(c *core.Context, plain, kind string) db.Row {
	r, err := c.DB.Where("token_hash", TokenHash(plain)).Where("type", kind).Where("used_at", nil).
		Where("expires_at >", helpers.Now()).Row("user_tokens")
	c.Check(err)
	return r
}

// consumeToken atomik: hanya satu request yang bisa memakai satu token.
func ConsumeToken(c *core.Context, plain, kind string) db.Row {
	r := FindToken(c, plain, kind)
	if r == nil {
		return nil
	}
	n, err := c.DB.Where("id", r["id"]).Where("used_at", nil).Where("expires_at >", helpers.Now()).
		Update("user_tokens", db.Row{"used_at": helpers.Now()})
	c.Check(err)
	if n != 1 {
		return nil
	}
	return r
}

// MailSender mengirim email aplikasi. Ganti untuk memakai layanan lain (atau di tes).
var MailSender = sendMail

func sendMail(from, fromName, to, subject, body string) error {
	switch p := strings.ToLower(os.Getenv("MAIL_PROTOCOL")); p {
	case "log":
		if os.Getenv("CI_ENV") == "production" {
			return fmt.Errorf("MAIL_PROTOCOL=log tidak dipakai di production")
		}
		if err := os.MkdirAll("storage/logs", 0o700); err != nil {
			return err
		}
		f, err := os.OpenFile("storage/logs/mail-"+time.Now().Format("2006-01-02")+".log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(f, "=== %s\nTo: %s\nFrom: %s <%s>\nSubject: %s\n\n%s\n\n", time.Now().Format(time.RFC3339), to, fromName, from, subject, body)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return err
	default:
		e := libraries.Email{Host: os.Getenv("SMTP_HOST"), Port: os.Getenv("SMTP_PORT"), User: os.Getenv("SMTP_USER"), Pass: os.Getenv("SMTP_PASS"),
			Crypto: os.Getenv("SMTP_CRYPTO"), From: from, FromName: fromName, Text: true}
		if e.Port == "" {
			e.Port = "587"
		}
		if p != "smtp" {
			e.Protocol = "sendmail"
		} else if e.Host == "" {
			return fmt.Errorf("SMTP_HOST belum diisi")
		}
		return e.Send(to, subject, body)
	}
}

// Mail mengirim email teks memakai pengirim dari Pengaturan.
func Mail(c *core.Context, to, subject, body string) bool {
	from, name := SettingValue(c, "email_from_address"), SettingValue(c, "email_from_name")
	if from == "" {
		from = os.Getenv("MAIL_FROM_ADDRESS")
	}
	if from == "" {
		host := "localhost"
		if u, err := url.Parse(c.App.BaseURL); err == nil && strings.Contains(u.Hostname(), ".") {
			host = u.Hostname()
		}
		from = "no-reply@" + host
	}
	if name == "" {
		name = os.Getenv("MAIL_FROM_NAME")
	}
	if name == "" {
		name = SettingValue(c, "app_name")
	}
	if err := MailSender(from, name, to, subject, body); err != nil {
		log.Printf("mailer: %v", err)
		return false
	}
	return true
}

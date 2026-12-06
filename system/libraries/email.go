package libraries

import (
	"bytes"
	"crypto/tls"
	"errors"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"os/exec"
	"strings"
	"time"
)

// Email = email library CI3. Protocol: "smtp" (default) atau "sendmail".
// Crypto: "ssl" (TLS langsung, port 465), "tls" (STARTTLS wajib), kosong = STARTTLS bila tersedia.
type Email struct {
	Host, Port, User, Pass, From string
	FromName, Crypto, Protocol   string
	Text                         bool // mailtype text
}

func (e Email) message(to, subject, body string) ([]byte, error) {
	if strings.ContainsAny(to+subject+e.From+e.FromName, "\r\n") {
		return nil, errors.New("header email tidak valid")
	}
	for _, a := range []string{to, e.From} {
		if p, err := mail.ParseAddress(a); err != nil || p.Address != a {
			return nil, errors.New("alamat email tidak valid")
		}
	}
	kind := "text/html"
	if e.Text {
		kind = "text/plain"
	}
	var b bytes.Buffer
	b.WriteString("From: " + (&mail.Address{Name: e.FromName, Address: e.From}).String() + "\r\nTo: " + to +
		"\r\nSubject: " + mime.QEncoding.Encode("utf-8", subject) + "\r\nDate: " + time.Now().Format(time.RFC1123Z) +
		"\r\nMIME-Version: 1.0\r\nContent-Type: " + kind + "; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n")
	w := quotedprintable.NewWriter(&b)
	if _, err := w.Write([]byte(body)); err != nil {
		return nil, err
	}
	err := w.Close()
	return b.Bytes(), err
}

func (e Email) Send(to, subject, body string) error {
	msg, err := e.message(to, subject, body)
	if err != nil {
		return err
	}
	if e.Protocol == "sendmail" {
		cmd := exec.Command("/usr/sbin/sendmail", "-i", "-f", e.From, "--", to)
		cmd.Stdin = bytes.NewReader(msg)
		return cmd.Run()
	}
	addr := net.JoinHostPort(e.Host, e.Port)
	conn, err := net.DialTimeout("tcp", addr, 10*time.Second)
	if err != nil {
		return err
	}
	if err := conn.SetDeadline(time.Now().Add(20 * time.Second)); err != nil {
		return errors.Join(err, conn.Close())
	}
	cfg := &tls.Config{ServerName: e.Host}
	if e.Crypto == "ssl" {
		conn = tls.Client(conn, cfg)
	}
	c, err := smtp.NewClient(conn, e.Host)
	if err != nil {
		return errors.Join(err, conn.Close())
	}
	defer c.Close()
	if e.Crypto != "ssl" {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(cfg); err != nil {
				return err
			}
		} else if e.Crypto == "tls" {
			return errors.New("server tidak mendukung STARTTLS")
		}
	}
	if e.User != "" {
		if err := c.Auth(smtp.PlainAuth("", e.User, e.Pass, e.Host)); err != nil {
			return err
		}
	}
	if err := c.Mail(e.From); err != nil {
		return err
	}
	if err := c.Rcpt(to); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

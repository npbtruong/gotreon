// Package mailer delivers the messages of the email outbox.
package mailer

import (
	"bytes"
	"fmt"
	"log/slog"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"time"
)

type Mailer interface {
	Send(to, subject, html string) error
	Name() string
}

// Log only writes a line; the message itself stays visible in the admin outbox.
type Log struct{ Logger *slog.Logger }

func (m Log) Send(to, subject, _ string) error {
	m.Logger.Info("email (not sent, SMTP disabled)", "to", to, "subject", subject)
	return nil
}
func (m Log) Name() string { return "log" }

type SMTP struct{ Addr, User, Pass, From string }

func (m SMTP) Name() string { return "smtp" }

func (m SMTP) Send(to, subject, html string) error {
	from, err := mail.ParseAddress(m.From)
	if err != nil {
		return err
	}
	rcpt, err := mail.ParseAddress(to)
	if err != nil {
		return err
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\n", from.String(), rcpt.String(), mime.QEncoding.Encode("utf-8", subject), time.Now().Format(time.RFC1123Z))
	b.WriteString("MIME-Version: 1.0\r\nContent-Type: text/html; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n")
	w := quotedprintable.NewWriter(&b)
	_, _ = w.Write([]byte(html))
	_ = w.Close()

	var auth smtp.Auth
	if m.User != "" {
		host, _, _ := net.SplitHostPort(m.Addr)
		auth = smtp.PlainAuth("", m.User, m.Pass, host)
	}
	return smtp.SendMail(m.Addr, auth, from.Address, []string{rcpt.Address}, b.Bytes())
}

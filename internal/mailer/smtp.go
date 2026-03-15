package mailer

import (
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"strconv"
	"strings"
)

type smtpAdapter struct {
	host     string
	port     int
	user     string
	password string
	protocol string // "tls", "ssl", or ""
}

func newSMTPAdapter(opts map[string]string) (*smtpAdapter, error) {
	a := &smtpAdapter{
		host:     opts["host"],
		port:     25,
		protocol: opts["protocol"],
		user:     opts["user"],
		password: opts["password"],
	}
	if p, ok := opts["port"]; ok {
		n, err := strconv.Atoi(p)
		if err == nil {
			a.port = n
		}
	}
	if a.host == "" {
		a.host = "localhost"
	}
	return a, nil
}

func (a *smtpAdapter) Type() string { return "smtp" }

func (a *smtpAdapter) Send(msg *EmailMessage) (string, error) {
	addr := net.JoinHostPort(a.host, strconv.Itoa(a.port))
	raw := buildMIME(msg)

	recipients := make([]string, 0, len(msg.To)+len(msg.CC))
	for _, r := range msg.To {
		recipients = append(recipients, r.Address)
	}
	for _, r := range msg.CC {
		recipients = append(recipients, r.Address)
	}

	var auth smtp.Auth
	if a.user != "" {
		auth = smtp.PlainAuth("", a.user, a.password, a.host)
	}

	switch a.protocol {
	case "ssl", "tls":
		return "", a.sendTLS(addr, auth, msg.From.Address, recipients, raw)
	default:
		return "", smtp.SendMail(addr, auth, msg.From.Address, recipients, raw)
	}
}

func (a *smtpAdapter) sendTLS(addr string, auth smtp.Auth, from string, to []string, raw []byte) error {
	conn, err := tls.Dial("tcp", addr, &tls.Config{ServerName: a.host})
	if err != nil {
		return fmt.Errorf("tls dial: %w", err)
	}
	client, err := smtp.NewClient(conn, a.host)
	if err != nil {
		return fmt.Errorf("smtp client: %w", err)
	}
	defer func() { _ = client.Close() }()

	if auth != nil {
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}
	if err := client.Mail(from); err != nil {
		return fmt.Errorf("smtp mail: %w", err)
	}
	for _, r := range to {
		if err := client.Rcpt(r); err != nil {
			return fmt.Errorf("smtp rcpt %s: %w", r, err)
		}
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("smtp data: %w", err)
	}
	if _, err := w.Write(raw); err != nil {
		return fmt.Errorf("smtp write: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("smtp close data: %w", err)
	}
	return client.Quit()
}

func buildMIME(msg *EmailMessage) []byte {
	var b strings.Builder
	boundary := "----=_PhorgeMailer_" + randomBoundary()

	b.WriteString("From: " + formatAddr(msg.From) + "\r\n")
	if len(msg.To) > 0 {
		addrs := make([]string, len(msg.To))
		for i, a := range msg.To {
			addrs[i] = formatAddr(a)
		}
		b.WriteString("To: " + strings.Join(addrs, ", ") + "\r\n")
	}
	if len(msg.CC) > 0 {
		addrs := make([]string, len(msg.CC))
		for i, a := range msg.CC {
			addrs[i] = formatAddr(a)
		}
		b.WriteString("Cc: " + strings.Join(addrs, ", ") + "\r\n")
	}
	if msg.ReplyTo != nil {
		b.WriteString("Reply-To: " + formatAddr(*msg.ReplyTo) + "\r\n")
	}
	b.WriteString("Subject: " + mime.QEncoding.Encode("utf-8", msg.Subject) + "\r\n")

	for _, h := range msg.Headers {
		name := sanitizeHeaderValue(h.Name)
		value := sanitizeHeaderValue(h.Value)
		b.WriteString(name + ": " + value + "\r\n")
	}

	b.WriteString("MIME-Version: 1.0\r\n")

	hasAttachments := len(msg.Attachments) > 0
	hasHTML := msg.HTMLBody != ""

	if hasAttachments {
		b.WriteString("Content-Type: multipart/mixed; boundary=\"" + boundary + "\"\r\n")
		b.WriteString("\r\n")
		writeBodyParts(&b, msg, boundary)
		for _, att := range msg.Attachments {
			b.WriteString("--" + boundary + "\r\n")
			ct := att.MimeType
			if ct == "" {
				ct = "application/octet-stream"
			}
			b.WriteString("Content-Type: " + ct + "; name=\"" + att.Filename + "\"\r\n")
			b.WriteString("Content-Disposition: attachment; filename=\"" + att.Filename + "\"\r\n")
			b.WriteString("Content-Transfer-Encoding: base64\r\n")
			b.WriteString("\r\n")
			b.WriteString(att.Data + "\r\n")
		}
		b.WriteString("--" + boundary + "--\r\n")
	} else if hasHTML {
		altBoundary := boundary + "_alt"
		b.WriteString("Content-Type: multipart/alternative; boundary=\"" + altBoundary + "\"\r\n")
		b.WriteString("\r\n")
		b.WriteString("--" + altBoundary + "\r\n")
		b.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
		b.WriteString("Content-Transfer-Encoding: base64\r\n\r\n")
		b.WriteString(base64.StdEncoding.EncodeToString([]byte(msg.TextBody)) + "\r\n")
		b.WriteString("--" + altBoundary + "\r\n")
		b.WriteString("Content-Type: text/html; charset=utf-8\r\n")
		b.WriteString("Content-Transfer-Encoding: base64\r\n\r\n")
		b.WriteString(base64.StdEncoding.EncodeToString([]byte(msg.HTMLBody)) + "\r\n")
		b.WriteString("--" + altBoundary + "--\r\n")
	} else {
		b.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
		b.WriteString("Content-Transfer-Encoding: base64\r\n\r\n")
		b.WriteString(base64.StdEncoding.EncodeToString([]byte(msg.TextBody)) + "\r\n")
	}

	return []byte(b.String())
}

func writeBodyParts(b *strings.Builder, msg *EmailMessage, boundary string) {
	altBoundary := boundary + "_alt"
	b.WriteString("--" + boundary + "\r\n")

	if msg.HTMLBody != "" {
		b.WriteString("Content-Type: multipart/alternative; boundary=\"" + altBoundary + "\"\r\n\r\n")
		b.WriteString("--" + altBoundary + "\r\n")
		b.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
		b.WriteString("Content-Transfer-Encoding: base64\r\n\r\n")
		b.WriteString(base64.StdEncoding.EncodeToString([]byte(msg.TextBody)) + "\r\n")
		b.WriteString("--" + altBoundary + "\r\n")
		b.WriteString("Content-Type: text/html; charset=utf-8\r\n")
		b.WriteString("Content-Transfer-Encoding: base64\r\n\r\n")
		b.WriteString(base64.StdEncoding.EncodeToString([]byte(msg.HTMLBody)) + "\r\n")
		b.WriteString("--" + altBoundary + "--\r\n")
	} else {
		b.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
		b.WriteString("Content-Transfer-Encoding: base64\r\n\r\n")
		b.WriteString(base64.StdEncoding.EncodeToString([]byte(msg.TextBody)) + "\r\n")
	}
}

func formatAddr(a Address) string {
	if a.Name != "" {
		return mime.QEncoding.Encode("utf-8", a.Name) + " <" + a.Address + ">"
	}
	return a.Address
}

func sanitizeHeaderValue(s string) string {
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\n", "")
	return s
}

func randomBoundary() string {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		panic("crypto/rand unavailable: " + err.Error())
	}
	return hex.EncodeToString(buf[:])
}

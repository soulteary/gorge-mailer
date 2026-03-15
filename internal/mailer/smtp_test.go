package mailer

import (
	"strings"
	"testing"
)

func TestBuildMIME_PlainText(t *testing.T) {
	msg := &EmailMessage{
		From:     Address{Name: "Sender", Address: "sender@example.com"},
		To:       []Address{{Address: "to@example.com"}},
		Subject:  "Test Subject",
		TextBody: "Hello, World!",
	}

	raw := string(buildMIME(msg))

	if !strings.Contains(raw, "Subject:") {
		t.Fatal("missing Subject header")
	}
	if !strings.Contains(raw, "From:") {
		t.Fatal("missing From header")
	}
	if !strings.Contains(raw, "To: to@example.com") {
		t.Fatal("missing To header")
	}
	if !strings.Contains(raw, "text/plain") {
		t.Fatal("missing text/plain content-type")
	}
}

func TestBuildMIME_WithHTML(t *testing.T) {
	msg := &EmailMessage{
		From:     Address{Address: "sender@example.com"},
		To:       []Address{{Address: "to@example.com"}},
		Subject:  "HTML Test",
		TextBody: "Plain text",
		HTMLBody: "<h1>HTML</h1>",
	}

	raw := string(buildMIME(msg))

	if !strings.Contains(raw, "multipart/alternative") {
		t.Fatal("expected multipart/alternative")
	}
	if !strings.Contains(raw, "text/plain") {
		t.Fatal("missing text/plain part")
	}
	if !strings.Contains(raw, "text/html") {
		t.Fatal("missing text/html part")
	}
}

func TestBuildMIME_WithAttachments(t *testing.T) {
	msg := &EmailMessage{
		From:     Address{Address: "sender@example.com"},
		To:       []Address{{Address: "to@example.com"}},
		Subject:  "Attachment Test",
		TextBody: "See attachment",
		Attachments: []Attachment{
			{Filename: "test.txt", MimeType: "text/plain", Data: "SGVsbG8="},
		},
	}

	raw := string(buildMIME(msg))

	if !strings.Contains(raw, "multipart/mixed") {
		t.Fatal("expected multipart/mixed")
	}
	if !strings.Contains(raw, "test.txt") {
		t.Fatal("missing attachment filename")
	}
}

func TestBuildMIME_WithCC(t *testing.T) {
	msg := &EmailMessage{
		From:     Address{Address: "sender@example.com"},
		To:       []Address{{Address: "to@example.com"}},
		CC:       []Address{{Address: "cc@example.com"}},
		Subject:  "CC Test",
		TextBody: "Hello",
	}

	raw := string(buildMIME(msg))
	if !strings.Contains(raw, "Cc: cc@example.com") {
		t.Fatal("missing Cc header")
	}
}

func TestBuildMIME_WithReplyTo(t *testing.T) {
	msg := &EmailMessage{
		From:     Address{Address: "sender@example.com"},
		To:       []Address{{Address: "to@example.com"}},
		ReplyTo:  &Address{Address: "reply@example.com"},
		Subject:  "Reply-To Test",
		TextBody: "Hello",
	}

	raw := string(buildMIME(msg))
	if !strings.Contains(raw, "Reply-To: reply@example.com") {
		t.Fatal("missing Reply-To header")
	}
}

func TestBuildMIME_CustomHeaders(t *testing.T) {
	msg := &EmailMessage{
		From:    Address{Address: "sender@example.com"},
		To:      []Address{{Address: "to@example.com"}},
		Subject: "Header Test",
		Headers: []Header{
			{Name: "X-Custom-Header", Value: "custom-value"},
		},
		TextBody: "Hello",
	}

	raw := string(buildMIME(msg))
	if !strings.Contains(raw, "X-Custom-Header: custom-value") {
		t.Fatal("missing custom header")
	}
}

func TestFormatAddr(t *testing.T) {
	got := formatAddr(Address{Address: "user@example.com"})
	if got != "user@example.com" {
		t.Fatalf("plain address: got %q, want %q", got, "user@example.com")
	}

	got = formatAddr(Address{Name: "User", Address: "user@example.com"})
	if !strings.Contains(got, "<user@example.com>") {
		t.Fatalf("named address should contain <addr>: got %q", got)
	}
	if !strings.Contains(got, "User") {
		t.Fatalf("named address should contain display name: got %q", got)
	}
}

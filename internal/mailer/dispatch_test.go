package mailer

import (
	"strings"
	"testing"

	"github.com/soulteary/gorge-mailer/internal/config"
)

func TestNewDispatcher_UnknownType(t *testing.T) {
	_, err := NewDispatcher([]config.MailerSpec{
		{Key: "bad", Type: "foobar"},
	})
	if err == nil || !strings.Contains(err.Error(), "unknown mailer type") {
		t.Fatalf("expected unknown mailer type error, got: %v", err)
	}
}

func TestNewDispatcher_TestAdapter(t *testing.T) {
	d, err := NewDispatcher([]config.MailerSpec{
		{Key: "t1", Type: "test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.MailerKeys()) != 1 || d.MailerKeys()[0] != "t1" {
		t.Fatalf("expected [t1], got %v", d.MailerKeys())
	}
}

func TestDispatcher_Send(t *testing.T) {
	d, err := NewDispatcher([]config.MailerSpec{
		{Key: "primary", Type: "test"},
	})
	if err != nil {
		t.Fatal(err)
	}

	msg := &EmailMessage{
		From:    Address{Address: "sender@example.com"},
		To:      []Address{{Address: "rcpt@example.com"}},
		Subject: "Hello",
	}

	result, err := d.Send(msg)
	if err != nil {
		t.Fatal(err)
	}
	if result.MailerKey != "primary" {
		t.Fatalf("expected primary, got %s", result.MailerKey)
	}
	if result.MessageID != "test-1" {
		t.Fatalf("expected test-1, got %s", result.MessageID)
	}
}

func TestDispatcher_SendWith(t *testing.T) {
	d, err := NewDispatcher([]config.MailerSpec{
		{Key: "a", Type: "test", Priority: 10},
		{Key: "b", Type: "test", Priority: 5},
	})
	if err != nil {
		t.Fatal(err)
	}

	msg := &EmailMessage{
		From:    Address{Address: "sender@example.com"},
		To:      []Address{{Address: "rcpt@example.com"}},
		Subject: "Hello",
	}

	result, err := d.SendWith(msg, []string{"b"})
	if err != nil {
		t.Fatal(err)
	}
	if result.MailerKey != "b" {
		t.Fatalf("expected b, got %s", result.MailerKey)
	}
}

func TestDispatcher_NoMailers(t *testing.T) {
	d, _ := NewDispatcher(nil)
	msg := &EmailMessage{
		From:    Address{Address: "sender@example.com"},
		To:      []Address{{Address: "rcpt@example.com"}},
		Subject: "Hello",
	}

	_, err := d.Send(msg)
	if err == nil || !strings.Contains(err.Error(), "no mailers configured") {
		t.Fatalf("expected no mailers error, got: %v", err)
	}
}

func TestDispatcher_MailerInfo(t *testing.T) {
	d, err := NewDispatcher([]config.MailerSpec{
		{Key: "sg", Type: "test", Priority: 10},
	})
	if err != nil {
		t.Fatal(err)
	}

	info := d.MailerInfo()
	if len(info) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(info))
	}
	if info[0]["key"] != "sg" || info[0]["type"] != "test" {
		t.Fatalf("unexpected info: %v", info[0])
	}
}

func TestDispatcher_PriorityOrder(t *testing.T) {
	d, err := NewDispatcher([]config.MailerSpec{
		{Key: "low", Type: "test", Priority: 1},
		{Key: "high", Type: "test", Priority: 100},
		{Key: "mid", Type: "test", Priority: 50},
	})
	if err != nil {
		t.Fatal(err)
	}

	keys := d.MailerKeys()
	if keys[0] != "high" || keys[1] != "mid" || keys[2] != "low" {
		t.Fatalf("expected [high mid low], got %v", keys)
	}
}

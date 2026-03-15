package mailer

import (
	"fmt"

	"github.com/soulteary/gorge-mailer/internal/config"
)

type Adapter interface {
	Type() string
	Send(msg *EmailMessage) (messageID string, err error)
}

func NewAdapter(spec config.MailerSpec) (Adapter, error) {
	switch spec.Type {
	case "smtp":
		return newSMTPAdapter(spec.Options)
	case "sendmail":
		return newSendmailAdapter(spec.Options)
	case "ses":
		return newSESAdapter(spec.Options)
	case "sendgrid":
		return newSendGridAdapter(spec.Options)
	case "mailgun":
		return newMailgunAdapter(spec.Options)
	case "postmark":
		return newPostmarkAdapter(spec.Options)
	case "test":
		return newTestAdapter()
	default:
		return nil, fmt.Errorf("unknown mailer type: %s", spec.Type)
	}
}

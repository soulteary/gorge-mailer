package mailer

type Address struct {
	Name    string `json:"name,omitempty"`
	Address string `json:"address"`
}

type Header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type Attachment struct {
	Filename string `json:"filename"`
	MimeType string `json:"mimeType"`
	Data     string `json:"data"` // base64-encoded
}

type EmailMessage struct {
	From        Address      `json:"from"`
	ReplyTo     *Address     `json:"replyTo,omitempty"`
	To          []Address    `json:"to"`
	CC          []Address    `json:"cc,omitempty"`
	Subject     string       `json:"subject"`
	TextBody    string       `json:"textBody,omitempty"`
	HTMLBody    string       `json:"htmlBody,omitempty"`
	Headers     []Header     `json:"headers,omitempty"`
	Attachments []Attachment `json:"attachments,omitempty"`
}

type SendResult struct {
	MailerKey string `json:"mailerKey"`
	MessageID string `json:"messageId,omitempty"`
}

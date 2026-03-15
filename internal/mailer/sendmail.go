package mailer

import (
	"bytes"
	"fmt"
	"os/exec"
)

type sendmailAdapter struct {
	path string
}

func newSendmailAdapter(opts map[string]string) (*sendmailAdapter, error) {
	path := opts["path"]
	if path == "" {
		path = "/usr/sbin/sendmail"
	}
	return &sendmailAdapter{path: path}, nil
}

func (a *sendmailAdapter) Type() string { return "sendmail" }

func (a *sendmailAdapter) Send(msg *EmailMessage) (string, error) {
	recipients := make([]string, 0, len(msg.To)+len(msg.CC))
	for _, r := range msg.To {
		recipients = append(recipients, r.Address)
	}
	for _, r := range msg.CC {
		recipients = append(recipients, r.Address)
	}

	args := append([]string{"-oi", "-f", msg.From.Address, "--"}, recipients...)
	cmd := exec.Command(a.path, args...)
	cmd.Stdin = bytes.NewReader(buildMIME(msg))

	output, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("sendmail: %w: %s", err, string(output))
	}
	return "", nil
}

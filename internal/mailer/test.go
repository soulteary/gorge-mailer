package mailer

import (
	"encoding/base64"
	"fmt"
	"sync"
)

type testAdapter struct {
	mu       sync.Mutex
	messages []*EmailMessage
	counter  int
}

func newTestAdapter() (*testAdapter, error) {
	return &testAdapter{}, nil
}

func (a *testAdapter) Type() string { return "test" }

func (a *testAdapter) Send(msg *EmailMessage) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.counter++
	a.messages = append(a.messages, msg)
	return fmt.Sprintf("test-%d", a.counter), nil
}

func (a *testAdapter) Messages() []*EmailMessage {
	a.mu.Lock()
	defer a.mu.Unlock()
	cp := make([]*EmailMessage, len(a.messages))
	copy(cp, a.messages)
	return cp
}

func (a *testAdapter) Reset() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.messages = nil
	a.counter = 0
}

func decodeBase64(s string) ([]byte, error) {
	return base64.StdEncoding.DecodeString(s)
}

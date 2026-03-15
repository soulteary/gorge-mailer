package mailer

import (
	"fmt"
	"log"
	"sort"

	"github.com/soulteary/gorge-mailer/internal/config"
)

type PermanentError struct {
	Err error
}

func (e *PermanentError) Error() string { return e.Err.Error() }
func (e *PermanentError) Unwrap() error { return e.Err }

type Dispatcher struct {
	adapters []namedAdapter
}

type namedAdapter struct {
	key      string
	priority int
	adapter  Adapter
}

func NewDispatcher(specs []config.MailerSpec) (*Dispatcher, error) {
	adapters := make([]namedAdapter, 0, len(specs))

	nextPriority := -1
	for _, spec := range specs {
		a, err := NewAdapter(spec)
		if err != nil {
			return nil, fmt.Errorf("mailer %q: %w", spec.Key, err)
		}

		pri := spec.Priority
		if pri == 0 {
			pri = nextPriority
			nextPriority--
		}

		adapters = append(adapters, namedAdapter{
			key:      spec.Key,
			priority: pri,
			adapter:  a,
		})
	}

	sort.Slice(adapters, func(i, j int) bool {
		return adapters[i].priority > adapters[j].priority
	})

	return &Dispatcher{adapters: adapters}, nil
}

func (d *Dispatcher) Send(msg *EmailMessage) (*SendResult, error) {
	if len(d.adapters) == 0 {
		return nil, fmt.Errorf("no mailers configured")
	}

	var lastErr error
	for _, na := range d.adapters {
		messageID, err := na.adapter.Send(msg)
		if err == nil {
			return &SendResult{
				MailerKey: na.key,
				MessageID: messageID,
			}, nil
		}

		log.Printf("[mailer] %s (%s) failed: %v", na.key, na.adapter.Type(), err)

		if _, ok := err.(*PermanentError); ok {
			return nil, err
		}

		lastErr = err
	}

	return nil, fmt.Errorf("all mailers failed, last error: %w", lastErr)
}

func (d *Dispatcher) SendWith(msg *EmailMessage, mailerKeys []string) (*SendResult, error) {
	if len(mailerKeys) == 0 {
		return d.Send(msg)
	}

	keySet := make(map[string]bool, len(mailerKeys))
	for _, k := range mailerKeys {
		keySet[k] = true
	}

	var lastErr error
	for _, na := range d.adapters {
		if !keySet[na.key] {
			continue
		}
		messageID, err := na.adapter.Send(msg)
		if err == nil {
			return &SendResult{
				MailerKey: na.key,
				MessageID: messageID,
			}, nil
		}

		log.Printf("[mailer] %s (%s) failed: %v", na.key, na.adapter.Type(), err)

		if _, ok := err.(*PermanentError); ok {
			return nil, err
		}
		lastErr = err
	}

	if lastErr == nil {
		return nil, fmt.Errorf("no matching mailers for keys: %v", mailerKeys)
	}
	return nil, fmt.Errorf("all matching mailers failed, last error: %w", lastErr)
}

func (d *Dispatcher) MailerKeys() []string {
	keys := make([]string, len(d.adapters))
	for i, na := range d.adapters {
		keys[i] = na.key
	}
	return keys
}

func (d *Dispatcher) MailerInfo() []map[string]any {
	info := make([]map[string]any, len(d.adapters))
	for i, na := range d.adapters {
		info[i] = map[string]any{
			"key":      na.key,
			"type":     na.adapter.Type(),
			"priority": na.priority,
		}
	}
	return info
}

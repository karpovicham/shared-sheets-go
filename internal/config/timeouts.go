// Package config reads non-secret process settings once at startup.
package config

import (
	"fmt"
	"time"
)

type Timeouts struct {
	GoogleRequest  time.Duration
	PickerRead     time.Duration
	PickerWrite    time.Duration
	SignInTTL      time.Duration
	Auth           AuthTiming
	Keychain       KeychainTiming
	ShutdownWait   time.Duration
	PickerShutdown time.Duration
}

type AuthTiming struct {
	SelectionTTL time.Duration
	RefreshAhead time.Duration
}

type KeychainTiming struct {
	Approval time.Duration
	Exit     time.Duration
}

const MaxApproval = 2 * time.Minute

func Defaults() Timeouts {
	return Timeouts{
		GoogleRequest:  20 * time.Second,
		PickerRead:     10 * time.Second,
		PickerWrite:    65 * time.Second,
		SignInTTL:      time.Hour,
		Auth:           AuthTiming{SelectionTTL: 10 * time.Minute, RefreshAhead: 90 * time.Second},
		Keychain:       KeychainTiming{Approval: MaxApproval, Exit: 2 * time.Second},
		ShutdownWait:   5 * time.Second,
		PickerShutdown: 3 * time.Second,
	}
}

type setting struct {
	name, section, field string
	dest                 *time.Duration
	max                  time.Duration
}

func (t *Timeouts) settings() []setting {
	return []setting{
		{"GOOGLE_TIMEOUT", "google", "request_timeout", &t.GoogleRequest, 0},
		{"PICKER_READ_TIMEOUT", "picker", "read_timeout", &t.PickerRead, 0},
		{"PICKER_WRITE_TIMEOUT", "picker", "write_timeout", &t.PickerWrite, 0},
		{"SIGN_IN_TTL", "picker", "sign_in_ttl", &t.SignInTTL, time.Hour},
		{"SELECTION_TTL", "picker", "selection_ttl", &t.Auth.SelectionTTL, 10 * time.Minute},
		{"REFRESH_AHEAD", "auth", "refresh_ahead", &t.Auth.RefreshAhead, time.Hour - time.Nanosecond},
		{"APPROVAL_TIMEOUT", "auth", "approval_timeout", &t.Keychain.Approval, MaxApproval},
		{"HELPER_EXIT_TIMEOUT", "shutdown", "helper_timeout", &t.Keychain.Exit, 0},
		{"SHUTDOWN_WAIT", "shutdown", "wait_timeout", &t.ShutdownWait, 0},
		{"PICKER_SHUTDOWN_TIMEOUT", "shutdown", "picker_timeout", &t.PickerShutdown, 0},
	}
}

// An empty override must fail, since zero disables HTTP deadlines.
func loadTiming(doc document, lookup func(string) (string, bool)) (Timeouts, error) {
	t := Defaults()
	for _, s := range t.settings() {
		key := "SHARED_SHEETS_" + s.name
		raw, ok := lookup(key)
		if !ok {
			raw, ok = doc[s.section][s.field]
			if !ok {
				continue
			}
			key = s.section + "." + s.field
		}
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			return Timeouts{}, fmt.Errorf("%s must be a positive duration such as 30s or 2m", key)
		}
		if s.max > 0 && d > s.max {
			return Timeouts{}, fmt.Errorf("%s must not exceed %s", key, s.max)
		}
		*s.dest = d
	}
	return t, nil
}

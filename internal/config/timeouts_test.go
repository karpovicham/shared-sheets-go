package config

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestDefaults(t *testing.T) {
	got, err := loadTiming(nil, func(string) (string, bool) { return "", false })
	want := Timeouts{
		GoogleRequest: 20 * time.Second, PickerRead: 10 * time.Second, PickerWrite: 65 * time.Second,
		SignInTTL: time.Hour, Auth: AuthTiming{SelectionTTL: 10 * time.Minute, RefreshAhead: 90 * time.Second},
		Keychain:     KeychainTiming{Approval: 2 * time.Minute, Exit: 2 * time.Second},
		ShutdownWait: 5 * time.Second, PickerShutdown: 3 * time.Second,
	}
	if err != nil || got != want {
		t.Fatalf("defaults: %+v, %v", got, err)
	}
}

func TestOverrides(t *testing.T) {
	for name, value := range map[string]string{
		"GOOGLE_TIMEOUT": "25s", "PICKER_READ_TIMEOUT": "4s", "PICKER_WRITE_TIMEOUT": "1m20s",
		"SIGN_IN_TTL": "30m", "SELECTION_TTL": "5m", "REFRESH_AHEAD": "2m",
		"APPROVAL_TIMEOUT": "45s", "HELPER_EXIT_TIMEOUT": "1500ms",
		"SHUTDOWN_WAIT": "8s", "PICKER_SHUTDOWN_TIMEOUT": "4.5s",
	} {
		t.Setenv("SHARED_SHEETS_"+name, value)
	}
	got, err := loadTiming(nil, os.LookupEnv)
	want := Timeouts{
		GoogleRequest: 25 * time.Second, PickerRead: 4 * time.Second, PickerWrite: 80 * time.Second,
		SignInTTL: 30 * time.Minute, Auth: AuthTiming{SelectionTTL: 5 * time.Minute, RefreshAhead: 2 * time.Minute},
		Keychain:     KeychainTiming{Approval: 45 * time.Second, Exit: 1500 * time.Millisecond},
		ShutdownWait: 8 * time.Second, PickerShutdown: 4500 * time.Millisecond,
	}
	if err != nil || got != want {
		t.Fatalf("overrides: %+v, %v", got, err)
	}
}

func TestInvalidOverrides(t *testing.T) {
	for _, test := range []struct{ name, value string }{
		{"GOOGLE_TIMEOUT", ""}, {"PICKER_READ_TIMEOUT", "0s"}, {"PICKER_WRITE_TIMEOUT", "-3s"},
		{"SHUTDOWN_WAIT", "10"}, {"HELPER_EXIT_TIMEOUT", "unknown"}, {"PICKER_SHUTDOWN_TIMEOUT", "999999999999h"},
		{"APPROVAL_TIMEOUT", "121s"}, {"REFRESH_AHEAD", "1h"}, {"SIGN_IN_TTL", "61m"}, {"SELECTION_TTL", "11m"},
	} {
		key := "SHARED_SHEETS_" + test.name
		_, err := loadTiming(nil, func(k string) (string, bool) { return test.value, k == key })
		if err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("expected error naming %s, got %v", key, err)
		}
	}
}

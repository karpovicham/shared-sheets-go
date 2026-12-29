package keychain

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"shared-sheets-go/internal/credentials"
)

type memoryStore struct {
	current      credentials.Data
	found        bool
	readErr      error
	reads, saves int
}

func (m *memoryStore) read() (credentials.Data, bool, error) {
	m.reads++
	return m.current, m.found, m.readErr
}
func (m *memoryStore) save(next credentials.Data) error {
	m.current, m.found = next, true
	m.saves++
	return nil
}

func TestHelperProtocol(t *testing.T) {
	original := credentials.Data{ClientID: "example", Secret: "test", Refresh: "old", IDs: []string{"chosen"}}
	for _, tc := range []struct {
		name                   string
		mode                   credentials.Mode
		found                  bool
		wantReads, wantPrompts int
	}{
		{"reuse", credentials.Initialize, true, 1, 0},
		{"first run", credentials.Initialize, false, 1, 1},
		{"unlock", credentials.Unlock, true, 1, 0},
		{"configure", credentials.Configure, true, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &memoryStore{current: original, found: tc.found}
			var in, out bytes.Buffer
			updates := json.NewEncoder(&in)
			for _, refresh := range []string{"rotated", "next"} {
				next := original
				next.Refresh = refresh
				if err := updates.Encode(next); err != nil {
					t.Fatal(err)
				}
			}
			prompts := 0
			ask := func() (credentials.Data, error) { prompts++; return original, nil }
			if err := serve(tc.mode, m, ask, &in, &out); err != nil {
				t.Fatal(err)
			}
			if m.reads != tc.wantReads || prompts != tc.wantPrompts || m.saves != 2 || m.current.Refresh != "next" {
				t.Fatal("unexpected helper lifecycle")
			}
			var got credentials.Data
			dec := json.NewDecoder(&out)
			if err := dec.Decode(&got); err != nil || !reflect.DeepEqual(got, original) {
				t.Fatal("invalid initial message")
			}
			for range 2 {
				var ack bool
				if err := dec.Decode(&ack); err != nil || !ack {
					t.Fatal("missing save confirmation")
				}
			}
		})
	}
}

func TestNoFallbackOnReadFailure(t *testing.T) {
	denied := errors.New("access denied")
	m := &memoryStore{readErr: denied}
	var out bytes.Buffer
	err := serve(credentials.Initialize, m, func() (credentials.Data, error) { t.Fatal("unexpected prompt"); return credentials.Data{}, nil }, &bytes.Buffer{}, &out)
	if !errors.Is(err, denied) || out.Len() != 0 || m.saves != 0 {
		t.Fatal("read failure ignored")
	}
}

func TestRejectIdentityChange(t *testing.T) {
	m := &memoryStore{found: true, current: credentials.Data{ClientID: "test", Secret: "dummy"}}
	in := bytes.NewBufferString(`{"client_id":"changed","client_secret":"dummy"}`)
	if serve(credentials.Unlock, m, nil, in, &bytes.Buffer{}) == nil || m.saves != 0 {
		t.Fatal("replaced identity")
	}
}

func TestValidation(t *testing.T) {
	valid := credentials.Data{ClientID: "123-test.apps.googleusercontent.com", Secret: "GOCSPX-test-only-credential"}
	if validationMessage(valid) != "" {
		t.Fatal("valid format rejected")
	}
	for _, bad := range []string{"", "****", "GOCSPX-************", "AIzaDemo", "password"} {
		cfg := valid
		cfg.Secret = bad
		if validationMessage(cfg) == "" {
			t.Fatal("invalid secret accepted")
		}
	}
}

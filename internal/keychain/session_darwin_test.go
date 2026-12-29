//go:build keychain_integration

package keychain

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	kc "github.com/keybase/go-keychain"

	"shared-sheets-go/internal/config"
	"shared-sheets-go/internal/credentials"
)

const testService = "Shared Sheets Go disposable session"

// The provider re-executes this test binary. Only the test build substitutes
// a disposable service name. Production accepts no service override.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == HelperCommand {
		if err := run(os.Args[2:], testService, "Shared Sheets Go dummy credential"); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestApprovedSessions(t *testing.T) {
	id := item{service: testService, account: rand.Text()}
	if _, found, err := id.read(); err != nil || found {
		t.Fatal("test namespace unavailable")
	}
	data := credentials.Data{ClientID: "example", Secret: rand.Text(), Refresh: rand.Text()}
	if err := id.save(data); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := kc.DeleteItem(id.query()); err != nil {
			t.Error(err)
		}
		if _, found, err := id.read(); err != nil || found {
			t.Error("could not verify deletion")
		} else {
			t.Log("dummy removed and absence verified")
		}
	})
	for i := 1; i <= 2; i++ {
		t.Run(fmt.Sprintf("session-%d", i), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 130*time.Second)
			defer cancel()
			provider := Provider{Timing: config.Defaults().Keychain}
			store, got, err := provider.Open(ctx, id.account, credentials.Unlock)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := store.Close(); err != nil {
					t.Error(err)
				}
			}()
			if !reflect.DeepEqual(data, got) {
				t.Fatal("approved read failed")
			}
			for range 2 {
				data.Refresh = rand.Text()
				if err := store.Save(data); err != nil {
					t.Fatal(err)
				}
			}
			got, found, err := id.read()
			if err != nil || !found || !reflect.DeepEqual(got, data) {
				t.Fatal("saved update mismatch")
			}
		})
		if t.Failed() {
			break
		}
	}
}

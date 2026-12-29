//go:build keychain_integration

package keychain

import (
	"crypto/rand"
	"reflect"
	"testing"

	kc "github.com/keybase/go-keychain"

	"shared-sheets-go/internal/credentials"
)

// TestDisposableItem only addresses a fresh, random service and account.
// It is opt-in because it writes to the real login Keychain.
func TestDisposableItem(t *testing.T) {
	id := item{service: "Shared Sheets Go disposable " + rand.Text(), account: rand.Text()}
	if _, found, err := id.read(); err != nil || found {
		t.Fatal("cannot establish empty test namespace")
	}
	data := credentials.Data{ClientID: "example", Secret: rand.Text()}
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
	for i := range 2 {
		got, found, err := id.read()
		if err != nil || !found || !reflect.DeepEqual(got, data) {
			t.Fatal("unexpected saved value")
		}
		data.Refresh = rand.Text()
		if err := id.save(data); err != nil {
			t.Fatal(err)
		}
		got, found, err = id.read()
		if err != nil || !found || !reflect.DeepEqual(got, data) {
			t.Fatal("update failed")
		}
		t.Logf("round %d verified", i+1)
	}
}

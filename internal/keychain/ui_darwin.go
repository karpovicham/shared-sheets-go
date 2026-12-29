package keychain

/*
#cgo CFLAGS: -x objective-c -fobjc-arc -fblocks
#cgo LDFLAGS: -framework AppKit -framework LocalAuthentication
#include <stdlib.h>
#include <stdint.h>
int approveSession(int64_t timeout, const char *reason);
int readClient(const char *message, char **clientID, char **secret);
*/
import "C"

import (
	"errors"
	"strings"
	"time"
	"unsafe"

	"shared-sheets-go/internal/credentials"
)

func approve(timeout time.Duration, reason string) error {
	text := C.CString(reason)
	defer C.free(unsafe.Pointer(text))
	switch C.approveSession(C.int64_t(timeout), text) {
	case 1:
		return nil
	case 0:
		return errors.New("device approval timed out")
	case -1:
		return errors.New("device authentication unavailable")
	case -2:
		return errors.New("device approval cancelled by user")
	default:
		return errors.New("device authentication failed or was interrupted")
	}
}

func prompt() (credentials.Data, error) {
	message := "Enter your Google web client ID and OAuth client secret. The login Keychain stores them for this folder."
	for {
		var id, secret *C.char
		text := C.CString(message)
		ok := C.readClient(text, &id, &secret)
		C.free(unsafe.Pointer(text))
		if ok == 0 {
			return credentials.Data{}, errors.New("dialog cancelled")
		}
		cfg := credentials.Data{ClientID: strings.TrimSpace(C.GoString(id)), Secret: strings.TrimSpace(C.GoString(secret))}
		C.free(unsafe.Pointer(id))
		C.free(unsafe.Pointer(secret))
		message = validationMessage(cfg)
		if message == "" {
			return cfg, nil
		}
	}
}

// Package keychain owns the lifetime and private pipes of the approved macOS helper.
package keychain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"time"

	"shared-sheets-go/internal/config"
	"shared-sheets-go/internal/credentials"
)

// Provider starts one native helper for each approved credential session.
type Provider struct {
	Timing config.KeychainTiming
}

var _ credentials.Provider = Provider{}

type Vault struct {
	cmd        *exec.Cmd
	input      io.Writer
	closeInput func() error
	output     *os.File
	decoder    *json.Decoder
}

// Close closes stdin so the helper can exit before it is reaped.
func (v *Vault) Close() error {
	// A prompt can outlive its caller. Bound even an ordinary lock without a signal.
	timer := time.AfterFunc(v.cmd.WaitDelay, func() { _ = v.cmd.Process.Kill() })
	defer timer.Stop()
	inputErr := v.closeInput()
	waitErr := v.cmd.Wait()
	if errors.Is(waitErr, context.Canceled) {
		waitErr = nil
	}
	return errors.Join(inputErr, v.output.Close(), waitErr)
}

func (v *Vault) Save(cfg credentials.Data) error {
	var ok bool
	if json.NewEncoder(v.input).Encode(cfg) != nil || v.decoder.Decode(&ok) != nil || !ok {
		return errors.New("macOS Keychain update failed")
	}
	return nil
}

func (p Provider) Open(ctx context.Context, folder string, mode credentials.Mode) (credentials.Store, credentials.Data, error) {
	timing := p.Timing
	exe, err := os.Executable()
	if err != nil {
		return nil, credentials.Data{}, err
	}
	args := []string{HelperCommand, string(mode), folder}
	if timing.Approval != config.MaxApproval {
		args = append(args, strconv.FormatInt(timing.Approval.Nanoseconds(), 10))
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.WaitDelay = timing.Exit
	read, write, err := os.Pipe()
	if err != nil {
		return nil, credentials.Data{}, err
	}
	cmd.ExtraFiles = []*os.File{write}
	input, err := cmd.StdinPipe()
	if err != nil {
		return nil, credentials.Data{}, errors.Join(err, read.Close(), write.Close())
	}
	// EOF lets the helper exit normally. CommandContext enforces WaitDelay
	// if the helper is still blocked in the macOS approval dialog.
	closeInput := sync.OnceValue(input.Close)
	cmd.Cancel = closeInput
	if err = cmd.Start(); err != nil {
		return nil, credentials.Data{}, errors.Join(fmt.Errorf("start Keychain helper: %w", err), input.Close(), read.Close(), write.Close())
	}
	v := &Vault{cmd: cmd, input: input, closeInput: closeInput, output: read, decoder: json.NewDecoder(read)}
	if err := write.Close(); err != nil {
		return nil, credentials.Data{}, errors.Join(err, v.Close())
	}
	var cfg credentials.Data
	if v.decoder.Decode(&cfg) != nil {
		_ = v.Close()
		return nil, credentials.Data{}, errors.New("macOS Keychain unavailable or approval declined")
	}
	return v, cfg, nil
}

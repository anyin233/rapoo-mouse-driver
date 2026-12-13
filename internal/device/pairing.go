package device

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/anyin233/rapoo-mouse-driver/internal/proto"
)

// Receiver work modes.
const (
	ModeNormal  = 0
	ModePairing = 1
	// enterPairing is the mode byte the web driver sends to start pairing.
	enterPairing = 129
)

// Pairing timing, from the web driver (readResult).
const (
	pairPolls        = 350
	pairPollInterval = 100 * time.Millisecond
	pairRetries      = 10
)

// ErrNotReceiver is returned by pairing calls over a cable.
var ErrNotReceiver = errors.New("pairing needs the mouse's USB receiver")

// receiverCommand sends a receiver command (no connection byte) and checks
// its ACK.
//
// Parameters: req the command; retries the reads allowed.
// Returns: the answer, or an error.
func (m *Mouse) receiverCommand(req []byte, retries int) ([]byte, error) {
	if !m.Wireless() {
		return nil, ErrNotReceiver
	}
	return m.command(req, retries)
}

// WorkMode reads the receiver's work mode.
//
// Returns: ModeNormal, ModePairing, or another value the receiver sends.
func (m *Mouse) WorkMode() (int, error) {
	resp, err := m.receiverCommand([]byte{proto.CmdReadWorkMode}, pairRetries)
	if err != nil {
		return 0, fmt.Errorf("read receiver work mode: %w", err)
	}
	if len(resp) < 2 {
		return 0, fmt.Errorf("receiver work mode answer of %d bytes", len(resp))
	}
	return int(resp[1]), nil
}

// ReceiverRF reads the RF address the receiver is paired with.
//
// Returns: the address, or an error.
func (m *Mouse) ReceiverRF() (uint32, error) {
	a := proto.AddrReceiverRF.Bytes()
	req := []byte{proto.CmdFirmwareVersion, proto.PairReadReceiverRF, 8, a[0], a[1], a[2], a[3]}
	resp, err := m.receiverCommand(req, pairRetries)
	if err != nil {
		return 0, fmt.Errorf("read receiver RF address: %w", err)
	}
	if len(resp) < 12 {
		return 0, fmt.Errorf("receiver RF answer of %d bytes", len(resp))
	}
	return uint32(resp[4]) | uint32(resp[5])<<8 | uint32(resp[6])<<16 | uint32(resp[7])<<24, nil
}

// ExitPairing leaves pairing mode.
//
// Returns: an error, or nil.
func (m *Mouse) ExitPairing() error {
	_, err := m.receiverCommand([]byte{proto.CmdPairing, proto.PairSubExit}, defaultRetries)
	return err
}

// exitAfterCancel leaves pairing mode after the user cancelled; a failure
// is only logged, since the cancellation is what the caller reports.
func (m *Mouse) exitAfterCancel() {
	if err := m.ExitPairing(); err != nil {
		log.Printf("leave pairing mode after cancel: %v", err)
	}
}

// Reconnect is how Pair reaches the receiver again when it re-enumerates
// during pairing: it waits for the receiver to come back and returns a
// Mouse over it.
type Reconnect func(ctx context.Context) (*Mouse, error)

// Pair pairs the receiver with a mouse, as the web driver's pairing does:
// enter pairing mode, write a fresh random RF address, then poll until the
// receiver is back in normal mode and holds that address. The user turns
// the mouse on (or presses its pairing button) meanwhile.
//
// Parameters: ctx cancels the wait; reconnect finds the receiver again if
// it re-enumerates (may be nil).
// Returns: true when the receiver paired with the new address.
func (m *Mouse) Pair(ctx context.Context, reconnect Reconnect) (bool, error) {
	if !m.Wireless() {
		return false, ErrNotReceiver
	}
	if _, err := m.receiverCommand([]byte{proto.CmdSwitchWorkMode, enterPairing}, defaultRetries); err != nil {
		return false, fmt.Errorf("enter pairing mode: %w", err)
	}
	var rf [4]byte
	if _, err := rand.Read(rf[:]); err != nil {
		return false, fmt.Errorf("make an RF address: %w", err)
	}
	req := []byte{proto.CmdPairing, proto.PairSubCodeMatch, rf[0], rf[1], rf[2], rf[3]}
	if _, err := m.receiverCommand(req, defaultRetries); err != nil {
		return false, fmt.Errorf("write RF address: %w", err)
	}
	want := uint32(rf[0]) | uint32(rf[1])<<8 | uint32(rf[2])<<16 | uint32(rf[3])<<24

	cur := m
	for i := 0; i < pairPolls; i++ {
		if err := ctx.Err(); err != nil {
			cur.exitAfterCancel()
			return false, err
		}
		mode, err := cur.WorkMode()
		if err != nil {
			if reconnect == nil {
				return false, err
			}
			// The receiver re-enumerates while it pairs; reach it again.
			next, rerr := reconnect(ctx)
			if rerr != nil {
				return false, fmt.Errorf("receiver went away while pairing: %w (after %v)", rerr, err)
			}
			cur = next
			// The web driver waits its poll interval after a failed read.
			select {
			case <-ctx.Done():
				cur.exitAfterCancel()
				return false, ctx.Err()
			case <-time.After(pairPollInterval):
			}
			continue
		}
		if mode == ModeNormal {
			got, err := cur.ReceiverRF()
			if err != nil {
				return false, err
			}
			return got == want, nil
		}
		select {
		case <-ctx.Done():
			cur.exitAfterCancel()
			return false, ctx.Err()
		case <-time.After(pairPollInterval):
		}
	}
	mode, err := cur.WorkMode()
	if err != nil {
		return false, err
	}
	if mode == ModePairing {
		if err := cur.ExitPairing(); err != nil {
			return false, fmt.Errorf("leave pairing mode after the wait: %w", err)
		}
	}
	return false, nil
}

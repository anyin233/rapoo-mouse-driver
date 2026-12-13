// Package devicetest simulates a VT2 MAX for tests: the firmware's side of
// the HID protocol over a sparse EEPROM.
package devicetest

import (
	"bytes"
	"fmt"
	"sync"

	"github.com/anyin233/rapoo-mouse-driver/internal/proto"
)

// Work modes of the receiver, as device.ModeNormal and device.ModePairing.
const (
	modeNormal  = 0
	modePairing = 1
)

// Fake simulates the mouse's side of the protocol over a sparse
// EEPROM, answering as the firmware does: busy for a few polls, then the
// ACK and data, with the report ID first as macOS returns it.
type Fake struct {
	mu       sync.Mutex
	Mem      map[uint32]byte
	answer   []byte
	busyLeft int
	BusyEach int
	Writes   []string // log of Writes, as "addr:len"
	Requests [][]byte
	mode     int
	rf       uint32
	FW       uint32 // firmware number both chips report
	FailGet  int
	FailSet  int // how many sends to refuse, as a busy USB endpoint
	WantConn byte
}

// New returns a fake mouse with an erased (0xFF) EEPROM.
//
// Returns: the fake, wired.
func New() *Fake {
	return &Fake{Mem: map[uint32]byte{}, WantConn: proto.ConnWired, FW: 123}
}

// get reads one byte of the simulated EEPROM.
//
// Returns: the byte, 0xFF when never written.
func (f *Fake) get(a uint32) byte {
	if v, ok := f.Mem[a]; ok {
		return v
	}
	return 0xFF
}

// SetOutputReport takes a request and prepares its answer.
func (f *Fake) SetOutputReport(id byte, data []byte, size int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if id != proto.OutputReportID || len(data) > size {
		return fmt.Errorf("fake: bad output report %d of %d bytes", id, len(data))
	}
	if f.FailSet > 0 {
		f.FailSet--
		return fmt.Errorf("fake: transient SetReport failure")
	}
	f.Requests = append(f.Requests, append([]byte(nil), data...))
	ans := make([]byte, proto.ReportSize)
	ans[0] = proto.AckOK
	f.busyLeft = f.BusyEach
	switch {
	case data[0] == proto.CmdReadWorkMode:
		ans[1] = byte(f.mode)
	case data[0] == proto.CmdSwitchWorkMode:
		f.mode = modePairing
	case data[0] == proto.CmdPairing && data[1] == proto.PairSubCodeMatch:
		f.rf = uint32(data[2]) | uint32(data[3])<<8 | uint32(data[4])<<16 | uint32(data[5])<<24
		f.mode = modeNormal // the simulated mouse pairs at once
	case data[0] == proto.CmdFirmwareVersion && data[1] == proto.PairReadReceiverRF:
		ans[4], ans[5], ans[6], ans[7] = byte(f.rf), byte(f.rf>>8), byte(f.rf>>16), byte(f.rf>>24)
	case data[0] == proto.CmdReceiverFirmware:
		ans[1] = byte(f.FW)
	case data[0] != f.WantConn:
		ans[0] = 0x55 // wrong link: the firmware would not ACK
	case data[1] == proto.CmdFirmwareVersion:
		ans[1], ans[7] = byte(f.FW), 5
	case data[1] == proto.CmdReadEEPROM:
		n := int(data[2])
		a := uint32(data[3]) | uint32(data[4])<<8 | uint32(data[5])<<16 | uint32(data[6])<<24
		for i := 0; i < n; i++ {
			ans[4+i] = f.get(a + uint32(i))
		}
	case data[1] == proto.CmdWriteEEPROM:
		n := int(data[2])
		a := uint32(data[3]) | uint32(data[4])<<8 | uint32(data[5])<<16 | uint32(data[6])<<24
		for i := 0; i < n; i++ {
			f.Mem[a+uint32(i)] = data[7+i]
		}
		f.Writes = append(f.Writes, fmt.Sprintf("%d:%d", a, n))
	default:
		ans[0] = 0x55
	}
	f.answer = ans
	return nil
}

// GetFeatureReport returns the prepared answer, busy first.
func (f *Fake) GetFeatureReport(id byte, size int) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.FailGet > 0 {
		f.FailGet--
		return nil, fmt.Errorf("fake: transient GetReport failure")
	}
	if id != proto.FeatureReportID {
		return nil, fmt.Errorf("fake: bad feature report %d", id)
	}
	out := make([]byte, size+1)
	out[0] = id
	if f.busyLeft > 0 {
		f.busyLeft--
		out[1] = proto.AckBusy
		return out, nil
	}
	copy(out[1:], f.answer)
	return out, nil
}

// Wrote reports whether a write of n bytes at a happened.
func (f *Fake) Wrote(a proto.Addr, n int) bool {
	want := fmt.Sprintf("%d:%d", uint32(a), n)
	for _, w := range f.Writes {
		if w == want {
			return true
		}
	}
	return false
}

// BytesAt returns n bytes of the simulated EEPROM.
func (f *Fake) BytesAt(a proto.Addr, n int) []byte {
	out := make([]byte, n)
	for i := range out {
		out[i] = f.get(uint32(a) + uint32(i))
	}
	return out
}

// EqualAt reports whether the EEPROM holds b at a.
func (f *Fake) EqualAt(a proto.Addr, b []byte) bool {
	return bytes.Equal(f.BytesAt(a, len(b)), b)
}

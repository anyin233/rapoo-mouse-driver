// Package device speaks the VT2 MAX's configuration protocol over a HID
// transport: it pairs every request with its answer, as the web driver's
// sendAndWait does, and offers every setting the vendor's drivers offer as
// methods.
package device

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/anyin233/rapoo-mouse-driver/internal/proto"
)

// Transport is the HID interface the mouse's configuration lives on.
type Transport interface {
	// SetOutputReport sends an output report (data without the ID,
	// padded to size).
	SetOutputReport(id byte, data []byte, size int) error
	// GetFeatureReport reads a feature report of payload size size.
	GetFeatureReport(id byte, size int) ([]byte, error)
}

// Timing of the request/answer exchange, from the web driver (class sm and
// its command queue).
const (
	answerTimeout    = 3 * time.Second
	defaultRetries   = 5
	busyPause        = 100 * time.Millisecond
	wiredPoll        = 1 * time.Millisecond
	wirelessPoll     = 10 * time.Millisecond
	commandInterval  = 10 * time.Millisecond
	activationDelay  = 200 * time.Millisecond
	configNamePause  = 500 * time.Millisecond
	configNameRetry  = 200 * time.Millisecond
	configNameChecks = 6
	// On the live VT2 MAX (wired, firmware 1.45) a send now and then fails
	// with IOKit's kIOReturnError after a dozen good exchanges, for longer
	// than 100 ms but less than a few seconds; the command is sent again
	// with a doubling pause, about 1.5 s in all, before giving up.
	sendAttempts  = 6
	sendFirstWait = 50 * time.Millisecond
)

// ErrTimeout is returned when the mouse doesn't answer in time.
var ErrTimeout = errors.New("the mouse did not answer in time")

// Mouse is a VT2 MAX reached through t, directly by cable or through its
// receiver.
type Mouse struct {
	t        Transport
	conn     byte
	sleep    func(time.Duration) // replaced in tests
	mu       sync.Mutex          // one request/answer pair at a time
	lastDone time.Time
}

// New returns a Mouse that talks over t.
//
// Parameters: t the configuration interface; wireless whether t is the
// receiver's (requests then name the radio link).
// Returns: the mouse.
func New(t Transport, wireless bool) *Mouse {
	conn := proto.ConnWired
	if wireless {
		conn = proto.ConnWireless
	}
	return &Mouse{t: t, conn: conn, sleep: time.Sleep}
}

// Wireless reports whether requests go through the receiver.
//
// Returns: true over the receiver.
func (m *Mouse) Wireless() bool { return m.conn == proto.ConnWireless }

// exchange sends a request and polls for its answer until accept takes it,
// following the web driver's sm.execute: wait the link's poll delay, read
// the feature report, pause 100 ms while the mouse is busy, give up after
// maxRetries reads or 3 seconds.
//
// Parameters: req the request payload; maxRetries the reads allowed;
// accept tells a final answer from a busy one.
// Returns: the answer (without the report ID), or an error.
func (m *Mouse) exchange(req []byte, maxRetries int, accept func([]byte) bool) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	// The web driver's command queue leaves 10 ms between commands, which
	// the receiver needs to forward each one over the air.
	if gap := commandInterval - time.Since(m.lastDone); gap > 0 {
		m.sleep(gap)
	}
	defer func() { m.lastDone = time.Now() }()

	var err error
	wait := sendFirstWait
	for attempt := 0; attempt < sendAttempts; attempt++ {
		if attempt > 0 {
			m.sleep(wait)
			wait *= 2
		}
		if err = m.t.SetOutputReport(proto.OutputReportID, req, proto.ReportSize); err == nil {
			break
		}
	}
	if err != nil {
		return nil, fmt.Errorf("send request % X (%d attempts): %w", req, sendAttempts, err)
	}
	poll := wiredPoll
	if m.Wireless() {
		poll = wirelessPoll
	}
	start := time.Now()
	var lastErr error
	for i := 0; i < maxRetries; i++ {
		if time.Since(start) > answerTimeout {
			return nil, fmt.Errorf("request % X: %w after %v", req, ErrTimeout, answerTimeout)
		}
		m.sleep(poll)
		raw, err := m.t.GetFeatureReport(proto.FeatureReportID, proto.ReportSize)
		if err != nil {
			lastErr = err
			continue
		}
		resp := proto.StripReportID(raw, proto.FeatureReportID)
		if accept(resp) {
			return resp, nil
		}
		m.sleep(busyPause)
	}
	if lastErr != nil {
		return nil, fmt.Errorf("request % X: %w", req, lastErr)
	}
	return nil, fmt.Errorf("request % X: %w (%d busy answers)", req, ErrTimeout, maxRetries)
}

// notBusy accepts any answer but a busy one.
//
// Parameters: resp the answer.
// Returns: true when it is final.
func notBusy(resp []byte) bool { return len(resp) > 0 && resp[0] != proto.AckBusy }

// command sends a request and checks that its answer is an OK.
//
// Parameters: req the request; retries the reads allowed.
// Returns: the answer, or an error.
func (m *Mouse) command(req []byte, retries int) ([]byte, error) {
	resp, err := m.exchange(req, retries, notBusy)
	if err != nil {
		return nil, err
	}
	if err := proto.CheckAck(resp); err != nil {
		return nil, fmt.Errorf("request % X: %w", req, err)
	}
	return resp, nil
}

// Read reads n bytes of EEPROM at addr.
//
// Parameters: addr the address; n the count (1..28).
// Returns: the bytes, or an error.
func (m *Mouse) Read(addr proto.Addr, n int) ([]byte, error) {
	req, err := proto.BuildRead(m.conn, addr, n)
	if err != nil {
		return nil, err
	}
	resp, err := m.command(req, defaultRetries)
	if err != nil {
		return nil, fmt.Errorf("read %d bytes at %s: %w", n, addr, err)
	}
	data, err := proto.ReadData(resp, n)
	if err != nil {
		return nil, fmt.Errorf("read %d bytes at %s: %w", n, addr, err)
	}
	out := make([]byte, n)
	copy(out, data)
	return out, nil
}

// Write writes data to EEPROM at addr; empty data commits a block.
//
// Parameters: addr the address; data at most 25 bytes.
// Returns: an error when the mouse refuses or doesn't answer.
func (m *Mouse) Write(addr proto.Addr, data []byte) error {
	req, err := proto.BuildWrite(m.conn, addr, data)
	if err != nil {
		return err
	}
	if _, err := m.command(req, defaultRetries); err != nil {
		return fmt.Errorf("write %d bytes at %s: %w", len(data), addr, err)
	}
	return nil
}

// readByte reads one byte at offset off of configuration cfg.
//
// Parameters: cfg the configuration; off the offset.
// Returns: the byte, or an error.
func (m *Mouse) readByte(cfg int, off uint32) (byte, error) {
	a, err := proto.ConfigAddr(cfg, off)
	if err != nil {
		return 0, err
	}
	b, err := m.Read(a, 1)
	if err != nil {
		return 0, err
	}
	return b[0], nil
}

// writeByte writes one byte at offset off of configuration cfg.
//
// Parameters: cfg the configuration; off the offset; v the value.
// Returns: an error, or nil.
func (m *Mouse) writeByte(cfg int, off uint32, v byte) error {
	a, err := proto.ConfigAddr(cfg, off)
	if err != nil {
		return err
	}
	return m.Write(a, []byte{v})
}

// Firmware is every firmware version the link reports.
type Firmware struct {
	MouseUSB, MouseMain       proto.FirmwareVersion
	ReceiverUSB, ReceiverMain proto.FirmwareVersion
	HasReceiver               bool
	// HasMouseUSB is whether MouseUSB was read: over the air the VT2 MAX
	// answers the USB chip's query with its main controller's version
	// (seen on firmware 1.45), so it is asked only by cable.
	HasMouseUSB bool
}

// firmware asks one firmware version.
//
// Parameters: receiver whether to ask the receiver; idx 0 USB, 1 main.
// Returns: the version, or an error.
func (m *Mouse) firmware(receiver bool, idx byte) (proto.FirmwareVersion, error) {
	resp, err := m.command(proto.BuildFirmwareQuery(m.conn, receiver, idx), defaultRetries)
	if err != nil {
		return proto.FirmwareVersion{}, fmt.Errorf("firmware version (receiver %v, %d): %w", receiver, idx, err)
	}
	if receiver {
		return proto.ParseReceiverFirmware(resp)
	}
	return proto.ParseFirmware(resp)
}

// Firmware reads the mouse's firmware versions, and the receiver's when
// the link goes through it.
//
// Returns: the versions, or the first error.
func (m *Mouse) Firmware() (Firmware, error) {
	var f Firmware
	var err error
	if !m.Wireless() {
		if f.MouseUSB, err = m.firmware(false, 0); err != nil {
			return f, err
		}
		f.HasMouseUSB = true
	}
	if f.MouseMain, err = m.firmware(false, 1); err != nil {
		return f, err
	}
	if m.Wireless() {
		f.HasReceiver = true
		if f.ReceiverUSB, err = m.firmware(true, 0); err != nil {
			return f, err
		}
		if f.ReceiverMain, err = m.firmware(true, 1); err != nil {
			return f, err
		}
	}
	return f, nil
}

// CurrentConfig reads the index of the active configuration.
//
// Returns: 0..7, or an error.
func (m *Mouse) CurrentConfig() (int, error) {
	b, err := m.Read(proto.AddrConfigCurrent, 1)
	if err != nil {
		return 0, err
	}
	if int(b[0]) >= proto.NumConfigs {
		return 0, fmt.Errorf("mouse reports configuration %d, beyond %d", b[0], proto.NumConfigs-1)
	}
	return int(b[0]), nil
}

// SetCurrentConfig activates configuration cfg.
//
// Parameters: cfg 0..7.
// Returns: an error, or nil.
func (m *Mouse) SetCurrentConfig(cfg int) error {
	if cfg < 0 || cfg >= proto.NumConfigs {
		return fmt.Errorf("configuration %d out of range", cfg)
	}
	// The web driver reads both bytes first and sets both to the index.
	if _, err := m.Read(proto.AddrConfigCurrent, 2); err != nil {
		return err
	}
	return m.Write(proto.AddrConfigCurrent, []byte{byte(cfg), byte(cfg)})
}

// ConfigName reads the name of configuration cfg.
//
// Parameters: cfg 0..7.
// Returns: the name, "" for an unused slot, or an error.
func (m *Mouse) ConfigName(cfg int) (string, error) {
	a, err := proto.ConfigAddr(cfg, proto.OffConfigName)
	if err != nil {
		return "", err
	}
	b, err := m.Read(a, proto.ConfigNameLen)
	if err != nil {
		return "", err
	}
	return proto.DecodeName(b), nil
}

// ConfigNames reads the names of all configurations.
//
// Returns: the 8 names, "" for unused slots, or an error.
func (m *Mouse) ConfigNames() ([proto.NumConfigs]string, error) {
	var out [proto.NumConfigs]string
	for i := range out {
		n, err := m.ConfigName(i)
		if err != nil {
			return out, err
		}
		out[i] = n
	}
	return out, nil
}

// RenameConfig writes a new name for configuration cfg.
//
// Parameters: cfg 0..7; name 1..16 bytes.
// Returns: an error, or nil.
func (m *Mouse) RenameConfig(cfg int, name string) error {
	b, err := proto.EncodeName(name)
	if err != nil {
		return err
	}
	a, err := proto.ConfigAddr(cfg, proto.OffConfigName)
	if err != nil {
		return err
	}
	return m.Write(a, b)
}

// waitConfigName polls until configuration cfg's name reads want, as the
// web driver does after creating or deleting one.
//
// Parameters: cfg the configuration; want the expected name.
// Returns: nil once it reads back, ErrTimeout otherwise.
func (m *Mouse) waitConfigName(cfg int, want string) error {
	m.sleep(configNamePause)
	var got string
	for i := 0; i < configNameChecks; i++ {
		n, err := m.ConfigName(cfg)
		if err == nil && n == want {
			return nil
		}
		got = n
		if i < configNameChecks-1 {
			m.sleep(configNameRetry)
		}
	}
	return fmt.Errorf("configuration %d reads %q after the write, want %q: %w", cfg, got, want, ErrTimeout)
}

// CreateConfig names an unused configuration slot, which makes it appear.
//
// Parameters: cfg the slot; name its name.
// Returns: an error, or nil once the name reads back.
func (m *Mouse) CreateConfig(cfg int, name string) error {
	if err := m.RenameConfig(cfg, name); err != nil {
		return err
	}
	return m.waitConfigName(cfg, name)
}

// DeleteConfig empties configuration cfg as the web driver does: leave it
// if active, clear its name, commit, restore its factory keys, and wait for
// the name to read empty.
//
// Parameters: cfg 1..7 (configuration 0 is the factory one and stays).
// Returns: an error, or nil.
func (m *Mouse) DeleteConfig(cfg int) error {
	if cfg <= 0 || cfg >= proto.NumConfigs {
		return fmt.Errorf("configuration %d can't be deleted", cfg)
	}
	cur, err := m.CurrentConfig()
	if err != nil {
		return err
	}
	if cur == cfg {
		if err := m.SetCurrentConfig(0); err != nil {
			return err
		}
	}
	a, err := proto.ConfigAddr(cfg, proto.OffConfigName)
	if err != nil {
		return err
	}
	if err := m.Write(a, make([]byte, proto.ConfigNameLen)); err != nil {
		return err
	}
	m.sleep(configNamePause)
	if err := m.Write(a, nil); err != nil {
		return err
	}
	for slot, raw := range proto.DefaultKeys {
		ka, err := proto.KeySlotAddr(cfg, slot)
		if err != nil {
			return err
		}
		if err := m.Write(ka, raw[:]); err != nil {
			return err
		}
	}
	return m.waitConfigName(cfg, "")
}

// DPIGears reads the 7 DPI gears of configuration cfg.
//
// Parameters: cfg 0..7.
// Returns: the gears, or an error.
func (m *Mouse) DPIGears(cfg int) ([]proto.DPIGear, error) {
	ax, err := proto.ConfigAddr(cfg, proto.OffDPIX)
	if err != nil {
		return nil, err
	}
	ay, _ := proto.ConfigAddr(cfg, proto.OffDPIY)
	xs, err := m.Read(ax, 2*proto.NumDPIGears)
	if err != nil {
		return nil, err
	}
	ys, err := m.Read(ay, 2*proto.NumDPIGears)
	if err != nil {
		return nil, err
	}
	enabled := proto.NumDPIGears
	// The web driver keeps all gears enabled when this read fails.
	if e, err := m.readByte(cfg, proto.OffDPIEnabledGears); err == nil {
		enabled = int(e) + 1
	}
	out := make([]proto.DPIGear, proto.NumDPIGears)
	for i := range out {
		out[i] = proto.DPIGear{
			X:       uint16(xs[2*i]) | uint16(xs[2*i+1])<<8,
			Y:       uint16(ys[2*i]) | uint16(ys[2*i+1])<<8,
			Enabled: i < enabled,
		}
	}
	return out, nil
}

// SetDPIGears writes the DPI gears of configuration cfg; the enabled ones
// must come first, as the firmware only stores how many are enabled.
//
// Parameters: cfg 0..7; gears up to 7 gears.
// Returns: an error, or nil.
func (m *Mouse) SetDPIGears(cfg int, gears []proto.DPIGear) error {
	if len(gears) == 0 || len(gears) > proto.NumDPIGears {
		return fmt.Errorf("%d DPI gears, want 1..%d", len(gears), proto.NumDPIGears)
	}
	ax, err := proto.ConfigAddr(cfg, proto.OffDPIX)
	if err != nil {
		return err
	}
	ay, _ := proto.ConfigAddr(cfg, proto.OffDPIY)
	xs := make([]byte, 0, 2*len(gears))
	ys := make([]byte, 0, 2*len(gears))
	enabled := 0
	for _, g := range gears {
		xs = append(xs, byte(g.X), byte(g.X>>8))
		ys = append(ys, byte(g.Y), byte(g.Y>>8))
		if g.Enabled {
			enabled++
		}
	}
	if enabled == 0 {
		return errors.New("at least one DPI gear must stay enabled")
	}
	if err := m.Write(ax, xs); err != nil {
		return err
	}
	if err := m.Write(ay, ys); err != nil {
		return err
	}
	return m.writeByte(cfg, proto.OffDPIEnabledGears, byte(enabled-1))
}

// CurrentDPIGear reads the active gear of configuration cfg.
//
// Returns: the gear index, or an error.
func (m *Mouse) CurrentDPIGear(cfg int) (int, error) {
	b, err := m.readByte(cfg, proto.OffDPICurrent)
	return int(b), err
}

// SetCurrentDPIGear makes gear the active one of configuration cfg.
//
// Returns: an error, or nil.
func (m *Mouse) SetCurrentDPIGear(cfg, gear int) error {
	if gear < 0 || gear >= proto.NumDPIGears {
		return fmt.Errorf("DPI gear %d out of range", gear)
	}
	return m.writeByte(cfg, proto.OffDPICurrent, byte(gear))
}

// Keys reads every key slot of configuration cfg.
//
// Returns: the 15 actions, or an error.
func (m *Mouse) Keys(cfg int) ([proto.NumKeySlots]proto.KeyAction, error) {
	var out [proto.NumKeySlots]proto.KeyAction
	for slot := range out {
		a, err := m.Key(cfg, slot)
		if err != nil {
			return out, err
		}
		out[slot] = a
	}
	return out, nil
}

// Key reads key slot slot of configuration cfg.
//
// Returns: the action, or an error.
func (m *Mouse) Key(cfg, slot int) (proto.KeyAction, error) {
	a, err := proto.KeySlotAddr(cfg, slot)
	if err != nil {
		return proto.KeyAction{}, err
	}
	b, err := m.Read(a, 4)
	if err != nil {
		return proto.KeyAction{}, err
	}
	return proto.DecodeKey(b, slot)
}

// SetKey writes key slot slot of configuration cfg.
//
// Returns: an error, or nil.
func (m *Mouse) SetKey(cfg, slot int, action proto.KeyAction) error {
	a, err := proto.KeySlotAddr(cfg, slot)
	if err != nil {
		return err
	}
	raw := proto.EncodeKey(action, slot)
	return m.Write(a, raw[:])
}

// Perf reads every performance setting of configuration cfg, as the web
// driver's getAllPerfCfg does.
//
// Returns: the settings, or an error.
func (m *Mouse) Perf(cfg int) (proto.PerfConfig, error) {
	rf, err := m.Read(proto.AddrRFProtocol, 1)
	if err != nil {
		return proto.PerfConfig{}, err
	}
	blocks := make([][]byte, 3)
	for i, b := range []struct {
		off uint32
		n   int
	}{{proto.OffReportRate, 8}, {proto.OffPressDebounce, 6}, {proto.OffRFBoost, 4}} {
		a, err := proto.ConfigAddr(cfg, b.off)
		if err != nil {
			return proto.PerfConfig{}, err
		}
		if blocks[i], err = m.Read(a, b.n); err != nil {
			return proto.PerfConfig{}, err
		}
	}
	p, err := proto.ParsePerfBlocks(blocks[0], blocks[1], blocks[2])
	if err != nil {
		return p, err
	}
	p.RFPacketType = rf[0]
	return p, nil
}

// Setting names a one-byte setting of a configuration.
type Setting uint32

// Settings that SetSetting writes.
const (
	SetReportRate      = Setting(proto.OffReportRate)
	SetKeyScanRate     = Setting(proto.OffKeyScanRate)
	SetLiftoffHeight   = Setting(proto.OffLiftoffHeight)
	SetMotionSync      = Setting(proto.OffMotionSync)
	SetPressDebounce   = Setting(proto.OffPressDebounce)
	SetReleaseDebounce = Setting(proto.OffReleaseDebounce)
	SetSleepTime       = Setting(proto.OffSleepTime)
	SetCorrection      = Setting(proto.OffCorrection)
	SetSensorAngle     = Setting(proto.OffSensorAngle)
	SetGlassTracking   = Setting(proto.OffGlassTracking)
	SetRFBoost         = Setting(proto.OffRFBoost)
	SetLowBatteryLight = Setting(proto.OffLowBatteryLight)
	SetDCSwitch        = Setting(proto.OffDCSwitch)
)

// SetSetting writes a one-byte setting of configuration cfg.
//
// Parameters: cfg 0..7; s the setting; v its value.
// Returns: an error, or nil.
func (m *Mouse) SetSetting(cfg int, s Setting, v byte) error {
	return m.writeByte(cfg, uint32(s), v)
}

// SetRFPacketType writes the radio protocol (global, not per configuration).
//
// Parameters: v proto.RFPacketTurbo or proto.RFPacketInitial.
// Returns: an error, or nil.
func (m *Mouse) SetRFPacketType(v byte) error {
	return m.Write(proto.AddrRFProtocol, []byte{v})
}

// SensorModes reads the sensor mode of each report-rate slot of cfg.
//
// Returns: the 7 modes, or an error.
func (m *Mouse) SensorModes(cfg int) ([]proto.SensorMode, error) {
	a, err := proto.ConfigAddr(cfg, proto.OffSensorModes)
	if err != nil {
		return nil, err
	}
	b, err := m.Read(a, len(proto.ReportRates))
	if err != nil {
		return nil, err
	}
	out := make([]proto.SensorMode, len(b))
	for i, v := range b {
		out[i] = proto.SensorMode(v)
	}
	return out, nil
}

// SetSensorMode writes the sensor mode of one report-rate slot of cfg.
//
// Parameters: cfg 0..7; rate the report rate whose mode changes; mode the mode.
// Returns: an error, or nil.
func (m *Mouse) SetSensorMode(cfg int, rate proto.ReportRate, mode proto.SensorMode) error {
	return m.writeByte(cfg, uint32(proto.OffSensorModes+rate.Slot()), byte(mode))
}

// SetSensorModes writes the sensor modes of every report-rate slot of cfg.
//
// Returns: an error, or nil.
func (m *Mouse) SetSensorModes(cfg int, modes []proto.SensorMode) error {
	if len(modes) > len(proto.ReportRates) {
		modes = modes[:len(proto.ReportRates)]
	}
	a, err := proto.ConfigAddr(cfg, proto.OffSensorModes)
	if err != nil {
		return err
	}
	b := make([]byte, len(modes))
	for i, v := range modes {
		b[i] = byte(v)
	}
	return m.Write(a, b)
}

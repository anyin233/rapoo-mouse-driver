package proto

import (
	"bytes"
	"errors"
	"reflect"
	"testing"
)

// TestAddresses checks the address map against values computed by hand
// from the web driver's l1 table.
func TestAddresses(t *testing.T) {
	cases := []struct {
		name string
		got  func() (Addr, error)
		want Addr
	}{
		{"config 0 name", func() (Addr, error) { return ConfigAddr(0, OffConfigName) }, 1536 + 1004},
		{"config 7 report rate", func() (Addr, error) { return ConfigAddr(7, OffReportRate) }, 8704 + 640},
		{"config 2 DPI Y", func() (Addr, error) { return ConfigAddr(2, OffDPIY) }, 3584 + 712},
		{"config 1 slot 13", func() (Addr, error) { return KeySlotAddr(1, 13) }, 2560 + 52},
		{"macro 11", func() (Addr, error) { return MacroPackageAddr(11) }, 65536 + 11*4096},
		{"macro name 3", func() (Addr, error) { return MacroNameAddr(3) }, 64768 + 48},
		{"pressure macro 3", func() (Addr, error) { return PressureMacroAddr(3) }, 131072 + 3*4096},
	}
	for _, c := range cases {
		got, err := c.got()
		if err != nil || got != c.want {
			t.Errorf("%s = %v, %v; want %v", c.name, got, err, c.want)
		}
	}
	if _, err := ConfigAddr(8, 0); err == nil {
		t.Error("config 8 accepted")
	}
	if _, err := KeySlotAddr(0, 15); err == nil {
		t.Error("slot 15 accepted")
	}
	if got := AddrConfigCurrent.Bytes(); got != [4]byte{12, 1, 0, 0} {
		t.Errorf("CONFIG_CURRENT bytes %v, want [12 1 0 0]", got)
	}
}

// TestActivation checks the low-byte-only increment of the web driver.
func TestActivation(t *testing.T) {
	if got := Addr(65536).Activation(); got != 65537 {
		t.Errorf("activation of 65536 = %d", got)
	}
	if got := Addr(0x1FF).Activation(); got != 0x100 {
		t.Errorf("activation of 0x1FF = %#x, want 0x100 (no carry)", got)
	}
}

// TestPackets checks the request layouts byte for byte.
func TestPackets(t *testing.T) {
	r, err := BuildRead(ConnWireless, 0x0A02, 16)
	if err != nil || !bytes.Equal(r, []byte{0xA5, 0xA4, 16, 0x02, 0x0A, 0, 0}) {
		t.Errorf("read packet %v, %v", r, err)
	}
	w, err := BuildWrite(ConnWired, AddrConfigCurrent, []byte{3, 3})
	if err != nil || !bytes.Equal(w, []byte{0xFF, 0xA5, 2, 12, 1, 0, 0, 3, 3}) {
		t.Errorf("write packet %v, %v", w, err)
	}
	e, err := BuildWrite(ConnWired, 65537, nil)
	if err != nil || !bytes.Equal(e, []byte{0xFF, 0xA5, 0, 1, 0, 1, 0}) {
		t.Errorf("activate packet %v, %v", e, err)
	}
	if _, err := BuildWrite(ConnWired, 0, make([]byte, MaxWriteData+1)); !errors.Is(err, ErrTooLong) {
		t.Errorf("oversized write: %v", err)
	}
	if _, err := BuildRead(ConnWired, 0, MaxReadData+1); err == nil {
		t.Error("oversized read accepted")
	}
	if got := BuildFirmwareQuery(ConnWireless, true, 1); !bytes.Equal(got, []byte{0xB0, 1}) {
		t.Errorf("receiver firmware query %v", got)
	}
}

// TestAck checks ACK handling and report-ID stripping.
func TestAck(t *testing.T) {
	if err := CheckAck([]byte{1}); err != nil {
		t.Error(err)
	}
	if err := CheckAck([]byte{2}); !errors.Is(err, ErrBusy) {
		t.Errorf("busy: %v", err)
	}
	if err := CheckAck([]byte{3}); !errors.Is(err, ErrBadAck) {
		t.Errorf("bad: %v", err)
	}
	withID := append([]byte{8}, make([]byte, 32)...)
	withID[1] = 1
	if got := StripReportID(withID, 8); len(got) != 32 || got[0] != 1 {
		t.Errorf("strip: %v", got)
	}
	plain := make([]byte, 32)
	if got := StripReportID(plain, 8); len(got) != 32 {
		t.Errorf("strip of plain: %d bytes", len(got))
	}
}

// TestFirmware checks the version parsing and formatting.
func TestFirmware(t *testing.T) {
	resp := []byte{1, 0x7B, 0, 0, 0, 0, 0, 5, 0}
	v, err := ParseFirmware(resp)
	if err != nil || v.String() != "1.23" || v.ChipID != 5 {
		t.Errorf("firmware %+v %q, %v", v, v.String(), err)
	}
}

// TestReceiverFirmware checks the receiver's major-number correction and
// the version comparison, with the answers of a live VT2 MAX receiver.
func TestReceiverFirmware(t *testing.T) {
	main := []byte{1, 0xCE, 0, 0, 0, 0x23, 0x14, 5, 0}
	v, err := ParseReceiverFirmware(main)
	if err != nil || v.String() != "1.6" {
		t.Errorf("receiver main %+v %q, %v", v, v.String(), err)
	}
	usb := []byte{1, 0x29, 0, 0, 0, 0x23, 0x14, 0xC8, 0}
	if v, err := ParseReceiverFirmware(usb); err != nil || v.String() != "0.41" {
		t.Errorf("receiver usb %+v %q, %v", v, v.String(), err)
	}
	cases := []struct {
		raw  uint32
		off  int
		want bool
	}{
		{206, -1, true}, // 1.6 > 0.74
		{74, 0, false},  // equal is not newer
		{75, 0, true},
		{106, -1, false}, // 0.6: minor 6 < 74, though raw 106 > 74
		{8, 0, false},    // 0.8: minor 8 < 74
	}
	for _, c := range cases {
		v := FirmwareVersion{Raw: c.raw, MajorOffset: c.off}
		if got := v.After(0, 74); got != c.want {
			t.Errorf("%s after 0.74 = %v, want %v", v, got, c.want)
		}
	}
}

// TestNames checks config-name encoding.
func TestNames(t *testing.T) {
	b, err := EncodeName("办公")
	if err != nil || len(b) != 16 {
		t.Fatalf("encode: %v %v", b, err)
	}
	if got := DecodeName(b); got != "办公" {
		t.Errorf("decode %q", got)
	}
	if got := DecodeName(bytes.Repeat([]byte{0xFF}, 16)); got != "" {
		t.Errorf("empty slot decoded to %q", got)
	}
	if _, err := EncodeName("this name is far too long"); err == nil {
		t.Error("long name accepted")
	}
}

// TestDefaultKeysRoundTrip decodes and re-encodes the factory table.
func TestDefaultKeysRoundTrip(t *testing.T) {
	for slot, raw := range DefaultKeys {
		a, err := DecodeKey(raw[:], slot)
		if err != nil {
			t.Fatal(err)
		}
		if got := EncodeKey(a, slot); got != raw {
			t.Errorf("slot %d: %v -> %+v -> %v", slot, raw, a, got)
		}
	}
	a, _ := DecodeKey(DefaultKeys[SlotLeft][:], SlotLeft)
	if a.Type != KeyMouseButton || a.Buttons != ButtonLeft {
		t.Errorf("left slot decoded to %+v", a)
	}
	a, _ = DecodeKey(DefaultKeys[SlotDPIPlus][:], SlotDPIPlus)
	if a.Type != KeyDPI || a.Code != DPIPlus {
		t.Errorf("DPI+ slot decoded to %+v", a)
	}
}

// TestKeyEncodings checks each key type's byte layout.
func TestKeyEncodings(t *testing.T) {
	cases := []struct {
		a    KeyAction
		slot int
		want [4]byte
	}{
		{KeyAction{Type: KeyKeyboard, Code: 0x04}, 5, [4]byte{0, 0, 0x04, 0}},
		{KeyAction{Type: KeyCombined, Code: 6, Modifiers: ModLGUI}, 5, [4]byte{2, 6, 8, 0}},
		{KeyAction{Type: KeyMedia, Code: 0x0192}, 5, [4]byte{4, 0, 0x01, 0x92}},
		{KeyAction{Type: KeyMacro, Code: 3}, 5, [4]byte{5, 0, 3, 0}},
		{KeyAction{Type: KeyDisable}, 5, [4]byte{7, 0, 0, 0}},
		{KeyAction{Type: KeyFunction, Code: FnFire}, 5, [4]byte{9, 0, 2, 0}},
		{KeyAction{Type: KeyDIY, Code: DIYConfigCycle}, 13, [4]byte{10, 0, 2, 0}},
		// A wheel-up action on the wheel-up slot keeps the slot's own
		// direction (0); on the wheel-down slot it is the opposite (1).
		{KeyAction{Type: KeyVWheel, Direction: 0}, SlotWheelUp, [4]byte{11, 0, 0, 0xFF}},
		{KeyAction{Type: KeyVWheel, Direction: 0}, SlotWheelDown, [4]byte{11, 0, 1, 0xFF}},
		{KeyAction{Type: KeyVWheel, Direction: 1}, SlotForward, [4]byte{11, 0, 1, 0xFF}},
		{KeyAction{Type: KeyHWheel, Direction: 1}, SlotBack, [4]byte{12, 0, 1, 0xFF}},
		{FactoryDefault, 9, [4]byte{0xFF, 0xFF, 0xFF, 0xFF}},
	}
	for _, c := range cases {
		got := EncodeKey(c.a, c.slot)
		if got != c.want {
			t.Errorf("encode %+v on slot %d = %v, want %v", c.a, c.slot, got, c.want)
			continue
		}
		back, err := DecodeKey(got[:], c.slot)
		if err != nil {
			t.Fatal(err)
		}
		if c.a.Type == KeyVWheel || c.a.Type == KeyHWheel {
			back.WheelType = 0 // EncodeKey fills the default 0xFF
		}
		if !reflect.DeepEqual(back, c.a) {
			t.Errorf("round trip on slot %d: %+v -> %+v", c.slot, c.a, back)
		}
	}
}

// TestMacroEncoding checks a macro against bytes computed by hand from the
// web driver's im function.
func TestMacroEncoding(t *testing.T) {
	m := Macro{Loop: 1, Events: []MacroEvent{
		{TimeMs: 50, Down: true, Key: 0x04},
		{TimeMs: 30, Down: false, Key: 0x04},
	}}
	got, total := EncodeMacro(m, MacroMaxLen)
	// The header's length is the whole payload: 2 length + 2 loop +
	// 2×3 event bytes = 10; loop=1; (50<<1|1)=101, key 4; (30<<1)=60, key 4.
	want := []byte{10, 0, 1, 0, 101, 0, 4, 60, 0, 4}
	if total != 10 || !bytes.Equal(got, want) {
		t.Errorf("encode = %v (total %d), want %v (total 10)", got, total, want)
	}
	back, err := DecodeMacro(got)
	if err != nil || !reflect.DeepEqual(back.Events, m.Events) || back.Loop != 1 {
		t.Errorf("decode = %+v, %v", back, err)
	}
}

// TestMacroSpecialEvents round-trips moves and full mouse events.
func TestMacroSpecialEvents(t *testing.T) {
	m := Macro{Loop: LoopToggle, Events: []MacroEvent{
		{TimeMs: 10, Down: true, Key: MacroKeyMove, X: -5, Y: 2047},
		{TimeMs: 0, Down: true, Key: MacroKeyMouse, Buttons: ButtonLeft, X: -300, Y: 400, VWheel: -1, HWheel: 1},
		{TimeMs: 7, Down: false, Key: MacroKeyMouseLeft},
	}}
	b, _ := EncodeMacro(m, MacroMaxLen)
	back, err := DecodeMacro(b)
	if err != nil || !reflect.DeepEqual(back.Events, m.Events) || back.Loop != LoopToggle {
		t.Errorf("round trip: %+v, %v", back, err)
	}
}

// TestMacroRules checks the while-held minimum delay, ignoreDelay and the
// length cut.
func TestMacroRules(t *testing.T) {
	held := Macro{Loop: LoopWhileHeld, Events: []MacroEvent{{TimeMs: 0, Down: true, Key: 4}}}
	b, _ := EncodeMacro(held, MacroMaxLen)
	if d, _ := DecodeMacro(b); d.Events[0].TimeMs != 20 {
		t.Errorf("while-held delay %d, want 20", d.Events[0].TimeMs)
	}
	fast := Macro{Loop: 1, IgnoreDelay: true, Events: []MacroEvent{{TimeMs: 500, Down: true, Key: 4}, {TimeMs: 9, Key: 4}}}
	b, _ = EncodeMacro(fast, MacroMaxLen)
	if d, _ := DecodeMacro(b); !d.IgnoreDelay {
		t.Errorf("ignoreDelay lost: %+v", d)
	}
	long := Macro{Loop: 1}
	for range 50 {
		long.Events = append(long.Events, MacroEvent{TimeMs: 1, Down: true, Key: 4})
	}
	b, total := EncodeMacro(long, 32)
	if len(b) > 32 || total > 32 {
		t.Errorf("cut macro is %d bytes (total %d)", len(b), total)
	}
}

// TestChunkAddrs checks macro packet addressing.
func TestChunkAddrs(t *testing.T) {
	got, err := ChunkAddrs(65536, 50, MacroChunk, MacroMaxLen)
	if err != nil || !reflect.DeepEqual(got, []Addr{65536, 65560, 65584}) {
		t.Errorf("chunks %v, %v", got, err)
	}
	if _, err := ChunkAddrs(0, 0, 24, 4096); err == nil {
		t.Error("empty block accepted")
	}
}

// TestPerf checks parsing of the three performance blocks.
func TestPerf(t *testing.T) {
	rate := []byte{1, 4, 0, 0, 3, 1, 0, 0}
	deb := []byte{2, 8, 10, 0b10, 0xF6, 1}
	rf := []byte{1, 0, 1, 0}
	p, err := ParsePerfBlocks(rate, deb, rf)
	if err != nil {
		t.Fatal(err)
	}
	want := PerfConfig{ReportRate: 1, KeyScanRate: 4, SilentHeight: 3, MotionSync: 1, PressDebounce: 2,
		ReleaseDebounce: 8, SleepTime: 10, LinearCorrection: 0, RippleCorrection: 1, SensorAngle: -10,
		GlassTracking: 1, RFBoost: 1, DCSwitch: 1}
	if p != want {
		t.Errorf("perf %+v\nwant %+v", p, want)
	}
	if CorrectionByte(p.LinearCorrection, p.RippleCorrection) != 0b10 {
		t.Error("correction byte")
	}
	if ReportRate(1).Hz() != 1000 || ReportRate(129).Hz() != 8000 || ReportRate(129).Slot() != 6 {
		t.Error("report rates")
	}
	if !SensorModeAllowed(129, SensorFrenzy) || SensorModeAllowed(8, SensorFrenzy) {
		t.Error("sensor mode rules")
	}
	if KeyScanRateLabel(6) != "8000Hz" {
		t.Errorf("scan label %q", KeyScanRateLabel(6))
	}
	if mm, ok := LiftoffMM(1); !ok || mm != 0.7 || LiftoffIndex(1.04) != 4 {
		t.Error("liftoff mapping")
	}
}

// TestUserData parses a report 7 as the mouse sends it.
func TestUserData(t *testing.T) {
	b := []byte{0x52, 2, 0x20, 0x03, 0x20, 0x03, 1, 87, 0, 4, 129, 3, 0x23, 0x14, 0x21, 0, 5, 0x80 | 40}
	u, ok := ParseUserData(b)
	if !ok {
		t.Fatal("not parsed")
	}
	if u.ConnProtocol != 2 || u.Sensor != 5 || u.DPIX != 800 || u.BatteryPct != 87 || u.ReportRate != 129 ||
		u.Config != 3 || u.USBPID != 0x1423 || u.KeyType != 1 || u.WheelType != 2 || u.SensorMode != SensorFrenzy ||
		!u.RFConnected || u.RFRSSI != 40 || !u.Wireless() {
		t.Errorf("user data %+v", u)
	}
	withID := append([]byte{7}, b...)
	if u2, ok := ParseUserData(withID); !ok || u2 != u {
		t.Errorf("with ID: %+v", u2)
	}
}

// TestSnapDPI checks DPI rounding to the device's steps.
func TestSnapDPI(t *testing.T) {
	for in, want := range map[int]uint16{1: 10, 804: 800, 10050: 10050, 10074: 10050, 10076: 10100, 99999: 45000} {
		if got := SnapDPI(in); got != want {
			t.Errorf("SnapDPI(%d) = %d, want %d", in, got, want)
		}
	}
}

// TestSnapshotCheck rejects snapshots of other models.
func TestSnapshotCheck(t *testing.T) {
	if _, err := ParseSnapshot([]byte(`{"metadata":{"deviceModel":"VT9","deviceType":"mouse"}}`)); err == nil {
		t.Error("other model accepted")
	}
	s, err := ParseSnapshot([]byte(`{"metadata":{"deviceModel":"VT2 MAX","deviceType":"mouse"},"payload":{"keyMap":[{"index":3,"keyAttr":{"type":8,"code":5}}]}}`))
	if err != nil || s.Payload.Keys[0].Action.Code != 5 {
		t.Errorf("snapshot %+v, %v", s, err)
	}
}

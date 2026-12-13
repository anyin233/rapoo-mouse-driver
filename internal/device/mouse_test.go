package device

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/anyin233/rapoo-mouse-driver/internal/device/devicetest"
	"github.com/anyin233/rapoo-mouse-driver/internal/proto"
)

// newTestMouse returns a Mouse over a fake that doesn't sleep.
func newTestMouse(f *devicetest.Fake, wireless bool) *Mouse {
	m := New(f, wireless)
	m.sleep = func(time.Duration) {}
	if wireless {
		f.WantConn = proto.ConnWireless
	}
	return m
}

// gear makes a DPI gear.
func gear(x, y uint16, on bool) proto.DPIGear { return proto.DPIGear{X: x, Y: y, Enabled: on} }

// TestBusyThenAnswer checks that busy answers are polled through.
func TestBusyThenAnswer(t *testing.T) {
	f := devicetest.New()
	f.BusyEach = 3
	m := newTestMouse(f, false)
	a, _ := proto.ConfigAddr(0, proto.OffReportRate)
	if err := m.Write(a, []byte{1}); err != nil {
		t.Fatal(err)
	}
	b, err := m.Read(a, 1)
	if err != nil || b[0] != 1 {
		t.Fatalf("read %v, %v", b, err)
	}
	f.BusyEach = 10
	if _, err := m.Read(a, 1); !errors.Is(err, ErrTimeout) {
		t.Errorf("endless busy: %v, want ErrTimeout", err)
	}
}

// TestTransientGetFailure checks that a failed GetReport is retried.
func TestTransientGetFailure(t *testing.T) {
	f := devicetest.New()
	f.FailGet = 2
	m := newTestMouse(f, false)
	if _, err := m.CurrentConfig(); err == nil {
		// An erased EEPROM reads 0xFF, which is out of range.
		t.Error("erased config index accepted")
	}
	f.Mem[uint32(proto.AddrConfigCurrent)] = 3
	if c, err := m.CurrentConfig(); err != nil || c != 3 {
		t.Errorf("current config %d, %v", c, err)
	}
}

// TestTransientSendFailure checks that a refused send is sent again.
func TestTransientSendFailure(t *testing.T) {
	f := devicetest.New()
	f.FailSet = sendAttempts - 1
	f.Mem[uint32(proto.AddrConfigCurrent)] = 4
	m := newTestMouse(f, false)
	var waited time.Duration
	m.sleep = func(d time.Duration) { waited += d }
	if c, err := m.CurrentConfig(); err != nil || c != 4 {
		t.Errorf("after %d refused sends: %d, %v", sendAttempts-1, c, err)
	}
	// 50+100+200+400+800 ms of backoff, plus the 1 ms polls.
	if waited < 1550*time.Millisecond || waited > 1600*time.Millisecond {
		t.Errorf("backoff waited %v, want about 1.55 s", waited)
	}
	f.FailSet = sendAttempts
	if _, err := m.CurrentConfig(); err == nil {
		t.Errorf("%d refused sends succeeded", sendAttempts)
	}
}

// TestWirelessConnByte checks that requests name the radio link.
func TestWirelessConnByte(t *testing.T) {
	f := devicetest.New()
	m := newTestMouse(f, true)
	if err := m.SetCurrentConfig(2); err != nil {
		t.Fatal(err)
	}
	for _, r := range f.Requests {
		if r[0] != proto.ConnWireless {
			t.Errorf("request % X lacks the wireless byte", r)
		}
	}
	if !f.EqualAt(proto.AddrConfigCurrent, []byte{2, 2}) {
		t.Errorf("config bytes %v", f.BytesAt(proto.AddrConfigCurrent, 2))
	}
}

// TestFirmware checks both links' version queries.
func TestFirmware(t *testing.T) {
	f := devicetest.New()
	fw, err := newTestMouse(f, false).Firmware()
	if err != nil || fw.MouseMain.String() != "1.23" || fw.HasReceiver || !fw.HasMouseUSB {
		t.Errorf("wired firmware %+v, %v", fw, err)
	}
	f2 := devicetest.New()
	fw, err = newTestMouse(f2, true).Firmware()
	if err != nil || !fw.HasReceiver || fw.ReceiverMain.Raw != 123 || fw.HasMouseUSB {
		t.Errorf("wireless firmware %+v, %v", fw, err)
	}
}

// TestConfigLifecycle creates, renames and deletes a configuration.
func TestConfigLifecycle(t *testing.T) {
	f := devicetest.New()
	m := newTestMouse(f, false)
	f.Mem[uint32(proto.AddrConfigCurrent)] = 2
	if err := m.CreateConfig(2, "FPS"); err != nil {
		t.Fatal(err)
	}
	names, err := m.ConfigNames()
	if err != nil || names[2] != "FPS" || names[1] != "" {
		t.Fatalf("names %q, %v", names, err)
	}
	if err := m.DeleteConfig(2); err != nil {
		t.Fatal(err)
	}
	if c, _ := m.CurrentConfig(); c != 0 {
		t.Errorf("deleting the active config left it active (%d)", c)
	}
	if n, _ := m.ConfigName(2); n != "" {
		t.Errorf("deleted config still named %q", n)
	}
	k, _ := proto.KeySlotAddr(2, proto.SlotDIY)
	if !f.EqualAt(k, []byte{10, 0, 0, 0}) {
		t.Errorf("DIY key not reset: %v", f.BytesAt(k, 4))
	}
	if err := m.DeleteConfig(0); err == nil {
		t.Error("factory config deleted")
	}
}

// TestDPI round-trips gears and checks the enabled count.
func TestDPI(t *testing.T) {
	f := devicetest.New()
	m := newTestMouse(f, false)
	gears := []proto.DPIGear{gear(400, 400, true), gear(800, 800, true), gear(1600, 1200, true), gear(3200, 3200, false),
		gear(6400, 6400, false), gear(12800, 12800, false), gear(26000, 26000, false)}
	if err := m.SetDPIGears(1, gears); err != nil {
		t.Fatal(err)
	}
	e, _ := proto.ConfigAddr(1, proto.OffDPIEnabledGears)
	if !f.EqualAt(e, []byte{2}) {
		t.Errorf("enabled gears byte %v, want 2", f.BytesAt(e, 1))
	}
	got, err := m.DPIGears(1)
	if err != nil || !reflect.DeepEqual(got, gears) {
		t.Errorf("gears %+v, %v", got, err)
	}
	if err := m.SetCurrentDPIGear(1, 2); err != nil {
		t.Fatal(err)
	}
	if g, _ := m.CurrentDPIGear(1); g != 2 {
		t.Errorf("current gear %d", g)
	}
	off := make([]proto.DPIGear, 2)
	if err := m.SetDPIGears(1, off); err == nil {
		t.Error("all gears disabled accepted")
	}
}

// TestKeys writes and reads key slots.
func TestKeys(t *testing.T) {
	f := devicetest.New()
	m := newTestMouse(f, false)
	act := proto.KeyAction{Type: proto.KeyCombined, Code: 6, Modifiers: proto.ModLGUI}
	if err := m.SetKey(3, proto.SlotForward, act); err != nil {
		t.Fatal(err)
	}
	got, err := m.Key(3, proto.SlotForward)
	if err != nil || got != act {
		t.Errorf("key %+v, %v", got, err)
	}
	all, err := m.Keys(3)
	if err != nil || all[proto.SlotForward] != act || all[0].Type != proto.KeyFactoryValue {
		t.Errorf("keys %+v, %v", all, err)
	}
}

// TestMacros writes a macro across several packets and reads it back.
func TestMacros(t *testing.T) {
	f := devicetest.New()
	m := newTestMouse(f, false)
	mac := proto.Macro{Name: "连发", Loop: 3}
	for i := 0; i < 20; i++ {
		mac.Events = append(mac.Events, proto.MacroEvent{TimeMs: uint16(10 + i), Down: i%2 == 0, Key: byte(4 + i/2)})
	}
	if err := m.SetMacro(4, mac); err != nil {
		t.Fatal(err)
	}
	base, _ := proto.MacroPackageAddr(4)
	if !f.Wrote(base.Activation(), 0) {
		t.Errorf("macro not committed; writes %v", f.Writes)
	}
	got, err := m.Macro(4)
	if err != nil || !reflect.DeepEqual(got, mac) {
		t.Errorf("macro %+v, %v", got, err)
	}
	names, err := m.MacroNames()
	if err != nil || names[4] != "连发" || names[0] != "" {
		t.Errorf("names %q, %v", names, err)
	}
	if err := m.DeleteMacro(4); err != nil {
		t.Fatal(err)
	}
	if names, _ := m.MacroNames(); names[4] != "" {
		t.Errorf("deleted macro still listed as %q", names[4])
	}
	if empty, err := m.PressureMacro(0); err != nil || len(empty.Events) != 0 {
		t.Errorf("erased recoil macro %+v, %v", empty, err)
	}
}

// TestPerfAndSnapshot applies a snapshot and reads it back.
func TestPerfAndSnapshot(t *testing.T) {
	f := devicetest.New()
	m := newTestMouse(f, true)
	f.Mem[uint32(proto.AddrConfigCurrent)] = 1
	src := proto.Snapshot{Meta: proto.SnapshotMeta{DeviceModel: proto.SnapshotModel, DeviceType: proto.SnapshotType}}
	src.Payload.DPIGears = []proto.DPIGear{gear(800, 800, true), gear(1600, 1600, true), gear(3200, 3200, false), gear(0, 0, false), gear(0, 0, false), gear(0, 0, false), gear(0, 0, false)}
	src.Payload.DPICurrent = 1
	src.Payload.Keys = []proto.SnapshotKey{{Index: proto.SlotDIY, Action: proto.KeyAction{Type: proto.KeyDIY, Code: proto.DIYConfigCycle}}}
	src.Payload.Macros = []proto.SnapshotMacro{{Index: 2, Macro: proto.Macro{Name: "m", Loop: proto.LoopToggle, Events: []proto.MacroEvent{{TimeMs: 5, Down: true, Key: 4}}}}}
	src.Payload.Perf = proto.PerfConfig{RFPacketType: proto.RFPacketInitial, ReportRate: 129, KeyScanRate: 6, SilentHeight: 2, MotionSync: 1,
		PressDebounce: 3, ReleaseDebounce: 9, SleepTime: proto.SleepNever, LinearCorrection: 1, RippleCorrection: 0, SensorAngle: -12,
		GlassTracking: 1, RFBoost: 1, LowBatteryLight: 1, DCSwitch: 0}
	src.Payload.SensorModes = []proto.SensorMode{1, 1, 2, 5, 5, 4, 3}
	if err := m.ApplySnapshot(1, src, nil); err != nil {
		t.Fatal(err)
	}
	p, err := m.Perf(1)
	if err != nil || p != src.Payload.Perf {
		t.Errorf("perf %+v\nwant %+v (%v)", p, src.Payload.Perf, err)
	}
	if err := m.SetSensorMode(1, 129, proto.SensorFrenzy); err != nil {
		t.Fatal(err)
	}
	snap, err := m.Snapshot(1, nil)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Payload.SensorModes[6] != proto.SensorFrenzy || snap.Payload.DPICurrent != 1 ||
		snap.Payload.Keys[proto.SlotDIY].Action.Code != proto.DIYConfigCycle || len(snap.Payload.Macros) != 1 ||
		len(snap.Payload.PressureMacros) != proto.NumPressureMacros {
		t.Errorf("snapshot %+v", snap.Payload)
	}
}

// TestPairing runs the pairing flow against the simulated receiver.
func TestPairing(t *testing.T) {
	f := devicetest.New()
	m := newTestMouse(f, true)
	ok, err := m.Pair(context.Background(), nil)
	if err != nil || !ok {
		t.Errorf("pair: %v, %v", ok, err)
	}
	if _, err := newTestMouse(devicetest.New(), false).Pair(context.Background(), nil); !errors.Is(err, ErrNotReceiver) {
		t.Errorf("wired pairing: %v", err)
	}
}

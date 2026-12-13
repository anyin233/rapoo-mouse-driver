package device

import (
	"fmt"
	"time"

	"github.com/anyin233/rapoo-mouse-driver/internal/proto"
)

// Progress reports how far a long task is, 0..100.
type Progress func(pct int)

// Snapshot reads everything configuration cfg holds, with the macros, as
// hub.rapoo.com's "export current configuration" does.
//
// Parameters: cfg 0..7; progress is told how far it is (may be nil).
// Returns: the snapshot, or the first error.
func (m *Mouse) Snapshot(cfg int, progress Progress) (proto.Snapshot, error) {
	if progress == nil {
		progress = func(int) {}
	}
	s := proto.Snapshot{Meta: proto.SnapshotMeta{
		DeviceType:  proto.SnapshotType,
		DeviceModel: proto.SnapshotModel,
		Timestamp:   time.Now().UnixMilli(),
		SDKVersion:  proto.SDKVersion,
	}}
	p := &s.Payload
	var err error
	progress(0)
	if p.ConfigName, err = m.ConfigName(cfg); err != nil {
		return s, err
	}
	if fw, err := m.Firmware(); err == nil {
		p.FirmwareVersion = fw.MouseMain.String()
	}
	progress(5)
	if p.DPIGears, err = m.DPIGears(cfg); err != nil {
		return s, err
	}
	if p.DPICurrent, err = m.CurrentDPIGear(cfg); err != nil {
		return s, err
	}
	progress(10)
	keys, err := m.Keys(cfg)
	if err != nil {
		return s, err
	}
	for i, k := range keys {
		p.Keys = append(p.Keys, proto.SnapshotKey{Index: i, Action: k})
	}
	progress(25)
	names, err := m.MacroNames()
	if err != nil {
		return s, err
	}
	used := 0
	for _, n := range names {
		if n != "" {
			used++
		}
	}
	done, total := 0, used+proto.NumPressureMacros
	for i, n := range names {
		if n == "" {
			continue
		}
		mac, err := m.Macro(i)
		if err != nil {
			return s, err
		}
		p.Macros = append(p.Macros, proto.SnapshotMacro{Index: i, Macro: mac})
		done++
		progress(30 + 40*done/total)
	}
	for i := 0; i < proto.NumPressureMacros; i++ {
		mac, err := m.PressureMacro(i)
		if err != nil {
			return s, err
		}
		p.PressureMacros = append(p.PressureMacros, mac)
		done++
		progress(30 + 40*done/total)
	}
	if p.Perf, err = m.Perf(cfg); err != nil {
		return s, err
	}
	progress(85)
	if p.SensorModes, err = m.SensorModes(cfg); err != nil {
		return s, err
	}
	progress(100)
	return s, nil
}

// ApplySnapshot writes a snapshot into configuration cfg, as hub.rapoo.com's
// "import configuration" does: DPI, keys, macros, recoil macros, then the
// performance settings and sensor modes.
//
// Parameters: cfg 0..7; s the snapshot (checked by proto.ParseSnapshot);
// progress is told how far it is (may be nil).
// Returns: the first error, or nil.
func (m *Mouse) ApplySnapshot(cfg int, s proto.Snapshot, progress Progress) error {
	if progress == nil {
		progress = func(int) {}
	}
	p := s.Payload
	progress(0)
	if len(p.DPIGears) > 0 {
		if err := m.SetDPIGears(cfg, p.DPIGears); err != nil {
			return fmt.Errorf("apply DPI gears: %w", err)
		}
		if err := m.SetCurrentDPIGear(cfg, p.DPICurrent); err != nil {
			return fmt.Errorf("apply DPI gear: %w", err)
		}
	}
	progress(20)
	for _, k := range p.Keys {
		if err := m.SetKey(cfg, k.Index, k.Action); err != nil {
			return fmt.Errorf("apply key %d: %w", k.Index, err)
		}
	}
	progress(30)
	n := len(p.Macros) + len(p.PressureMacros)
	done := 0
	for _, mac := range p.Macros {
		if err := m.SetMacro(mac.Index, mac.Macro); err != nil {
			return fmt.Errorf("apply macro %d: %w", mac.Index, err)
		}
		done++
		progress(30 + 40*done/max(n, 1))
	}
	for i, mac := range p.PressureMacros {
		if len(mac.Events) == 0 {
			done++
			continue
		}
		if err := m.SetPressureMacro(i, mac); err != nil {
			return fmt.Errorf("apply recoil macro %d: %w", i, err)
		}
		done++
		progress(30 + 40*done/max(n, 1))
	}
	progress(70)
	if err := m.ApplyPerf(cfg, p.Perf); err != nil {
		return err
	}
	progress(85)
	if len(p.SensorModes) > 0 {
		if err := m.SetSensorModes(cfg, p.SensorModes); err != nil {
			return fmt.Errorf("apply sensor modes: %w", err)
		}
	}
	progress(100)
	return nil
}

// ApplyPerf writes every performance setting of p into configuration cfg,
// in the web driver's order (setAllPerfCfg). The radio protocol is only
// written over the receiver, the only link that has it.
//
// Returns: the first error, or nil.
func (m *Mouse) ApplyPerf(cfg int, p proto.PerfConfig) error {
	if m.Wireless() {
		if err := m.SetRFPacketType(p.RFPacketType); err != nil {
			return fmt.Errorf("apply radio protocol: %w", err)
		}
	}
	steps := []struct {
		s Setting
		v byte
	}{
		{SetReportRate, byte(p.ReportRate)},
		{SetKeyScanRate, p.KeyScanRate},
		{SetLiftoffHeight, p.SilentHeight},
		{SetMotionSync, p.MotionSync},
		{SetPressDebounce, p.PressDebounce},
		{SetReleaseDebounce, p.ReleaseDebounce},
		{SetSleepTime, p.SleepTime},
		{SetCorrection, proto.CorrectionByte(p.LinearCorrection, p.RippleCorrection)},
		{SetSensorAngle, byte(p.SensorAngle)},
		{SetGlassTracking, p.GlassTracking},
		{SetRFBoost, p.RFBoost},
		{SetLowBatteryLight, p.LowBatteryLight},
		{SetDCSwitch, p.DCSwitch},
	}
	for _, st := range steps {
		if err := m.SetSetting(cfg, st.s, st.v); err != nil {
			return fmt.Errorf("apply performance setting at offset %d: %w", st.s, err)
		}
	}
	return nil
}

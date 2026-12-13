package proto

import "fmt"

// ReportRate is the code the firmware stores for a report (polling) rate.
type ReportRate byte

// ReportRates are the report-rate codes of the VT2 MAX in the order of
// their slots (the web driver's nk): 125 Hz to 8000 Hz. A code's slot index
// is also where its sensor mode lives in the 7-byte sensor-mode list.
var ReportRates = []ReportRate{8, 4, 2, 1, 132, 130, 129}

// NumReportRates is how many report rates there are, and how many sensor
// modes a configuration keeps (one per rate).
const NumReportRates = 7

// ReportRateKnown reports whether r is one of ReportRates.
//
// Returns: true for a rate the mouse offers.
func ReportRateKnown(r ReportRate) bool {
	for _, c := range ReportRates {
		if c == r {
			return true
		}
	}
	return false
}

// reportRateHz are the rates of the slots of ReportRates.
var reportRateHz = []int{125, 250, 500, 1000, 2000, 4000, 8000}

// Slot returns the index of r in ReportRates.
//
// Returns: the slot 0..6, or 0 when r is unknown (as the web driver does).
func (r ReportRate) Slot() int {
	for i, c := range ReportRates {
		if c == r {
			return i
		}
	}
	return 0
}

// Hz returns the rate in hertz.
//
// Returns: the rate, or 0 for an unknown code.
func (r ReportRate) Hz() int {
	for i, c := range ReportRates {
		if c == r {
			return reportRateHz[i]
		}
	}
	return 0
}

// String formats the rate as "1000Hz".
//
// Returns: the label, or the raw code for an unknown one.
func (r ReportRate) String() string {
	if hz := r.Hz(); hz > 0 {
		return fmt.Sprintf("%dHz", hz)
	}
	return fmt.Sprintf("code %d", byte(r))
}

// SensorMode is one of the sensor's performance presets.
type SensorMode byte

// Sensor modes of the "retail" tier, from fastest to most frugal.
const (
	SensorOffice      SensorMode = 0
	SensorBalanced    SensorMode = 1
	SensorFirepower   SensorMode = 2
	SensorHyperCore   SensorMode = 3
	SensorCompetitive SensorMode = 4
	SensorFrenzy      SensorMode = 5
)

// SensorModes lists the modes in the order the web driver shows them.
var SensorModes = []SensorMode{SensorFrenzy, SensorCompetitive, SensorHyperCore, SensorFirepower, SensorBalanced, SensorOffice}

// Name returns the mode's Chinese name, as the vendor's drivers show it.
//
// Returns: the name, or the raw value for an unknown mode.
func (m SensorMode) Name() string {
	switch m {
	case SensorFrenzy:
		return "狂暴竞技模式"
	case SensorCompetitive:
		return "竞技超核模式"
	case SensorHyperCore:
		return "超核模式"
	case SensorFirepower:
		return "火力模式"
	case SensorBalanced:
		return "均衡模式"
	case SensorOffice:
		return "办公模式"
	}
	return fmt.Sprintf("模式 %d", byte(m))
}

// Blurb returns the one-line description the vendor gives the mode.
//
// Returns: the description, "" for an unknown mode.
func (m SensorMode) Blurb() string {
	switch m {
	case SensorFrenzy:
		return "≥20K引擎速率 · 疾速扫描至强性能"
	case SensorCompetitive:
		return "≥13K FPS引擎扫描帧速率 · 全速竞技，性能全开"
	case SensorHyperCore:
		return "超核电竞，微秒响应"
	case SensorFirepower:
		return "电竞游戏，轻松拿捏"
	case SensorBalanced:
		return "游戏娱乐，开心无虑"
	case SensorOffice:
		return "日常游戏，兼顾办公"
	}
	return ""
}

// allowedModes are the sensor modes each report rate allows (the web
// driver's oI for the "retail" tier).
var allowedModes = map[ReportRate][]SensorMode{
	8:   {1, 0},
	4:   {1, 0},
	2:   {2, 1, 0},
	1:   {5, 4, 3, 2, 1},
	132: {5, 4, 3, 2},
	130: {5, 4, 3},
	129: {5, 4, 3},
}

// AllowedSensorModes returns the sensor modes report rate r allows.
//
// Returns: the modes, best first; nil for an unknown rate.
func AllowedSensorModes(r ReportRate) []SensorMode {
	return allowedModes[r]
}

// SensorModeAllowed reports whether rate r allows mode m.
//
// Returns: true when m is among AllowedSensorModes(r).
func SensorModeAllowed(r ReportRate, m SensorMode) bool {
	for _, a := range allowedModes[r] {
		if a == m {
			return true
		}
	}
	return false
}

// KeyScanRates are the key scan rate codes; a code is an index into the
// labels of ReportRates' rates (the web driver's dI and A4).
var KeyScanRates = []byte{3, 4, 5, 6}

// KeyScanRateLabel returns the label of a key scan rate code.
//
// Returns: the rate, as "1000Hz", or the raw code for an unknown one.
func KeyScanRateLabel(code byte) string {
	if hz := KeyScanRateHz(code); hz > 0 {
		return fmt.Sprintf("%dHz", hz)
	}
	return fmt.Sprintf("code %d", code)
}

// KeyScanRateHz returns the rate of a key scan rate code in hertz.
//
// Returns: the rate, or 0 for an unknown code.
func KeyScanRateHz(code byte) int {
	if int(code) < len(reportRateHz) {
		return reportRateHz[code]
	}
	return 0
}

// LiftoffHeights are the lift-off distances in millimetres (capability p1);
// the firmware stores the 1-based index into this list.
var LiftoffHeights = []float64{0.7, 0.8, 0.9, 1.0, 1.1, 1.2, 1.3, 1.4, 1.5, 1.6, 1.7}

// RF packet types (communication protocol), shown only over the receiver.
const (
	RFPacketTurbo   byte = 0 // 高效协议 turbo
	RFPacketInitial byte = 2 // 初始协议
)

// SleepNever is the sleep time that turns automatic sleep off.
const SleepNever byte = 255

// Sleep-time bounds in minutes (capability p1).
const (
	SleepMinMinutes = 2
	SleepMaxMinutes = 120
)

// Debounce bounds in milliseconds; the web driver offers 0..16 by 1 and
// 18..32 by 2, and warns below 2 ms.
const (
	DebounceMax = 32
)

// DebounceSteps lists the debounce values the web driver offers.
//
// Returns: 0..16 then 18..32 by 2.
func DebounceSteps() []int {
	out := make([]int, 0, 25)
	for v := 0; v <= 16; v++ {
		out = append(out, v)
	}
	for v := 18; v <= DebounceMax; v += 2 {
		out = append(out, v)
	}
	return out
}

// Sensor angle bounds in degrees.
const (
	SensorAngleMin = -30
	SensorAngleMax = 30
)

// PerfConfig is every performance setting of one configuration, as the web
// driver's getAllPerfCfg reads them. The switches hold the firmware's
// values; see the methods for their meaning.
type PerfConfig struct {
	RFPacketType     byte       `json:"rfPacketType"`
	ReportRate       ReportRate `json:"reportRate"`
	KeyScanRate      byte       `json:"keyScanRate"`
	SilentHeight     byte       `json:"silentHeight"` // 1-based index into LiftoffHeights
	MotionSync       byte       `json:"motionSynSwitch"`
	PressDebounce    byte       `json:"keyDebounceTime"`
	ReleaseDebounce  byte       `json:"keyReleaseDebounceTime"`
	SleepTime        byte       `json:"sleepTime"`
	LinearCorrection byte       `json:"linearCorrectionSwitch"` // 0 means ON
	RippleCorrection byte       `json:"rippleCorrectionSwitch"` // 0 means ON
	SensorAngle      int8       `json:"sensorAngle"`
	GlassTracking    byte       `json:"glassSurfaceSwitch"`
	RFBoost          byte       `json:"rfBoostSwitch"`
	LowBatteryLight  byte       `json:"lowLightEffectSwitch"`
	DCSwitch         byte       `json:"dcSwitch"`
}

// ParsePerfBlocks fills a PerfConfig from the three blocks the web driver
// reads: 8 bytes at OffReportRate, 6 at OffPressDebounce and 4 at OffRFBoost.
//
// Parameters: rate, debounce, rf are the data of the three reads (without
// the answer's 4-byte header).
// Returns: the settings, or an error when a block is too short.
func ParsePerfBlocks(rate, debounce, rf []byte) (PerfConfig, error) {
	if len(rate) < 6 || len(debounce) < 6 || len(rf) < 3 {
		return PerfConfig{}, fmt.Errorf("%w: perf blocks of %d/%d/%d bytes", ErrBadLength, len(rate), len(debounce), len(rf))
	}
	return PerfConfig{
		ReportRate:       ReportRate(rate[0]),
		KeyScanRate:      rate[1],
		SilentHeight:     rate[4],
		MotionSync:       rate[5],
		PressDebounce:    debounce[0],
		ReleaseDebounce:  debounce[1],
		SleepTime:        debounce[2],
		LinearCorrection: debounce[3] & 1,
		RippleCorrection: (debounce[3] >> 1) & 1,
		SensorAngle:      int8(debounce[4]),
		GlassTracking:    debounce[5],
		RFBoost:          rf[0],
		LowBatteryLight:  rf[1],
		DCSwitch:         rf[2],
	}, nil
}

// CorrectionByte packs the two correction switches as the firmware stores
// them at OffCorrection.
//
// Parameters: linear and ripple are the firmware's values (0 means ON).
// Returns: the packed byte.
func CorrectionByte(linear, ripple byte) byte {
	return (linear & 1) | (ripple&1)<<1
}

// LiftoffMM returns the lift-off distance of a stored index.
//
// Parameters: idx the 1-based index the firmware stores.
// Returns: the distance in mm, and false when idx is out of range.
func LiftoffMM(idx byte) (float64, bool) {
	i := int(idx) - 1
	if i < 0 || i >= len(LiftoffHeights) {
		return 0, false
	}
	return LiftoffHeights[i], true
}

// LiftoffIndex returns the stored index of the distance nearest mm.
//
// Parameters: mm the distance in millimetres.
// Returns: the 1-based index to store.
func LiftoffIndex(mm float64) byte {
	best, bestD := 0, -1.0
	for i, h := range LiftoffHeights {
		d := h - mm
		if d < 0 {
			d = -d
		}
		if bestD < 0 || d < bestD {
			best, bestD = i, d
		}
	}
	return byte(best + 1)
}

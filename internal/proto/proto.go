// Package proto implements the configuration protocol of the Rapoo VT2 MAX
// (driver family "VT_nrf54L", Nordic nRF54L15 MCU) without any I/O: the EEPROM
// address map, the request packets, the response parsing and the codecs of
// every setting. It is a faithful port of the WebHID driver that
// hub.rapoo.com ships, which is the vendor's own, newest description of the
// protocol; the desktop A HUB app speaks the same commands.
//
// A request is sent as HID output report 6 (32 bytes) on the vendor
// collection FF00:02 of the mouse or its receiver; its answer is read back as
// HID feature report 8 (32 bytes), whose first byte is an ACK: 1 for done,
// 2 for busy.
package proto

import (
	"errors"
	"fmt"
)

// Report IDs and ACK values of the transport.
const (
	OutputReportID  = 6  // requests are sent as this output report
	FeatureReportID = 8  // answers are read back as this feature report
	UserDataReport  = 7  // unsolicited input report with live status
	ReportSize      = 32 // payload size of reports 6 and 8, without the ID
	AckOK           = 1
	AckBusy         = 2
)

// Connection bytes: the first byte of every mouse request says which link
// carries it, so that the receiver forwards it over the air when needed.
const (
	ConnWired    byte = 0xFF
	ConnWireless byte = 0xA5
)

// Command bytes (the web driver's `tn` table).
const (
	CmdFirmwareVersion   byte = 0xA3 // [conn, A3, idx] mouse; receiver uses 0xB0
	CmdReceiverFirmware  byte = 0xB0
	CmdReadEEPROM        byte = 0xA4
	CmdWriteEEPROM       byte = 0xA5
	CmdReadWorkMode      byte = 0xA7 // receiver: 0 normal, 1 pairing
	CmdSwitchWorkMode    byte = 0xA0 // receiver: [A0, mode]
	CmdPairing           byte = 0xA1 // receiver: [A1, sub]
	CmdInitDefaultFlash  byte = 0xAD // factory reset: [conn, AD, 0x52, 0x3D]
	PairSubCodeMatch     byte = 0x8F // [A1, 8F, rf0..rf3]
	PairSubClearStatus   byte = 0x82
	PairSubStatus        byte = 0x01
	PairSubExit          byte = 0x84
	PairReadReceiverRF   byte = 0xA4 // [A3, A4] reads the receiver's RF address
	FactoryResetMagicOne byte = 0x52
	FactoryResetMagicTwo byte = 0x3D
)

// MaxWriteData is the most data bytes one write request can carry: the
// 32-byte report minus conn, command, length and the 4-byte address.
const MaxWriteData = ReportSize - 7

// MaxReadData is the most data bytes one answer can carry: the 32-byte
// report minus the 4 bytes of ACK and echo before the data.
const MaxReadData = ReportSize - 4

// ResponseDataOffset is where the data of a read starts in its answer.
const ResponseDataOffset = 4

// Errors of the protocol layer.
var (
	ErrBusy      = errors.New("device busy")
	ErrBadAck    = errors.New("unexpected ACK")
	ErrTooLong   = errors.New("data too long for one packet")
	ErrBadLength = errors.New("bad length")
)

// Addr is an EEPROM address of the mouse; it travels as 4 little-endian bytes.
type Addr uint32

// Bytes returns the 4 little-endian bytes the address travels as.
//
// Returns: the address as [4]byte, least significant byte first.
func (a Addr) Bytes() [4]byte {
	return [4]byte{byte(a), byte(a >> 8), byte(a >> 16), byte(a >> 24)}
}

// Activation returns the address the firmware watches to commit a block
// written at a: the web driver adds one to the low byte only (a JavaScript
// byte array, so 255 wraps to 0 without a carry), and so does this.
//
// Returns: a with its low byte incremented modulo 256.
func (a Addr) Activation() Addr {
	return (a &^ 0xFF) | Addr(byte(a)+1)
}

// String formats the address as hex for logs and errors.
//
// Returns: "0x" followed by the address in hex.
func (a Addr) String() string { return fmt.Sprintf("0x%05X", uint32(a)) }

// NumConfigs is how many configurations (profiles) the mouse stores.
const NumConfigs = 8

// configBases are the base addresses of the 8 configurations (the web
// driver's R9): 0x600 + 0x400·n.
var configBases = [NumConfigs]Addr{0x600, 0xA00, 0xE00, 0x1200, 0x1600, 0x1A00, 0x1E00, 0x2200}

// Global addresses, outside any configuration.
const (
	AddrConfigCurrent    Addr = 0x010C // 2 bytes: [index, index]
	AddrConnectProtocol  Addr = 0x0104
	AddrRFProtocol       Addr = 0x0060 // RF packet type: 0 turbo, 2 initial
	AddrFirmwareVersion0 Addr = 0x0010
	AddrReceiverRF       Addr = 0x0020
)

// Offsets inside a configuration (the web driver's l1 map, Z1(n)).
const (
	OffKeys            = 0    // 15 slots of 4 bytes
	OffReportRate      = 640  // report-rate slot code, see ReportRates
	OffKeyScanRate     = 641  // key scan rate, see KeyScanRates
	OffLiftoffHeight   = 644  // 1-based index into LiftoffHeights
	OffMotionSync      = 645  // 0 off, 1 on
	OffDPIX            = 648  // 7 × uint16 LE
	OffDPIEnabledGears = 662  // number of enabled gears minus one
	OffDPICurrent      = 664  // current gear index
	OffLightMode       = 665  // unused by the VT2 MAX (no lighting)
	OffPowerSave       = 684  // unused by the web driver
	OffLightRGB        = 696  // unused by the VT2 MAX
	OffPressDebounce   = 704  // ms
	OffReleaseDebounce = 705  // ms
	OffSleepTime       = 706  // minutes, 255 = never
	OffCorrection      = 707  // bit0 linear, bit1 ripple; 0 means ON
	OffSensorAngle     = 708  // int8 degrees, -30..30
	OffGlassTracking   = 709  // 0 off, 1 on
	OffLowPower        = 710  // unused by the web driver
	OffDPIY            = 712  // 7 × uint16 LE
	OffRFBoost         = 728  // 0 smart, 1 full power
	OffLowBatteryLight = 729  // 0 off, 1 on
	OffDCSwitch        = 730  // read by the web driver, not shown
	OffSensorModes     = 732  // 7 bytes: sensor mode per report-rate slot
	OffConfigName      = 1004 // 16 bytes UTF-8, 0x00/0xFF first byte = empty
)

// NumKeySlots is how many key slots each configuration has.
const NumKeySlots = 15

// NumDPIGears is how many DPI gears each configuration has.
const NumDPIGears = 7

// ConfigNameLen is the byte length of a configuration's name.
const ConfigNameLen = 16

// Macro storage.
const (
	NumMacros         = 12
	NumPressureMacros = 4
	MacroNameLen      = 16
	MacroChunk        = 24   // bytes per macro packet, as the web driver
	MacroMaxLen       = 4096 // capability n1 of the VT2 MAX
)

// ConfigAddr returns the address of offset off within configuration cfg.
//
// Parameters: cfg is the configuration index 0..7; off the offset in it.
// Returns: the absolute address, or an error when cfg is out of range.
func ConfigAddr(cfg int, off uint32) (Addr, error) {
	if cfg < 0 || cfg >= NumConfigs {
		return 0, fmt.Errorf("config index %d out of range 0..%d", cfg, NumConfigs-1)
	}
	return configBases[cfg] + Addr(off), nil
}

// KeySlotAddr returns the address of key slot slot in configuration cfg.
//
// Parameters: cfg 0..7; slot 0..14.
// Returns: the slot's address, or an error when either is out of range.
func KeySlotAddr(cfg, slot int) (Addr, error) {
	if slot < 0 || slot >= NumKeySlots {
		return 0, fmt.Errorf("key slot %d out of range 0..%d", slot, NumKeySlots-1)
	}
	return ConfigAddr(cfg, uint32(OffKeys+4*slot))
}

// MacroPackageAddr returns where macro i's payload is stored.
//
// Parameters: i is the macro index 0..11.
// Returns: the address, or an error when i is out of range.
func MacroPackageAddr(i int) (Addr, error) {
	if i < 0 || i >= NumMacros {
		return 0, fmt.Errorf("macro index %d out of range 0..%d", i, NumMacros-1)
	}
	return Addr(65536 + i*4096), nil
}

// MacroNameAddr returns where macro i's 16-byte name is stored.
//
// Parameters: i is the macro index 0..11.
// Returns: the address, or an error when i is out of range.
func MacroNameAddr(i int) (Addr, error) {
	if i < 0 || i >= NumMacros {
		return 0, fmt.Errorf("macro index %d out of range 0..%d", i, NumMacros-1)
	}
	return Addr(64768 + i*16), nil
}

// PressureMacroAddr returns where recoil ("压枪") macro i is stored.
//
// Parameters: i is the pressure macro index 0..3.
// Returns: the address, or an error when i is out of range.
func PressureMacroAddr(i int) (Addr, error) {
	if i < 0 || i >= NumPressureMacros {
		return 0, fmt.Errorf("pressure macro index %d out of range 0..%d", i, NumPressureMacros-1)
	}
	return Addr(131072 + i*4096), nil
}

// ChunkAddrs splits a block of length n at base into the addresses of its
// packets of size chunk (the web driver's nm).
//
// Parameters: base the block's address; n its length in bytes (1..max);
// chunk the packet size; max the largest block allowed.
// Returns: one address per packet, or an error for a bad length.
func ChunkAddrs(base Addr, n, chunk, max int) ([]Addr, error) {
	if n <= 0 || n > max {
		return nil, fmt.Errorf("%w: block length %d outside 1..%d", ErrBadLength, n, max)
	}
	if chunk <= 0 {
		return nil, fmt.Errorf("%w: chunk size %d", ErrBadLength, chunk)
	}
	count := (n + chunk - 1) / chunk
	out := make([]Addr, count)
	for i := range out {
		out[i] = base + Addr(i*chunk)
	}
	return out, nil
}

// BuildRead builds the request that reads n bytes at addr.
//
// Parameters: conn is ConnWired or ConnWireless; addr the address; n the
// byte count (1..MaxReadData).
// Returns: the request payload (without the report ID), or an error.
func BuildRead(conn byte, addr Addr, n int) ([]byte, error) {
	if n <= 0 || n > MaxReadData {
		return nil, fmt.Errorf("%w: read of %d bytes at %s (max %d)", ErrBadLength, n, addr, MaxReadData)
	}
	a := addr.Bytes()
	return []byte{conn, CmdReadEEPROM, byte(n), a[0], a[1], a[2], a[3]}, nil
}

// BuildWrite builds the request that writes data at addr; an empty data
// is the "activate" write that commits a block.
//
// Parameters: conn is ConnWired or ConnWireless; addr the address; data the
// bytes (at most MaxWriteData).
// Returns: the request payload (without the report ID), or an error.
func BuildWrite(conn byte, addr Addr, data []byte) ([]byte, error) {
	if len(data) > MaxWriteData {
		return nil, fmt.Errorf("%w: write of %d bytes at %s (max %d)", ErrTooLong, len(data), addr, MaxWriteData)
	}
	a := addr.Bytes()
	out := make([]byte, 0, 7+len(data))
	out = append(out, conn, CmdWriteEEPROM, byte(len(data)), a[0], a[1], a[2], a[3])
	return append(out, data...), nil
}

// StripReportID removes the leading report ID that macOS's GetReport puts
// before the data of a numbered report, when it is there.
//
// Parameters: buf the bytes GetReport returned; id the report's ID.
// Returns: the report's data without the ID.
func StripReportID(buf []byte, id byte) []byte {
	// IOKit returns the ID first for numbered reports, and the ACK byte can
	// never be 8, so a leading 8 is always the ID.
	if len(buf) == ReportSize+1 && buf[0] == id {
		return buf[1:]
	}
	return buf
}

// CheckAck checks the ACK byte of an answer.
//
// Parameters: resp the answer (without the report ID).
// Returns: nil when done, ErrBusy when the device is still working, or
// ErrBadAck wrapped with the value otherwise.
func CheckAck(resp []byte) error {
	if len(resp) == 0 {
		return fmt.Errorf("%w: empty answer", ErrBadAck)
	}
	switch resp[0] {
	case AckOK:
		return nil
	case AckBusy:
		return ErrBusy
	default:
		return fmt.Errorf("%w: got 0x%02X, want 0x%02X", ErrBadAck, resp[0], AckOK)
	}
}

// ReadData returns the n data bytes of a read's answer.
//
// Parameters: resp the answer (without the report ID); n the bytes asked.
// Returns: the data, or an error when the answer is too short.
func ReadData(resp []byte, n int) ([]byte, error) {
	if len(resp) < ResponseDataOffset+n {
		return nil, fmt.Errorf("%w: answer of %d bytes holds no %d data bytes", ErrBadLength, len(resp), n)
	}
	return resp[ResponseDataOffset : ResponseDataOffset+n], nil
}

// FirmwareVersion is one firmware version the mouse or receiver reports.
type FirmwareVersion struct {
	Raw    uint32 // the number the device sends
	ChipID byte
	// MajorOffset corrects the major number of some receivers, as the
	// web driver's getVersion does (see ParseReceiverFirmware).
	MajorOffset int
}

// Major returns the version's major number: Raw/100, corrected.
//
// Returns: the major number.
func (v FirmwareVersion) Major() int { return int(v.Raw/100) + v.MajorOffset }

// Minor returns the version's minor number: Raw%100.
//
// Returns: the minor number.
func (v FirmwareVersion) Minor() int { return int(v.Raw % 100) }

// String formats the version as the vendor does (its Uo): major "." minor,
// the minor unpadded, so 206 is "2.6" and 41 is "0.41".
//
// Returns: the version, as "1.23".
func (v FirmwareVersion) String() string {
	return fmt.Sprintf("%d.%d", v.Major(), v.Minor())
}

// After tells whether v is newer than major.minor, comparing the numbers
// one by one as the web driver's Xv does with the version strings.
//
// Parameters: major, minor the version to compare with.
// Returns: true when v is strictly newer.
func (v FirmwareVersion) After(major, minor int) bool {
	if v.Major() != major {
		return v.Major() > major
	}
	return v.Minor() > minor
}

// BuildFirmwareQuery builds the request for a firmware version.
//
// Parameters: conn the connection byte (ignored for the receiver);
// receiver whether to ask the receiver; idx 0 for the USB chip, 1 for the
// main controller.
// Returns: the request payload.
func BuildFirmwareQuery(conn byte, receiver bool, idx byte) []byte {
	if receiver {
		return []byte{CmdReceiverFirmware, idx}
	}
	return []byte{conn, CmdFirmwareVersion, idx}
}

// ParseFirmware parses the answer to a firmware query.
//
// Parameters: resp the answer (without the report ID).
// Returns: the version, or an error when the answer is too short.
func ParseFirmware(resp []byte) (FirmwareVersion, error) {
	if len(resp) < 8 {
		return FirmwareVersion{}, fmt.Errorf("%w: firmware answer of %d bytes", ErrBadLength, len(resp))
	}
	raw := uint32(resp[1]) | uint32(resp[2])<<8 | uint32(resp[3])<<16 | uint32(resp[4])<<24
	return FirmwareVersion{Raw: raw, ChipID: resp[7]}, nil
}

// ParseReceiverFirmware parses the receiver's answer to a firmware query.
// A receiver that answers with chip ID 5 and a zero byte after it counts
// its major number one too high: the web driver's getVersion takes one off
// for every device whose driver is neither Telink_Base nor VT_nrf54L_Base,
// which includes the VT2 MAX (driver "VT_nrf54L").
//
// Parameters: resp the answer (without the report ID).
// Returns: the version, or an error when the answer is too short.
func ParseReceiverFirmware(resp []byte) (FirmwareVersion, error) {
	v, err := ParseFirmware(resp)
	if err != nil {
		return v, err
	}
	if len(resp) < 9 {
		return v, fmt.Errorf("%w: receiver firmware answer of %d bytes", ErrBadLength, len(resp))
	}
	if v.ChipID == 5 && resp[8] == 0 {
		v.MajorOffset = -1
	}
	return v, nil
}

// DecodeName decodes a 16-byte UTF-8 name as the firmware stores it.
//
// Parameters: b the stored bytes.
// Returns: the name, "" when the slot is empty (first byte 0x00 or 0xFF).
func DecodeName(b []byte) string {
	if len(b) == 0 || b[0] == 0x00 || b[0] == 0xFF {
		return ""
	}
	out := make([]byte, 0, len(b))
	for _, c := range b {
		if c == 0 {
			break
		}
		out = append(out, c)
	}
	return string(out)
}

// EncodeName encodes a name into the 16 bytes the firmware stores.
//
// Parameters: name the name; it must be 1..16 bytes of UTF-8 once trimmed.
// Returns: the 16 bytes, zero-padded, or an error when the name is empty or
// too long.
func EncodeName(name string) ([]byte, error) {
	b := []byte(name)
	if len(b) == 0 {
		return nil, fmt.Errorf("%w: name is empty", ErrBadLength)
	}
	if len(b) > ConfigNameLen {
		return nil, fmt.Errorf("%w: name %q is %d bytes, max %d", ErrTooLong, name, len(b), ConfigNameLen)
	}
	out := make([]byte, ConfigNameLen)
	copy(out, b)
	return out, nil
}

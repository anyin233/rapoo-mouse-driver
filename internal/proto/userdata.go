package proto

// UserData is the live status the mouse sends unasked as input report 7
// (the web driver's mm): it changes when the user presses DPI or DIY keys,
// switches configuration, and as the battery drains.
type UserData struct {
	ConnProtocol byte   // low nibble of byte 0: 0 wired, 2 wireless
	Sensor       byte   // high nibble of byte 0
	DPIGear      byte   // current DPI gear index
	DPIX, DPIY   uint16 // current DPI
	BatteryState byte   // charging state as the firmware reports it
	BatteryPct   byte   // 0..100
	LightMode    byte
	KeyScanRate  byte
	ReportRate   ReportRate
	Config       byte // current configuration index
	USBPID       uint16
	KeyType      byte
	WheelType    byte
	RFType       byte
	SensorMode   SensorMode
	RFConnected  bool
	RFRSSI       byte
	Fields       int // how many bytes the report carried
}

// ParseUserData parses input report 7 (without its report ID).
//
// Parameters: b the report's bytes.
// Returns: the status, and false when b is too short to hold any.
func ParseUserData(b []byte) (UserData, bool) {
	// IOKit hands input reports over with their ID first; drop it.
	if len(b) > 0 && b[0] == UserDataReport && len(b) == 19 {
		b = b[1:]
	}
	if len(b) < 8 {
		return UserData{}, false
	}
	u := UserData{
		ConnProtocol: b[0] & 0x0F,
		Sensor:       b[0] >> 4,
		DPIGear:      b[1],
		DPIX:         uint16(b[2]) | uint16(b[3])<<8,
		DPIY:         uint16(b[4]) | uint16(b[5])<<8,
		BatteryState: b[6],
		BatteryPct:   b[7],
		Fields:       len(b),
	}
	at := func(i int) (byte, bool) {
		if len(b) > i {
			return b[i], true
		}
		return 0, false
	}
	if v, ok := at(8); ok {
		u.LightMode = v
	}
	if v, ok := at(9); ok {
		u.KeyScanRate = v
	}
	if v, ok := at(10); ok {
		u.ReportRate = ReportRate(v)
	}
	if v, ok := at(11); ok {
		u.Config = v
	}
	if len(b) > 13 {
		u.USBPID = uint16(b[12]) | uint16(b[13])<<8
	}
	if v, ok := at(14); ok {
		u.KeyType, u.WheelType = v&0x0F, v>>4
	}
	if v, ok := at(15); ok {
		u.RFType = v
	}
	if v, ok := at(16); ok {
		u.SensorMode = SensorMode(v)
	}
	if v, ok := at(17); ok {
		u.RFConnected, u.RFRSSI = v>>7 == 1, v&0x7F
	}
	return u, true
}

// Wireless reports whether the status came over the receiver.
//
// Returns: true when the connection protocol isn't wired (0).
func (u UserData) Wireless() bool { return u.ConnProtocol != 0 }

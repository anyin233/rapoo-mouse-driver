package proto

import "fmt"

// KeyType is the first byte of a key slot: what the button does.
type KeyType byte

// Key types (the web driver's E1 enum).
const (
	KeyKeyboard     KeyType = 0  // a keyboard key: Code
	KeyCombined     KeyType = 2  // modifiers + up to two keys
	KeyMouseButton  KeyType = 3  // mouse buttons: Buttons bitmask
	KeyMedia        KeyType = 4  // consumer or system control: Code (u16)
	KeyMacro        KeyType = 5  // play macro Code
	KeyDisable      KeyType = 7  // the button does nothing
	KeyDPI          KeyType = 8  // DPI function Code (DPIFn*)
	KeyFunction     KeyType = 9  // sniper / fire / macro switch: Code (Fn*)
	KeyDIY          KeyType = 10 // DIY function Code (DIY*)
	KeyVWheel       KeyType = 11 // vertical wheel step: Direction
	KeyHWheel       KeyType = 12 // horizontal wheel step: Direction
	KeyArbitrary    KeyType = 13 // three raw key codes
	KeyFactoryValue KeyType = 255
)

// Mouse button bits of KeyMouseButton (codes 240..244 in the key tables).
const (
	ButtonLeft    byte = 1 << 0
	ButtonRight   byte = 1 << 1
	ButtonMiddle  byte = 1 << 2
	ButtonBack    byte = 1 << 3
	ButtonForward byte = 1 << 4
)

// DPI functions of KeyDPI.
const (
	DPICyclePlus  uint16 = 3
	DPICycleMinus uint16 = 4
	DPIPlus       uint16 = 5
	DPIMinus      uint16 = 6
)

// Functions of KeyFunction.
const (
	FnSniper      uint16 = 1
	FnFire        uint16 = 2
	FnMacroSwitch uint16 = 3
)

// DIY functions of KeyDIY.
const (
	DIYReportRateCycle uint16 = 0
	DIYLightMode       uint16 = 1
	DIYConfigCycle     uint16 = 2
	DIYDongleCycle     uint16 = 3
)

// Modifier bits of KeyCombined: bit n is HID usage 0xE0+n.
const (
	ModLCtrl  byte = 1 << 0
	ModLShift byte = 1 << 1
	ModLAlt   byte = 1 << 2
	ModLGUI   byte = 1 << 3 // ⌘ on a Mac
	ModRCtrl  byte = 1 << 4
	ModRShift byte = 1 << 5
	ModRAlt   byte = 1 << 6
	ModRGUI   byte = 1 << 7
)

// Key slot indexes of the VT2 MAX that its buttons use (its layout).
const (
	SlotLeft      = 0
	SlotMiddle    = 1
	SlotRight     = 2
	SlotDPIPlus   = 3
	SlotDPIMinus  = 4
	SlotForward   = 5 // the front side button (右侧 in the vendor's layout)
	SlotBack      = 6 // the rear side button (左侧)
	SlotWheelUp   = 9
	SlotWheelDown = 10
	SlotDIY       = 13 // the button under the mouse
)

// LayoutSlots are the slots the VT2 MAX's buttons use, in the vendor's order.
var LayoutSlots = []int{SlotLeft, SlotMiddle, SlotRight, SlotDPIPlus, SlotDPIMinus, SlotForward, SlotBack, SlotWheelUp, SlotWheelDown, SlotDIY}

// SlotName returns the vendor's name of a key slot, as the original
// app's VT2 MAX profile labels its picture.
//
// Returns: the name, or "按键 n" for a slot the layout doesn't use.
func SlotName(slot int) string {
	switch slot {
	case SlotLeft:
		return "左击"
	case SlotMiddle:
		return "中键"
	case SlotRight:
		return "右击"
	case SlotDPIPlus:
		return "DPI+"
	case SlotDPIMinus:
		return "DPI-"
	case SlotForward:
		return "右侧"
	case SlotBack:
		return "左侧"
	case SlotWheelUp:
		return "上滚"
	case SlotWheelDown:
		return "下滚"
	case 11:
		return "滚轮右滚"
	case 12:
		return "滚轮左滚"
	case SlotDIY:
		return "DIY"
	}
	return fmt.Sprintf("按键 %d", slot)
}

// wheelNatural is the direction each wheel slot has by itself (the web
// driver's su): a wheel action on its own slot stores 0, the opposite 1.
var wheelNatural = map[int]byte{9: 0, 10: 1, 11: 0, 12: 1}

// KeyAction is the decoded content of a key slot.
type KeyAction struct {
	Type      KeyType `json:"type"`
	Code      uint16  `json:"code,omitempty"`      // see Type
	Code2     byte    `json:"code2,omitempty"`     // second key of KeyCombined
	Modifiers byte    `json:"modifiers,omitempty"` // Mod* bits of KeyCombined
	Buttons   byte    `json:"buttons,omitempty"`   // Button* bits of KeyMouseButton
	Double    bool    `json:"double,omitempty"`    // double click, KeyMouseButton
	FireType  byte    `json:"fireType,omitempty"`  // KeyFunction
	Direction byte    `json:"direction,omitempty"` // wheel: 0 up/right, 1 down/left
	WheelType byte    `json:"wheelType,omitempty"` // wheel: 4th byte, 255 by default
	Raw       [3]byte `json:"raw,omitempty"`       // KeyArbitrary
}

// FactoryDefault is the action of a slot left to the firmware's default.
var FactoryDefault = KeyAction{Type: KeyFactoryValue}

// DecodeKey decodes the 4 bytes of key slot slot.
//
// Parameters: b the slot's 4 bytes; slot its index, which wheel actions
// need to tell their direction.
// Returns: the action, or an error when b isn't 4 bytes.
func DecodeKey(b []byte, slot int) (KeyAction, error) {
	if len(b) < 4 {
		return KeyAction{}, fmt.Errorf("%w: key slot of %d bytes", ErrBadLength, len(b))
	}
	a := KeyAction{Type: KeyType(b[0])}
	switch a.Type {
	case KeyKeyboard:
		a.Code = uint16(b[2])
	case KeyCombined:
		a.Code, a.Modifiers, a.Code2 = uint16(b[1]), b[2], b[3]
	case KeyMouseButton:
		a.Buttons = b[2]
		// The web driver writes the double-click flag to byte 1 but reads
		// it from byte 3; accept either so neither copy loses it.
		a.Double = b[1]&1 == 1 || b[3]&1 == 1
	case KeyMedia:
		a.Code = uint16(b[2])<<8 | uint16(b[3])
	case KeyMacro, KeyDPI, KeyDIY:
		a.Code = uint16(b[2])
	case KeyFunction:
		a.Code, a.FireType = uint16(b[2]), b[3]
	case KeyVWheel, KeyHWheel, KeyFactoryValue:
		nat := wheelNatural[slot]
		a.Direction = nat
		if b[2] == 1 {
			a.Direction = nat ^ 1
		}
		a.WheelType = b[3]
		if a.Type == KeyFactoryValue {
			// An all-0xFF slot is the factory default; keep no wheel data.
			a.Direction, a.WheelType = 0, 0
		}
	case KeyArbitrary:
		a.Raw = [3]byte{b[1], b[2], b[3]}
	}
	return a, nil
}

// EncodeKey encodes an action for key slot slot.
//
// Parameters: a the action; slot the slot's index (wheel actions store
// their direction relative to the slot's own).
// Returns: the slot's 4 bytes.
func EncodeKey(a KeyAction, slot int) [4]byte {
	var b [4]byte
	b[0] = byte(a.Type)
	switch a.Type {
	case KeyKeyboard:
		b[2] = byte(a.Code)
	case KeyCombined:
		b[1], b[2], b[3] = byte(a.Code), a.Modifiers, a.Code2
	case KeyMouseButton:
		b[2] = a.Buttons
		if a.Double {
			b[1] = 1
		}
	case KeyMedia:
		b[2], b[3] = byte(a.Code>>8), byte(a.Code)
	case KeyMacro, KeyDPI, KeyDIY:
		b[2] = byte(a.Code)
	case KeyFunction:
		b[2], b[1] = byte(a.Code), a.FireType
	case KeyVWheel, KeyHWheel:
		var v byte
		if a.Direction != wheelNatural[slot] {
			v = 1
		}
		wt := a.WheelType
		if wt == 0 {
			wt = 0xFF
		}
		b[2], b[3] = v, wt
	case KeyArbitrary:
		b[1], b[2], b[3] = a.Raw[0], a.Raw[1], a.Raw[2]
	case KeyFactoryValue:
		b = [4]byte{0xFF, 0xFF, 0xFF, 0xFF}
	}
	return b
}

// DefaultKeys is the factory key table of a configuration (the web
// driver's om), which deleting a configuration writes back.
var DefaultKeys = [NumKeySlots][4]byte{
	{3, 0, 1, 0}, {3, 0, 4, 0}, {3, 0, 2, 0}, {8, 0, 5, 0}, {8, 0, 6, 0},
	{3, 0, 16, 0}, {3, 0, 8, 0}, {3, 0, 16, 0}, {3, 0, 8, 0},
	{0xFF, 0xFF, 0xFF, 0xFF}, {0xFF, 0xFF, 0xFF, 0xFF}, {0xFF, 0xFF, 0xFF, 0xFF}, {0xFF, 0xFF, 0xFF, 0xFF},
	{10, 0, 0, 0}, // the web driver's Yx: the DIY key switches the report rate
	{3, 0, 32, 0},
}

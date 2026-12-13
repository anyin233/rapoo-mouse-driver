package proto

import "fmt"

// Macro play modes, stored in the loop field: a count of 1..65533 plays the
// macro that many times.
const (
	LoopWhileHeld uint16 = 65534 // play while the button is held (按下时播放)
	LoopToggle    uint16 = 65535 // a press starts, the next stops (切换开/关播放)
	LoopMaxCount  uint16 = 65533
)

// Special key bytes of macro events; other values are HID keyboard usages.
const (
	MacroKeyMouseLeft    byte = 240
	MacroKeyMouseRight   byte = 241
	MacroKeyMouseMiddle  byte = 242
	MacroKeyMouseBack    byte = 243
	MacroKeyMouseForward byte = 244
	MacroKeyMove         byte = 247 // relative move, 12-bit X and Y
	MacroKeyMouse        byte = 248 // buttons, 16-bit X/Y and both wheels
)

// MacroEvent is one step of a macro: a key goes down or up, then the macro
// waits TimeMs before the next step.
type MacroEvent struct {
	TimeMs  uint16 `json:"time"`              // delay after the event, 0..32767
	Down    bool   `json:"down"`              // key down (true) or up
	Key     byte   `json:"key"`               // HID usage, or a MacroKey*
	X       int16  `json:"x,omitempty"`       // MacroKeyMove / MacroKeyMouse
	Y       int16  `json:"y,omitempty"`       // MacroKeyMove / MacroKeyMouse
	Buttons byte   `json:"buttons,omitempty"` // MacroKeyMouse: Button* bits
	VWheel  int8   `json:"vWheel,omitempty"`  // MacroKeyMouse
	HWheel  int8   `json:"hWheel,omitempty"`  // MacroKeyMouse
}

// Macro is a macro as the mouse stores it.
type Macro struct {
	Name        string       `json:"name,omitempty"`
	Loop        uint16       `json:"loop"`
	IgnoreDelay bool         `json:"ignoreDelay"` // every delay is 2 ms
	Events      []MacroEvent `json:"events"`
}

// eventSize returns the bytes an event with key k takes.
//
// Returns: 3, 6 for a move, or 10 for a mouse event.
func eventSize(k byte) int {
	switch k {
	case MacroKeyMove:
		return 6
	case MacroKeyMouse:
		return 10
	}
	return 3
}

// EncodeMacro encodes a macro's payload as the web driver's im does:
// [total length LE16][loop LE16] then the events, cut at maxLen bytes.
//
// Parameters: m the macro; maxLen the most bytes the payload may take.
// Returns: the payload bytes and the length its header holds.
func EncodeMacro(m Macro, maxLen int) ([]byte, int) {
	body := []byte{byte(m.Loop), byte(m.Loop >> 8)}
	for _, ev := range m.Events {
		t := int(ev.TimeMs)
		// While-held macros must not spin without a pause between rounds.
		if m.Loop == LoopWhileHeld && t == 0 {
			t = 20
		}
		if m.IgnoreDelay {
			t = 2
		}
		if t > 32767 {
			t = 32767
		}
		if 2+len(body)+eventSize(ev.Key) > maxLen {
			break
		}
		h := t << 1
		if ev.Down {
			h |= 1
		}
		body = append(body, byte(h), byte(h>>8), ev.Key)
		switch ev.Key {
		case MacroKeyMove:
			x := uint16(clamp(int(ev.X), -2048, 2047)) & 0xFFF
			y := uint16(clamp(int(ev.Y), -2048, 2047)) & 0xFFF
			body = append(body, byte(x>>8)<<4|byte(y>>8), byte(x), byte(y))
		case MacroKeyMouse:
			x, y := uint16(ev.X), uint16(ev.Y)
			body = append(body, ev.Buttons&0x1F, byte(x), byte(x>>8), byte(y), byte(y>>8), byte(ev.VWheel), byte(ev.HWheel))
		}
	}
	total := len(body) + 2
	out := append([]byte{byte(total), byte(total >> 8)}, body...)
	if len(out) > maxLen {
		out = out[:maxLen]
	}
	return out, total
}

// clamp limits v to lo..hi.
//
// Returns: v, lo or hi.
func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// DecodeMacro decodes a payload EncodeMacro made, header included.
//
// Parameters: b the payload; its first 4 bytes are length and loop.
// Returns: the macro (without its name), or an error when b has no header.
func DecodeMacro(b []byte) (Macro, error) {
	if len(b) < 4 {
		return Macro{}, fmt.Errorf("%w: macro payload of %d bytes", ErrBadLength, len(b))
	}
	m := Macro{Loop: uint16(b[2]) | uint16(b[3])<<8}
	for s := 4; s+2 < len(b); {
		h := uint16(b[s]) | uint16(b[s+1])<<8
		ev := MacroEvent{TimeMs: h >> 1 & 0x7FFF, Down: h&1 == 1, Key: b[s+2]}
		size := 3
		switch {
		case ev.Key == MacroKeyMove && s+5 < len(b):
			hi := b[s+3]
			x := int(hi>>4)<<8 | int(b[s+4])
			y := int(hi&0x0F)<<8 | int(b[s+5])
			if x > 2047 {
				x -= 4096
			}
			if y > 2047 {
				y -= 4096
			}
			ev.X, ev.Y = int16(x), int16(y)
			size = 6
		case ev.Key == MacroKeyMouse && s+9 < len(b):
			ev.Buttons = b[s+3] & 0x1F
			ev.X = int16(uint16(b[s+4]) | uint16(b[s+5])<<8)
			ev.Y = int16(uint16(b[s+6]) | uint16(b[s+7])<<8)
			ev.VWheel, ev.HWheel = int8(b[s+8]), int8(b[s+9])
			size = 10
		}
		m.Events = append(m.Events, ev)
		s += size
	}
	m.IgnoreDelay = len(m.Events) > 0
	for _, ev := range m.Events {
		if ev.TimeMs != 2 {
			m.IgnoreDelay = false
			break
		}
	}
	return m, nil
}

// MacroPlayMode names a macro's loop field for display.
//
// Returns: "按住播放", "切换播放" or "播放 n 次".
func MacroPlayMode(loop uint16) string {
	switch loop {
	case LoopWhileHeld:
		return "按住时循环播放"
	case LoopToggle:
		return "按键切换开/关播放"
	}
	return fmt.Sprintf("播放 %d 次", loop)
}

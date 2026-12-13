package device

import (
	"fmt"

	"github.com/anyin233/rapoo-mouse-driver/internal/proto"
)

// MacroNames reads the names of the 12 macros; an unused slot reads "".
//
// Returns: the names, or an error.
func (m *Mouse) MacroNames() ([proto.NumMacros]string, error) {
	var out [proto.NumMacros]string
	for i := range out {
		a, err := proto.MacroNameAddr(i)
		if err != nil {
			return out, err
		}
		b, err := m.Read(a, proto.MacroNameLen)
		if err != nil {
			return out, err
		}
		// The list treats a name starting with 0x00 or 0x0A as no macro,
		// as the web driver's isEmptyListName does.
		if b[0] == 0x00 || b[0] == 0x0A || b[0] == 0xFF {
			continue
		}
		out[i] = proto.DecodeName(b)
	}
	return out, nil
}

// readPayload reads a macro payload stored at base.
//
// Parameters: base the payload's address.
// Returns: the macro, empty when the stored length is out of range.
func (m *Mouse) readPayload(base proto.Addr) (proto.Macro, error) {
	head, err := m.Read(base, 4)
	if err != nil {
		return proto.Macro{}, err
	}
	n := int(head[0]) | int(head[1])<<8
	loop := uint16(head[2]) | uint16(head[3])<<8
	// An erased or never-written slot reads 0 or 0xFFFF: no macro.
	if n <= 4 || n > proto.MacroMaxLen {
		return proto.Macro{Loop: loop}, nil
	}
	addrs, err := proto.ChunkAddrs(base, n, proto.MacroChunk, proto.MacroMaxLen)
	if err != nil {
		return proto.Macro{}, err
	}
	buf := make([]byte, 0, n)
	for _, a := range addrs {
		k := min(proto.MacroChunk, n-len(buf))
		b, err := m.Read(a, k)
		if err != nil {
			return proto.Macro{}, fmt.Errorf("read macro at %s: %w", base, err)
		}
		buf = append(buf, b...)
	}
	return proto.DecodeMacro(buf)
}

// writePayload writes a macro payload at base and commits it.
//
// Parameters: base the payload's address; mac the macro.
// Returns: an error, or nil.
func (m *Mouse) writePayload(base proto.Addr, mac proto.Macro) error {
	full, total := proto.EncodeMacro(mac, proto.MacroMaxLen)
	addrs, err := proto.ChunkAddrs(base, total, proto.MacroChunk, proto.MacroMaxLen)
	if err != nil {
		return err
	}
	off := 0
	for _, a := range addrs {
		end := min(off+proto.MacroChunk, len(full))
		if err := m.Write(a, full[off:end]); err != nil {
			return fmt.Errorf("write macro at %s: %w", base, err)
		}
		off = end
	}
	return m.activate(base)
}

// activate commits a block written at a, as the web driver does: an empty
// write at the address with its low byte incremented, then 200 ms.
//
// Returns: an error, or nil.
func (m *Mouse) activate(a proto.Addr) error {
	if err := m.Write(a.Activation(), nil); err != nil {
		return fmt.Errorf("commit block at %s: %w", a, err)
	}
	m.sleep(activationDelay)
	return nil
}

// Macro reads macro i with its name.
//
// Parameters: i 0..11.
// Returns: the macro, or an error.
func (m *Mouse) Macro(i int) (proto.Macro, error) {
	base, err := proto.MacroPackageAddr(i)
	if err != nil {
		return proto.Macro{}, err
	}
	mac, err := m.readPayload(base)
	if err != nil {
		return mac, err
	}
	na, _ := proto.MacroNameAddr(i)
	b, err := m.Read(na, proto.MacroNameLen)
	if err != nil {
		return mac, err
	}
	allFF := true
	for _, c := range b {
		if c != 0xFF {
			allFF = false
			break
		}
	}
	if !allFF {
		mac.Name = proto.DecodeName(b)
	}
	return mac, nil
}

// SetMacro writes macro i and its name ("MacroN" when empty).
//
// Parameters: i 0..11; mac the macro.
// Returns: an error, or nil.
func (m *Mouse) SetMacro(i int, mac proto.Macro) error {
	base, err := proto.MacroPackageAddr(i)
	if err != nil {
		return err
	}
	if err := m.writePayload(base, mac); err != nil {
		return err
	}
	name := mac.Name
	if name == "" {
		name = fmt.Sprintf("Macro%d", i+1)
	}
	b := []byte(name)
	if len(b) > proto.MacroNameLen {
		b = b[:proto.MacroNameLen]
	}
	nb := make([]byte, proto.MacroNameLen)
	copy(nb, b)
	na, _ := proto.MacroNameAddr(i)
	if err := m.Write(na, nb); err != nil {
		return err
	}
	return m.activate(na)
}

// DeleteMacro clears macro i: an empty payload and an empty name.
//
// Parameters: i 0..11.
// Returns: an error, or nil.
func (m *Mouse) DeleteMacro(i int) error {
	base, err := proto.MacroPackageAddr(i)
	if err != nil {
		return err
	}
	if err := m.writePayload(base, proto.Macro{Loop: 1}); err != nil {
		return err
	}
	na, _ := proto.MacroNameAddr(i)
	if err := m.Write(na, make([]byte, proto.MacroNameLen)); err != nil {
		return err
	}
	return m.activate(na)
}

// PressureMacro reads recoil macro i, which has no name.
//
// Parameters: i 0..3.
// Returns: the macro, or an error.
func (m *Mouse) PressureMacro(i int) (proto.Macro, error) {
	base, err := proto.PressureMacroAddr(i)
	if err != nil {
		return proto.Macro{}, err
	}
	return m.readPayload(base)
}

// SetPressureMacro writes recoil macro i.
//
// Parameters: i 0..3; mac the macro.
// Returns: an error, or nil.
func (m *Mouse) SetPressureMacro(i int, mac proto.Macro) error {
	base, err := proto.PressureMacroAddr(i)
	if err != nil {
		return err
	}
	return m.writePayload(base, mac)
}

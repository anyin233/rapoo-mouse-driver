// Package keymap lists the functions a VT2 MAX button can take, grouped as
// the vendor's drivers group them, and names any key action for display.
package keymap

// keys_gen.go is made by tools/gen_keymap.py from the keycode table of
// hub.rapoo.com's bundle; see that script for how to run it.

import (
	"fmt"
	"strings"

	"github.com/anyin233/rapoo-mouse-driver/internal/proto"
)

// named is a code with its label.
type named struct {
	Code  uint16
	Label string
}

// Entry is one function a button can take.
type Entry struct {
	ID     string // stable identifier, for selects
	Label  string
	Action proto.KeyAction
}

// Category is a group of entries.
type Category struct {
	ID      string
	Label   string
	Entries []Entry
}

// mouseEntries are the mouse functions (the vendor's "basic keys").
var mouseEntries = []Entry{
	{"btn-left", "左键", proto.KeyAction{Type: proto.KeyMouseButton, Buttons: proto.ButtonLeft}},
	{"btn-right", "右键", proto.KeyAction{Type: proto.KeyMouseButton, Buttons: proto.ButtonRight}},
	{"btn-middle", "中键", proto.KeyAction{Type: proto.KeyMouseButton, Buttons: proto.ButtonMiddle}},
	{"btn-back", "后退（侧键）", proto.KeyAction{Type: proto.KeyMouseButton, Buttons: proto.ButtonBack}},
	{"btn-forward", "前进（侧键）", proto.KeyAction{Type: proto.KeyMouseButton, Buttons: proto.ButtonForward}},
	{"wheel-up", "滚轮上滚", proto.KeyAction{Type: proto.KeyVWheel, Direction: 0}},
	{"wheel-down", "滚轮下滚", proto.KeyAction{Type: proto.KeyVWheel, Direction: 1}},
	{"wheel-right", "滚轮右滚", proto.KeyAction{Type: proto.KeyHWheel, Direction: 0}},
	{"wheel-left", "滚轮左滚", proto.KeyAction{Type: proto.KeyHWheel, Direction: 1}},
	{"disable", "禁用按键", proto.KeyAction{Type: proto.KeyDisable}},
}

// dpiEntries are the DPI functions.
var dpiEntries = []Entry{
	{"dpi-plus", "DPI+", proto.KeyAction{Type: proto.KeyDPI, Code: proto.DPIPlus}},
	{"dpi-minus", "DPI-", proto.KeyAction{Type: proto.KeyDPI, Code: proto.DPIMinus}},
	{"dpi-cycle-plus", "DPI 循环+", proto.KeyAction{Type: proto.KeyDPI, Code: proto.DPICyclePlus}},
	{"dpi-cycle-minus", "DPI 循环-", proto.KeyAction{Type: proto.KeyDPI, Code: proto.DPICycleMinus}},
}

// functionEntries are the special functions of the firmware.
var functionEntries = []Entry{
	{"fire", "火力键（连发）", proto.KeyAction{Type: proto.KeyFunction, Code: proto.FnFire}},
	{"sniper", "狙击键", proto.KeyAction{Type: proto.KeyFunction, Code: proto.FnSniper}},
	{"macro-switch", "宏开关", proto.KeyAction{Type: proto.KeyFunction, Code: proto.FnMacroSwitch}},
	{"diy-rate", "回报率切换", proto.KeyAction{Type: proto.KeyDIY, Code: proto.DIYReportRateCycle}},
	{"diy-config", "配置切换", proto.KeyAction{Type: proto.KeyDIY, Code: proto.DIYConfigCycle}},
	{"diy-dongle", "接收器切换", proto.KeyAction{Type: proto.KeyDIY, Code: proto.DIYDongleCycle}},
}

// shortcutEntries are the vendor's ready-made shortcuts, in their macOS
// form (the web driver's Fv table).
var shortcutEntries = []Entry{
	{"sc-close", "关闭窗口 (⌘W)", combo(0x1A, proto.ModLGUI)},
	{"sc-lock", "锁定屏幕 (⌃⌘Q)", combo(0x14, proto.ModLCtrl|proto.ModLGUI)},
	{"sc-run", "聚焦搜索 (⌘Space)", combo(0x2C, proto.ModLGUI)},
	{"sc-desktop", "显示桌面 (F11)", proto.KeyAction{Type: proto.KeyKeyboard, Code: 0x44}},
	{"sc-zoom-in", "放大 (⌥⌘=)", combo(0x2E, proto.ModLAlt|proto.ModLGUI)},
	{"sc-zoom-out", "缩小 (⌥⌘-)", combo(0x2D, proto.ModLAlt|proto.ModLGUI)},
	{"sc-copy", "复制 (⌘C)", combo(0x06, proto.ModLGUI)},
	{"sc-paste", "粘贴 (⌘V)", combo(0x19, proto.ModLGUI)},
	{"sc-cut", "剪切 (⌘X)", combo(0x1B, proto.ModLGUI)},
	{"sc-select-all", "全选 (⌘A)", combo(0x04, proto.ModLGUI)},
}

// combo makes a modifier + key action.
//
// Parameters: code the HID usage; mods the Mod* bits.
// Returns: the action.
func combo(code uint16, mods byte) proto.KeyAction {
	return proto.KeyAction{Type: proto.KeyCombined, Code: code, Modifiers: mods}
}

// Categories returns the fixed categories of functions; macros are added
// by the caller from the mouse's macro list (see MacroEntry).
//
// Returns: the categories in the order the vendor shows them.
func Categories() []Category {
	kb := make([]Entry, 0, len(keyboardKeys))
	for _, k := range keyboardKeys {
		kb = append(kb, Entry{fmt.Sprintf("kb-%02x", k.Code), k.Label, proto.KeyAction{Type: proto.KeyKeyboard, Code: k.Code}})
	}
	media := make([]Entry, 0, len(mediaKeys))
	for _, k := range mediaKeys {
		media = append(media, Entry{fmt.Sprintf("media-%03x", k.Code), k.Label, proto.KeyAction{Type: proto.KeyMedia, Code: k.Code}})
	}
	return []Category{
		{"mouse", "鼠标功能", mouseEntries},
		{"dpi", "DPI", dpiEntries},
		{"function", "特殊功能", functionEntries},
		{"shortcut", "快捷功能", shortcutEntries},
		{"media", "多媒体", media},
		{"keyboard", "键盘按键", kb},
	}
}

// MacroEntry makes the entry that plays macro i.
//
// Parameters: i the macro index; name its name.
// Returns: the entry.
func MacroEntry(i int, name string) Entry {
	return Entry{fmt.Sprintf("macro-%d", i), fmt.Sprintf("宏 %d：%s", i+1, name), proto.KeyAction{Type: proto.KeyMacro, Code: uint16(i)}}
}

// same reports whether two actions do the same thing, ignoring the
// fields the firmware keeps but the user can't set.
//
// Returns: true when equal.
func same(a, b proto.KeyAction) bool {
	a.WheelType, b.WheelType = 0, 0
	a.Double, b.Double = false, false
	a.FireType, b.FireType = 0, 0
	return a == b
}

// Find returns the entry of an action among the categories.
//
// Parameters: a the action; extra more entries to search (macros).
// Returns: the entry, and false when no entry does exactly a.
func Find(a proto.KeyAction, extra ...Entry) (Entry, bool) {
	for _, c := range Categories() {
		for _, e := range c.Entries {
			if same(e.Action, a) {
				return e, true
			}
		}
	}
	for _, e := range extra {
		if same(e.Action, a) {
			return e, true
		}
	}
	return Entry{}, false
}

// KeyName returns the label of a HID keyboard usage.
//
// Returns: the label, or the usage in hex.
func KeyName(code uint16) string {
	for _, k := range keyboardKeys {
		if k.Code == code {
			return k.Label
		}
	}
	return fmt.Sprintf("键 0x%02X", code)
}

// ModifierNames lists the modifiers of a Mod* bit set, Mac style.
//
// Returns: the symbols, as "⌃⇧⌥⌘".
func ModifierNames(mods byte) string {
	var b strings.Builder
	for _, m := range []struct {
		bits byte
		s    string
	}{
		{proto.ModLCtrl | proto.ModRCtrl, "⌃"},
		{proto.ModLShift | proto.ModRShift, "⇧"},
		{proto.ModLAlt | proto.ModRAlt, "⌥"},
		{proto.ModLGUI | proto.ModRGUI, "⌘"},
	} {
		if mods&m.bits != 0 {
			b.WriteString(m.s)
		}
	}
	return b.String()
}

// Describe names any action for display.
//
// Parameters: a the action; macroNames the mouse's macro names (by index).
// Returns: a short label.
func Describe(a proto.KeyAction, macroNames []string) string {
	if a.Type == proto.KeyMacro {
		name := ""
		if int(a.Code) < len(macroNames) {
			name = macroNames[a.Code]
		}
		if name == "" {
			name = "(未命名)"
		}
		return MacroEntry(int(a.Code), name).Label
	}
	if e, ok := Find(a); ok {
		return e.Label
	}
	switch a.Type {
	case proto.KeyFactoryValue:
		return "出厂默认"
	case proto.KeyCombined:
		s := ModifierNames(a.Modifiers) + KeyName(a.Code)
		if a.Code2 != 0 {
			s += "+" + KeyName(uint16(a.Code2))
		}
		return "组合键 " + s
	case proto.KeyMouseButton:
		return fmt.Sprintf("鼠标按键组合 0x%02X", a.Buttons)
	case proto.KeyMedia:
		return fmt.Sprintf("多媒体 0x%03X", a.Code)
	case proto.KeyArbitrary:
		return fmt.Sprintf("组合 %02X %02X %02X", a.Raw[0], a.Raw[1], a.Raw[2])
	}
	return fmt.Sprintf("类型 %d 代码 %d", a.Type, a.Code)
}

// MacroKeyName names the key of a macro event.
//
// Parameters: k the event's key byte.
// Returns: the label.
func MacroKeyName(k byte) string {
	switch k {
	case proto.MacroKeyMouseLeft:
		return "鼠标左键"
	case proto.MacroKeyMouseRight:
		return "鼠标右键"
	case proto.MacroKeyMouseMiddle:
		return "鼠标中键"
	case proto.MacroKeyMouseBack:
		return "鼠标后退"
	case proto.MacroKeyMouseForward:
		return "鼠标前进"
	case proto.MacroKeyMove:
		return "鼠标移动"
	case proto.MacroKeyMouse:
		return "鼠标/滚轮"
	}
	return KeyName(uint16(k))
}

// MacroKeys lists the keys a macro event can press, for the editor.
//
// Returns: the key bytes with their labels.
func MacroKeys() []Entry {
	out := []Entry{}
	for _, k := range []byte{proto.MacroKeyMouseLeft, proto.MacroKeyMouseRight, proto.MacroKeyMouseMiddle, proto.MacroKeyMouseBack, proto.MacroKeyMouseForward} {
		out = append(out, Entry{fmt.Sprintf("mk-%d", k), MacroKeyName(k), proto.KeyAction{Code: uint16(k)}})
	}
	for _, k := range keyboardKeys {
		out = append(out, Entry{fmt.Sprintf("mk-%d", k.Code), k.Label, proto.KeyAction{Code: k.Code}})
	}
	return out
}

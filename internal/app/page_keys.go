package app

import (
	"fmt"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/anyin233/rapoo-mouse-driver/internal/device"
	"github.com/anyin233/rapoo-mouse-driver/internal/keymap"
	"github.com/anyin233/rapoo-mouse-driver/internal/proto"
)

// Categories of the key editor beyond keymap's: they need more than a pick.
const (
	catCombo   = "combo"
	catMacro   = "macro"
	catDefault = "default"
)

// defaultAction returns the factory function of a slot.
//
// Parameters: slot the key slot.
// Returns: the action the firmware gives the slot.
func defaultAction(slot int) proto.KeyAction {
	a, err := proto.DecodeKey(proto.DefaultKeys[slot][:], slot)
	if err != nil {
		return proto.FactoryDefault
	}
	return a
}

// clicksLeft reports whether an action is a left click, as the factory
// value of the left button is.
func clicksLeft(slot int, a proto.KeyAction) bool {
	if a.Type == proto.KeyFactoryValue {
		a = defaultAction(slot)
	}
	return a.Type == proto.KeyMouseButton && a.Buttons&proto.ButtonLeft != 0
}

// keepsLeftClick reports whether some button still clicks left once slot
// takes act: without one the mouse could no longer click.
//
// Parameters: keys the current actions; slot and act the change.
// Returns: true when a left click remains.
func keepsLeftClick(keys [proto.NumKeySlots]proto.KeyAction, slot int, act proto.KeyAction) bool {
	keys[slot] = act
	for _, sl := range proto.LayoutSlots {
		if clicksLeft(sl, keys[sl]) {
			return true
		}
	}
	return false
}

// macroEntries lists the macros a button can play.
//
// Parameters: names the mouse's macro names.
// Returns: an entry per macro that exists.
func macroEntries(names [proto.NumMacros]string) []keymap.Entry {
	var out []keymap.Entry
	for i, n := range names {
		if n != "" {
			out = append(out, keymap.MacroEntry(i, n))
		}
	}
	return out
}

// keysPage lists the buttons and what each does.
func (a *App) keysPage() {
	ed := a.newKeyEditor()
	ui.Column().Style(pageStyle).Children(func() {
		pageTitle("按键设置")
		section("按键", "", func() {
			for _, slot := range proto.LayoutSlots {
				ui.Row().Style(rowStyle).Children(func() {
					ui.Text(proto.SlotName(slot)).Style(s.Width(80), s.FontWeight(s.Bold))
					ui.Text(func() string {
						return keymap.Describe(a.keys.Get()[slot], macroList(a.macros.Get()))
					}).Style(grow)
					ui.Button("修改").Label("修改" + proto.SlotName(slot)).OnClick(func() { ed.open(slot) })
					ui.Button("恢复默认").Label("恢复默认" + proto.SlotName(slot)).OnClick(func() {
						a.setKey(slot, defaultAction(slot))
					})
				})
			}
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8)).Children(func() {
			ui.Button("全部恢复默认").OnClick(a.resetKeys)
		})
	})
	ed.dialog()
}

// setKey writes one button's function, refusing to lose the left click.
//
// Parameters: slot the button; act its new function.
func (a *App) setKey(slot int, act proto.KeyAction) {
	if !keepsLeftClick(a.keys.Peek(), slot, act) {
		a.say(Failure, "至少要保留一个按键为左键")
		return
	}
	cfg := a.cfg.Peek()
	a.do("写入按键", func(m *device.Mouse) error { return m.SetKey(cfg, slot, act) }, func() {
		a.keys.Update(func(k [proto.NumKeySlots]proto.KeyAction) [proto.NumKeySlots]proto.KeyAction {
			k[slot] = act
			return k
		})
		a.say(Success, "%s 已设为 %s", proto.SlotName(slot), keymap.Describe(act, macroList(a.macros.Peek())))
	})
}

// resetKeys gives every button its factory function.
func (a *App) resetKeys() {
	cfg := a.cfg.Peek()
	var acts [proto.NumKeySlots]proto.KeyAction
	for _, slot := range proto.LayoutSlots {
		acts[slot] = defaultAction(slot)
	}
	a.do("恢复默认按键", func(m *device.Mouse) error {
		for _, slot := range proto.LayoutSlots {
			if err := m.SetKey(cfg, slot, acts[slot]); err != nil {
				return err
			}
		}
		return nil
	}, func() {
		a.keys.Update(func(k [proto.NumKeySlots]proto.KeyAction) [proto.NumKeySlots]proto.KeyAction {
			for _, slot := range proto.LayoutSlots {
				k[slot] = acts[slot]
			}
			return k
		})
		a.say(Success, "按键已恢复默认")
	})
}

// keyEditor is the dialog choosing a button's function.
type keyEditor struct {
	a        *App
	shown    *ui.Signal[bool]
	slot     *ui.Signal[int]
	category *ui.Signal[string]
	entry    *ui.Signal[string]
	mods     [4]*ui.Signal[bool] // ⌃ ⇧ ⌥ ⌘
	comboKey *ui.Signal[string]
	macro    *ui.Signal[string]
	double   *ui.Signal[bool]
}

// modBits are the left modifiers the editor's check boxes set.
var modBits = [4]struct {
	Bit   byte
	Label string
}{
	{proto.ModLCtrl, "⌃ Control"}, {proto.ModLShift, "⇧ Shift"}, {proto.ModLAlt, "⌥ Option"}, {proto.ModLGUI, "⌘ Command"},
}

// newKeyEditor makes the editor's state.
//
// Returns: the editor, closed.
func (a *App) newKeyEditor() *keyEditor {
	e := &keyEditor{
		a: a, shown: ui.NewSignal(false), slot: ui.NewSignal(0), category: ui.NewSignal("mouse"),
		entry: ui.NewSignal(""), comboKey: ui.NewSignal("kb-04"), macro: ui.NewSignal("0"), double: ui.NewSignal(false),
	}
	for i := range e.mods {
		e.mods[i] = ui.NewSignal(false)
	}
	return e
}

// open shows the editor for a button, set to its current function.
//
// Parameters: slot the button.
func (e *keyEditor) open(slot int) {
	act := e.a.keys.Peek()[slot]
	if act.Type == proto.KeyFactoryValue {
		act = defaultAction(slot)
	}
	e.slot.Set(slot)
	e.double.Set(act.Type == proto.KeyMouseButton && act.Double)
	for i, m := range modBits {
		e.mods[i].Set(act.Modifiers&(m.Bit|m.Bit<<4) != 0)
	}
	switch act.Type {
	case proto.KeyCombined:
		e.category.Set(catCombo)
		e.comboKey.Set(fmt.Sprintf("kb-%02x", act.Code))
	case proto.KeyMacro:
		e.category.Set(catMacro)
		e.macro.Set(strconv.Itoa(int(act.Code)))
	default:
		e.category.Set("mouse")
		e.entry.Set("")
		if en, ok := keymap.Find(act); ok {
			for _, c := range keymap.Categories() {
				for _, x := range c.Entries {
					if x.ID == en.ID {
						e.category.Set(c.ID)
						e.entry.Set(en.ID)
					}
				}
			}
		}
	}
	e.shown.Set(true)
}

// categoryIDs lists the editor's categories.
func categoryIDs() []string {
	var ids []string
	for _, c := range keymap.Categories() {
		ids = append(ids, c.ID)
	}
	return append(ids, catCombo, catMacro, catDefault)
}

// categoryName names a category.
func categoryName(id string) string {
	switch id {
	case catCombo:
		return "组合键"
	case catMacro:
		return "宏"
	case catDefault:
		return "恢复默认"
	}
	for _, c := range keymap.Categories() {
		if c.ID == id {
			return c.Label
		}
	}
	return id
}

// entriesOf lists the entries of a category.
func entriesOf(cat string) []keymap.Entry {
	for _, c := range keymap.Categories() {
		if c.ID == cat {
			return c.Entries
		}
	}
	return nil
}

// entryByID finds an entry among the categories.
func entryByID(id string) (keymap.Entry, bool) {
	for _, c := range keymap.Categories() {
		for _, e := range c.Entries {
			if e.ID == id {
				return e, true
			}
		}
	}
	return keymap.Entry{}, false
}

// action builds the function the editor shows.
//
// Returns: the action, and false when nothing is chosen.
func (e *keyEditor) action() (proto.KeyAction, bool) {
	slot := e.slot.Peek()
	switch e.category.Peek() {
	case catDefault:
		return defaultAction(slot), true
	case catMacro:
		i, err := strconv.Atoi(e.macro.Peek())
		if err != nil {
			return proto.KeyAction{}, false
		}
		return keymap.MacroEntry(i, "").Action, true
	case catCombo:
		en, ok := entryByID(e.comboKey.Peek())
		if !ok {
			return proto.KeyAction{}, false
		}
		var mods byte
		for i, m := range modBits {
			if e.mods[i].Peek() {
				mods |= m.Bit
			}
		}
		return proto.KeyAction{Type: proto.KeyCombined, Code: en.Action.Code, Modifiers: mods}, true
	}
	en, ok := entryByID(e.entry.Peek())
	if !ok {
		return proto.KeyAction{}, false
	}
	act := en.Action
	if act.Type == proto.KeyMouseButton {
		act.Double = e.double.Peek()
	}
	return act, true
}

// keyboardIDs lists the keyboard entries' IDs.
func keyboardIDs() []string {
	var ids []string
	for _, en := range entriesOf("keyboard") {
		ids = append(ids, en.ID)
	}
	return ids
}

// entryName names an entry by its ID.
func entryName(id string) string {
	if en, ok := entryByID(id); ok {
		return en.Label
	}
	return id
}

// capture makes a box that takes the next key pressed, by its HID usage.
//
// Parameters: hint the box's text; got takes the key's entry ID and the
// modifiers held.
func capture(hint string, got func(id string, mods ui.Modifiers)) {
	focused := ui.NewSignal(false)
	ui.Box().Focusable().Label(hint).Style(s.Padding(10), s.Radius(6), s.BorderWidth(1),
		s.BorderColor(func() s.Color {
			if focused.Get() {
				return s.Palette.Focus
			}
			return s.Palette.Border
		}), s.Width(s.Fill)).
		OnFocus(focused.Set).
		OnKey(func(k ui.KeyEvent) bool {
			id := fmt.Sprintf("kb-%02x", uint16(k.Code))
			if _, ok := entryByID(id); !ok || isModifierCode(uint16(k.Code)) {
				return false
			}
			got(id, k.Mods)
			return true
		}).
		Children(func() {
			ui.Text(func() string {
				if focused.Get() {
					return "请按下按键…"
				}
				return hint
			}).Style(mutedStyle)
		})
}

// isModifierCode reports whether a HID usage is a modifier key.
func isModifierCode(c uint16) bool { return c >= 0xE0 && c <= 0xE7 }

// dialog makes the editor's dialog.
func (e *keyEditor) dialog() {
	ui.Dialog(e.shown, func(panel ui.Element) {
		panel.Style(s.Width(460), s.Padding(20), s.Gap(14))
		ui.Text(func() string { return "设置 " + proto.SlotName(e.slot.Get()) }).Style(headStyle)
		ui.Form(func() {
			ui.Field("类别", func() {
				ui.SelectNamed(e.category, categoryIDs(), categoryName).OnChange(func() {
					if es := entriesOf(e.category.Peek()); len(es) > 0 {
						e.entry.Set(es[0].ID)
					}
				})
			})
		})
		ui.DynamicOn(e.category.Get, func(cat string) {
			switch cat {
			case catDefault:
				ui.Text(func() string {
					return "恢复为出厂功能：" + keymap.Describe(defaultAction(e.slot.Get()), nil)
				}).Style(mutedStyle)
			case catMacro:
				names := e.a.macros.Peek()
				ents := macroEntries(names)
				if len(ents) == 0 {
					ui.Text("鼠标里还没有宏，请先在“宏管理”中创建。").Style(mutedStyle)
					return
				}
				ids := make([]string, len(ents))
				for i, en := range ents {
					ids[i] = strconv.Itoa(int(en.Action.Code))
				}
				if !containsString(ids, e.macro.Peek()) {
					e.macro.Set(ids[0])
				}
				ui.Form(func() {
					ui.Field("宏", func() {
						ui.SelectNamed(e.macro, ids, func(v string) string {
							i, _ := strconv.Atoi(v)
							return keymap.MacroEntry(i, names[i]).Label
						})
					})
				})
			case catCombo:
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(10), s.Wrap(true)).Children(func() {
					for i, m := range modBits {
						ui.Checkbox(e.mods[i], m.Label)
					}
				})
				ui.Form(func() {
					ui.Field("按键", func() { ui.Select(e.comboKey, keyboardIDs()) })
				})
				ui.Text(func() string { return "当前：" + entryName(e.comboKey.Get()) }).Style(mutedStyle)
				capture("点此后按下组合键录入", func(id string, mods ui.Modifiers) {
					e.comboKey.Set(id)
					e.mods[0].Set(mods&ui.Ctrl != 0)
					e.mods[1].Set(mods&ui.Shift != 0)
					e.mods[2].Set(mods&ui.Alt != 0)
					e.mods[3].Set(mods&ui.Super != 0)
				})
			default:
				ents := entriesOf(cat)
				ids := make([]string, len(ents))
				for i, en := range ents {
					ids[i] = en.ID
				}
				if !containsString(ids, e.entry.Peek()) && len(ids) > 0 {
					e.entry.Set(ids[0])
				}
				ui.Form(func() {
					ui.Field("功能", func() { ui.SelectNamed(e.entry, ids, entryName) })
				})
				if cat == "mouse" {
					ui.Checkbox(e.double, "双击（按一次发送两次点击）")
				}
				if cat == "keyboard" {
					capture("点此后按下键盘按键录入", func(id string, _ ui.Modifiers) { e.entry.Set(id) })
				}
			}
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Justify(s.End), s.Width(s.Fill)).Children(func() {
			ui.Button("取消").OnClick(func() { e.shown.Set(false) })
			ui.PrimaryButton("确定").OnClick(func() {
				act, ok := e.action()
				if !ok {
					e.a.say(Failure, "请先选择一个功能")
					return
				}
				e.shown.Set(false)
				e.a.setKey(e.slot.Peek(), act)
			})
		})
	})
}

// containsString reports whether xs holds x.
func containsString(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// macroList turns the macro names into a slice.
func macroList(n [proto.NumMacros]string) []string { return n[:] }

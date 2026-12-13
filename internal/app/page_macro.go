package app

import (
	"fmt"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/anyin233/rapoo-mouse-driver/internal/device"
	"github.com/anyin233/rapoo-mouse-driver/internal/keymap"
	"github.com/anyin233/rapoo-mouse-driver/internal/proto"
)

// Play modes of the editor, as the vendor names them.
const (
	playCount  = 0 // 循环指定次数
	playHeld   = 1 // 按住时循环
	playToggle = 2 // 按一次开始，再按一次停止
)

// evRow is one event of the macro being edited: its delay has a signal
// of its own, so typing a delay does not remake the list.
type evRow struct {
	ev    proto.MacroEvent
	delay *ui.Signal[float64]
}

// macroEditor holds the macro being edited.
type macroEditor struct {
	a         *App
	index     *ui.Signal[int] // which macro, -1 for none
	name      *ui.Signal[string]
	mode      *ui.Signal[int]
	count     *ui.Signal[float64]
	noDelay   *ui.Signal[bool]
	rows      *ui.Signal[[]*evRow]
	recording *ui.Signal[bool]
	lastAt    time.Time
	insertKey *ui.Signal[string]
}

// rowsEqual compares two lists of rows by identity.
func rowsEqual(x, y []*evRow) bool {
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

// macroPage lists the twelve macros and edits one.
func (a *App) macroPage() {
	e := &macroEditor{
		a: a, index: ui.NewSignal(-1), name: ui.NewSignal(""), mode: ui.NewSignal(playCount),
		count: ui.NewSignal(1.0), noDelay: ui.NewSignal(false), recording: ui.NewSignal(false),
		rows: ui.NewSignalFunc([]*evRow(nil), rowsEqual), insertKey: ui.NewSignal("mk-240"),
	}
	ui.Column().Style(pageStyle).Children(func() {
		pageTitle("宏管理")
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(16), s.Width(s.Fill), s.Align(s.Start)).Children(func() {
			panel(s.Of(s.Width(200), s.Gap(4)), func() {
				ui.Text("宏列表").Style(headStyle)
				for i := range proto.NumMacros {
					ui.Button(func() string {
						n := a.macros.Get()[i]
						if n == "" {
							n = "（空）"
						}
						mark := ""
						if e.index.Get() == i {
							mark = "▶ "
						}
						return fmt.Sprintf("%s%d. %s", mark, i+1, n)
					}).Label(fmt.Sprintf("宏 %d", i+1)).Style(s.Width(s.Fill)).OnClick(func() { e.load(i) })
				}
			})
			ui.Column().Style(grow, s.Gap(12)).Children(func() {
				ui.Show(func() bool { return e.index.Get() >= 0 }, e.view, func() {
					panel(s.Of(), func() {
						ui.Text("从左侧选择一个宏进行编辑。").Style(mutedStyle)
					})
				})
			})
		})
	})
}

// load reads macro i from the mouse into the editor.
//
// Parameters: i the macro.
func (e *macroEditor) load(i int) {
	var mac proto.Macro
	e.recording.Set(false)
	if e.a.macros.Peek()[i] == "" {
		e.set(i, proto.Macro{Name: fmt.Sprintf("Macro%d", i+1), Loop: 1})
		return
	}
	e.a.do("读取宏", func(m *device.Mouse) error {
		var err error
		mac, err = m.Macro(i)
		return err
	}, func() { e.set(i, mac) })
}

// set shows a macro in the editor.
//
// Parameters: i its index; mac the macro.
func (e *macroEditor) set(i int, mac proto.Macro) {
	e.index.Set(i)
	e.name.Set(mac.Name)
	e.noDelay.Set(mac.IgnoreDelay)
	switch {
	case mac.Loop == proto.LoopWhileHeld:
		e.mode.Set(playHeld)
	case mac.Loop == proto.LoopToggle:
		e.mode.Set(playToggle)
	default:
		e.mode.Set(playCount)
		e.count.Set(float64(max(mac.Loop, 1)))
	}
	rows := make([]*evRow, len(mac.Events))
	for j, ev := range mac.Events {
		rows[j] = &evRow{ev: ev, delay: ui.NewSignal(float64(ev.TimeMs))}
	}
	e.rows.Set(rows)
}

// macro builds the macro the editor shows.
//
// Returns: the macro.
func (e *macroEditor) macro() proto.Macro {
	mac := proto.Macro{Name: e.name.Peek(), IgnoreDelay: e.noDelay.Peek()}
	switch e.mode.Peek() {
	case playHeld:
		mac.Loop = proto.LoopWhileHeld
	case playToggle:
		mac.Loop = proto.LoopToggle
	default:
		mac.Loop = uint16(e.count.Peek())
	}
	for _, r := range e.rows.Peek() {
		ev := r.ev
		ev.TimeMs = uint16(r.delay.Peek())
		mac.Events = append(mac.Events, ev)
	}
	return mac
}

// add appends an event, ending the delay of the one before when recording.
//
// Parameters: ev the event.
func (e *macroEditor) add(ev proto.MacroEvent) {
	rows := e.rows.Peek()
	if e.recording.Peek() {
		now := time.Now()
		if len(rows) > 0 && !e.lastAt.IsZero() {
			ms := min(now.Sub(e.lastAt).Milliseconds(), 65535/2)
			rows[len(rows)-1].delay.Set(float64(max(ms, 1)))
		}
		e.lastAt = now
	}
	if ev.TimeMs == 0 {
		ev.TimeMs = 20
	}
	next := append(append([]*evRow(nil), rows...), &evRow{ev: ev, delay: ui.NewSignal(float64(ev.TimeMs))})
	e.rows.Set(next)
}

// remove drops event j.
func (e *macroEditor) remove(j int) {
	rows := e.rows.Peek()
	next := append(append([]*evRow(nil), rows[:j]...), rows[j+1:]...)
	e.rows.Set(next)
}

// move swaps event j with its neighbour by d (-1 up, +1 down).
func (e *macroEditor) move(j, d int) {
	rows := append([]*evRow(nil), e.rows.Peek()...)
	k := j + d
	if k < 0 || k >= len(rows) {
		return
	}
	rows[j], rows[k] = rows[k], rows[j]
	e.rows.Set(rows)
}

// eventLabel describes an event.
func eventLabel(ev proto.MacroEvent) string {
	switch ev.Key {
	case proto.MacroKeyMove:
		return fmt.Sprintf("鼠标移动 (%d, %d)", ev.X, ev.Y)
	case proto.MacroKeyMouse:
		return fmt.Sprintf("鼠标事件 按键 0x%02X 移动 (%d, %d) 滚轮 %d/%d", ev.Buttons, ev.X, ev.Y, ev.VWheel, ev.HWheel)
	}
	dir := "抬起"
	if ev.Down {
		dir = "按下"
	}
	return dir + " " + keymap.MacroKeyName(ev.Key)
}

// view makes the editor.
func (e *macroEditor) view() {
	section("宏设置", "", func() {
		ui.Form(func() {
			ui.Field("名称", func() {
				ui.TextInput(e.name).MaxLength(proto.ConfigNameLen).Placeholder("宏名称")
			})
			ui.Field("播放方式", func() {
				ui.Segmented(e.mode, "循环次数", "按住循环", "单击开关")
			})
			ui.Field("循环次数", func() {
				ui.NumberInput(e.count, 1, float64(proto.LoopMaxCount), 1).Disabled(func() bool { return e.mode.Get() != playCount })
			})
			ui.Field("", func() {
				ui.Checkbox(e.noDelay, "忽略录制的延时（每步 2 ms）")
			})
		})
	})
	section("事件", "点“开始录制”后，在下方框内按键即可录入，按键间隔会记为延时。", func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Button(func() string {
				if e.recording.Get() {
					return "停止录制"
				}
				return "开始录制"
			}).OnClick(func() {
				e.lastAt = time.Time{}
				e.recording.Set(!e.recording.Peek())
			})
			ui.Select(e.insertKey, func() []string {
				var ids []string
				for _, k := range keymap.MacroKeys() {
					ids = append(ids, k.ID)
				}
				return ids
			}).Label("插入的按键").Style(s.Width(160))
			ui.Button("插入按下+抬起").OnClick(func() {
				k, err := strconv.Atoi(e.insertKey.Peek()[3:])
				if err != nil {
					return
				}
				e.add(proto.MacroEvent{Down: true, Key: byte(k), TimeMs: 20})
				e.add(proto.MacroEvent{Down: false, Key: byte(k), TimeMs: 20})
			})
			ui.Button("清空").OnClick(func() { e.rows.Set(nil) })
		})
		ui.Show(e.recording.Get, func() {
			box := ui.Box().Focusable().Label("录制区").
				Style(s.Width(s.Fill), s.Padding(14), s.Radius(6), s.BorderWidth(2), s.BorderColor(s.Palette.Danger)).
				OnKey(func(k ui.KeyEvent) bool {
					if k.Repeat {
						return true
					}
					e.add(proto.MacroEvent{Down: true, Key: byte(k.Code)})
					return true
				}).
				OnKeyUp(func(k ui.KeyEvent) bool {
					e.add(proto.MacroEvent{Down: false, Key: byte(k.Code)})
					return true
				}).
				OnPointer(func(p ui.PointerEvent) {
					if key, ok := macroButton(p.Button); ok && (p.Kind == ui.PointerPress || p.Kind == ui.PointerRelease) {
						e.add(proto.MacroEvent{Down: p.Kind == ui.PointerPress, Key: key})
					}
				}).
				Children(func() {
					ui.Text("● 录制中：在此处按键盘按键或点击鼠标").Style(s.TextColor(s.Palette.Danger))
				})
			box.Focus()
		})
		ui.Dynamic(func() {
			rows := e.rows.Get()
			if len(rows) == 0 {
				ui.Text("还没有事件。").Style(mutedStyle)
				return
			}
			for j, r := range rows {
				ui.Row().Style(rowStyle).Children(func() {
					ui.Text(fmt.Sprintf("%d", j+1)).Style(mutedStyle, s.Width(28))
					ui.Text(eventLabel(r.ev)).Style(grow)
					ui.Text("延时").Style(mutedStyle)
					ui.NumberInput(r.delay, 1, 32767, 1).Label(fmt.Sprintf("第 %d 步延时", j+1)).Style(s.Width(90))
					ui.Text("ms").Style(mutedStyle)
					ui.Button("↑").Label(fmt.Sprintf("第 %d 步上移", j+1)).Disabled(j == 0).OnClick(func() { e.move(j, -1) })
					ui.Button("↓").Label(fmt.Sprintf("第 %d 步下移", j+1)).Disabled(j == len(rows)-1).OnClick(func() { e.move(j, 1) })
					ui.Button("删除").Label(fmt.Sprintf("删除第 %d 步", j+1)).OnClick(func() { e.remove(j) })
				})
			}
		})
	})
	ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8)).Children(func() {
		ui.PrimaryButton("保存到鼠标").OnClick(e.save)
		ui.Button("删除此宏").Disabled(func() bool { return e.index.Get() < 0 || e.a.macros.Get()[e.index.Get()] == "" }).
			OnClick(e.delete)
		ui.Text(func() string {
			_, total := proto.EncodeMacro(e.macroSnapshot(), proto.MacroMaxLen)
			return fmt.Sprintf("%d / %d 字节", total, proto.MacroMaxLen)
		}).Style(mutedStyle)
	})
}

// macroSnapshot is macro for a binding: it reads the signals it shows,
// so the size follows edits.
func (e *macroEditor) macroSnapshot() proto.Macro {
	e.rows.Get()
	e.mode.Get()
	e.name.Get()
	return e.macro()
}

// macroButton maps a pointer button to the macro's mouse keys.
//
// Returns: the key, and false for a button macros don't know.
func macroButton(b int) (byte, bool) {
	switch b {
	case 0:
		return proto.MacroKeyMouseLeft, true
	case 1:
		return proto.MacroKeyMouseRight, true
	case 2:
		return proto.MacroKeyMouseMiddle, true
	case 3:
		return proto.MacroKeyMouseBack, true
	case 4:
		return proto.MacroKeyMouseForward, true
	}
	return 0, false
}

// save writes the macro to the mouse.
func (e *macroEditor) save() {
	i := e.index.Peek()
	mac := e.macro()
	if mac.Name == "" {
		mac.Name = fmt.Sprintf("Macro%d", i+1)
	}
	if len(mac.Events) == 0 {
		e.a.say(Failure, "宏里没有事件")
		return
	}
	if _, total := proto.EncodeMacro(mac, proto.MacroMaxLen); total > proto.MacroMaxLen {
		e.a.say(Failure, "宏太长：%d 字节，最多 %d", total, proto.MacroMaxLen)
		return
	}
	e.recording.Set(false)
	e.a.do("保存宏", func(m *device.Mouse) error { return m.SetMacro(i, mac) }, func() {
		e.a.macros.Update(func(n [proto.NumMacros]string) [proto.NumMacros]string { n[i] = mac.Name; return n })
		e.name.Set(mac.Name)
		e.a.say(Success, "宏 %d 已保存", i+1)
	})
}

// delete erases the macro from the mouse.
func (e *macroEditor) delete() {
	i := e.index.Peek()
	e.a.do("删除宏", func(m *device.Mouse) error { return m.DeleteMacro(i) }, func() {
		e.a.macros.Update(func(n [proto.NumMacros]string) [proto.NumMacros]string { n[i] = ""; return n })
		e.index.Set(-1)
		e.a.say(Success, "宏 %d 已删除", i+1)
	})
}

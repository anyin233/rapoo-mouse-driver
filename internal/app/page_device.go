package app

import (
	"embed"
	"fmt"
	"strconv"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/anyin233/rapoo-mouse-driver/internal/device"
	"github.com/anyin233/rapoo-mouse-driver/internal/proto"
)

// assets holds the product pictures, one per colour, as
// assets/vt2max_<key>.png. They are the original app's own images
// (Image/Device/VT2 MAX_<key>.png in its resources), so the repository
// does not carry them: a build with them shows them, one without them
// draws the mouse (mouseDrawing). The README in the folder keeps the
// embed pattern matching when they are absent.
//
//go:embed assets
var assets embed.FS

var (
	picturesOnce sync.Once
	pictures     = map[int]ui.ImageSource{}
)

// productPicture returns the picture of the mouse in a colour: the
// product photo when the build has it, else a drawing in that colour.
//
// Parameters: key the colour's key, 1..6.
// Returns: the picture, nil for an unknown key.
func productPicture(key int) ui.ImageSource {
	picturesOnce.Do(func() {
		for _, c := range ProductColors {
			if b, err := assets.ReadFile(fmt.Sprintf("assets/vt2max_%d.png", c.Key)); err == nil {
				if bm, err := ui.DecodeBitmap(b); err == nil {
					pictures[c.Key] = bm
					continue
				}
			}
			if svg, err := mouseDrawing(c.Hex); err == nil {
				pictures[c.Key] = svg
			}
		}
	})
	return pictures[key]
}

// mouseDrawing draws the mouse from above in a colour, with the lit edge
// and green-lit wheel of the app's icon, at the product photos' 150×296
// proportions.
//
// Parameters: hex the body's colour, as "#694091".
// Returns: the drawing, or an error when the SVG doesn't parse.
func mouseDrawing(hex string) (*ui.SVG, error) {
	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 150 296">
<defs>
  <linearGradient id="body" x1="0" y1="0" x2="0.35" y2="1">
    <stop offset="0" stop-color="` + hex + `" stop-opacity="0.82"/>
    <stop offset="1" stop-color="` + hex + `"/>
  </linearGradient>
  <linearGradient id="shine" x1="0" y1="0" x2="1" y2="1">
    <stop offset="0" stop-color="#fff" stop-opacity="0.55"/>
    <stop offset="0.45" stop-color="#fff" stop-opacity="0"/>
  </linearGradient>
</defs>
<path d="M75 6 C 118 6 140 40 142 96 L 144 200 C 144 258 114 290 75 290 C 36 290 6 258 6 200 L 8 96 C 10 40 32 6 75 6 Z" fill="url(#body)" stroke="#000" stroke-opacity="0.18" stroke-width="2"/>
<path d="M75 6 C 118 6 140 40 142 96 L 144 200 C 144 258 114 290 75 290 C 36 290 6 258 6 200 L 8 96 C 10 40 32 6 75 6 Z" fill="url(#shine)"/>
<path d="M75 10 L 75 120" stroke="#000" stroke-opacity="0.22" stroke-width="2"/>
<rect x="66" y="40" width="18" height="48" rx="9" fill="#1f2a36" fill-opacity="0.55"/>
<rect x="68.5" y="43" width="13" height="42" rx="6.5" fill="#34c759"/>
</svg>`
	s, err := ui.ParseSVG([]byte(svg))
	if err != nil {
		return nil, fmt.Errorf("draw the mouse in %s: %w", hex, err)
	}
	return s, nil
}

// debounce runs fn after d without another call of the same key, as for
// a value the user drags or types, written to the mouse once it settles.
//
// Parameters: key names the value; d the quiet time; fn the work.
func (a *App) debounce(key string, d time.Duration, fn func()) {
	if a.timers == nil {
		a.timers = map[string]func(){}
	}
	if cancel := a.timers[key]; cancel != nil {
		cancel()
	}
	if a.ctx == nil {
		fn() // no window (yet): nothing to wait in
		return
	}
	a.timers[key] = a.ctx.After(d, func() {
		delete(a.timers, key)
		fn()
	})
}

// infoRow makes a label and its value.
//
// Parameters: label the name; value gives the value.
func infoRow(label string, value func() string) {
	ui.Row().Style(rowStyle, s.PaddingY(2)).Children(func() {
		ui.Text(label).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.Width(96))
		ui.Text(value).Style(grow, s.FontSize(13), tabular)
	})
}

// overviewPage shows the mouse's state at a glance.
func (a *App) overviewPage() {
	ui.Column().Style(pageStyle).Children(func() {
		pageTitle("VT2 MAX")
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(24), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Gap(12), s.Align(s.Center), s.Width(180)).Children(func() {
				ui.Image(func() ui.ImageSource { return productPicture(a.color.Get()) }).
					Label("鼠标外观").Style(s.Width(150), s.Height(296))
				keys := make([]string, len(ProductColors))
				for i, c := range ProductColors {
					keys[i] = strconv.Itoa(c.Key)
				}
				sel := ui.NewSignal(strconv.Itoa(a.color.Peek()))
				ui.SelectNamed(sel, keys, func(v string) string {
					for _, c := range ProductColors {
						if strconv.Itoa(c.Key) == v {
							return c.Name
						}
					}
					return v
				}).Label("产品颜色").OnChange(func() {
					k, err := strconv.Atoi(sel.Peek())
					if err != nil {
						return
					}
					a.color.Set(k)
					if err := a.p.Prefs.SetProductColor(k); err != nil {
						a.say(Failure, "保存产品颜色失败：%v", err)
					}
				})
			})
			ui.Column().Style(grow, s.Gap(24)).Children(func() {
				section("状态", "", func() {
					infoRow("连接方式", a.linkDesc.Get)
					hairline()
					infoRow("电量", func() string { return BatteryText(a.status.Get()) })
					hairline()
					infoRow("当前配置", func() string {
						return configLabel(a.cfg.Get(), a.cfgNames.Get()[a.cfg.Get()])
					})
					hairline()
					infoRow("当前 DPI", func() string {
						g := a.gears.Get()[min(a.curGear.Get(), proto.NumDPIGears-1)]
						return fmt.Sprintf("档位 %d · %s", a.curGear.Get()+1, dpiText(g))
					})
					hairline()
					infoRow("回报率", func() string { return a.perf.Get().ReportRate.String() })
					hairline()
					infoRow("传感器模式", func() string {
						p := a.perf.Get()
						return a.modes.Get()[p.ReportRate.Slot()].Name()
					})
					ui.Show(a.wireless.Get, func() {
						hairline()
						infoRow("无线信号", func() string {
							u := a.status.Get()
							if u.Fields < 18 {
								return "—"
							}
							if !u.RFConnected {
								return "未连接到鼠标"
							}
							return fmt.Sprintf("已连接 · RSSI %d", u.RFRSSI)
						})
					})
				})
				section("固件版本", "仅显示版本号。本应用不提供固件升级。", func() {
					infoRow("鼠标", func() string {
						f := a.firmware.Get()
						if !f.HasMouseUSB {
							return fmt.Sprintf("主控 %s（USB 芯片版本需用数据线连接时读取）", f.MouseMain)
						}
						return fmt.Sprintf("主控 %s · USB %s", f.MouseMain, f.MouseUSB)
					})
					ui.Show(func() bool { return a.firmware.Get().HasReceiver }, func() {
						hairline()
						infoRow("接收器", func() string {
							f := a.firmware.Get()
							return fmt.Sprintf("主控 %s · USB %s", f.ReceiverMain, f.ReceiverUSB)
						})
					})
				})
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8)).Children(func() {
					ui.Button("重新读取").OnClick(a.Reload)
				})
			})
		})
	})
}

// dpiText formats a gear's DPI.
//
// Returns: "1600" or "1600 × 1200" when the axes differ.
func dpiText(g proto.DPIGear) string {
	if g.X == g.Y {
		return strconv.Itoa(int(g.X))
	}
	return fmt.Sprintf("%d × %d", g.X, g.Y)
}

// configLabel names a configuration.
//
// Parameters: i its index; name its stored name.
// Returns: "配置 1 · 名称", or the defaults' names.
func configLabel(i int, name string) string {
	if name == "" {
		if i == 0 {
			return "配置 1 · 默认配置"
		}
		return fmt.Sprintf("配置 %d", i+1)
	}
	return fmt.Sprintf("配置 %d · %s", i+1, name)
}

// enabledGears counts the gears in use; the firmware enables the first n.
//
// Returns: 1..7.
func enabledGears(g [proto.NumDPIGears]proto.DPIGear) int {
	n := 0
	for _, x := range g {
		if x.Enabled {
			n++
		}
	}
	return max(n, 1)
}

// dpiSection edits the seven DPI gears, as a section of the DPI and
// performance page.
func (a *App) dpiSection() {
	var x, y [proto.NumDPIGears]*ui.Signal[float64]
	g0 := a.gears.Peek()
	split := false
	for i := range g0 {
		x[i] = ui.NewSignal(float64(g0[i].X))
		y[i] = ui.NewSignal(float64(g0[i].Y))
		split = split || g0[i].X != g0[i].Y
	}
	count := ui.NewSignal(float64(enabledGears(g0)))
	separate := ui.NewSignal(split)
	current := ui.NewSignal(a.curGear.Peek())

	// Follow what the mouse says (a reload, or its DPI button).
	ui.Watch(a.gears.Get, func(g, _ [proto.NumDPIGears]proto.DPIGear) {
		for i := range g {
			x[i].Set(float64(g[i].X))
			y[i].Set(float64(g[i].Y))
		}
		count.Set(float64(enabledGears(g)))
	})
	ui.Watch(a.curGear.Get, func(v, _ int) { current.Set(v) })

	commit := func() {
		var g [proto.NumDPIGears]proto.DPIGear
		n := int(count.Peek())
		for i := range g {
			g[i].X = proto.SnapDPI(int(x[i].Peek()))
			g[i].Y = g[i].X
			if separate.Peek() {
				g[i].Y = proto.SnapDPI(int(y[i].Peek()))
			}
			g[i].Enabled = i < n
		}
		cfg := a.cfg.Peek()
		a.debounce("dpi", 400*time.Millisecond, func() {
			a.do("写入 DPI", func(m *device.Mouse) error { return m.SetDPIGears(cfg, g[:]) }, func() {
				a.gears.Set(g)
				if cur := a.curGear.Peek(); cur >= n {
					a.setCurrentGear(n - 1)
				}
				a.say(Success, "DPI 已保存")
			})
		})
	}

	// Folded by default: the gears are set once and seldom changed, and
	// the page leads with performance. The header still tells them.
	panel(s.Of(s.PaddingY(10)), func() {
		co := ui.CollapsibleBase(a.dpiOpen)
		co.Trigger.Label("DPI 档位").Style(rowStyle, s.Padding(2, 0), s.Radius(6)).Children(func() {
			ui.Text("›").Style(s.FontSize(18), s.Width(14), s.TextColor(s.Palette.TextMuted),
				ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true}),
				s.Dynamic(func() s.Attr {
					if a.dpiOpen.Get() {
						return s.Rotate(90)
					}
					return s.Rotate(0)
				}))
			ui.Text("DPI 档位").Style(headStyle)
			ui.Spacer()
			ui.Text(func() string {
				g, c := a.gears.Get(), a.curGear.Get()
				cur := "—"
				if c >= 0 && c < len(g) {
					cur = fmt.Sprintf("%d DPI", g[c].X)
				}
				return fmt.Sprintf("已启用 %d 档 · 当前 %s", enabledGears(g), cur)
			}).Style(mutedStyle).ContentTransition(ui.ContentTransition{Numeric: true})
		})
		co.Panel(func(panel ui.Element) {
			panel.Style(s.Width(s.Fill), s.Gap(12), s.PaddingY(8), s.NoShrink(true),
				ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.EaseOut}}),
				s.Enter(s.Collapse(true), s.Opacity(0)), s.Exit(s.Collapse(true), s.Opacity(0)))
			a.dpiGears(count, separate, current, x, y, commit)
		})
	})
}

// dpiGears makes the DPI section's controls: the gear count, the X/Y
// switch, and each gear's slider and inputs.
//
// Parameters: count, separate, current the section's signals; x, y each
// gear's DPI; commit writes them after a pause.
func (a *App) dpiGears(count *ui.Signal[float64], separate *ui.Signal[bool], current *ui.Signal[int],
	x, y [proto.NumDPIGears]*ui.Signal[float64], commit func()) {
	ui.Text(fmt.Sprintf("DPI 范围 %d–%d：10050 以下步进 10，以上步进 50。鼠标上的 DPI 键在已启用的档位间切换。", proto.DPIMin, proto.DPIMax)).
		Style(mutedStyle)
	ui.Row().Style(rowStyle).Children(func() {
		ui.Text("启用档位数").Style(s.Width(96))
		ui.Stepper(count, 1, proto.NumDPIGears, 1).Label("启用档位数").OnChange(commit)
		ui.Textf("%.0f 个", count)
		ui.Spacer()
		ui.Switch(separate, "X / Y 轴分别设置").OnChange(commit)
	})
	ui.Divider()
	for i := range proto.NumDPIGears {
		off := func() bool { return i >= int(count.Get()) }
		ui.Row().Style(rowStyle).Children(func() {
			ui.Radio(current, i, fmt.Sprintf("档位 %d", i+1)).Disabled(off).OnChange(func() {
				a.setCurrentGear(i)
			}).Style(s.Width(96))
			ui.Slider(x[i], proto.DPIMin, proto.DPIMax).Label(fmt.Sprintf("档位 %d DPI", i+1)).
				Disabled(off).Style(grow).OnChange(commit)
			ui.NumberInput(x[i], proto.DPIMin, proto.DPIMax, 10).Label(fmt.Sprintf("档位 %d X", i+1)).
				Disabled(off).Style(s.Width(110)).OnChange(commit)
			ui.Show(separate.Get, func() {
				ui.NumberInput(y[i], proto.DPIMin, proto.DPIMax, 10).Label(fmt.Sprintf("档位 %d Y", i+1)).
					Disabled(off).Style(s.Width(110)).OnChange(commit)
			})
		})
	}
}

// setCurrentGear makes gear the one in use.
//
// Parameters: gear 0..6.
func (a *App) setCurrentGear(gear int) {
	cfg := a.cfg.Peek()
	a.do("切换 DPI 档位", func(m *device.Mouse) error { return m.SetCurrentDPIGear(cfg, gear) }, func() {
		a.curGear.Set(gear)
	})
}

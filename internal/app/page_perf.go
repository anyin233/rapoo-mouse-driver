package app

import (
	"fmt"
	"math"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/anyin233/rapoo-mouse-driver/internal/device"
	"github.com/anyin233/rapoo-mouse-driver/internal/proto"
)

// The web driver offers the communication protocol choice only with a
// receiver whose main firmware is newer than 0.74 (VT2 MAX's
// minReceiverVersion).
const (
	rfProtocolAfterMajor = 0
	rfProtocolAfterMinor = 74
)

// writePerf writes one setting and keeps the signal in step.
//
// Parameters: what names it; job writes it; change updates the shown
// settings after a success.
func (a *App) writePerf(what string, job func(m *device.Mouse, cfg int) error, change func(p *proto.PerfConfig)) {
	cfg := a.cfg.Peek()
	a.do("写入"+what, func(m *device.Mouse) error { return job(m, cfg) }, func() {
		a.perf.Update(func(p proto.PerfConfig) proto.PerfConfig { change(&p); return p })
		a.say(Success, "%s 已保存", what)
	})
}

// setByte writes a one-byte setting.
//
// Parameters: what names it; st the setting; v the value; change updates
// the shown settings.
func (a *App) setByte(what string, st device.Setting, v byte, change func(p *proto.PerfConfig)) {
	a.writePerf(what, func(m *device.Mouse, cfg int) error { return m.SetSetting(cfg, st, v) }, change)
}

// choice makes a select bound to a setting.
//
// Parameters: label names it; options its values as strings; name shows
// a value; get reads it from the settings; set writes a value chosen.
func (a *App) choice(label string, options func() []string, name func(string) string,
	get func(p proto.PerfConfig) string, set func(v string)) {
	sel := ui.NewSignal(get(a.perf.Peek()))
	ui.Watch(func() string { return get(a.perf.Get()) }, func(v, _ string) { sel.Set(v) })
	ui.Field(label, func() {
		ui.SelectNamed(sel, options, name).OnChange(func() { set(sel.Peek()) })
	})
}

// toggle makes a switch bound to a setting.
//
// Parameters: label names it; desc describes it; get reads it; set
// writes it.
func (a *App) toggle(label, desc string, get func(p proto.PerfConfig) bool, set func(on bool)) {
	on := ui.NewSignal(get(a.perf.Peek()))
	ui.Watch(func() bool { return get(a.perf.Get()) }, func(v, _ bool) { on.Set(v) })
	f := ui.Field(label, func() {
		ui.Switch(on, "").Label(label).OnChange(func() { set(on.Peek()) })
	})
	if desc != "" {
		f.Description(desc)
	}
}

// byteOf turns a bool into the firmware's 0/1.
func byteOf(on bool) byte {
	if on {
		return 1
	}
	return 0
}

// The stops of the stage's segmented sliders: report rates by slot,
// sensor modes by value (SensorOffice 0 … SensorFrenzy 5), key scan rates
// by index into proto.KeyScanRates.
var (
	rateStops = []segStop{{"125"}, {"250"}, {"500"}, {"1K"}, {"2K"}, {"4K"}, {"8K"}}
	modeStops = []segStop{{"办公"}, {"均衡"}, {"火力"}, {"超核"}, {"竞技超核"}, {"狂暴竞技"}}
	scanStops = []segStop{{"1K"}, {"2K"}, {"4K"}, {"8K"}}
)

// perfWritePause is how long a slider rests before its stop is written:
// a drag across several stops writes once.
const perfWritePause = 300 * time.Millisecond

// stopIndex turns a slider's value into a stop.
//
// Parameters: v the value; n how many stops.
// Returns: v rounded and held within 0..n-1.
func stopIndex(v float64, n int) int {
	return min(max(int(math.Round(v)), 0), n-1)
}

// scanIndex finds a key scan rate code among proto.KeyScanRates.
//
// Returns: its index, or 0 for a code not there.
func scanIndex(code byte) int {
	for i, c := range proto.KeyScanRates {
		if c == code {
			return i
		}
	}
	return 0
}

// perfPage edits DPI and performance on one page: a stage whose dot
// matrix shows the report rate, sensor mode and key scan rate, which its
// segmented sliders set; the DPI gears; and the 2.4G radio.
func (a *App) perfPage() {
	// The stops shown move at once as the user drags; they are written
	// after a pause, and go back to the mouse's if the write fails.
	rateIdx := ui.NewSignal(float64(a.perf.Peek().ReportRate.Slot()))
	scanIdx := ui.NewSignal(float64(scanIndex(a.perf.Peek().KeyScanRate)))
	modeIdx := ui.NewSignal(0.0)
	// modeSet is false while the rate shown has no mode saved (erased
	// flash reads 0xFF): the knob then rests on the lowest stop allowed.
	modeSet := ui.NewSignal(true)
	ui.Watch(func() int { return a.perf.Get().ReportRate.Slot() }, func(v, _ int) { rateIdx.Set(float64(v)) })
	ui.Watch(func() int { return scanIndex(a.perf.Get().KeyScanRate) }, func(v, _ int) { scanIdx.Set(float64(v)) })
	// Each report rate keeps a mode of its own: the mode shown is the one
	// of the rate shown.
	ui.Watch(func() int {
		return int(a.modes.Get()[stopIndex(rateIdx.Get(), proto.NumReportRates)])
	}, func(v, _ int) {
		r := proto.ReportRates[stopIndex(rateIdx.Peek(), proto.NumReportRates)]
		known := v < len(modeStops)
		modeSet.Set(known)
		if !known {
			v = nearestFree(0, len(modeStops), func(i int) bool { return !proto.SensorModeAllowed(r, proto.SensorMode(i)) })
		}
		modeIdx.Set(float64(v))
	})

	rate := func() proto.ReportRate { return proto.ReportRates[stopIndex(rateIdx.Get(), proto.NumReportRates)] }
	mode := func() proto.SensorMode { return proto.SensorMode(stopIndex(modeIdx.Get(), len(modeStops))) }
	scan := func() byte { return proto.KeyScanRates[stopIndex(scanIdx.Get(), len(scanStops))] }
	look := func() perfLook {
		return lookOf(mode(), stopIndex(rateIdx.Get(), proto.NumReportRates), stopIndex(scanIdx.Get(), len(scanStops)))
	}
	modeLocked := func(i int) bool { return !proto.SensorModeAllowed(rate(), proto.SensorMode(i)) }
	// The dot field behind the pane follows the stops shown.
	ui.Watch(look, func(v, _ perfLook) { a.look.Set(v) })
	ink := ui.AnimateColorTo(func() s.Color { return look().Secondary },
		ui.Animation{Duration: 700 * time.Millisecond, Ease: ui.EaseInOut, Oklab: true})

	commitRate := func() {
		r := proto.ReportRates[stopIndex(rateIdx.Peek(), proto.NumReportRates)]
		a.debounce("rate", perfWritePause, func() {
			cfg := a.cfg.Peek()
			a.try("写入回报率", func(m *device.Mouse) error { return m.SetSetting(cfg, device.SetReportRate, byte(r)) }, func() {
				a.perf.Update(func(p proto.PerfConfig) proto.PerfConfig { p.ReportRate = r; return p })
				a.say(Success, "回报率已设为 %s", r)
			}, func() { rateIdx.Set(float64(a.perf.Peek().ReportRate.Slot())) })
		})
	}
	commitMode := func() {
		r := proto.ReportRates[stopIndex(rateIdx.Peek(), proto.NumReportRates)]
		want := stopIndex(modeIdx.Peek(), len(modeStops))
		// A locked stop isn't a choice: the knob goes to the nearest the
		// rate allows, as the web driver offers only those.
		got := nearestFree(want, len(modeStops), func(i int) bool {
			return !proto.SensorModeAllowed(r, proto.SensorMode(i))
		})
		modeSet.Set(true)
		if got != want {
			modeIdx.Set(float64(got))
			a.say(Info, "%s 不支持%s", r, proto.SensorMode(want).Name())
		}
		md := proto.SensorMode(got)
		a.debounce("mode", perfWritePause, func() {
			cfg := a.cfg.Peek()
			a.try("写入性能模式", func(m *device.Mouse) error { return m.SetSensorMode(cfg, r, md) }, func() {
				a.modes.Update(func(ms [proto.NumReportRates]proto.SensorMode) [proto.NumReportRates]proto.SensorMode {
					ms[r.Slot()] = md
					return ms
				})
				a.say(Success, "%s 下的性能模式已设为 %s", r, md.Name())
			}, func() { modeIdx.Set(float64(a.modes.Peek()[r.Slot()])) })
		})
	}
	commitScan := func() {
		k := proto.KeyScanRates[stopIndex(scanIdx.Peek(), len(scanStops))]
		a.debounce("scan", perfWritePause, func() {
			cfg := a.cfg.Peek()
			a.try("写入按键扫描率", func(m *device.Mouse) error { return m.SetSetting(cfg, device.SetKeyScanRate, k) }, func() {
				a.perf.Update(func(p proto.PerfConfig) proto.PerfConfig { p.KeyScanRate = k; return p })
				a.say(Success, "按键扫描率已设为 %s", proto.KeyScanRateLabel(k))
			}, func() { scanIdx.Set(float64(scanIndex(a.perf.Peek().KeyScanRate))) })
		})
	}

	ui.Column().Style(pageStyle).Children(func() {
		pageTitle("DPI 与性能")
		// The hero sits on the matrix itself, unboxed: the mode, and the
		// three figures as an instrument's readout.
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(24), s.Width(s.Fill), s.Align(s.End)).Children(func() {
			ui.Column().Style(s.Gap(6), s.Grow(1), s.Width(0)).Children(func() {
				ui.Text(func() string {
					if !modeSet.Get() {
						return "未设置性能模式"
					}
					return mode().Name()
				}).Style(s.FontSize(32), s.FontWeight(s.Semibold)).
					ContentTransition(ui.ContentTransition{Morph: true, Animation: ui.Snappy})
				ui.Text(func() string {
					if !modeSet.Get() {
						return "此回报率还没有保存性能模式，在下方选择一个"
					}
					return mode().Blurb()
				}).Style(s.FontSize(13), onMatrix).ContentTransition(ui.ContentTransition{})
			})
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(20), s.Align(s.Center)).Children(func() {
				readout("回报率", func() string { return strconv.Itoa(rate().Hz()) }, "Hz")
				readoutRule()
				readout("扫描率", func() string { return strconv.Itoa(proto.KeyScanRateHz(scan())) }, "Hz")
				readoutRule()
				readout("DPI", func() string {
					g, c := a.gears.Get(), a.curGear.Get()
					if c < 0 || c >= len(g) {
						return "—"
					}
					return strconv.Itoa(int(g[c].X))
				}, "")
			})
		})
		panel(s.Of(s.PaddingY(8), s.Gap(0)), func() {
			perfRow("回报率", func() {
				segSlider("回报率", rateStops, rateIdx, nil, ink, func() string { return rate().String() }).
					OnChange(commitRate)
			})
			hairline()
			perfRow("性能模式", func() {
				segSlider("性能模式", modeStops, modeIdx, modeLocked, ink, func() string {
					if !modeSet.Get() {
						return "未设置"
					}
					return mode().Name()
				}).OnChange(commitMode)
			})
			a.radioRows()
			hairline()
			perfRow("按键扫描率", func() {
				segSlider("按键扫描率", scanStops, scanIdx, nil, ink, func() string { return proto.KeyScanRateLabel(scan()) }).
					OnChange(commitScan)
			})
		})
		a.dpiSection()
	})
}

// readout makes one figure of the hero's readout: the number large in
// digits of one width, rolling as it changes, its unit and name small.
//
// Parameters: label names it; value gives the number; unit follows it.
func readout(label string, value func() string, unit string) {
	ui.Column().Style(s.Gap(2)).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(3), s.Align(s.End)).Children(func() {
			ui.Text(value).Style(s.FontSize(22), s.FontWeight(s.Semibold), tabular).
				ContentTransition(ui.ContentTransition{Numeric: true, Animation: ui.Snappy})
			if unit != "" {
				ui.Text(unit).Style(s.FontSize(12), onMatrix, s.PaddingY(3))
			}
		})
		ui.Text(label).Style(mutedStyle, onMatrix)
	})
}

// readoutRule parts two figures of the readout.
func readoutRule() {
	ui.Box().Style(s.Width(1), s.Height(36), s.Background(s.Palette.Border))
}

// perfRow makes a labeled row of the performance controls.
//
// Parameters: label names the row; fn makes its control.
func perfRow(label string, fn func()) {
	ui.Row().Style(s.Direction(s.Horizontal), s.Gap(16), s.Width(s.Fill), s.Align(s.Start), s.PaddingY(12)).Children(func() {
		ui.Text(label).Style(s.FontSize(13), s.Width(92), s.PaddingY(6))
		ui.Column().Style(s.Grow(1), s.Width(0), s.Gap(4)).Children(fn)
	})
}

// radioRows sets the 2.4G radio with buttons, under the mode slider:
// shown only over the receiver, the protocol only with a receiver newer
// than 0.74.
func (a *App) radioRows() {
	ui.Show(a.wireless.Get, func() {
		hairline()
		perfRow("无线射频策略", func() {
			a.perfButtons("无线射频策略", []string{"智能调节", "满格射频"},
				[]string{"根据信号强度智能调节射频功率，更加节能", "保持满格射频，功率更大，抗干扰更强"},
				// Only 1 means full power; the vendor's drivers show any
				// other byte (erased flash's 0xFF too) as smart.
				func(p proto.PerfConfig) int {
					if p.RFBoost == 1 {
						return 1
					}
					return 0
				},
				func(m *device.Mouse, cfg, i int) error { return m.SetSetting(cfg, device.SetRFBoost, byte(i)) },
				func(p *proto.PerfConfig, i int) { p.RFBoost = byte(i) })
		})
		ui.Show(func() bool { return a.firmware.Get().ReceiverMain.After(rfProtocolAfterMajor, rfProtocolAfterMinor) }, func() {
			codes := []byte{proto.RFPacketTurbo, proto.RFPacketInitial}
			hairline()
			perfRow("通讯协议", func() {
				a.perfButtons("通讯协议", []string{"高效协议 turbo", "初始协议"}, nil,
					func(p proto.PerfConfig) int {
						if p.RFPacketType == proto.RFPacketInitial {
							return 1
						}
						return 0
					},
					func(m *device.Mouse, _, i int) error { return m.SetRFPacketType(codes[i]) },
					func(p *proto.PerfConfig, i int) { p.RFPacketType = codes[i] })
			})
		})
	})
}

// perfButtons makes a row of buttons choosing one value of a setting,
// written as one is chosen and undone if the mouse refuses it.
//
// Parameters: what names the setting; labels the buttons; blurbs, if not
// nil, a line under them for each choice; get reads the choice from the
// settings; write writes choice i; change records it in the settings.
func (a *App) perfButtons(what string, labels, blurbs []string, get func(p proto.PerfConfig) int,
	write func(m *device.Mouse, cfg, i int) error, change func(p *proto.PerfConfig, i int)) {
	sel := ui.NewSignal(get(a.perf.Peek()))
	ui.Watch(func() int { return get(a.perf.Get()) }, func(v, _ int) { sel.Set(v) })
	ui.Segmented(sel, labels...).Label(what).Style(s.AlignSelf(s.Start)).OnChange(func() {
		i := sel.Peek()
		cfg := a.cfg.Peek()
		a.try("写入"+what, func(m *device.Mouse) error { return write(m, cfg, i) }, func() {
			a.perf.Update(func(p proto.PerfConfig) proto.PerfConfig { change(&p, i); return p })
			a.say(Success, "%s已设为%s", what, labels[i])
		}, func() { sel.Set(get(a.perf.Peek())) })
	})
	if blurbs != nil {
		ui.Text(func() string { return blurbs[min(max(sel.Get(), 0), len(blurbs)-1)] }).
			Style(mutedStyle).ContentTransition(ui.ContentTransition{})
	}
}

// paramsPage edits the sensor and button parameters.
func (a *App) paramsPage() {
	ui.Column().Style(pageStyle).Children(func() {
		pageTitle("参数设置")
		section("传感器", "", func() {
			ui.Form(func() {
				a.choice("光学引擎静默高度", func() []string {
					var out []string
					for i := range proto.LiftoffHeights {
						out = append(out, strconv.Itoa(i+1))
					}
					return out
				}, func(v string) string {
					n, _ := strconv.Atoi(v)
					mm, _ := proto.LiftoffMM(byte(n))
					return fmt.Sprintf("%.1f mm", mm)
				}, func(p proto.PerfConfig) string { return strconv.Itoa(int(p.SilentHeight)) }, func(v string) {
					n, _ := strconv.Atoi(v)
					a.setByte("光学引擎静默高度", device.SetLiftoffHeight, byte(n), func(p *proto.PerfConfig) { p.SilentHeight = byte(n) })
				})
				a.toggle("移动同步", "对鼠标移动轨迹进行算法修正，提高追踪的稳定性。",
					func(p proto.PerfConfig) bool { return p.MotionSync != 0 }, func(on bool) {
						a.setByte("移动同步", device.SetMotionSync, byteOf(on), func(p *proto.PerfConfig) { p.MotionSync = byteOf(on) })
					})
				// The firmware stores the corrections inverted: 0 is on.
				a.toggle("直线修正", "在鼠标直线移动时修正轨迹偏差，清除偏移抖动。",
					func(p proto.PerfConfig) bool { return p.LinearCorrection == 0 }, func(on bool) {
						a.setCorrection(func(p *proto.PerfConfig) { p.LinearCorrection = byteOf(!on) })
					})
				a.toggle("波纹修正", "鼠标高 DPI 下调整波浪形抖动，平滑控制移动速度。",
					func(p proto.PerfConfig) bool { return p.RippleCorrection == 0 }, func(on bool) {
						a.setCorrection(func(p *proto.PerfConfig) { p.RippleCorrection = byteOf(!on) })
					})
				a.toggle("玻璃追踪技术", "提升 PAW3950 引擎在玻璃介质表面的稳定性，非玻璃介质表面建议关闭。",
					func(p proto.PerfConfig) bool { return p.GlassTracking != 0 }, func(on bool) {
						a.setByte("玻璃追踪技术", device.SetGlassTracking, byteOf(on), func(p *proto.PerfConfig) { p.GlassTracking = byteOf(on) })
					})
				a.angleField()
			})
		})
		section("按键", "", func() {
			ui.Form(func() {
				steps := func() []string {
					var out []string
					for _, v := range proto.DebounceSteps() {
						out = append(out, strconv.Itoa(v))
					}
					return out
				}
				ms := func(v string) string {
					if n, _ := strconv.Atoi(v); n < 2 {
						return v + " ms（低防抖延迟可能带来自动触发的风险）"
					}
					return v + " ms"
				}
				a.choice("按下去抖延迟", steps, ms, func(p proto.PerfConfig) string { return strconv.Itoa(int(p.PressDebounce)) }, func(v string) {
					n, _ := strconv.Atoi(v)
					a.setByte("按下去抖延迟", device.SetPressDebounce, byte(n), func(p *proto.PerfConfig) { p.PressDebounce = byte(n) })
				})
				a.choice("抬起去抖延迟", steps, ms, func(p proto.PerfConfig) string { return strconv.Itoa(int(p.ReleaseDebounce)) }, func(v string) {
					n, _ := strconv.Atoi(v)
					a.setByte("抬起去抖延迟", device.SetReleaseDebounce, byte(n), func(p *proto.PerfConfig) { p.ReleaseDebounce = byte(n) })
				})
			})
		})
		section("电源", "", func() {
			ui.Form(func() {
				a.sleepField()
				a.toggle("低电量显示", "当低电量时，鼠标灯效将会频繁闪烁进行提示。",
					func(p proto.PerfConfig) bool { return p.LowBatteryLight != 0 }, func(on bool) {
						a.setByte("低电量显示", device.SetLowBatteryLight, byteOf(on), func(p *proto.PerfConfig) { p.LowBatteryLight = byteOf(on) })
					})
			})
		})
	})
}

// setCorrection writes both corrections, which share a byte.
//
// Parameters: change sets one of them in a copy of the settings.
func (a *App) setCorrection(change func(p *proto.PerfConfig)) {
	p := a.perf.Peek()
	change(&p)
	v := proto.CorrectionByte(p.LinearCorrection, p.RippleCorrection)
	a.setByte("修正设置", device.SetCorrection, v, func(q *proto.PerfConfig) {
		q.LinearCorrection, q.RippleCorrection = p.LinearCorrection, p.RippleCorrection
	})
}

// angleField sets the sensor's angle, written once the slider settles.
func (a *App) angleField() {
	angle := ui.NewSignal(float64(a.perf.Peek().SensorAngle))
	ui.Watch(func() int8 { return a.perf.Get().SensorAngle }, func(v, _ int8) { angle.Set(float64(v)) })
	ui.Field("传感器角度", func() {
		ui.Row().Style(rowStyle).Children(func() {
			ui.StepSlider(angle, proto.SensorAngleMin, proto.SensorAngleMax, 1).Label("传感器角度").Style(grow).OnChange(func() {
				v := int8(angle.Peek())
				a.debounce("angle", 300*time.Millisecond, func() {
					a.setByte("传感器角度", device.SetSensorAngle, byte(v), func(p *proto.PerfConfig) { p.SensorAngle = v })
				})
			})
			ui.Textf("%+.0f°", angle).Style(s.Width(48))
		})
	}).Description("范围 -30° 至 30°。")
}

// sleepField sets the minutes before the mouse sleeps, or never.
func (a *App) sleepField() {
	never := ui.NewSignal(a.perf.Peek().SleepTime == proto.SleepNever)
	minutes := ui.NewSignal(10.0)
	ui.Watch(func() byte { return a.perf.Get().SleepTime }, func(v, _ byte) {
		never.Set(v == proto.SleepNever)
		if v != proto.SleepNever {
			minutes.Set(float64(min(max(int(v), proto.SleepMinMinutes), proto.SleepMaxMinutes)))
		}
	})
	write := func() {
		v := byte(minutes.Peek())
		if never.Peek() {
			v = proto.SleepNever
		}
		a.debounce("sleep", 400*time.Millisecond, func() {
			a.setByte("休眠时间", device.SetSleepTime, v, func(p *proto.PerfConfig) { p.SleepTime = v })
		})
	}
	ui.Field("休眠时间", func() {
		ui.Row().Style(rowStyle).Children(func() {
			ui.NumberInput(minutes, proto.SleepMinMinutes, proto.SleepMaxMinutes, 1).Label("休眠分钟数").
				Disabled(never.Get).Style(s.Width(90)).OnChange(write)
			ui.Text("分钟内未操作鼠标将进行休眠").Style(mutedStyle)
			ui.Spacer()
			ui.Switch(never, "不休眠").OnChange(write)
		})
	})
}

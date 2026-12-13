// Package app is the driver's window: the state of the mouse as signals, the
// jobs that read and write it off the main thread, and the views.
//
// Threading: signals belong to the main thread. Device I/O runs on one
// worker goroutine, one job after the other, as the firmware takes one
// command at a time; a job hands its results back with post, which runs a
// function on the main thread.
package app

import (
	"context"
	"fmt"
	"image/color"
	"log"

	"github.com/egoist/mygo/ui"

	"github.com/anyin233/rapoo-mouse-driver/internal/device"
	"github.com/anyin233/rapoo-mouse-driver/internal/proto"
)

// Platform is what the app needs from the machine. main fills it from
// mygo, the HID service and package macos; tests fill it with fakes.
type Platform struct {
	// Post runs fn on the main thread.
	Post func(fn func())
	// Go runs fn off the main thread; nil runs it on the device worker.
	Go func(fn func())
	// Retry opens the mouse again, as after the permission is granted.
	Retry func()
	// Reconnect waits for the receiver to come back while pairing.
	Reconnect device.Reconnect
	// IsPermissionError tells the error of a mouse that macOS won't open
	// without Input Monitoring.
	IsPermissionError func(error) bool
	// IsExclusiveError tells the error of a mouse another program has
	// seized for itself.
	IsExclusiveError func(error) bool
	// GuidePermission opens System Settings at Input Monitoring and waits.
	// It runs off the main thread.
	GuidePermission func() error
	// Pointer speed in the system's settings, as levels 1..20.
	TrackingLevel, ScrollLevel       func() (int, error)
	SetTrackingLevel, SetScrollLevel func(level int) error
	// OpenAtLogin reads and sets whether the app starts with the session.
	OpenAtLogin    func() bool
	SetOpenAtLogin func(bool) error
	// SaveFile asks where to save data and saves it; OpenFile asks for a
	// file and reads it. Both block, and run off the main thread. An empty
	// path with a nil error means the user canceled.
	SaveFile func(name string, data []byte) (string, error)
	OpenFile func() (data []byte, path string, err error)
	// Notify shows a system notification.
	Notify func(title, body string)
	// Relaunch quits the app and starts it again: macOS applies a new
	// Input Monitoring grant to an app only once it starts anew.
	Relaunch func()
	// SetAppearance, when set, shows the window in an appearance, one of
	// Appearances.
	SetAppearance func(appearance string)
	// Prefs keeps the app's own settings.
	Prefs *Prefs
}

// Level is how a message in the status bar reads.
type Level int

// Message levels.
const (
	Info Level = iota
	Success
	Failure
)

// Message is a message for the user, shown as a toast.
type Message struct {
	Text  string
	Level Level
}

// App is the state of the window.
type App struct {
	p    Platform
	jobs chan func()

	// mouse is the open link's mouse, read and set on the main thread.
	mouse *device.Mouse

	// Connection.
	connected *ui.Signal[bool]
	wireless  *ui.Signal[bool]
	linkDesc  *ui.Signal[string]
	needPerm  *ui.Signal[bool]
	permErr   *ui.Signal[string]
	seized    *ui.Signal[bool]
	linkErr   *ui.Signal[string]
	loaded    *ui.Signal[bool]
	busy      *ui.Signal[int]
	msg       *ui.Signal[Message]
	status    *ui.Signal[proto.UserData]

	// Device.
	firmware *ui.Signal[device.Firmware]
	cfg      *ui.Signal[int]
	cfgNames *ui.Signal[[proto.NumConfigs]string]
	macros   *ui.Signal[[proto.NumMacros]string]

	// The configuration shown, as last read or written.
	gears   *ui.Signal[[proto.NumDPIGears]proto.DPIGear]
	curGear *ui.Signal[int]
	keys    *ui.Signal[[proto.NumKeySlots]proto.KeyAction]
	perf    *ui.Signal[proto.PerfConfig]
	modes   *ui.Signal[[proto.NumReportRates]proto.SensorMode]

	// The DPI and performance page's look, which the dot field behind the
	// content pane paints while that page shows, and whether its DPI
	// section is open (kept as the user moves between pages).
	look    *ui.Signal[perfLook]
	dpiOpen *ui.Signal[bool]

	// Navigation and the app's own state.
	page   *ui.Signal[string]
	color  *ui.Signal[int]
	timers map[string]func()
	// ctx is the window's context, taken as the view is made, for timers.
	ctx *ui.Context

	// Battery warning: the percentage last warned at, so one level warns once.
	warnedAt int
	// StatusHook, when set, hears every status report (the tray uses it).
	StatusHook func(u proto.UserData)
}

// New makes the app's state.
//
// Parameters: p the platform.
// Returns: the app; Start runs its device worker.
func New(p Platform) *App {
	if p.Prefs == nil {
		p.Prefs = &Prefs{}
	}
	return &App{
		p:         p,
		jobs:      make(chan func(), 64),
		connected: ui.NewSignal(false),
		wireless:  ui.NewSignal(false),
		linkDesc:  ui.NewSignal(""),
		needPerm:  ui.NewSignal(false),
		permErr:   ui.NewSignal(""),
		seized:    ui.NewSignal(false),
		linkErr:   ui.NewSignal(""),
		loaded:    ui.NewSignal(false),
		busy:      ui.NewSignal(0),
		msg:       ui.NewSignal(Message{}),
		status:    ui.NewSignal(proto.UserData{}),
		firmware:  ui.NewSignal(device.Firmware{}),
		cfg:       ui.NewSignal(0),
		cfgNames:  ui.NewSignal([proto.NumConfigs]string{}),
		macros:    ui.NewSignal([proto.NumMacros]string{}),
		gears:     ui.NewSignal([proto.NumDPIGears]proto.DPIGear{}),
		curGear:   ui.NewSignal(0),
		keys:      ui.NewSignal([proto.NumKeySlots]proto.KeyAction{}),
		perf:      ui.NewSignal(proto.PerfConfig{}),
		modes:     ui.NewSignal([proto.NumReportRates]proto.SensorMode{}),
		look:      ui.NewSignal(lookOf(proto.SensorBalanced, 3, 0)),
		dpiOpen:   ui.NewSignal(false),
		page:      ui.NewSignal("overview"),
		color:     ui.NewSignal(p.Prefs.ProductColor()),
		warnedAt:  101,
	}
}

// Start runs the device worker until ctx is done.
//
// Parameters: ctx bounds the worker.
func (a *App) Start(ctx context.Context) {
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case job := <-a.jobs:
				job()
			}
		}
	}()
}

// RunJobsInline makes jobs run as they are queued, for tests.
func (a *App) RunJobsInline() { a.jobs = nil }

// enqueue runs job on the device worker.
//
// Parameters: job the work.
func (a *App) enqueue(job func()) {
	if a.jobs == nil {
		job()
		return
	}
	a.jobs <- job
}

// post runs fn on the main thread.
func (a *App) post(fn func()) {
	if a.p.Post == nil {
		fn()
		return
	}
	a.p.Post(fn)
}

// goOff runs fn off the main thread, for work that blocks on the user, as
// a file dialog.
func (a *App) goOff(fn func()) {
	if a.p.Go != nil {
		a.p.Go(fn)
		return
	}
	go fn()
}

// say shows a message in the status bar.
//
// Parameters: level how it reads; format and args the text.
func (a *App) say(level Level, format string, args ...any) {
	a.msg.Set(Message{Text: fmt.Sprintf(format, args...), Level: level})
}

// do runs a job against the mouse on the worker and reports its failure.
// It must be called on the main thread.
//
// Parameters: what names the work for the status bar ("写入 DPI");
// job the work, given the mouse; done, if not nil, runs on the main
// thread after a success.
func (a *App) do(what string, job func(m *device.Mouse) error, done func()) {
	a.try(what, job, done, nil)
}

// try is do with a way back: failed, if not nil, runs on the main thread
// after a failure (the mouse gone included), as a control showing a value
// the mouse refused goes back to the one it has.
//
// Parameters: what, job and done as do's; failed runs after a failure.
func (a *App) try(what string, job func(m *device.Mouse) error, done, failed func()) {
	m := a.mouse
	if m == nil {
		a.say(Failure, "%s：鼠标未连接", what)
		if failed != nil {
			failed()
		}
		return
	}
	a.busy.Update(func(n int) int { return n + 1 })
	a.enqueue(func() {
		err := job(m)
		if err != nil {
			log.Printf("%s: %v", what, err)
		}
		a.post(func() {
			a.busy.Update(func(n int) int { return n - 1 })
			if err != nil {
				a.say(Failure, "%s失败：%v", what, err)
				if failed != nil {
					failed()
				}
				return
			}
			if done != nil {
				done()
			}
		})
	})
}

// OnLink takes the news of the HID service; it runs on the main thread.
//
// Parameters: l the open link (nil when none); err why it failed.
func (a *App) OnLink(l *device.Link, err error) {
	if err != nil {
		a.mouse = nil
		a.connected.Set(false)
		a.loaded.Set(false)
		a.seized.Set(a.p.IsExclusiveError != nil && a.p.IsExclusiveError(err))
		if a.p.IsPermissionError != nil && a.p.IsPermissionError(err) {
			a.needPerm.Set(true)
			a.linkErr.Set("")
			a.permErr.Set(err.Error())
			return
		}
		a.needPerm.Set(false)
		a.linkErr.Set(err.Error())
		return
	}
	if l == nil {
		a.mouse = nil
		a.connected.Set(false)
		a.loaded.Set(false)
		a.linkErr.Set("")
		a.say(Info, "鼠标已断开")
		// The menu bar item forgets the battery of a mouse gone.
		if a.StatusHook != nil {
			a.StatusHook(proto.UserData{})
		}
		return
	}
	a.mouse = l.Mouse
	a.needPerm.Set(false)
	a.seized.Set(false)
	a.linkErr.Set("")
	a.wireless.Set(l.Wireless)
	a.linkDesc.Set(l.Describe())
	a.connected.Set(true)
	a.say(Info, "已连接：%s", l.Describe())
	a.Reload()
}

// OnStatus takes a status report (input report 7) on the main thread.
//
// Parameters: u the report.
func (a *App) OnStatus(u proto.UserData) {
	prev := a.status.Peek()
	a.status.Set(u)
	if a.StatusHook != nil {
		a.StatusHook(u)
	}
	a.warnBattery(u)
	if !a.loaded.Peek() || u.Fields < 12 {
		return
	}
	// The mouse's own buttons switch the configuration and the DPI gear.
	if int(u.Config) != a.cfg.Peek() && int(u.Config) < proto.NumConfigs {
		a.cfg.Set(int(u.Config))
		a.loadConfig(int(u.Config))
		return
	}
	if u.DPIGear != prev.DPIGear || prev.Fields == 0 {
		a.curGear.Set(int(u.DPIGear))
	}
	if u.ReportRate != a.perf.Peek().ReportRate && proto.ReportRateKnown(u.ReportRate) {
		a.perf.Update(func(p proto.PerfConfig) proto.PerfConfig { p.ReportRate = u.ReportRate; return p })
	}
}

// warnBattery notifies once per level when the battery runs low.
//
// Parameters: u the latest report.
func (a *App) warnBattery(u proto.UserData) {
	if u.Fields < 8 || charging(u) || !a.p.Prefs.LowBatteryAlert() {
		if charging(u) {
			a.warnedAt = 101
		}
		return
	}
	pct := int(u.BatteryPct)
	for _, level := range []int{5, 10, 20} {
		if pct <= level && a.warnedAt > level {
			a.warnedAt = level
			if a.p.Notify != nil {
				a.p.Notify("鼠标电量低", fmt.Sprintf("VT2 MAX 剩余电量 %d%%，请及时充电。", pct))
			}
			return
		}
	}
}

// charging reports whether a status report says the mouse charges: the
// web driver counts 1 charging, 2 fast and 3 slow charging.
func charging(u proto.UserData) bool {
	return u.BatteryState >= 1 && u.BatteryState <= 3
}

// BatteryText describes the battery for the overview and the tray.
//
// Parameters: u the latest report.
// Returns: "85%", "85%（充电中）", or "—" before the first report.
func BatteryText(u proto.UserData) string {
	if u.Fields < 8 {
		return "—"
	}
	labels := map[byte]string{1: "充电中", 2: "快充中", 3: "慢充中", 4: "已充满"}
	if l, ok := labels[u.BatteryState]; ok {
		return fmt.Sprintf("%d%%（%s）", u.BatteryPct, l)
	}
	return fmt.Sprintf("%d%%", u.BatteryPct)
}

// The battery's colors, Apple's system colors: the menu bar item paints
// the mouse's scroll wheel in them.
var (
	batteryFull     = color.NRGBA{R: 52, G: 199, B: 89, A: 255}
	batteryHalf     = color.NRGBA{R: 255, G: 204, B: 0, A: 255}
	batteryLow      = color.NRGBA{R: 255, G: 59, B: 48, A: 255}
	batteryCharging = color.NRGBA{R: 0, G: 122, B: 255, A: 255}
)

// WheelColor picks the color of the menu bar icon's scroll wheel for the
// battery: blue while it charges, otherwise green from 60% up, turning
// yellow by 30% and red by 10%.
//
// Parameters: u the latest status report.
// Returns: the color, and false when the report tells no battery (no
// mouse, or a report too short), for the wheel to keep the ink's color.
func WheelColor(u proto.UserData) (color.NRGBA, bool) {
	if u.Fields < 8 {
		return color.NRGBA{}, false
	}
	switch u.BatteryState {
	case 1, 2, 3:
		return batteryCharging, true
	}
	pct := float64(min(u.BatteryPct, 100))
	switch {
	case pct >= 60:
		return batteryFull, true
	case pct >= 30:
		return mixColor(batteryHalf, batteryFull, (pct-30)/30), true
	case pct >= 10:
		return mixColor(batteryLow, batteryHalf, (pct-10)/20), true
	}
	return batteryLow, true
}

// mixColor mixes two opaque colors.
//
// Parameters: a, b the colors; t how far from a to b, 0..1.
// Returns: the mix.
func mixColor(a, b color.NRGBA, t float64) color.NRGBA {
	m := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*t + 0.5) }
	return color.NRGBA{R: m(a.R, b.R), G: m(a.G, b.G), B: m(a.B, b.B), A: 255}
}

// Reload reads everything from the mouse again.
func (a *App) Reload() {
	type all struct {
		fw     device.Firmware
		cfg    int
		names  [proto.NumConfigs]string
		macros [proto.NumMacros]string
	}
	var got all
	a.do("读取设备信息", func(m *device.Mouse) error {
		var err error
		if got.fw, err = m.Firmware(); err != nil {
			return err
		}
		if got.cfg, err = m.CurrentConfig(); err != nil {
			return err
		}
		if got.names, err = m.ConfigNames(); err != nil {
			return err
		}
		got.macros, err = m.MacroNames()
		return err
	}, func() {
		a.firmware.Set(got.fw)
		a.cfg.Set(got.cfg)
		a.cfgNames.Set(got.names)
		a.macros.Set(got.macros)
		a.loadConfig(got.cfg)
	})
}

// loadConfig reads one configuration's settings into the signals.
//
// Parameters: cfg the configuration.
func (a *App) loadConfig(cfg int) {
	type config struct {
		gears []proto.DPIGear
		cur   int
		keys  [proto.NumKeySlots]proto.KeyAction
		perf  proto.PerfConfig
		modes []proto.SensorMode
	}
	var got config
	a.do("读取配置", func(m *device.Mouse) error {
		var err error
		if got.gears, err = m.DPIGears(cfg); err != nil {
			return err
		}
		if got.cur, err = m.CurrentDPIGear(cfg); err != nil {
			return err
		}
		if got.keys, err = m.Keys(cfg); err != nil {
			return err
		}
		if got.perf, err = m.Perf(cfg); err != nil {
			return err
		}
		got.modes, err = m.SensorModes(cfg)
		return err
	}, func() {
		if cfg != a.cfg.Peek() {
			return // the user switched again meanwhile; that load follows
		}
		var g [proto.NumDPIGears]proto.DPIGear
		copy(g[:], got.gears)
		a.gears.Set(g)
		a.curGear.Set(got.cur)
		a.keys.Set(got.keys)
		a.perf.Set(got.perf)
		var md [proto.NumReportRates]proto.SensorMode
		copy(md[:], got.modes)
		a.modes.Set(md)
		a.loaded.Set(true)
	})
}

// GrantPermission guides the user to Input Monitoring, then opens the
// mouse again.
func (a *App) GrantPermission() {
	if a.p.GuidePermission == nil {
		return
	}
	a.say(Info, "请在“系统设置 › 隐私与安全性 › 输入监控”中打开 Rapoo Mouse Driver，然后重新启动它")
	a.goOff(func() {
		err := a.p.GuidePermission()
		a.post(func() {
			if err != nil {
				a.say(Failure, "打开系统设置失败：%v", err)
				return
			}
			if a.p.Retry != nil {
				a.p.Retry()
			}
		})
	})
}

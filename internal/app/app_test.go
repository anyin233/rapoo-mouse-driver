package app

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/anyin233/rapoo-mouse-driver/internal/device"
	"github.com/anyin233/rapoo-mouse-driver/internal/device/devicetest"
	"github.com/anyin233/rapoo-mouse-driver/internal/proto"
)

var errPerm = errors.New("not permitted")

// errSeized stands for a mouse another program holds exclusively.
var errSeized = errors.New("exclusive access")

// newTestApp makes an app whose jobs and posts run inline, and its window.
//
// Returns: the app, its tester, and the platform calls it made.
func newTestApp(t *testing.T) (*App, *ui.Tester, *[]string) {
	t.Helper()
	var calls []string
	a := New(Platform{
		Go:                func(fn func()) { fn() },
		Retry:             func() { calls = append(calls, "retry") },
		IsPermissionError: func(err error) bool { return errors.Is(err, errPerm) },
		IsExclusiveError:  func(err error) bool { return errors.Is(err, errSeized) },
		GuidePermission:   func() error { calls = append(calls, "guide"); return nil },
		SaveFile:          func(string, []byte) (string, error) { return "", nil },
		OpenFile:          func() ([]byte, string, error) { return nil, "", nil },
		Notify:            func(title, body string) { calls = append(calls, "notify:"+body) },
	})
	a.RunJobsInline()
	tt := ui.NewTester(a.View, 1000, 720)
	t.Cleanup(tt.Close)
	return a, tt, &calls
}

// connect opens a simulated wired mouse with a named first configuration.
//
// Returns: the simulated mouse.
func connect(t *testing.T, a *App, tt *ui.Tester) *devicetest.Fake {
	t.Helper()
	f := prepared()
	a.OnLink(&device.Link{Mouse: device.New(f, false)}, nil)
	tt.Frame()
	if !a.loaded.Peek() {
		t.Fatalf("mouse not loaded: %v", a.msg.Peek())
	}
	return f
}

// prepared makes a simulated mouse holding one configuration, "Daily",
// with 3 DPI gears enabled and 1000 Hz.
//
// Returns: the simulated mouse.
func prepared() *devicetest.Fake {
	f := devicetest.New()
	f.Mem[uint32(proto.AddrConfigCurrent)] = 0
	name, _ := proto.ConfigAddr(0, proto.OffConfigName)
	for i, c := range []byte("Daily") {
		f.Mem[uint32(name)+uint32(i)] = c
	}
	f.Mem[uint32(name)+5] = 0
	gx, _ := proto.ConfigAddr(0, proto.OffDPIX)
	gy, _ := proto.ConfigAddr(0, proto.OffDPIY)
	for i, v := range []uint16{800, 1600, 3200, 6400, 12800, 26000, 45000} {
		for _, base := range []proto.Addr{gx, gy} {
			f.Mem[uint32(base)+uint32(2*i)] = byte(v)
			f.Mem[uint32(base)+uint32(2*i)+1] = byte(v >> 8)
		}
	}
	count, _ := proto.ConfigAddr(0, proto.OffDPIEnabledGears)
	f.Mem[uint32(count)] = 2
	cur, _ := proto.ConfigAddr(0, proto.OffDPICurrent)
	f.Mem[uint32(cur)] = 1
	rate, _ := proto.ConfigAddr(0, proto.OffReportRate)
	f.Mem[uint32(rate)] = 1 // 1000 Hz
	return f
}

// TestWirelessProtocol offers the communication protocol only over the
// receiver and only with receiver firmware newer than 0.74.
func TestWirelessProtocol(t *testing.T) {
	for _, c := range []struct {
		fw   uint32
		want bool
	}{{74, false}, {75, true}} {
		a, tt, _ := newTestApp(t)
		f := prepared()
		f.WantConn = proto.ConnWireless
		f.FW = c.fw
		a.OnLink(&device.Link{Mouse: device.New(f, true), Wireless: true}, nil)
		a.page.Set("perf")
		tt.Frame()
		if !a.loaded.Peek() {
			t.Fatalf("fw %d: not loaded: %v", c.fw, a.msg.Peek())
		}
		if got := tt.HasText("通讯协议"); got != c.want || !tt.HasText("无线射频策略") {
			t.Errorf("fw %d: protocol shown %v, want %v: %q", c.fw, got, c.want, tt.Texts())
		}
		// The radio's choices are buttons under the mode slider.
		if err := tt.Click("满格射频"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.perf.Peek().RFBoost != 1 || !tt.HasText("保持满格射频，功率更大，抗干扰更强") {
			t.Errorf("fw %d: RF boost %d after a click (%v)", c.fw, a.perf.Peek().RFBoost, a.msg.Peek())
		}
		if c.want {
			if err := tt.Click("初始协议"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if a.perf.Peek().RFPacketType != proto.RFPacketInitial {
				t.Errorf("protocol %d after a click (%v)", a.perf.Peek().RFPacketType, a.msg.Peek())
			}
		}
		a.page.Set("overview")
		tt.Frame()
		if !tt.HasText("USB 芯片版本需用数据线连接时读取") {
			t.Errorf("fw %d: mouse USB version shown over the air: %q", c.fw, tt.Texts())
		}
		tt.Close()
	}
}

// TestNoMouse shows the empty state, then the permission banner.
func TestNoMouse(t *testing.T) {
	a, tt, calls := newTestApp(t)
	if !tt.HasText("未检测到 VT2 MAX") {
		t.Fatalf("texts %q", tt.Texts())
	}
	a.OnLink(nil, errPerm)
	tt.Frame()
	if !tt.HasText("需要“输入监控”权限") {
		t.Fatalf("no permission banner: %q", tt.Texts())
	}
	if err := tt.Click("前往授权"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(*calls, ",") != "guide,retry" {
		t.Errorf("calls %v, want guide then retry", *calls)
	}
	a.OnLink(nil, errors.New("unplugged"))
	tt.Frame()
	if tt.HasText("需要“输入监控”权限") || !tt.HasText("连接失败：unplugged") {
		t.Errorf("texts %q", tt.Texts())
	}
	*calls = nil
	a.OnLink(nil, fmt.Errorf("open: %w", errSeized))
	tt.Frame()
	if tt.HasText("需要“输入监控”权限") || !a.seized.Peek() {
		t.Errorf("seized device not told apart: %q", tt.Texts())
	}
	if err := tt.Click("重试"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(*calls, ",") != "retry" {
		t.Errorf("calls %v, want retry", *calls)
	}
}

// TestShowPage opens a page by id and refuses an unknown one.
func TestShowPage(t *testing.T) {
	a, _, _ := newTestApp(t)
	if err := a.ShowPage("perf"); err != nil || a.page.Peek() != "perf" {
		t.Errorf("ShowPage(perf): %v, page %q", err, a.page.Peek())
	}
	if err := a.ShowPage("nope"); err == nil || a.page.Peek() != "perf" {
		t.Errorf("ShowPage(nope): %v, page %q", err, a.page.Peek())
	}
}

// TestPairUnreadMouse pairs through a receiver whose mouse can't be read
// yet, as with a new receiver, then reads the mouse.
func TestPairUnreadMouse(t *testing.T) {
	a, tt, _ := newTestApp(t)
	f := prepared()
	f.WantConn = proto.ConnWired // the receiver forwards nothing: no mouse answers
	a.OnLink(&device.Link{Mouse: device.New(f, true), Wireless: true}, nil)
	tt.Frame()
	if a.loaded.Peek() {
		t.Fatal("mouse read through an unpaired receiver")
	}
	a.page.Set("pair")
	tt.Frame()
	f.WantConn = proto.ConnWireless // pairing will reach the mouse
	if err := tt.Click("开始配对"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
	if !tt.HasText("配对成功") || !a.loaded.Peek() {
		t.Errorf("after pairing: loaded %v, %q", a.loaded.Peek(), tt.Texts())
	}
}

// TestLoadFailure offers to read again after a failed load.
func TestLoadFailure(t *testing.T) {
	a, tt, _ := newTestApp(t)
	f := devicetest.New()
	f.FailSet = 100 // every send fails
	a.OnLink(&device.Link{Mouse: device.New(f, false)}, nil)
	tt.Frame()
	if !tt.HasText("读取鼠标设置失败") {
		t.Fatalf("texts %q", tt.Texts())
	}
	f.FailSet = 0
	f.Mem[uint32(proto.AddrConfigCurrent)] = 0
	if err := tt.Click("重新读取"); err != nil {
		t.Fatal(err)
	}
	if !a.loaded.Peek() {
		t.Errorf("not loaded after retry: %v", a.msg.Peek())
	}
}

// TestOverview reads the simulated mouse into the overview.
func TestOverview(t *testing.T) {
	a, tt, _ := newTestApp(t)
	connect(t, a, tt)
	for _, want := range []string{"配置 1 · Daily", "档位 2 · 1600", "1000Hz", "主控 1.23"} {
		if !tt.HasText(want) {
			t.Errorf("overview lacks %q: %q", want, tt.Texts())
		}
	}
	a.OnStatus(proto.UserData{BatteryPct: 64, BatteryState: 1, Fields: 18, DPIGear: 0, Config: 0, ReportRate: 1})
	tt.Frame()
	if !tt.HasText("64%（充电中）") {
		t.Errorf("battery not shown: %q", tt.Texts())
	}
	if a.curGear.Peek() != 0 {
		t.Errorf("DPI gear from the report not followed: %d", a.curGear.Peek())
	}
}

// TestLowBattery notifies once per level.
func TestLowBattery(t *testing.T) {
	a, tt, calls := newTestApp(t)
	connect(t, a, tt)
	for _, pct := range []byte{30, 19, 18, 9, 9} {
		a.OnStatus(proto.UserData{BatteryPct: pct, Fields: 18, ReportRate: 1})
	}
	if len(*calls) != 2 || !strings.Contains((*calls)[0], "19%") || !strings.Contains((*calls)[1], "9%") {
		t.Errorf("notifications %v, want one at 19%% and one at 9%%", *calls)
	}
}

// TestKeys writes a button and refuses to lose the left click.
func TestKeys(t *testing.T) {
	a, tt, _ := newTestApp(t)
	f := connect(t, a, tt)
	a.page.Set("keys")
	tt.Frame()
	if !tt.HasText("左击") || !tt.HasText("右侧") {
		t.Fatalf("keys page: %q", tt.Texts())
	}
	a.setKey(proto.SlotForward, proto.KeyAction{Type: proto.KeyCombined, Code: 0x06, Modifiers: proto.ModLGUI})
	tt.Frame()
	addr, _ := proto.KeySlotAddr(0, proto.SlotForward)
	if !f.EqualAt(addr, []byte{2, 0x06, proto.ModLGUI, 0}) {
		t.Errorf("forward key bytes %v", f.BytesAt(addr, 4))
	}
	if !tt.HasText("组合键 ⌘C") && !tt.HasText("复制 (⌘C)") {
		t.Errorf("forward key not shown as copy: %q", tt.Texts())
	}
	a.setKey(proto.SlotLeft, proto.KeyAction{Type: proto.KeyDisable})
	tt.Frame()
	if a.msg.Peek().Text != "至少要保留一个按键为左键" {
		t.Errorf("left click removed: %v", a.msg.Peek())
	}
}

// TestKeyEditor opens the editor and picks a DPI function.
func TestKeyEditor(t *testing.T) {
	a, tt, _ := newTestApp(t)
	f := connect(t, a, tt)
	a.page.Set("keys")
	tt.Frame()
	if err := tt.Click("修改DIY"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("设置 DIY") {
		t.Fatalf("editor not open: %q", tt.Texts())
	}
	if err := tt.Click("确定"); err != nil {
		t.Fatal(err)
	}
	// The DIY key's factory function is the configuration cycle.
	addr, _ := proto.KeySlotAddr(0, proto.SlotDIY)
	if got := f.BytesAt(addr, 4); got[0] != byte(proto.KeyDIY) {
		t.Errorf("DIY key bytes %v", got)
	}
}

// TestDPI changes the gear count and writes after the pause.
func TestDPI(t *testing.T) {
	a, tt, _ := newTestApp(t)
	f := connect(t, a, tt)
	a.page.Set("perf")
	tt.Frame()
	if tt.HasText("启用档位数") {
		t.Errorf("DPI section open before a click: %q", tt.Texts())
	}
	if err := tt.Click("DPI 档位"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if err := tt.Click("档位 1"); err != nil {
		t.Fatal(err)
	}
	cur, _ := proto.ConfigAddr(0, proto.OffDPICurrent)
	if !f.EqualAt(cur, []byte{0}) {
		t.Errorf("current gear byte %v", f.BytesAt(cur, 1))
	}
	r, ok := tt.Find("档位 1 X")
	if !ok {
		t.Fatalf("no DPI input: %q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: r.X + r.W/3, Y: r.Y + r.H/2})
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("1000")
	tt.Advance(time.Second)
	x, _ := proto.ConfigAddr(0, proto.OffDPIX)
	if !f.EqualAt(x, []byte{0xE8, 0x03}) {
		t.Errorf("gear 1 DPI bytes %v, want 1000", f.BytesAt(x, 2))
	}
	// The enabled-gears byte 2 means three gears.
	if g := a.gears.Peek(); g[0].X != 1000 || g[0].Y != 1000 || !g[2].Enabled || g[3].Enabled {
		t.Errorf("gears shown %+v", g)
	}
}

// TestUntracked checks every page binds what it reads.
func TestUntracked(t *testing.T) {
	a, tt, _ := newTestApp(t)
	connect(t, a, tt)
	for _, p := range pages {
		a.page.Set(p.ID)
		tt.Frame()
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once, outside any binding, at %v", u)
	}
}

// TestPerf toggles a parameter and the inverted corrections.
func TestPerf(t *testing.T) {
	a, tt, _ := newTestApp(t)
	f := connect(t, a, tt)
	a.page.Set("params")
	tt.Frame()
	if err := tt.Click("移动同步"); err != nil {
		t.Fatal(err)
	}
	ms, _ := proto.ConfigAddr(0, proto.OffMotionSync)
	if got := f.BytesAt(ms, 1)[0]; got != 1 && got != 0 {
		t.Errorf("motion sync byte %d", got)
	}
	a.setCorrection(func(p *proto.PerfConfig) { p.LinearCorrection = 0; p.RippleCorrection = 1 })
	corr, _ := proto.ConfigAddr(0, proto.OffCorrection)
	if !f.EqualAt(corr, []byte{proto.CorrectionByte(0, 1)}) {
		t.Errorf("correction byte %v", f.BytesAt(corr, 1))
	}
	a.page.Set("perf")
	tt.Frame()
	if !tt.HasText("性能模式") {
		t.Errorf("perf page: %q", tt.Texts())
	}
}

// TestPerfStage moves the segmented sliders with the keys: each writes
// its stop after the pause, a locked mode goes to the nearest allowed one,
// and a write the mouse refuses puts the knob back.
func TestPerfStage(t *testing.T) {
	a, tt, _ := newTestApp(t)
	f := connect(t, a, tt)
	a.page.Set("perf")
	tt.Frame()
	for _, want := range []string{"DPI 与性能", "扫描率", "DPI 档位", "1000", "1600"} {
		if !tt.HasText(want) {
			t.Fatalf("no %q: %q", want, tt.Texts())
		}
	}
	at := func(off uint32) uint32 { addr, _ := proto.ConfigAddr(0, off); return uint32(addr) }
	// press focuses a slider by a click on its knob, which keeps its
	// value, then presses key; stop is the stop chosen, of n.
	press := func(slider string, stop, n int, key ui.Key) {
		t.Helper()
		info, ok := tt.AccessByRole(ui.RoleSlider, slider)
		if !ok {
			t.Fatalf("no slider %q", slider)
		}
		r := info.Bounds
		tt.ClickAt(ui.Point{X: r.X + 12 + (r.W-24)*float32(stop)/float32(n-1), Y: r.Y + 14})
		tt.Key(0, key)
		tt.Advance(time.Second)
		tt.Frame()
	}
	value := func(slider string) string {
		info, _ := tt.AccessByRole(ui.RoleSlider, slider)
		return info.Value
	}

	press("回报率", 3, 7, ui.KeyRight) // 1000 Hz → 2000 Hz
	if got := f.Mem[at(proto.OffReportRate)]; got != 132 || a.perf.Peek().ReportRate != 132 {
		t.Errorf("report rate byte %d, shown %v", got, a.perf.Peek().ReportRate)
	}
	if !tt.HasText("2000") || value("回报率") != "2000Hz" {
		t.Errorf("stage doesn't show 2000 Hz (slider reads %q): %q", value("回报率"), tt.Texts())
	}

	// 2000 Hz allows 火力 and faster: 办公 goes to 火力.
	// The simulated mouse's modes read 0xFF, as erased flash: none is
	// set, and the knob rests on 火力, the lowest 2000 Hz allows.
	if !tt.HasText("未设置性能模式") || value("性能模式") != "未设置" {
		t.Errorf("unset mode shown as %q: %q", value("性能模式"), tt.Texts())
	}
	slot := proto.ReportRate(132).Slot()
	press("性能模式", int(proto.SensorFirepower), 6, ui.KeyHome)
	if got := f.Mem[at(proto.OffSensorModes)+uint32(slot)]; got != byte(proto.SensorFirepower) {
		t.Errorf("2000 Hz mode byte %d, want 火力", got)
	}
	if !tt.HasText("火力模式") || value("性能模式") != "火力模式" {
		t.Errorf("stage doesn't show 火力模式 (slider reads %q): %q", value("性能模式"), tt.Texts())
	}

	press("按键扫描率", scanIndex(a.perf.Peek().KeyScanRate), 4, ui.KeyEnd)
	if got := f.Mem[at(proto.OffKeyScanRate)]; got != 6 {
		t.Errorf("key scan byte %d, want 6 (8000 Hz)", got)
	}

	f.FailSet = 100
	press("按键扫描率", 3, 4, ui.KeyHome)
	if got := f.Mem[at(proto.OffKeyScanRate)]; got != 6 {
		t.Errorf("key scan byte %d after a refused write", got)
	}
	if !tt.HasText("8000") || !tt.HasText("写入按键扫描率失败") {
		t.Errorf("refused write not undone or not told: %q", tt.Texts())
	}
	f.FailSet = 0
}

// TestLookOf maps each setting to one property of the clouds.
func TestLookOf(t *testing.T) {
	seen := map[s.Color]proto.SensorMode{}
	for _, m := range proto.SensorModes {
		c := lookOf(m, 3, 0).Primary
		if o, dup := seen[c]; dup {
			t.Errorf("%s and %s share a color", m.Name(), o.Name())
		}
		seen[c] = m
	}
	// Each setting drives one thing: the rate the pace, the scan rate the
	// flicker, the mode the colors, and nothing else.
	for slot := 1; slot < proto.NumReportRates; slot++ {
		lo, hi := lookOf(proto.SensorBalanced, slot-1, 1), lookOf(proto.SensorBalanced, slot, 1)
		if hi.Speed <= lo.Speed || hi.Twinkle != lo.Twinkle || hi.Primary != lo.Primary {
			t.Errorf("rate slot %d: %+v after %+v", slot, hi, lo)
		}
	}
	for i := 1; i < len(proto.KeyScanRates); i++ {
		lo, hi := lookOf(proto.SensorBalanced, 3, i-1), lookOf(proto.SensorBalanced, 3, i)
		if hi.Twinkle <= lo.Twinkle || hi.Speed != lo.Speed || hi.Primary != lo.Primary {
			t.Errorf("scan %d: %+v after %+v", i, hi, lo)
		}
	}
	if a, b := lookOf(proto.SensorOffice, 3, 1), lookOf(proto.SensorFrenzy, 3, 1); a.Speed != b.Speed || a.Twinkle != b.Twinkle {
		t.Errorf("mode changed more than colors: %+v, %+v", a, b)
	}
	// The clouds light some of the matrix, not none or all of it.
	lit, all := 0, 0
	for y := 0.0; y < 600; y += 12 {
		for x := 0.0; x < 800; x += 12 {
			all++
			if g, _ := cloudAt(x, y, 3, cloudCoverage); g > 0.5 {
				lit++
			}
		}
	}
	if lit == 0 || lit == all {
		t.Errorf("clouds light %d of %d dots", lit, all)
	}
	locked := func(i int) bool { return i < 2 || i == 3 }
	for _, c := range [][2]int{{0, 2}, {3, 2}, {4, 4}, {1, 2}} {
		if got := nearestFree(c[0], 6, locked); got != c[1] {
			t.Errorf("nearestFree(%d) = %d, want %d", c[0], got, c[1])
		}
	}
}

// TestSidebar chooses pages from the sidebar's tabs and follows a page
// chosen elsewhere; its badge sums up the mouse.
func TestSidebar(t *testing.T) {
	a, tt, _ := newTestApp(t)
	connect(t, a, tt)
	if err := tt.Click("按键设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.page.Peek() != "keys" {
		t.Errorf("page %q after a click on 按键设置", a.page.Peek())
	}
	a.page.Set("system")
	tt.Frame()
	if info, ok := tt.AccessByRole(ui.RoleTab, "系统与应用"); !ok || !info.Selected && !info.Checked {
		t.Errorf("系统与应用 tab not chosen: %+v", info)
	}
	// The simulated mouse's modes read 0xFF: none is set at 1000 Hz.
	if !tt.HasExactText("未设置模式 · 1000Hz") || !tt.HasExactText("有线 · —") {
		t.Errorf("badge: %q", tt.Texts())
	}
}

// TestConfigs creates, renames and switches configurations.
func TestConfigs(t *testing.T) {
	a, tt, _ := newTestApp(t)
	f := connect(t, a, tt)
	a.page.Set("config")
	tt.Frame()
	if err := tt.Click("新建配置 3"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("确定"); err != nil {
		t.Fatal(err)
	}
	if n := a.cfgNames.Peek()[2]; n != "配置3" {
		t.Fatalf("config 3 named %q", n)
	}
	if err := tt.Click("切换到配置 3"); err != nil {
		t.Fatal(err)
	}
	if !f.EqualAt(proto.AddrConfigCurrent, []byte{2, 2}) || a.cfg.Peek() != 2 {
		t.Errorf("current config bytes %v, shown %d", f.BytesAt(proto.AddrConfigCurrent, 2), a.cfg.Peek())
	}
	if validName("") == "" || validName(strings.Repeat("长", 6)) == "" || validName("FPS") != "" {
		t.Error("name check")
	}
}

// TestMacroEditor records keys and saves a macro.
func TestMacroEditor(t *testing.T) {
	a, tt, _ := newTestApp(t)
	connect(t, a, tt)
	a.page.Set("macro")
	tt.Frame()
	if err := tt.Click("宏 1"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("插入按下+抬起"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("按下 鼠标左键") || !tt.HasText("抬起 鼠标左键") {
		t.Fatalf("events: %q", tt.Texts())
	}
	if err := tt.Click("保存到鼠标"); err != nil {
		t.Fatal(err)
	}
	if n := a.macros.Peek()[0]; n != "Macro1" {
		t.Fatalf("macro 1 named %q (%v)", n, a.msg.Peek())
	}
	var m proto.Macro
	a.do("read", func(mm *device.Mouse) (err error) { m, err = mm.Macro(0); return }, nil)
	if len(m.Events) != 2 || m.Events[0].Key != proto.MacroKeyMouseLeft || m.Loop != 1 {
		t.Errorf("macro on the mouse %+v", m)
	}
}

// TestBatteryText formats the battery.
func TestBatteryText(t *testing.T) {
	for _, c := range []struct {
		u    proto.UserData
		want string
	}{
		{proto.UserData{}, "—"},
		{proto.UserData{Fields: 8, BatteryPct: 50}, "50%"},
		{proto.UserData{Fields: 8, BatteryPct: 100, BatteryState: 4}, "100%（已充满）"},
	} {
		if got := BatteryText(c.u); got != c.want {
			t.Errorf("BatteryText(%+v) = %q, want %q", c.u, got, c.want)
		}
	}
}

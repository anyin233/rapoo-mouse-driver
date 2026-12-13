package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Version is the app's version, set by main.
var Version = "dev"

// systemPage sets the pointer speeds macOS keeps and the app's own options.
func (a *App) systemPage() {
	ui.Column().Style(pageStyle).Children(func() {
		pageTitle("系统与应用")
		section("macOS 指针", "与原版 A HUB 一样写入系统偏好设置；部分应用需要重新登录后才完全生效。", func() {
			a.levelSlider("跟踪速度", a.p.TrackingLevel, a.p.SetTrackingLevel)
			a.levelSlider("滚动速度", a.p.ScrollLevel, a.p.SetScrollLevel)
		})
		section("应用", "", func() {
			ui.Form(func() {
				if a.p.SetAppearance != nil {
					look := ui.NewSignal(0)
					for i, k := range Appearances {
						if k == a.p.Prefs.Appearance() {
							look.Set(i)
						}
					}
					ui.Field("外观", func() {
						ui.Segmented(look, "跟随系统", "浅色", "深色").Label("外观").Style(s.AlignSelf(s.Start)).OnChange(func() {
							k := Appearances[look.Peek()]
							a.p.SetAppearance(k)
							if err := a.p.Prefs.SetAppearance(k); err != nil {
								a.say(Failure, "保存外观失败：%v", err)
							}
						})
					})
				}
				if a.p.OpenAtLogin != nil && a.p.SetOpenAtLogin != nil {
					login := ui.NewSignal(a.p.OpenAtLogin())
					ui.Field("登录时启动", func() {
						ui.Switch(login, "").Label("登录时启动").OnChange(func() {
							if err := a.p.SetOpenAtLogin(login.Peek()); err != nil {
								a.say(Failure, "设置登录时启动失败：%v", err)
								login.Set(!login.Peek())
							}
						})
					})
				}
				hidden := ui.NewSignal(a.p.Prefs.HideWindowAtStart())
				ui.Field("启动时只显示菜单栏图标", func() {
					ui.Switch(hidden, "").Label("启动时只显示菜单栏图标").OnChange(func() {
						if err := a.p.Prefs.SetHideWindowAtStart(hidden.Peek()); err != nil {
							a.say(Failure, "保存设置失败：%v", err)
						}
					})
				})
				alert := ui.NewSignal(a.p.Prefs.LowBatteryAlert())
				ui.Field("低电量通知", func() {
					ui.Switch(alert, "").Label("低电量通知").OnChange(func() {
						if err := a.p.Prefs.SetLowBatteryAlert(alert.Peek()); err != nil {
							a.say(Failure, "保存设置失败：%v", err)
						}
					})
				}).Description("电量降到 20%、10%、5% 时发送系统通知。")
			})
		})
		section("关于", "", func() {
			infoRow("版本", func() string { return "Rapoo Mouse Driver " + Version })
			infoRow("支持设备", func() string { return "雷柏 VT2 MAX（有线 / 2.4G 接收器）" })
			ui.Text("关闭窗口后本应用只在菜单栏运行，不占用程序坞；从菜单栏图标重新打开或退出。").Style(mutedStyle)
		})
	})
}

// levelSlider makes a 1..20 slider over a system setting.
//
// Parameters: label names it; get reads the level; set writes one. Nil
// functions hide the slider.
func (a *App) levelSlider(label string, get func() (int, error), set func(int) error) {
	if get == nil || set == nil {
		return
	}
	v := ui.NewSignal(10.0)
	if l, err := get(); err == nil {
		v.Set(float64(l))
	}
	ui.Row().Style(rowStyle).Children(func() {
		ui.Text(label).Style(s.Width(96))
		ui.Text("慢").Style(mutedStyle)
		ui.StepSlider(v, 1, 20, 1).Label(label).Style(grow).OnChange(func() {
			level := int(v.Peek())
			a.debounce(label, 300*time.Millisecond, func() {
				if err := set(level); err != nil {
					a.say(Failure, "设置%s失败：%v", label, err)
					return
				}
				a.say(Success, "%s已设为 %d", label, level)
			})
		})
		ui.Text("快").Style(mutedStyle)
		ui.Textf("%.0f", v).Style(s.Width(28))
	})
}

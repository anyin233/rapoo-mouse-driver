package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

// Shared styles.
var (
	rootStyle    = s.Of(s.Width(s.Fill), s.Height(s.Fill))
	bodyStyle    = s.Of(s.Direction(s.Horizontal), s.Grow(1), s.Height(0), s.Width(s.Fill))
	contentStyle = s.Of(s.Direction(s.Vertical), s.Grow(1), s.Width(0), s.Height(s.Fill))
	// A page rises into place as it opens: motion answering the choice
	// of a page, the only entrance the app plays. Its top is short: the
	// window's drag strip sits above it.
	pageStyle = s.Of(s.Width(s.Fill), s.MaxWidth(860), s.Padding(4, 32, 28, 32), s.Gap(28),
		s.Enter(s.Opacity(0), s.Y(12)), ui.Animate(&ui.Transition{Animation: ui.Snappy}))
	// The type scale: a page's title, a group's title, body, and notes.
	titleStyle = s.Of(s.FontSize(26), s.FontWeight(s.Bold))
	headStyle  = s.Of(s.FontSize(13), s.FontWeight(s.Semibold))
	mutedStyle = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	// onMatrix is secondary text set straight on the dot matrix, with no
	// glass under it: darker than TextMuted, so that it reads where a
	// cloud passes behind it.
	onMatrix = s.TextColor(s.Palette.Text.Alpha(0.72))
	// tabular sets digits of one width, so changing numbers don't jitter.
	tabular = s.FontFeatures("tnum")
	// cardStyle is a group's panel, laid out; panelGlass fills it.
	cardStyle = s.Of(s.Width(s.Fill), s.PaddingX(18), s.PaddingY(14), s.Gap(12), s.Radius(panelRadius))
	// hairlineStyle parts the rows of a panel, as grouped settings do.
	hairlineStyle = s.Of(s.Width(s.Fill), s.Height(1), s.Background(s.Palette.Border.Alpha(0.55)))
	rowStyle      = s.Of(s.Direction(s.Horizontal), s.Gap(12), s.Align(s.Center), s.Width(s.Fill))
	bannerStyle   = s.Of(s.Direction(s.Horizontal), s.Gap(12), s.Align(s.Center), s.Padding(12),
		s.Background(s.Palette.Warning), s.Width(s.Fill))
	sidebarStyle = s.Of(s.Width(190), s.Height(s.Fill))
	grow         = s.Of(s.Grow(1))
)

// pages lists the sidebar's items: ID, label, and whether it needs the mouse.
var pages = []struct {
	ID, Label string
	Device    bool
}{
	{"overview", "设备概览", true},
	{"perf", "DPI 与性能", true},
	{"keys", "按键设置", true},
	{"macro", "宏管理", true},
	{"params", "参数设置", true},
	{"config", "配置管理", true},
	{"pair", "无线配对", true},
	{"system", "系统与应用", false},
}

// ShowPage opens the page with the given id; an unknown id is refused.
//
// Parameters: id one of the sidebar's page ids, such as "perf".
// Returns: an error naming the known ids when id is not one of them.
func (a *App) ShowPage(id string) error {
	ids := make([]string, 0, len(pages))
	for _, p := range pages {
		if p.ID == id {
			a.page.Set(id)
			return nil
		}
		ids = append(ids, p.ID)
	}
	return fmt.Errorf("unknown page %q (known: %s)", id, strings.Join(ids, ", "))
}

// pageKey is what remakes the content: the page, whether a link is open,
// and whether the mouse's data is there to show.
type pageKey struct {
	ID        string
	Connected bool
	Ready     bool
}

// View is the window's view.
func (a *App) View() {
	a.ctx = ui.Current()
	// The cloud shows the mouse's own settings; the DPI and performance
	// page shows its sliders' stops in their place as they move.
	ui.Watch(a.deviceLook, func(v, _ perfLook) { a.look.Set(v) })
	a.toastMessages()
	// The dot matrix fills the whole window, title bar's room included;
	// the sidebar's glass floats over it, and the pages scroll over it.
	a.dotField(rootStyle, func() {
		ui.Row().Style(bodyStyle, s.Height(s.Fill)).Children(func() {
			a.sidebar()
			ui.Column().Style(contentStyle).Children(func() {
				// The window drags by the strip beside the traffic lights.
				ui.Box().Style(s.Dynamic(func() s.Attr {
					return s.Of(s.Width(s.Fill), s.NoShrink(true), s.Height(max(a.ctx.TitleBar().Get().Bottom, 20)))
				})).DragWindow()
				ui.Show(a.needPerm.Get, a.permissionBanner)
				ui.ScrollView().Style(s.Grow(1), s.Height(0), s.Width(s.Fill)).Children(func() {
					ui.DynamicOn(func() pageKey {
						c := a.connected.Get()
						id := a.page.Get()
						// The pairing page keeps its state (and its cancel)
						// while the mouse's data comes and goes.
						if id == "pair" {
							return pageKey{id, c, false}
						}
						return pageKey{id, c, c && a.loaded.Get()}
					}, a.content)
				})
			})
		})
	})
}

// deviceLook is the point cloud's look of the mouse's settings.
//
// Returns: the look (tracked).
func (a *App) deviceLook() perfLook {
	p := a.perf.Get()
	return lookOf(a.modes.Get()[p.ReportRate.Slot()], p.ReportRate.Slot(), scanIndex(p.KeyScanRate))
}

// content makes the page chosen.
//
// Parameters: k the page and whether the mouse is ready.
func (a *App) content(k pageKey) {
	needsDevice := true
	for _, p := range pages {
		if p.ID == k.ID {
			needsDevice = p.Device
		}
	}
	// Pairing talks to the receiver alone, so its page works while the
	// mouse can't be read: a new receiver isn't paired with it yet.
	if k.ID == "pair" && k.Connected {
		a.pairPage()
		return
	}
	if needsDevice && !k.Ready {
		a.noDevicePage()
		return
	}
	switch k.ID {
	case "overview":
		a.overviewPage()
	case "keys":
		a.keysPage()
	case "macro":
		a.macroPage()
	case "perf":
		a.perfPage()
	case "params":
		a.paramsPage()
	case "config":
		a.configPage()
	case "pair":
		a.pairPage()
	case "system":
		a.systemPage()
	}
}

// permissionBanner asks for Input Monitoring, without which macOS keeps
// the mouse's configuration interface closed.
func (a *App) permissionBanner() {
	ui.Row().Style(bannerStyle).Children(func() {
		ui.Column().Style(grow).Children(func() {
			ui.Text("需要“输入监控”权限").Style(headStyle)
			ui.Text("macOS 只允许获得“输入监控”权限的应用读写鼠标的设置接口。授权后点“重试”；如仍无效，请重新启动本应用。").Style(s.FontSize(12))
			ui.Text(a.permErr).Style(s.FontSize(11), s.Opacity(0.7))
		})
		ui.PrimaryButton("前往授权").OnClick(a.GrantPermission)
		if a.p.Relaunch != nil {
			ui.Button("重新启动").OnClick(a.p.Relaunch)
		}
		ui.Button("重试").OnClick(func() {
			if a.p.Retry != nil {
				a.p.Retry()
			}
		})
	})
}

// noDevicePage shows while no mouse is open, or its data is loading.
func (a *App) noDevicePage() {
	ui.Column().Style(pageStyle, s.Align(s.Center), s.PaddingY(80)).Children(func() {
		ui.Show(func() bool { return a.connected.Get() && !a.loaded.Get() }, func() {
			ui.Show(func() bool { return a.busy.Get() > 0 }, func() {
				ui.Spinner()
				ui.Text("正在读取鼠标设置…").Style(headStyle)
			}, func() {
				ui.Text("读取鼠标设置失败").Style(titleStyle)
				ui.Text(func() string { return a.msg.Get().Text }).Style(mutedStyle)
				ui.PrimaryButton("重新读取").OnClick(a.Reload)
			})
		}, func() {
			ui.Text("未检测到 VT2 MAX").Style(titleStyle)
			ui.Text(func() string {
				switch {
				case a.needPerm.Get():
					return "已发现鼠标，但还没有“输入监控”权限。"
				case a.seized.Get():
					return "已发现鼠标，但它的设置接口被其他程序独占。最常见的是 Karabiner-Elements：" +
						"请在 Karabiner-Elements 设置 › Devices 中关闭 Rapoo Gaming Device 的“Modify events”，然后点“重试”。"
				case a.linkErr.Get() != "":
					return "连接失败：" + a.linkErr.Get()
				}
				return "请用数据线连接鼠标，或插入 2.4G 接收器。"
			}).Style(mutedStyle)
			ui.Show(func() bool { return a.seized.Get() || a.linkErr.Get() != "" }, func() {
				ui.PrimaryButton("重试").OnClick(func() {
					if a.p.Retry != nil {
						a.p.Retry()
					}
				})
			})
		})
	})
}

// toastMessages shows each new message as a toast near the bottom of
// the window, in place of a status bar: one at a time, a new one taking
// the place of the last, failures in the danger color and longer.
func (a *App) toastMessages() {
	ui.Watch(a.msg.Get, func(m, _ Message) {
		if m.Text == "" {
			return
		}
		toast := ui.Toast{ID: "status", Title: m.Text}
		if m.Level == Failure {
			toast.Type = "error"
			toast.Timeout = 6 * time.Second
		}
		a.ctx.AddToast(toast)
	})
}

// panelRadius is the corner of the panels: rounder than controls, as
// macOS 26's grouped panes, and no rounder than the sidebar's glass.
const panelRadius = 16

// The glass's layers. glassBlur is the Gaussian blur of the matrix
// under a pane, in DIPs: wide enough to melt the dots into soft color,
// not so wide that a cloud's shape is lost. glassGain is how much the
// blurred color is strengthened away from the window's background: the
// dots fill a third of the matrix, so their blur alone is a faint tint,
// and Apple's materials likewise boost what they blur (vibrancy). The
// veils are how much of the surface color is laid over it: enough for
// text to read, little enough that the clouds glow through.
const (
	glassBlur   = 14
	glassGain   = 2.6
	panelVeil   = 0.38
	sidebarVeil = 0.26
)

// vibrancyShader is the pane's body under its glass: the matrix behind
// it, blurred (shader.Options.BackdropBlur), its colors pushed away from
// the background by Gain, under a veil.
var vibrancyShader = shader.MustCompile(`package main

var Base vec4
var Gain float
var Veil vec4

func Fragment(dst vec4, pos vec2) vec4 {
	b := backdropSample(pos)
	c := clamp(Base.rgb+(b.rgb-Base.rgb)*Gain, 0.0, 1.0)
	c = mix(c, Veil.rgb, Veil.a)
	return vec4(c, 1.0)
}
`)

// glassPane makes a pane of Liquid Glass in layers, so that its blur,
// its color and its transparency are set apart: what is under it
// blurred by a Gaussian and its color strengthened (vibrancyShader),
// under a thin veil of the surface color, then clear glass over it all,
// which bends what is near the rim as a lens's edge does and lights the
// rim. Without a GPU the veil alone fills it, thicker.
//
// Parameters: st the pane's style; radius its corners; veil the veil's
// opacity 0..1; fn the pane's content.
// Returns: the pane.
func glassPane(st s.Attr, radius, veil float32, fn func()) ui.Element {
	values := vibrancyShader.NewValues()
	return ui.Column().Style(st, s.Radius(radius)).Draw(func(p *ui.Painter, r ui.Rect) {
		if !p.Accelerated() {
			p.Fill(r, s.Palette.Surface.Alpha(min(veil+0.4, 1)), radius)
			return
		}
		values.Color(vibBase, s.Palette.Background).Float(vibGain, glassGain).Color(vibVeil, s.Palette.Surface.Alpha(veil))
		vibrancyShader.Draw(p, r, shader.Options{Values: values, BackdropBlur: glassBlur, Radius: radius})
	}).Children(func() {
		// First, so that it paints under the content, which takes the
		// pointer over it.
		ui.Box().Style(s.Position(s.Absolute), s.Insets(0), s.Radius(radius)).
			Material(glass.Glass{Style: glass.Clear})
		fn()
	})
}

// vibrancyShader's uniforms, looked up once.
var (
	vibBase = vibrancyShader.Uniform("Base")
	vibGain = vibrancyShader.Uniform("Gain")
	vibVeil = vibrancyShader.Uniform("Veil")
)

// panel makes a glass panel holding what fn makes.
//
// Parameters: st more style over cardStyle; fn the content.
// Returns: the panel.
func panel(st s.Attr, fn func()) ui.Element {
	return glassPane(s.Of(cardStyle, st), panelRadius, panelVeil, fn)
}

// hairline parts two rows of a panel.
func hairline() {
	ui.Box().Style(hairlineStyle)
}

// section makes a group: its title and note above, outside the panel, as
// macOS's grouped settings place them, and the panel holding fn's
// content.
//
// Parameters: title the heading; desc a line under it ("" for none);
// fn the panel's content.
func section(title, desc string, fn func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Column().Style(s.Gap(3), s.PaddingX(4)).Children(func() {
			ui.Text(title).Style(headStyle)
			if desc != "" {
				ui.Text(desc).Style(mutedStyle, onMatrix, s.MaxWidth(600))
			}
		})
		panel(s.Of(), fn)
	})
}

// pageTitle makes a page's heading, alone: the page's content says the
// rest.
//
// Parameters: title the heading.
func pageTitle(title string) {
	ui.Text(title).Style(titleStyle)
}

package app

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Where the window's traffic lights sit, from its top-left corner: on the
// sidebar's glass, as far in from its edges as from each other.
const (
	TrafficLightX = 22
	TrafficLightY = 22
)

// sidebarInset is how far the sidebar's glass floats in from the
// window's edges; sidebarRadius its corners, concentric with the
// window's.
const (
	sidebarInset  = 8
	sidebarRadius = 18
)

// The sidebar's glass is clearer than a panel's, as macOS's sidebars,
// so that the clouds move behind it; see glassPane.

// icon makes a 24×24 line icon from the shapes of its SVG body, drawn in
// the color of the text around it.
//
// Parameters: body the SVG elements.
// Returns: the icon.
func icon(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" ` +
		`stroke="black" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round">` + body + `</svg>`))
}

// navIcons are the sidebar's icons, by page id.
var navIcons = map[string]*ui.SVG{
	"overview": icon(`<path d="M4 16a8 8 0 1 1 16 0"/><path d="M12 16l4-5"/><circle cx="12" cy="16" r="1.2"/>`),
	"perf":     icon(`<path d="M3 12h4l3-7 4 14 3-7h4"/>`),
	"keys":     icon(`<rect x="6" y="3" width="12" height="18" rx="6"/><path d="M12 7v4"/>`),
	"macro":    icon(`<rect x="3" y="6" width="18" height="12" rx="3"/><path d="M7 10h.01M11 10h.01M15 10h.01M8 14h8"/>`),
	"params":   icon(`<path d="M4 7h10M18 7h2M4 17h4M12 17h8"/><circle cx="16" cy="7" r="2"/><circle cx="10" cy="17" r="2"/>`),
	"config":   icon(`<path d="M12 3l9 5-9 5-9-5 9-5z"/><path d="M3 13l9 5 9-5"/>`),
	"pair":     icon(`<path d="M5 10a10 10 0 0 1 14 0"/><path d="M8 13.5a5.5 5.5 0 0 1 8 0"/><circle cx="12" cy="17.5" r="1.2"/>`),
	"system":   icon(`<circle cx="12" cy="12" r="3"/><path d="M12 3v3M12 18v3M3 12h3M18 12h3M5.6 5.6l2.1 2.1M16.3 16.3l2.1 2.1M5.6 18.4l2.1-2.1M16.3 7.7l2.1-2.1"/>`),
}

// navPill is the identity of the chosen item's highlight, which glides
// from item to item as the choice changes.
type navPill struct{}

// The sidebar's looks.
var (
	navSectionStyle = s.Of(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted),
		s.PaddingX(10), s.PaddingY(2), s.AlignSelf(s.Start))
	navItemStyle = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.Width(s.Fill),
		s.Height(34), s.PaddingX(10), s.Radius(9), s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(s.Palette.Text.Alpha(0.05)), s.TextColor(s.Palette.Text)),
		s.Checked(s.TextColor(s.Palette.Text), s.FontWeight(s.Semibold)),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 160 * time.Millisecond}}))
)

// sidebar makes the window's navigation: the mouse at a glance, then the
// pages as tabs, the app's own page at the bottom. The chosen page's
// highlight glides between them, tinted with the mouse's performance
// color, on Liquid Glass floating over the dot matrix, the window's
// traffic lights at its top.
func (a *App) sidebar() {
	sel := ui.NewSignal(pageIndex(a.page.Peek()))
	ui.Watch(func() int { return pageIndex(a.page.Get()) }, func(v, _ int) { sel.Set(v) })
	ui.Watch(sel.Get, func(v, _ int) {
		if v >= 0 && v < len(pages) {
			a.page.Set(pages[v].ID)
		}
	})
	tint := ui.AnimateColorTo(func() s.Color { return a.look.Get().Primary },
		ui.Animation{Duration: 700 * time.Millisecond, Ease: ui.EaseInOut, Oklab: true})

	ui.Column().Style(sidebarStyle, s.Padding(sidebarInset, 0, sidebarInset, sidebarInset), s.NoShrink(true)).Children(func() {
		glassPane(s.Of(s.Width(s.Fill), s.Grow(1), s.PaddingX(10), s.PaddingBottom(12), s.Gap(16)), sidebarRadius, sidebarVeil, func() {
			// The traffic lights' row: it drags the window, as a title bar.
			ui.Box().Style(s.Dynamic(func() s.Attr {
				return s.Of(s.Width(s.Fill), s.NoShrink(true), s.Height(max(a.ctx.TitleBar().Get().Bottom-sidebarInset+4, 12)))
			})).DragWindow()
			a.deviceBadge(tint)
			tabs := ui.TabsBase(sel)
			tabs.List.Label("页面").Style(s.Direction(s.Vertical), s.Gap(2), s.Width(s.Fill), s.Grow(1)).Children(func() {
				for i, pg := range pages {
					if i == len(pages)-1 {
						// The app's own page sits apart, at the bottom.
						ui.Spacer()
						ui.Text("应用").Style(navSectionStyle)
					}
					tabs.Tab().Label(pg.Label).Style(navItemStyle).Children(func() {
						ui.Show(func() bool { return sel.Get() == i }, func() {
							ui.Box().Style(s.Position(s.Absolute), s.Insets(0), s.Radius(9),
								s.Background(func() s.Color { return tint.Get().Alpha(0.16) }),
								s.BorderWidth(1), s.BorderColor(func() s.Color { return tint.Get().Alpha(0.28) }),
								ui.Animate(&ui.Transition{Animation: ui.Snappy, Match: navPill{}}))
						})
						ui.Icon(navIcons[pg.ID]).Style(s.Width(17), s.Height(17), s.TextColor(func() s.Color {
							if sel.Get() == i {
								return tint.Get()
							}
							return s.Palette.TextMuted
						}))
						ui.Text(pg.Label).Style(s.FontSize(13))
					})
				}
			})
		})
	})
}

// pageIndex finds a page among pages.
//
// Returns: its index, or 0 for an id not there.
func pageIndex(id string) int {
	for i, p := range pages {
		if p.ID == id {
			return i
		}
	}
	return 0
}

// deviceBadge shows the mouse at a glance at the top of the sidebar: its
// picture, its link and battery, and its performance in its color.
//
// Parameters: tint the performance color.
func (a *App) deviceBadge(tint *ui.AnimatedColor) {
	ui.Row().Style(s.Direction(s.Horizontal), s.Gap(12), s.Align(s.Center), s.Width(s.Fill),
		s.PaddingX(8), s.PaddingY(4)).Children(func() {
		ui.Image(func() ui.ImageSource { return productPicture(a.color.Get()) }).
			Label("鼠标外观").Style(s.Width(26), s.Height(51))
		ui.Column().Style(s.Gap(3), s.Grow(1), s.Width(0)).Children(func() {
			ui.Text("VT2 MAX").Style(s.FontSize(15), s.FontWeight(s.Semibold))
			ui.Text(func() string {
				if !a.connected.Get() {
					return "未连接"
				}
				link := "有线"
				if a.wireless.Get() {
					link = "2.4G"
				}
				return link + " · " + BatteryText(a.status.Get())
			}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			ui.Show(func() bool { return a.connected.Get() && a.loaded.Get() }, func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(5), s.Align(s.Center)).Children(func() {
					ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(tint.Get))
					ui.Text(a.perfSummary).Style(s.FontSize(11), s.TextColor(tint.Get), s.SingleLine(true)).
						ContentTransition(ui.ContentTransition{})
				})
			})
		})
	})
}

// perfSummary names the mouse's performance in a few words, as "均衡 ·
// 500Hz".
//
// Returns: the words (tracked).
func (a *App) perfSummary() string {
	p := a.perf.Get()
	m := a.modes.Get()[p.ReportRate.Slot()]
	name := "未设置模式"
	if int(m) < len(modeStops) {
		name = strings.TrimSuffix(m.Name(), "模式")
	}
	return name + " · " + p.ReportRate.String()
}

//go:build darwin

// Rapoo Mouse Driver is a native arm64 driver for the Rapoo VT2 MAX mouse, rebuilt
// with MyGo in place of the vendor's x86-only Qt app. It talks to the
// mouse over HID (IOKit through purego) and draws its window natively.
package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/permissionflow"
	"github.com/egoist/mygo/ui"

	"github.com/anyin233/rapoo-mouse-driver/internal/app"
	"github.com/anyin233/rapoo-mouse-driver/internal/device"
	"github.com/anyin233/rapoo-mouse-driver/internal/hid"
	"github.com/anyin233/rapoo-mouse-driver/internal/macos"
	"github.com/anyin233/rapoo-mouse-driver/internal/proto"
)

// version is set at build time by mygo build (-version) or ldflags.
var version = "1.0.0"

// shell holds the app's windows and menu bar item.
type shell struct {
	a        *app.App
	win      *mygo.Window
	tray     *mygo.Tray
	svc      *device.Service
	quitting bool
	battery  string
	// status is the last status report, for the menu bar icon's wheel.
	status proto.UserData
}

// main starts the app, once per user session.
func main() {
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	app.Version = version
	sh := &shell{battery: "—"}
	mygo.App.WhenReady(sh.ready)
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// prefsPath is where the app keeps its own settings.
//
// Returns: the path, in the user's configuration folder.
func prefsPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = filepath.Join(os.Getenv("HOME"), "Library", "Application Support")
	}
	return filepath.Join(dir, "ahub-oss", "prefs.json")
}

// ready makes the window, the menu bar item and the HID service.
func (sh *shell) ready() {
	prefs, err := app.LoadPrefs(prefsPath())
	if err != nil {
		log.Printf("preferences: %v (using defaults)", err)
	}
	ctx := context.Background()
	sh.a = app.New(app.Platform{
		Post: func(fn func()) { sh.win.Update(fn) },
		Retry: func() {
			if sh.svc != nil {
				go sh.svc.Retry() // opening may block briefly on IOKit
			}
		},
		Reconnect:         func(ctx context.Context) (*device.Mouse, error) { return sh.svc.WaitReceiver(ctx) },
		IsPermissionError: func(err error) bool { return errors.Is(err, hid.ErrNotPermitted) },
		IsExclusiveError:  func(err error) bool { return errors.Is(err, hid.ErrExclusive) },
		GuidePermission:   guidePermission,
		TrackingLevel:     macos.TrackingLevel,
		ScrollLevel:       macos.ScrollLevel,
		SetTrackingLevel:  macos.SetTrackingLevel,
		SetScrollLevel:    macos.SetScrollLevel,
		OpenAtLogin:       mygo.App.OpenAtLogin,
		SetOpenAtLogin:    mygo.App.SetOpenAtLogin,
		SaveFile:          sh.saveFile,
		OpenFile:          sh.openFile,
		Notify:            notify,
		Relaunch: func() {
			sh.quitting = true
			mygo.App.Relaunch()
		},
		Prefs: prefs,
		SetAppearance: func(a string) {
			mygo.Theme.SetSource(themeSource(a))
		},
	})
	sh.a.StatusHook = sh.onStatus
	// AHUB_PAGE opens a page at start, so a test can check one page
	// without driving the sidebar.
	if id := os.Getenv("AHUB_PAGE"); id != "" {
		if err := sh.a.ShowPage(id); err != nil {
			log.Printf("AHUB_PAGE: %v", err)
		}
	}
	sh.a.Start(ctx)

	// The window opens in the appearance the user chose.
	mygo.Theme.SetSource(themeSource(prefs.Appearance()))
	if prefs.HideWindowAtStart() {
		// Starting in the menu bar only, the app takes no place in the Dock.
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	}
	sh.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     "Rapoo Mouse Driver",
		Width:     980,
		Height:    700,
		MinWidth:  820,
		MinHeight: 560,
		Hidden:    prefs.HideWindowAtStart(),
		// No title bar: the traffic lights sit on the sidebar's glass, as
		// macOS 26's own apps place them.
		TitleBarStyle:        mygo.TitleBarHiddenInset,
		TrafficLightPosition: &mygo.Point{X: app.TrafficLightX, Y: app.TrafficLightY},
		Content:              ui.View(sh.a.View),
	})
	// Closing the window keeps the driver in the menu bar, as the original,
	// and takes the app out of the Dock until the window shows again.
	sh.win.OnClose(func(e *mygo.CloseEvent) {
		if !sh.quitting {
			e.PreventDefault()
			sh.win.Hide()
			mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
		}
	})
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { sh.quitting = true })
	mygo.App.OnActivate(func(visible bool) {
		if !visible {
			sh.show()
		}
	})
	mygo.App.OnSecondInstance(func([]string, string) { sh.show() })

	sh.makeTray()
	if os.Getenv("AHUB_TRACE") != "" {
		st, err := permissionflow.Check(permissionflow.InputMonitoring)
		exe, _ := os.Executable()
		log.Printf("input monitoring for %s (pid %d): %v, %v", exe, os.Getpid(), st, err)
	}

	sh.svc, err = device.Start(device.Handlers{
		Link:   func(l *device.Link, err error) { sh.win.Update(func() { sh.a.OnLink(l, err) }) },
		Status: func(u proto.UserData) { sh.win.Update(func() { sh.a.OnStatus(u) }) },
	})
	if err != nil {
		mygo.Dialog.Error("Rapoo Mouse Driver", fmt.Sprintf("无法访问 USB HID 设备：%v", err))
	}
}

// show brings the window forward, the app back in the Dock with it.
func (sh *shell) show() {
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyRegular)
	sh.win.Show()
	sh.win.Focus()
	mygo.App.Focus()
}

// onStatus follows the battery for the menu bar item.
//
// Parameters: u the latest status report.
func (sh *shell) onStatus(u proto.UserData) {
	before, hadColor := app.WheelColor(sh.status)
	sh.status = u
	if after, has := app.WheelColor(u); has != hadColor || after != before {
		sh.drawTray()
	}
	b := app.BatteryText(u)
	if b == sh.battery {
		return
	}
	sh.battery = b
	sh.tray.SetToolTip("Rapoo Mouse Driver · VT2 MAX 电量 " + b)
	sh.tray.SetMenu(sh.menu())
}

// menu builds the menu bar item's menu.
//
// Returns: the menu.
func (sh *shell) menu() *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: "打开 Rapoo Mouse Driver", Click: func(*mygo.MenuItem, *mygo.Window) { sh.show() }},
		{Label: "VT2 MAX 电量：" + sh.battery, Disabled: true},
		mygo.Separator(),
		{Label: "退出 Rapoo Mouse Driver", Click: func(*mygo.MenuItem, *mygo.Window) {
			sh.quitting = true
			mygo.App.Quit()
		}},
	})
}

// makeTray adds the menu bar item.
func (sh *shell) makeTray() {
	t, err := mygo.NewTray(mygo.TrayOptions{
		ID:      "ahub-oss",
		Icon:    trayIcon(false, color.NRGBA{}, false),
		ToolTip: "Rapoo Mouse Driver · VT2 MAX",
		Menu:    sh.menu(),
	})
	if err != nil {
		log.Printf("menu bar item: %v", err)
		return
	}
	sh.tray = t
	// The icon is in color, so it draws its own ink for the bar it is on.
	t.OnAppearanceChange(sh.drawTray)
	sh.drawTray()
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { t.Destroy() })
}

// drawTray sets the menu bar icon for the bar's appearance and the
// battery: the mouse in the bar's ink, its scroll wheel in the battery's
// color.
func (sh *shell) drawTray() {
	if sh.tray == nil {
		return
	}
	wheel, has := app.WheelColor(sh.status)
	if err := sh.tray.SetIcon(trayIcon(sh.tray.Dark(), wheel, has), false); err != nil {
		log.Printf("set menu bar icon: %v", err)
	}
}

// themeSource maps an appearance the preferences keep to mygo's.
//
// Parameters: a one of app.Appearances.
// Returns: the theme source, the system's for anything else.
func themeSource(a string) mygo.ThemeSource {
	switch a {
	case "light":
		return mygo.ThemeLight
	case "dark":
		return mygo.ThemeDark
	}
	return mygo.ThemeSystem
}

// guidePermission asks for Input Monitoring: the system's prompt first,
// which adds the app to the list, then System Settings with the panel to
// drag the app from, waiting until the user turns it on.
//
// Returns: an error when System Settings can't be opened.
func guidePermission() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	st, err := permissionflow.Request(ctx, permissionflow.InputMonitoring)
	if err != nil {
		return fmt.Errorf("ask for Input Monitoring: %w", err)
	}
	if st == permissionflow.Granted {
		return nil
	}
	if _, err := permissionflow.Guide(ctx, permissionflow.InputMonitoring, permissionflow.GuideOptions{}); err != nil &&
		!errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("open Input Monitoring settings: %w", err)
	}
	return nil
}

// saveFile asks where to save data and writes it there.
//
// Parameters: name the suggested file name; data the content.
// Returns: the path, "" when canceled, or an error.
func (sh *shell) saveFile(name string, data []byte) (string, error) {
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:            sh.win,
		Title:             "导出配置",
		DefaultPath:       name,
		CreateDirectories: true,
		Filters:           []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}},
	})
	if err != nil || path == "" {
		return "", err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", fmt.Errorf("write %s: %w", path, err)
	}
	return path, nil
}

// openFile asks for a snapshot file and reads it.
//
// Returns: its content and path, "" when canceled, or an error.
func (sh *shell) openFile() ([]byte, string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:  sh.win,
		Title:   "导入配置",
		Filters: []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}},
	})
	if err != nil || len(paths) == 0 {
		return nil, "", err
	}
	data, err := os.ReadFile(paths[0])
	if err != nil {
		return nil, "", fmt.Errorf("read %s: %w", paths[0], err)
	}
	return data, paths[0], nil
}

// notify shows a system notification, logging a failure.
//
// Parameters: title and body its text.
func notify(title, body string) {
	n := mygo.NewNotification(mygo.NotificationOptions{ID: "ahub-battery", Title: title, Body: body})
	if err := n.Show(); err != nil {
		log.Printf("notification %q: %v", title, err)
	}
}

// trayIcon draws the menu bar icon: a mouse seen from above, its outline
// and the line between its buttons in the bar's ink, its scroll wheel a
// rounded bar in the battery's color. Edges are antialiased by
// sampling each pixel 4×4.
//
// Parameters: dark whether the bar is dark (white ink, else black);
// wheel the wheel's color; hasWheel false to draw the wheel in the ink.
// Returns: a 36×36 PNG (18 pt at 2×).
func trayIcon(dark bool, wheel color.NRGBA, hasWheel bool) []byte {
	const w, h, ss = 36, 36, 4
	ink := color.NRGBA{A: 255}
	if dark {
		ink = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	}
	if !hasWheel {
		wheel = ink
	}
	// A capsule 18 wide, 30 tall.
	cx, top, bot, r := 18.0, 3.0, 33.0, 9.0
	inside := func(x, y, inset float64) bool {
		rr := r - inset
		switch {
		case y < top+r:
			dx, dy := x-cx, y-(top+r)
			return dx*dx+dy*dy <= rr*rr
		case y > bot-r:
			dx, dy := x-cx, y-(bot-r)
			return dx*dx+dy*dy <= rr*rr
		}
		return x >= cx-rr && x <= cx+rr && y >= top+inset && y <= bot-inset
	}
	// The wheel: a pill 5 wide, 9 tall, its ends round.
	wx0, wx1, wy0, wy1 := cx-2.5, cx+2.5, top+5.0, top+14.0
	inWheel := func(x, y float64) bool {
		if x < wx0 || x > wx1 || y < wy0 || y > wy1 {
			return false
		}
		rr := (wx1 - wx0) / 2
		for _, cy := range []float64{wy0 + rr, wy1 - rr} {
			if (y < wy0+rr && cy == wy0+rr) || (y > wy1-rr && cy == wy1-rr) {
				dx, dy := x-cx, y-cy
				return dx*dx+dy*dy <= rr*rr
			}
		}
		return true
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var inkN, wheelN int
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					fx := float64(x) + (float64(sx)+0.5)/ss
					fy := float64(y) + (float64(sy)+0.5)/ss
					switch {
					case inWheel(fx, fy):
						wheelN++
					case inside(fx, fy, 0) && !inside(fx, fy, 2.2):
						inkN++
					// The line between the buttons, cut by a gap around
					// the wheel so that its color stands alone.
					case fx > cx-0.9 && fx < cx+0.9 && fy > top+1 && fy < top+17 &&
						!(fy > wy0-1.5 && fy < wy1+1.5):
						inkN++
					}
				}
			}
			if n := inkN + wheelN; n > 0 {
				c := ink
				if wheelN > inkN {
					c = wheel
				}
				c.A = uint8(n * 255 / (ss * ss))
				img.SetNRGBA(x, y, c)
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		log.Printf("draw menu bar icon: %v", err)
	}
	return buf.Bytes()
}

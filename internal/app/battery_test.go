package app

import (
	"image/color"
	"path/filepath"
	"testing"

	"github.com/anyin233/rapoo-mouse-driver/internal/proto"
)

// TestWheelColor checks the menu bar wheel's battery colors: blue while
// charging, green to yellow to red as the battery runs down, none
// without a battery.
func TestWheelColor(t *testing.T) {
	at := func(pct, state byte) color.NRGBA {
		c, ok := WheelColor(proto.UserData{Fields: 18, BatteryPct: pct, BatteryState: state})
		if !ok {
			t.Fatalf("no color at %d%% state %d", pct, state)
		}
		return c
	}
	for _, c := range []struct {
		pct, state byte
		want       color.NRGBA
	}{
		{100, 0, batteryFull}, {60, 0, batteryFull}, {30, 0, batteryHalf},
		{10, 0, batteryLow}, {3, 0, batteryLow},
		{40, 1, batteryCharging}, {40, 2, batteryCharging}, {40, 3, batteryCharging},
		// Full on the cable is no longer charging.
		{100, 4, batteryFull},
	} {
		if got := at(c.pct, c.state); got != c.want {
			t.Errorf("%d%% state %d: %v, want %v", c.pct, c.state, got, c.want)
		}
	}
	// Between the stops the color moves the way of the battery: redder
	// as it runs down (green and yellow differ in red, not in green).
	if r45, r35 := at(45, 0).R, at(35, 0).R; r45 >= r35 {
		t.Errorf("red %d at 45%%, %d at 35%%", r45, r35)
	}
	if mid := at(20, 0); mid == batteryLow || mid == batteryHalf {
		t.Errorf("20%% not between red and yellow: %v", mid)
	}
	if _, ok := WheelColor(proto.UserData{}); ok {
		t.Error("a color without a battery")
	}
}

// TestAppearancePref keeps the appearance across a reload and refuses an
// unknown one.
func TestAppearancePref(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prefs.json")
	p, err := LoadPrefs(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Appearance(); got != "system" {
		t.Errorf("default %q", got)
	}
	if err := p.SetAppearance("dark"); err != nil {
		t.Fatal(err)
	}
	if err := p.SetAppearance("purple"); err == nil {
		t.Error("unknown appearance accepted")
	}
	q, err := LoadPrefs(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := q.Appearance(); got != "dark" {
		t.Errorf("reloaded %q", got)
	}
}

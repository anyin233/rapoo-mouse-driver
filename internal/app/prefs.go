package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

// ProductColors are the VT2 MAX's colours as the original app's device
// profile (DeviceProfile/Device/VT2-MAX.json) lists them, with its
// Chinese names (translations/zh_CN.qm) and swatches. Key picks the
// product picture assets/vt2max_<key>.png.
var ProductColors = []struct {
	Key       int
	Name, Hex string
}{
	{1, "白色", "#FBFBFB"},
	{2, "黑色", "#000000"},
	{3, "电驭紫", "#694091"},
	{4, "树莓粉", "#FF2558"},
	{5, "炽光黄", "#E1F049"},
	{6, "熔岩红", "#F61D00"},
}

// prefsData is what the preferences file holds.
type prefsData struct {
	ProductColor    int  `json:"productColor"`
	NoLowBattery    bool `json:"noLowBatteryAlert"`
	HideWindowStart bool `json:"hideWindowAtStart"`
	// Appearance is "system", "light" or "dark"; empty is "system".
	Appearance string `json:"appearance,omitempty"`
}

// Appearances are the window's appearances, as Prefs keeps them, in the
// order the setting shows them.
var Appearances = []string{"system", "light", "dark"}

// Prefs are the app's own settings, kept as JSON in the user's
// configuration folder. The zero value keeps them in memory only.
type Prefs struct {
	mu   sync.Mutex
	path string
	d    prefsData
}

// LoadPrefs reads the preferences at path; a missing file gives defaults.
//
// Parameters: path the JSON file.
// Returns: the preferences, and an error when the file is unreadable (the
// defaults are returned with it).
func LoadPrefs(path string) (*Prefs, error) {
	p := &Prefs{path: path, d: prefsData{ProductColor: 2}}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return p, fmt.Errorf("read preferences %s: %w", path, err)
	}
	if err := json.Unmarshal(b, &p.d); err != nil {
		return p, fmt.Errorf("parse preferences %s: %w", path, err)
	}
	return p, nil
}

// save writes the preferences; callers hold mu.
//
// Returns: an error, or nil (always nil without a path).
func (p *Prefs) save() error {
	if p.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p.path), 0o755); err != nil {
		return fmt.Errorf("make preferences folder: %w", err)
	}
	b, err := json.MarshalIndent(p.d, "", "  ")
	if err != nil {
		return fmt.Errorf("encode preferences: %w", err)
	}
	if err := os.WriteFile(p.path, b, 0o644); err != nil {
		return fmt.Errorf("write preferences %s: %w", p.path, err)
	}
	return nil
}

// ProductColor returns the key of the colour chosen for the mouse.
//
// Returns: 1..6, black (2) by default.
func (p *Prefs) ProductColor() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.d.ProductColor < 1 || p.d.ProductColor > len(ProductColors) {
		return 2
	}
	return p.d.ProductColor
}

// SetProductColor chooses the mouse's colour by its key.
//
// Returns: an error when the file can't be written.
func (p *Prefs) SetProductColor(key int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.d.ProductColor = key
	return p.save()
}

// LowBatteryAlert reports whether to notify when the battery runs low.
func (p *Prefs) LowBatteryAlert() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.d.NoLowBattery
}

// SetLowBatteryAlert turns the low-battery notification on or off.
//
// Returns: an error when the file can't be written.
func (p *Prefs) SetLowBatteryAlert(on bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.d.NoLowBattery = !on
	return p.save()
}

// HideWindowAtStart reports whether the app starts in the menu bar only.
func (p *Prefs) HideWindowAtStart() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.d.HideWindowStart
}

// SetHideWindowAtStart sets whether the app starts in the menu bar only.
//
// Returns: an error when the file can't be written.
func (p *Prefs) SetHideWindowAtStart(on bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.d.HideWindowStart = on
	return p.save()
}

// Appearance returns the window's appearance.
//
// Returns: one of Appearances, "system" by default.
func (p *Prefs) Appearance() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, a := range Appearances {
		if p.d.Appearance == a {
			return a
		}
	}
	return "system"
}

// SetAppearance keeps the window's appearance.
//
// Parameters: a one of Appearances.
// Returns: an error for an unknown appearance, or when the file can't be
// written.
func (p *Prefs) SetAppearance(a string) error {
	known := false
	for _, k := range Appearances {
		known = known || k == a
	}
	if !known {
		return fmt.Errorf("unknown appearance %q", a)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.d.Appearance = a
	return p.save()
}

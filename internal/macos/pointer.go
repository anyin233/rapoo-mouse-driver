// Package macos reads and writes the system's pointer settings that the
// original A HUB app exposes on its parameter page: tracking speed and
// scrolling speed. Like the original, it writes them with `defaults` into
// the global domain, where macOS reads them at the next login.
package macos

import (
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"
)

// Global-domain keys of the pointer settings.
const (
	keyTracking = "com.apple.mouse.scaling"
	keyScroll   = "com.apple.scrollwheel.scaling"
	defaultsBin = "/usr/bin/defaults"
)

// Slider levels the original app shows for both settings.
const (
	LevelMin = 1
	LevelMax = 20
)

// Ranges of the stored values: macOS's tracking speed goes from 0 to 3
// (System Settings' slider), scrolling speed from 0 to 1.
const (
	trackingMax = 3.0
	scrollMax   = 1.0
)

// run runs /usr/bin/defaults.
//
// Parameters: args its arguments.
// Returns: its trimmed output, or an error with that output.
func run(args ...string) (string, error) {
	out, err := exec.Command(defaultsBin, args...).CombinedOutput()
	s := strings.TrimSpace(string(out))
	if err != nil {
		return s, fmt.Errorf("defaults %s: %w: %s", strings.Join(args, " "), err, s)
	}
	return s, nil
}

// readFloat reads a float in the global domain.
//
// Parameters: key the key.
// Returns: the value, or an error when unset or not a number.
func readFloat(key string) (float64, error) {
	s, err := run("read", "-g", key)
	if err != nil {
		return 0, err
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, fmt.Errorf("parse %s = %q: %w", key, s, err)
	}
	return v, nil
}

// writeFloat writes a float in the global domain.
//
// Parameters: key the key; v the value.
// Returns: an error, or nil.
func writeFloat(key string, v float64) error {
	_, err := run("write", "-g", key, "-float", strconv.FormatFloat(v, 'f', 4, 64))
	return err
}

// toLevel maps a stored value in 0..hi to a slider level.
//
// Returns: the level, LevelMin..LevelMax.
func toLevel(v, hi float64) int {
	l := int(math.Round(v/hi*float64(LevelMax-LevelMin))) + LevelMin
	return min(max(l, LevelMin), LevelMax)
}

// fromLevel maps a slider level to a stored value in 0..hi.
//
// Returns: the value.
func fromLevel(level int, hi float64) float64 {
	level = min(max(level, LevelMin), LevelMax)
	return float64(level-LevelMin) / float64(LevelMax-LevelMin) * hi
}

// TrackingLevel reads the pointer's tracking speed as a level 1..20.
//
// Returns: the level, or an error.
func TrackingLevel() (int, error) {
	v, err := readFloat(keyTracking)
	if err != nil {
		return 0, err
	}
	return toLevel(v, trackingMax), nil
}

// SetTrackingLevel writes the pointer's tracking speed from a level 1..20.
//
// Returns: an error, or nil.
func SetTrackingLevel(level int) error {
	return writeFloat(keyTracking, fromLevel(level, trackingMax))
}

// ScrollLevel reads the scrolling speed as a level 1..20.
//
// Returns: the level, or an error.
func ScrollLevel() (int, error) {
	v, err := readFloat(keyScroll)
	if err != nil {
		return 0, err
	}
	return toLevel(v, scrollMax), nil
}

// SetScrollLevel writes the scrolling speed from a level 1..20.
//
// Returns: an error, or nil.
func SetScrollLevel(level int) error {
	return writeFloat(keyScroll, fromLevel(level, scrollMax))
}

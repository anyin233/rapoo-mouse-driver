package proto

import (
	"encoding/json"
	"fmt"
)

// DPIGear is one DPI step of a configuration.
type DPIGear struct {
	X       uint16 `json:"x"`
	Y       uint16 `json:"y"`
	Enabled bool   `json:"enable"`
}

// DPI bounds of the VT2 MAX (capability kt): 10..10050 by 10, then by 50 up
// to 45000.
const (
	DPIMin = 10
	DPIMax = 45000
)

// SnapDPI rounds a DPI to the nearest value the VT2 MAX accepts.
//
// Parameters: v any DPI.
// Returns: v clamped to DPIMin..DPIMax and rounded to its step.
func SnapDPI(v int) uint16 {
	v = clamp(v, DPIMin, DPIMax)
	if v <= 10050 {
		return uint16((v + 5) / 10 * 10)
	}
	return uint16(10050 + (v-10050+25)/50*50)
}

// SnapshotMeta identifies the device a snapshot comes from.
type SnapshotMeta struct {
	DeviceType  string `json:"deviceType"`
	DeviceModel string `json:"deviceModel"`
	Timestamp   int64  `json:"timestamp"`
	SDKVersion  string `json:"sdkVersion"`
}

// SnapshotKey is one key slot in a snapshot.
type SnapshotKey struct {
	Index  int       `json:"index"`
	Action KeyAction `json:"keyAttr"`
}

// SnapshotMacro is a macro in a snapshot.
type SnapshotMacro struct {
	Index int `json:"index"`
	Macro
}

// SnapshotPayload is the content of a configuration snapshot.
type SnapshotPayload struct {
	ConfigName      string          `json:"configName"`
	FirmwareVersion string          `json:"firmwareVersion"`
	DPIGears        []DPIGear       `json:"dpiGears"`
	DPICurrent      int             `json:"dpiCurrentGearIndex"`
	Keys            []SnapshotKey   `json:"keyMap"`
	Macros          []SnapshotMacro `json:"macroList"`
	PressureMacros  []Macro         `json:"pressureMacroList"`
	Perf            PerfConfig      `json:"performanceConfig"`
	SensorModes     []SensorMode    `json:"sensorModes"`
}

// Snapshot is a whole configuration saved to a file, as hub.rapoo.com's
// "upload/download current config" does, in this driver's own JSON.
type Snapshot struct {
	Meta    SnapshotMeta    `json:"metadata"`
	Payload SnapshotPayload `json:"payload"`
}

// Model and type this driver writes into snapshots and checks on import.
const (
	SnapshotModel = "VT2 MAX"
	SnapshotType  = "mouse"
	SDKVersion    = "ahub-oss-1"
)

// ParseSnapshot decodes and checks a snapshot file.
//
// Parameters: data the file's bytes.
// Returns: the snapshot, or an error when it isn't valid JSON or was taken
// from another model.
func ParseSnapshot(data []byte) (Snapshot, error) {
	var s Snapshot
	if err := json.Unmarshal(data, &s); err != nil {
		return Snapshot{}, fmt.Errorf("parse snapshot: %w", err)
	}
	if s.Meta.DeviceModel != SnapshotModel || s.Meta.DeviceType != SnapshotType {
		return Snapshot{}, fmt.Errorf("snapshot is for %q (%s), not %q", s.Meta.DeviceModel, s.Meta.DeviceType, SnapshotModel)
	}
	if len(s.Payload.DPIGears) > NumDPIGears {
		return Snapshot{}, fmt.Errorf("snapshot has %d DPI gears, max %d", len(s.Payload.DPIGears), NumDPIGears)
	}
	for _, k := range s.Payload.Keys {
		if k.Index < 0 || k.Index >= NumKeySlots {
			return Snapshot{}, fmt.Errorf("snapshot key slot %d out of range", k.Index)
		}
	}
	for _, m := range s.Payload.Macros {
		if m.Index < 0 || m.Index >= NumMacros {
			return Snapshot{}, fmt.Errorf("snapshot macro index %d out of range", m.Index)
		}
	}
	if len(s.Payload.PressureMacros) > NumPressureMacros {
		return Snapshot{}, fmt.Errorf("snapshot has %d pressure macros, max %d", len(s.Payload.PressureMacros), NumPressureMacros)
	}
	return s, nil
}

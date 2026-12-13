//go:build darwin

// Package hid reaches HID devices on macOS through IOKit, loaded with purego
// so that the app builds without cgo, as mygo requires. It does what hidapi's
// macOS backend does: an IOHIDManager watches devices on a run loop of its
// own thread, where input reports and hot-plug events arrive, while
// SetReport and GetReport run synchronously on the caller's goroutine.
package hid

import (
	"errors"
	"fmt"
	"log"
	"os"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

// IOKit and CoreFoundation constants.
const (
	kIOReturnSuccess         = 0
	kIOReturnExclusiveAccess = 0xE00002C5
	kIOReturnNotPermitted    = 0xE00002E2
	kIOReturnNotPrivileged   = 0xE00002C1
	kIOHIDReportTypeInput    = 0
	kIOHIDReportTypeOutput   = 1
	kIOHIDReportTypeFeature  = 2
	kCFNumberSInt32Type      = 3
	kCFStringEncodingUTF8    = 0x08000100
	kIOHIDOptionsTypeNone    = 0
	inputBufferSize          = 64
	maxCFStringBytes         = 256
	frameworkIOKit           = "/System/Library/Frameworks/IOKit.framework/IOKit"
	frameworkCoreFoundation  = "/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation"
	libSystem                = "/usr/lib/libSystem.B.dylib"
)

// ErrNotPermitted is returned by Open when macOS refuses the device for
// lack of the Input Monitoring permission, which keyboard-class interfaces
// such as the mouse's configuration interface need.
var ErrNotPermitted = errors.New("macOS refused the device: grant Input Monitoring to this app")

// ErrExclusive is returned by Open when another program has seized the
// device for itself, as Karabiner-Elements does with every keyboard-class
// interface it modifies; no permission lets a second program in.
var ErrExclusive = errors.New("another program holds the device exclusively")

// IOReturnError is a failed IOKit call.
type IOReturnError struct {
	Op   string
	Code uint32
}

// Error formats the failed call with its IOReturn code.
//
// Returns: the message.
func (e *IOReturnError) Error() string {
	return fmt.Sprintf("%s: IOReturn 0x%08X", e.Op, e.Code)
}

// Unwrap maps the codes callers act on to ErrNotPermitted and ErrExclusive.
//
// Returns: the sentinel for a missing permission or a seized device, or nil.
func (e *IOReturnError) Unwrap() error {
	switch e.Code {
	case kIOReturnNotPermitted, kIOReturnNotPrivileged:
		return ErrNotPermitted
	case kIOReturnExclusiveAccess:
		return ErrExclusive
	}
	return nil
}

// ioErr turns an IOReturn into an error.
//
// Parameters: op names the call; r is what it returned.
// Returns: nil on success, an *IOReturnError otherwise.
func ioErr(op string, r int32) error {
	if r == kIOReturnSuccess {
		return nil
	}
	return &IOReturnError{Op: op, Code: uint32(r)}
}

var (
	loadOnce sync.Once
	loadErr  error

	// CoreFoundation.
	cfRelease                 func(uintptr)
	cfRetain                  func(uintptr) uintptr
	cfDictionaryCreateMutable func(alloc uintptr, capacity int, keyCB, valueCB uintptr) uintptr
	cfDictionarySetValue      func(dict, key, value uintptr)
	cfNumberCreate            func(alloc uintptr, typ int, valuePtr unsafe.Pointer) uintptr
	cfNumberGetValue          func(num uintptr, typ int, valuePtr unsafe.Pointer) bool
	cfGetTypeID               func(obj uintptr) uintptr
	cfNumberGetTypeID         func() uintptr
	cfStringGetTypeID         func() uintptr
	cfStringCreateWithCString func(alloc uintptr, cstr *byte, enc uint32) uintptr
	cfStringGetCString        func(str uintptr, buf *byte, size int, enc uint32) bool
	cfSetGetCount             func(set uintptr) int
	cfSetGetValues            func(set uintptr, values unsafe.Pointer)
	cfRunLoopGetCurrent       func() uintptr
	cfRunLoopRun              func()
	cfRunLoopWakeUp           func(rl uintptr)
	kCFTypeDictionaryKeyCBs   uintptr
	kCFTypeDictionaryValueCBs uintptr
	kCFRunLoopDefaultMode     uintptr

	// IOKit.
	ioHIDManagerCreate                   func(alloc uintptr, options uint32) uintptr
	ioHIDManagerSetDeviceMatching        func(mgr, dict uintptr)
	ioHIDManagerCopyDevices              func(mgr uintptr) uintptr
	ioHIDManagerScheduleWithRunLoop      func(mgr, rl, mode uintptr)
	ioHIDManagerRegisterDeviceMatchingCB func(mgr, cb, ctx uintptr)
	ioHIDManagerRegisterDeviceRemovalCB  func(mgr, cb, ctx uintptr)
	ioHIDDeviceOpen                      func(dev uintptr, options uint32) int32
	ioHIDDeviceClose                     func(dev uintptr, options uint32) int32
	ioHIDDeviceSetReport                 func(dev uintptr, typ int, id int, report unsafe.Pointer, length int) int32
	ioHIDDeviceGetReport                 func(dev uintptr, typ int, id int, report unsafe.Pointer, length *int) int32
	ioHIDDeviceGetProperty               func(dev, key uintptr) uintptr
	ioHIDDeviceRegisterInputReportCB     func(dev uintptr, buf unsafe.Pointer, length int, cb, ctx uintptr)
	ioHIDDeviceScheduleWithRunLoop       func(dev, rl, mode uintptr)
	ioHIDDeviceUnscheduleFromRunLoop     func(dev, rl, mode uintptr)

	// libc, for buffers IOKit keeps after the call returns.
	libcMalloc func(size uintptr) unsafe.Pointer

	// Callbacks are a scarce, never-freed resource: one per signature.
	matchCB, removeCB, inputCB uintptr
)

// load opens the frameworks and binds the functions, once.
//
// Returns: an error when a framework or symbol is missing.
func load() error {
	loadOnce.Do(func() {
		cf, err := purego.Dlopen(frameworkCoreFoundation, purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			loadErr = fmt.Errorf("load CoreFoundation: %w", err)
			return
		}
		iokit, err := purego.Dlopen(frameworkIOKit, purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			loadErr = fmt.Errorf("load IOKit: %w", err)
			return
		}
		libc, err := purego.Dlopen(libSystem, purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			loadErr = fmt.Errorf("load libSystem: %w", err)
			return
		}
		purego.RegisterLibFunc(&cfRelease, cf, "CFRelease")
		purego.RegisterLibFunc(&cfRetain, cf, "CFRetain")
		purego.RegisterLibFunc(&cfDictionaryCreateMutable, cf, "CFDictionaryCreateMutable")
		purego.RegisterLibFunc(&cfDictionarySetValue, cf, "CFDictionarySetValue")
		purego.RegisterLibFunc(&cfNumberCreate, cf, "CFNumberCreate")
		purego.RegisterLibFunc(&cfNumberGetValue, cf, "CFNumberGetValue")
		purego.RegisterLibFunc(&cfGetTypeID, cf, "CFGetTypeID")
		purego.RegisterLibFunc(&cfNumberGetTypeID, cf, "CFNumberGetTypeID")
		purego.RegisterLibFunc(&cfStringGetTypeID, cf, "CFStringGetTypeID")
		purego.RegisterLibFunc(&cfStringCreateWithCString, cf, "CFStringCreateWithCString")
		purego.RegisterLibFunc(&cfStringGetCString, cf, "CFStringGetCString")
		purego.RegisterLibFunc(&cfSetGetCount, cf, "CFSetGetCount")
		purego.RegisterLibFunc(&cfSetGetValues, cf, "CFSetGetValues")
		purego.RegisterLibFunc(&cfRunLoopGetCurrent, cf, "CFRunLoopGetCurrent")
		purego.RegisterLibFunc(&cfRunLoopRun, cf, "CFRunLoopRun")
		purego.RegisterLibFunc(&cfRunLoopWakeUp, cf, "CFRunLoopWakeUp")
		if kCFTypeDictionaryKeyCBs, err = purego.Dlsym(cf, "kCFTypeDictionaryKeyCallBacks"); err != nil {
			loadErr = fmt.Errorf("find kCFTypeDictionaryKeyCallBacks: %w", err)
			return
		}
		if kCFTypeDictionaryValueCBs, err = purego.Dlsym(cf, "kCFTypeDictionaryValueCallBacks"); err != nil {
			loadErr = fmt.Errorf("find kCFTypeDictionaryValueCallBacks: %w", err)
			return
		}
		mode, err := purego.Dlsym(cf, "kCFRunLoopDefaultMode")
		if err != nil {
			loadErr = fmt.Errorf("find kCFRunLoopDefaultMode: %w", err)
			return
		}
		// The symbol is a variable holding the CFStringRef: read through it.
		kCFRunLoopDefaultMode = **(**uintptr)(unsafe.Pointer(&mode))

		purego.RegisterLibFunc(&ioHIDManagerCreate, iokit, "IOHIDManagerCreate")
		purego.RegisterLibFunc(&ioHIDManagerSetDeviceMatching, iokit, "IOHIDManagerSetDeviceMatching")
		purego.RegisterLibFunc(&ioHIDManagerCopyDevices, iokit, "IOHIDManagerCopyDevices")
		purego.RegisterLibFunc(&ioHIDManagerScheduleWithRunLoop, iokit, "IOHIDManagerScheduleWithRunLoop")
		purego.RegisterLibFunc(&ioHIDManagerRegisterDeviceMatchingCB, iokit, "IOHIDManagerRegisterDeviceMatchingCallback")
		purego.RegisterLibFunc(&ioHIDManagerRegisterDeviceRemovalCB, iokit, "IOHIDManagerRegisterDeviceRemovalCallback")
		purego.RegisterLibFunc(&ioHIDDeviceOpen, iokit, "IOHIDDeviceOpen")
		purego.RegisterLibFunc(&ioHIDDeviceClose, iokit, "IOHIDDeviceClose")
		purego.RegisterLibFunc(&ioHIDDeviceSetReport, iokit, "IOHIDDeviceSetReport")
		purego.RegisterLibFunc(&ioHIDDeviceGetReport, iokit, "IOHIDDeviceGetReport")
		purego.RegisterLibFunc(&ioHIDDeviceGetProperty, iokit, "IOHIDDeviceGetProperty")
		purego.RegisterLibFunc(&ioHIDDeviceRegisterInputReportCB, iokit, "IOHIDDeviceRegisterInputReportCallback")
		purego.RegisterLibFunc(&ioHIDDeviceScheduleWithRunLoop, iokit, "IOHIDDeviceScheduleWithRunLoop")
		purego.RegisterLibFunc(&ioHIDDeviceUnscheduleFromRunLoop, iokit, "IOHIDDeviceUnscheduleFromRunLoop")
		purego.RegisterLibFunc(&libcMalloc, libc, "malloc")

		matchCB = purego.NewCallback(onDeviceMatched)
		removeCB = purego.NewCallback(onDeviceRemoved)
		inputCB = purego.NewCallback(onInputReport)
	})
	return loadErr
}

// cfString makes a CFString; the caller releases it.
//
// Parameters: s the Go string.
// Returns: the CFStringRef.
func cfString(s string) uintptr {
	b := append([]byte(s), 0)
	return cfStringCreateWithCString(0, &b[0], kCFStringEncodingUTF8)
}

// cfInt makes a CFNumber holding v; the caller releases it.
//
// Parameters: v the value.
// Returns: the CFNumberRef.
func cfInt(v int32) uintptr {
	return cfNumberCreate(0, kCFNumberSInt32Type, unsafe.Pointer(&v))
}

// intProperty reads an integer property of a device.
//
// Parameters: dev the IOHIDDeviceRef; key the property's name.
// Returns: the value, and false when the device has no such number.
func intProperty(dev uintptr, key string) (int, bool) {
	k := cfString(key)
	defer cfRelease(k)
	v := ioHIDDeviceGetProperty(dev, k)
	if v == 0 || cfGetTypeID(v) != cfNumberGetTypeID() {
		return 0, false
	}
	var out int32
	if !cfNumberGetValue(v, kCFNumberSInt32Type, unsafe.Pointer(&out)) {
		return 0, false
	}
	return int(out), true
}

// stringProperty reads a string property of a device.
//
// Parameters: dev the IOHIDDeviceRef; key the property's name.
// Returns: the value, "" when the device has no such string.
func stringProperty(dev uintptr, key string) string {
	k := cfString(key)
	defer cfRelease(k)
	v := ioHIDDeviceGetProperty(dev, k)
	if v == 0 || cfGetTypeID(v) != cfStringGetTypeID() {
		return ""
	}
	buf := make([]byte, maxCFStringBytes)
	if !cfStringGetCString(v, &buf[0], len(buf), kCFStringEncodingUTF8) {
		return ""
	}
	for i, c := range buf {
		if c == 0 {
			return string(buf[:i])
		}
	}
	return string(buf)
}

// Info describes a HID interface.
type Info struct {
	VendorID, ProductID int
	UsagePage, Usage    int // primary usage of the interface
	Product, Serial     string
	Manufacturer        string
	LocationID          int
	MaxInput            int
	MaxOutput           int
	MaxFeature          int
	Version             int
}

// infoOf reads a device's properties.
//
// Parameters: dev the IOHIDDeviceRef.
// Returns: what IOKit tells of it.
func infoOf(dev uintptr) Info {
	var in Info
	in.VendorID, _ = intProperty(dev, "VendorID")
	in.ProductID, _ = intProperty(dev, "ProductID")
	in.UsagePage, _ = intProperty(dev, "PrimaryUsagePage")
	in.Usage, _ = intProperty(dev, "PrimaryUsage")
	in.LocationID, _ = intProperty(dev, "LocationID")
	in.MaxInput, _ = intProperty(dev, "MaxInputReportSize")
	in.MaxOutput, _ = intProperty(dev, "MaxOutputReportSize")
	in.MaxFeature, _ = intProperty(dev, "MaxFeatureReportSize")
	in.Version, _ = intProperty(dev, "VersionNumber")
	in.Product = stringProperty(dev, "Product")
	in.Serial = stringProperty(dev, "SerialNumber")
	in.Manufacturer = stringProperty(dev, "Manufacturer")
	return in
}

// Event is a change of the set of devices.
type Event struct {
	Added  bool
	Device *Device
}

// Filter selects the interfaces a Manager reports.
type Filter func(Info) bool

// Manager watches the HID interfaces of one vendor.
type Manager struct {
	ref    uintptr
	rl     uintptr
	filter Filter
	events chan Event

	mu      sync.Mutex
	devices map[uintptr]*Device
}

// managers routes IOKit callbacks to their Manager by the context value;
// purego callbacks must not carry Go pointers through C.
var (
	registryMu  sync.Mutex
	managers            = map[uintptr]*Manager{}
	devicesByID         = map[uintptr]*Device{}
	nextID      uintptr = 1
)

// NewManager starts watching the interfaces of vendor vid that filter
// accepts, on a run loop thread of its own.
//
// Parameters: vid the USB vendor ID; filter chooses among its interfaces
// (nil accepts all).
// Returns: the manager, whose Events channel tells of arrivals and
// departures, or an error when IOKit can't be loaded.
func NewManager(vid int, filter Filter) (*Manager, error) {
	if err := load(); err != nil {
		return nil, err
	}
	m := &Manager{filter: filter, events: make(chan Event, 32), devices: map[uintptr]*Device{}}
	ready := make(chan error, 1)
	go m.run(vid, ready)
	if err := <-ready; err != nil {
		return nil, err
	}
	return m, nil
}

// run owns the IOHIDManager: it creates it, schedules it on this thread's
// run loop and runs the loop forever.
//
// Parameters: vid the vendor ID to match; ready receives the setup's result.
func (m *Manager) run(vid int, ready chan<- error) {
	// The run loop belongs to this OS thread; Go must not move us off it.
	runtime.LockOSThread()
	m.ref = ioHIDManagerCreate(0, kIOHIDOptionsTypeNone)
	if m.ref == 0 {
		ready <- errors.New("IOHIDManagerCreate returned NULL")
		return
	}
	dict := cfDictionaryCreateMutable(0, 0, kCFTypeDictionaryKeyCBs, kCFTypeDictionaryValueCBs)
	key, val := cfString("VendorID"), cfInt(int32(vid))
	cfDictionarySetValue(dict, key, val)
	cfRelease(key)
	cfRelease(val)
	ioHIDManagerSetDeviceMatching(m.ref, dict)
	cfRelease(dict)

	registryMu.Lock()
	ctx := nextID
	nextID++
	managers[ctx] = m
	registryMu.Unlock()

	m.rl = cfRunLoopGetCurrent()
	ioHIDManagerRegisterDeviceMatchingCB(m.ref, matchCB, ctx)
	ioHIDManagerRegisterDeviceRemovalCB(m.ref, removeCB, ctx)
	ioHIDManagerScheduleWithRunLoop(m.ref, m.rl, kCFRunLoopDefaultMode)
	ready <- nil
	// Matching callbacks for the devices already present fire from here.
	cfRunLoopRun()
}

// Events returns the channel of arrivals and departures. It is buffered;
// a slow reader loses no events but blocks the HID thread.
//
// Returns: the channel.
func (m *Manager) Events() <-chan Event { return m.events }

// Devices returns the interfaces present now.
//
// Returns: the devices, in no order.
func (m *Manager) Devices() []*Device {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*Device, 0, len(m.devices))
	for _, d := range m.devices {
		out = append(out, d)
	}
	return out
}

// managerFor finds the manager of a callback's context.
//
// Parameters: ctx the context value given to IOKit.
// Returns: the manager, nil when unknown.
func managerFor(ctx uintptr) *Manager {
	registryMu.Lock()
	defer registryMu.Unlock()
	return managers[ctx]
}

// onDeviceMatched is IOKit's matching callback: a device arrived.
//
// Parameters: ctx the manager's context; result, sender unused; dev the
// IOHIDDeviceRef.
func onDeviceMatched(ctx, result, sender, dev uintptr) {
	m := managerFor(ctx)
	if m == nil || dev == 0 {
		return
	}
	info := infoOf(dev)
	if m.filter != nil && !m.filter(info) {
		return
	}
	cfRetain(dev)
	d := &Device{ref: dev, Info: info, mgr: m}
	m.mu.Lock()
	m.devices[dev] = d
	m.mu.Unlock()
	m.events <- Event{Added: true, Device: d}
}

// onDeviceRemoved is IOKit's removal callback: a device left.
//
// Parameters: ctx the manager's context; result, sender unused; dev the
// IOHIDDeviceRef.
func onDeviceRemoved(ctx, result, sender, dev uintptr) {
	m := managerFor(ctx)
	if m == nil {
		return
	}
	m.mu.Lock()
	d, ok := m.devices[dev]
	delete(m.devices, dev)
	m.mu.Unlock()
	if !ok {
		return
	}
	d.markGone()
	m.events <- Event{Added: false, Device: d}
}

// onInputReport is IOKit's input report callback.
//
// Parameters: ctx the device's context; result the IOReturn; sender the
// device; typ the report type; id the report ID; report and length the bytes.
func onInputReport(ctx, result, sender, typ, id uintptr, report *byte, length uintptr) {
	registryMu.Lock()
	d := devicesByID[ctx]
	registryMu.Unlock()
	if d == nil || int32(result) != kIOReturnSuccess || report == nil {
		return
	}
	n := int(length)
	if n <= 0 || n > inputBufferSize {
		return
	}
	data := make([]byte, n)
	copy(data, unsafe.Slice(report, n))
	tracef("input %d % X", byte(id), data)
	d.deliver(byte(id), data)
}

// Device is one HID interface.
type Device struct {
	ref  uintptr
	Info Info
	mgr  *Manager

	mu      sync.Mutex
	open    bool
	gone    bool
	ctx     uintptr
	inBuf   unsafe.Pointer
	onInput func(id byte, data []byte)
}

// String names the interface for logs.
//
// Returns: product, IDs and usage.
func (d *Device) String() string {
	return fmt.Sprintf("%s [%04X:%04X usage %04X:%04X loc %08X]", d.Info.Product, d.Info.VendorID, d.Info.ProductID, d.Info.UsagePage, d.Info.Usage, d.Info.LocationID)
}

// markGone records that the device was unplugged.
func (d *Device) markGone() {
	d.mu.Lock()
	d.gone = true
	d.open = false
	d.mu.Unlock()
}

// Gone reports whether the device was unplugged.
//
// Returns: true after its removal.
func (d *Device) Gone() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.gone
}

// deliver hands an input report to the device's handler.
//
// Parameters: id the report ID; data the report's bytes.
func (d *Device) deliver(id byte, data []byte) {
	d.mu.Lock()
	h := d.onInput
	d.mu.Unlock()
	if h != nil {
		h(id, data)
	}
}

// Open opens the interface without seizing it, and routes its input
// reports to onInput when it isn't nil.
//
// Parameters: onInput receives each input report on the HID thread; it
// must return quickly.
// Returns: nil, ErrNotPermitted (wrapped) when macOS wants Input
// Monitoring, or another IOKit error.
func (d *Device) Open(onInput func(id byte, data []byte)) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.gone {
		return fmt.Errorf("open %s: device was unplugged", d)
	}
	if d.open {
		d.onInput = onInput
		return nil
	}
	r := ioHIDDeviceOpen(d.ref, kIOHIDOptionsTypeNone)
	tracef("open %s -> 0x%08X", d, uint32(r))
	if err := ioErr("IOHIDDeviceOpen", r); err != nil {
		return fmt.Errorf("open %s: %w", d, err)
	}
	d.open = true
	d.onInput = onInput
	if d.ctx == 0 {
		// IOKit keeps writing into this buffer after the call returns, so
		// it lives in C memory, which Go's collector never moves or frees.
		d.inBuf = libcMalloc(inputBufferSize)
		registryMu.Lock()
		d.ctx = nextID
		nextID++
		devicesByID[d.ctx] = d
		registryMu.Unlock()
		ioHIDDeviceRegisterInputReportCB(d.ref, d.inBuf, inputBufferSize, inputCB, d.ctx)
		ioHIDDeviceScheduleWithRunLoop(d.ref, d.mgr.rl, kCFRunLoopDefaultMode)
		cfRunLoopWakeUp(d.mgr.rl)
	}
	return nil
}

// Close closes the interface; input reports stop.
//
// Returns: an error when IOKit refuses.
func (d *Device) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.onInput = nil
	if !d.open || d.gone {
		d.open = false
		return nil
	}
	d.open = false
	return ioErr("IOHIDDeviceClose", ioHIDDeviceClose(d.ref, kIOHIDOptionsTypeNone))
}

// SetOutputReport sends output report id with data (without the ID).
//
// Parameters: id the report ID; data the payload, padded to size with zeros.
// size the report's payload size.
// Returns: an IOKit error, or nil.
func (d *Device) SetOutputReport(id byte, data []byte, size int) error {
	if len(data) > size {
		return fmt.Errorf("output report %d: %d bytes exceed its size %d", id, len(data), size)
	}
	// IOKit wants the report ID first for numbered reports, as hidapi sends.
	buf := make([]byte, size+1)
	buf[0] = id
	copy(buf[1:], data)
	r := ioHIDDeviceSetReport(d.ref, kIOHIDReportTypeOutput, int(id), unsafe.Pointer(&buf[0]), len(buf))
	runtime.KeepAlive(buf)
	tracef("set  out %d % X -> 0x%08X", id, buf, uint32(r))
	if err := ioErr("IOHIDDeviceSetReport", r); err != nil {
		return fmt.Errorf("set output report %d on %s: %w", id, d, err)
	}
	return nil
}

// GetFeatureReport reads feature report id.
//
// Parameters: id the report ID; size its payload size.
// Returns: the bytes IOKit gave (which may start with the ID), or an error.
func (d *Device) GetFeatureReport(id byte, size int) ([]byte, error) {
	buf := make([]byte, size+1)
	buf[0] = id
	n := len(buf)
	r := ioHIDDeviceGetReport(d.ref, kIOHIDReportTypeFeature, int(id), unsafe.Pointer(&buf[0]), &n)
	runtime.KeepAlive(buf)
	tracef("get feat %d % X (n %d) -> 0x%08X", id, buf[:max(0, min(n, len(buf)))], n, uint32(r))
	if err := ioErr("IOHIDDeviceGetReport", r); err != nil {
		return nil, fmt.Errorf("get feature report %d on %s: %w", id, d, err)
	}
	if n < 0 || n > len(buf) {
		return nil, fmt.Errorf("get feature report %d on %s: IOKit returned length %d", id, d, n)
	}
	return buf[:n], nil
}

// trace is whether AHUB_TRACE asks for a log of every report.
var trace = os.Getenv("AHUB_TRACE") != ""

// Tracef logs one line when AHUB_TRACE asks for a trace, for other
// packages that take part in the exchange.
//
// Parameters: format and args the line.
func Tracef(format string, args ...any) { tracef(format, args...) }

// tracef logs one report exchange when tracing.
//
// Parameters: format and args the line.
func tracef(format string, args ...any) {
	if trace {
		log.Printf("%s hid "+format, append([]any{time.Now().Format("15:04:05.000")}, args...)...)
	}
}

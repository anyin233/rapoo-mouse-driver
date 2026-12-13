//go:build darwin

// Command rapooctl inspects a Rapoo VT2 MAX from the terminal. It only
// reads: it never writes the mouse's memory.
//
//	rapooctl list           list the mouse's HID interfaces (no permission needed)
//	rapooctl info           firmware, configurations and settings of the active one
//	rapooctl read ADDR N    hex dump of N bytes of EEPROM at ADDR (0x… or decimal)
//	rapooctl watch          print the live status reports (Ctrl-C to stop)
//
// Reading needs Input Monitoring for the program that runs rapooctl (the
// terminal), in System Settings › Privacy & Security.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"time"

	"github.com/anyin233/rapoo-mouse-driver/internal/device"
	"github.com/anyin233/rapoo-mouse-driver/internal/hid"
	"github.com/anyin233/rapoo-mouse-driver/internal/proto"
)

// main dispatches the subcommand.
func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "list":
		err = list()
	case "info":
		err = info()
	case "read":
		err = read(os.Args[2:])
	case "watch":
		err = watch()
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "rapooctl:", err)
		if errors.Is(err, hid.ErrNotPermitted) {
			fmt.Fprintln(os.Stderr, "Grant Input Monitoring to your terminal in System Settings › Privacy & Security, then try again.")
		}
		if errors.Is(err, hid.ErrExclusive) {
			fmt.Fprintln(os.Stderr, "Another program (often Karabiner-Elements) has seized the mouse; stop it from modifying the Rapoo device, then try again.")
		}
		os.Exit(1)
	}
}

// usage prints the commands and exits.
func usage() {
	fmt.Fprintln(os.Stderr, "usage: rapooctl list | info | read ADDR N | watch")
	os.Exit(2)
}

// connect starts the service and waits for the link.
//
// Parameters: status receives live reports (may be nil).
// Returns: the open link, or why there is none.
func connect(status func(proto.UserData)) (*device.Service, *device.Link, error) {
	type result struct {
		l   *device.Link
		err error
	}
	ch := make(chan result, 4)
	svc, err := device.Start(device.Handlers{
		Link: func(l *device.Link, err error) {
			select {
			case ch <- result{l, err}:
			default:
			}
		},
		Status: status,
	})
	if err != nil {
		return nil, nil, err
	}
	select {
	case r := <-ch:
		if r.err != nil {
			return svc, nil, r.err
		}
		if r.l == nil {
			return svc, nil, errors.New("the mouse went away")
		}
		return svc, r.l, nil
	case <-time.After(3 * time.Second):
		return svc, nil, errors.New("no VT2 MAX found (VID 24AE, PID 4623 or 1423)")
	}
}

// list prints every interface of the vendor.
//
// Returns: an error when IOKit can't be reached.
func list() error {
	mgr, err := hid.NewManager(device.VendorID, nil)
	if err != nil {
		return err
	}
	time.Sleep(500 * time.Millisecond) // matching callbacks arrive on the HID thread
	for _, d := range mgr.Devices() {
		in := d.Info
		fmt.Printf("%04X:%04X usage %04X:%04X in/out/feature %d/%d/%d loc %08X ver %d %q serial %q\n",
			in.VendorID, in.ProductID, in.UsagePage, in.Usage, in.MaxInput, in.MaxOutput, in.MaxFeature,
			in.LocationID, in.Version, in.Product, in.Serial)
	}
	return nil
}

// info prints what the mouse holds.
//
// Returns: the first error.
func info() error {
	_, l, err := connect(nil)
	if err != nil {
		return err
	}
	m := l.Mouse
	fmt.Println("link:", l.Describe(), l.Dev)
	fw, err := m.Firmware()
	if err != nil {
		return err
	}
	fmt.Printf("firmware: mouse USB %s (chip %d), main %s (chip %d)\n", fw.MouseUSB, fw.MouseUSB.ChipID, fw.MouseMain, fw.MouseMain.ChipID)
	if fw.HasReceiver {
		fmt.Printf("receiver: USB %s, main %s\n", fw.ReceiverUSB, fw.ReceiverMain)
	}
	cur, err := m.CurrentConfig()
	if err != nil {
		return err
	}
	names, err := m.ConfigNames()
	if err != nil {
		return err
	}
	for i, n := range names {
		mark := " "
		if i == cur {
			mark = "*"
		}
		fmt.Printf("config %s%d %q\n", mark, i, n)
	}
	snap, err := m.Snapshot(cur, nil)
	if err != nil {
		return err
	}
	out, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return fmt.Errorf("format snapshot: %w", err)
	}
	fmt.Println(string(out))
	return nil
}

// read hex-dumps EEPROM.
//
// Parameters: args ADDR and N.
// Returns: an error for bad arguments or a failed read.
func read(args []string) error {
	if len(args) != 2 {
		usage()
	}
	a, err := strconv.ParseUint(args[0], 0, 32)
	if err != nil {
		return fmt.Errorf("address %q: %w", args[0], err)
	}
	n, err := strconv.Atoi(args[1])
	if err != nil || n <= 0 || n > 4096 {
		return fmt.Errorf("count %q: want 1..4096", args[1])
	}
	_, l, err := connect(nil)
	if err != nil {
		return err
	}
	for off := 0; off < n; off += 16 {
		k := min(16, n-off)
		b, err := l.Mouse.Read(proto.Addr(a)+proto.Addr(off), k)
		if err != nil {
			return err
		}
		fmt.Printf("%06X  % X\n", a+uint64(off), b)
	}
	return nil
}

// watch prints status reports until interrupted.
//
// Returns: an error when the mouse can't be opened.
func watch() error {
	_, l, err := connect(func(u proto.UserData) {
		fmt.Printf("%s %+v\n", time.Now().Format("15:04:05.000"), u)
	})
	if err != nil {
		return err
	}
	fmt.Println("watching", l.Dev, "— move, click DPI, switch profile; Ctrl-C to stop")
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	<-stop
	return nil
}

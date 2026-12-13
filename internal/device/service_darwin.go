//go:build darwin

package device

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/anyin233/rapoo-mouse-driver/internal/hid"
	"github.com/anyin233/rapoo-mouse-driver/internal/proto"
)

// USB identity of the VT2 MAX (the web manifest's hardware block).
const (
	VendorID    = 0x24AE // Rapoo
	PIDWired    = 0x4623 // the mouse itself, by cable
	PIDReceiver = 0x1423 // its 2.4 GHz receiver
)

// isConfigInterface tells the interface carrying reports 6, 7 and 8: the
// one whose primary usage is the keyboard collection (1:6), which also holds
// the vendor collections FF00:02 and FF00:0E..12.
//
// Parameters: in the interface's description.
// Returns: true for the VT2 MAX's configuration interface.
func isConfigInterface(in hid.Info) bool {
	if in.ProductID != PIDWired && in.ProductID != PIDReceiver {
		return false
	}
	return in.UsagePage == 1 && in.Usage == 6
}

// Link is the configuration interface in use and the mouse behind it.
type Link struct {
	Dev      *hid.Device
	Mouse    *Mouse
	Wireless bool
}

// Describe names the link for the UI.
//
// Returns: "有线" or "2.4G 无线" with the product name.
func (l *Link) Describe() string {
	if l.Wireless {
		return "2.4G 无线接收器"
	}
	return "USB 有线"
}

// Handlers receive the service's news. They run on the service's
// goroutines and must not block; post to the UI thread from them.
type Handlers struct {
	Link   func(l *Link, err error) // a link opened (err nil), failed, or closed (l nil)
	Status func(u proto.UserData)   // input report 7
}

// Service finds the VT2 MAX, opens its configuration interface, and
// follows it as it is plugged and unplugged.
type Service struct {
	mgr *hid.Manager
	h   Handlers

	mu   sync.Mutex
	link *Link
}

// Start watches for the mouse.
//
// Parameters: h the handlers.
// Returns: the service, or an error when IOKit can't be reached.
func Start(h Handlers) (*Service, error) {
	mgr, err := hid.NewManager(VendorID, isConfigInterface)
	if err != nil {
		return nil, fmt.Errorf("watch HID devices: %w", err)
	}
	s := &Service{mgr: mgr, h: h}
	go s.loop()
	return s, nil
}

// loop follows arrivals and departures.
func (s *Service) loop() {
	for ev := range s.mgr.Events() {
		hid.Tracef("event added=%v %s", ev.Added, ev.Device)
		if ev.Added {
			s.consider(ev.Device)
			continue
		}
		s.mu.Lock()
		lost := s.link != nil && s.link.Dev == ev.Device
		if lost {
			s.link = nil
		}
		s.mu.Unlock()
		if lost {
			s.h.Link(nil, nil)
			// The other link may still be there (cable pulled, receiver in).
			s.Retry()
		}
	}
}

// pick chooses among the present interfaces: the cable first, since the
// mouse answers there directly, else the receiver.
//
// Returns: the chosen device, nil when none is present.
func (s *Service) pick() *hid.Device {
	var best *hid.Device
	for _, d := range s.mgr.Devices() {
		if d.Gone() {
			continue
		}
		if best == nil || d.Info.ProductID == PIDWired {
			best = d
		}
	}
	return best
}

// consider opens d when no link is open, or when d is the cable and the
// open link is the receiver.
//
// Parameters: d the interface that arrived.
func (s *Service) consider(d *hid.Device) {
	s.mu.Lock()
	cur := s.link
	s.mu.Unlock()
	if cur != nil && !(cur.Wireless && d.Info.ProductID == PIDWired) {
		return
	}
	s.open(d)
}

// Retry tries to open the best present interface again, as after the
// user grants Input Monitoring.
func (s *Service) Retry() {
	hid.Tracef("retry")
	d := s.pick()
	if d == nil {
		return
	}
	s.mu.Lock()
	cur := s.link
	s.mu.Unlock()
	// Reopening the interface already in use would only make the app read
	// every setting again.
	if cur != nil && cur.Dev == d {
		return
	}
	s.open(d)
}

// open opens d and makes it the link.
//
// Parameters: d the interface to open.
func (s *Service) open(d *hid.Device) {
	wireless := d.Info.ProductID == PIDReceiver
	err := d.Open(func(id byte, data []byte) {
		if id != proto.UserDataReport || s.h.Status == nil {
			return
		}
		if u, ok := proto.ParseUserData(data); ok {
			s.h.Status(u)
		}
	})
	if err != nil {
		s.h.Link(nil, err)
		return
	}
	l := &Link{Dev: d, Mouse: New(d, wireless), Wireless: wireless}
	s.mu.Lock()
	old := s.link
	s.link = l
	s.mu.Unlock()
	if old != nil && old.Dev != d {
		if err := old.Dev.Close(); err != nil {
			log.Printf("close the previous link %s: %v", old.Dev, err)
		}
	}
	s.h.Link(l, nil)
}

// Current returns the open link.
//
// Returns: the link, nil when none is open.
func (s *Service) Current() *Link {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.link
}

// Present reports whether any VT2 MAX interface is plugged in, open or not.
//
// Returns: true when one is.
func (s *Service) Present() bool { return s.pick() != nil }

// WaitReceiver waits for the receiver's interface to come back (it
// re-enumerates while pairing) and opens it; it is Pair's Reconnect.
//
// Parameters: ctx bounds the wait.
// Returns: a Mouse over the receiver, or an error.
func (s *Service) WaitReceiver(ctx context.Context) (*Mouse, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for {
		// A failed read while the receiver is still there is only a
		// transient error (the web driver keeps polling then); and a
		// receiver that came back may already be open through its arrival
		// event. Either way the open link serves, and reopening it would
		// make the app read every setting again mid-pairing.
		if l := s.Current(); l != nil && l.Wireless && !l.Dev.Gone() {
			return l.Mouse, nil
		}
		for _, d := range s.mgr.Devices() {
			if d.Gone() || d.Info.ProductID != PIDReceiver {
				continue
			}
			s.open(d)
			if l := s.Current(); l != nil && l.Dev == d {
				return l.Mouse, nil
			}
		}
		select {
		case <-ctx.Done():
			return nil, errors.Join(errors.New("the receiver did not come back"), ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// Devices lists every VT2 MAX interface present, for diagnostics.
//
// Returns: the interfaces.
func (s *Service) Devices() []*hid.Device { return s.mgr.Devices() }

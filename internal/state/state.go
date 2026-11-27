// Package state holds what the dashboard knows about the reflector and
// tells the web pages when it changes.
package state

import (
	"bytes"
	"context"
	"log"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/jxmx/xlx-observatory/internal/callhome"
	"github.com/jxmx/xlx-observatory/internal/xlxd"
)

// OnAir is a station transmitting right now, as reported by the monitor.
type OnAir struct {
	Callsign string    `json:"callsign"`
	Module   string    `json:"module"`
	Node     string    `json:"node"`
	Since    time.Time `json:"since"`
}

// Event is sent to subscribers: "update" when the tables change, "onair"
// when someone starts or stops transmitting.
type Event struct {
	Name string
}

type State struct {
	mu sync.RWMutex

	snap     *xlxd.Snapshot
	snapErr  error
	raw      []byte
	started  time.Time // xlxd process start, zero if not running
	live     bool      // monitor is delivering
	onAir    map[string]OnAir
	lastSeen []xlxd.MonitorStation

	reflectors   []callhome.Listed
	reflectorsAt time.Time
	reflectorErr error

	subs map[chan Event]struct{}
}

func New() *State {
	return &State{onAir: map[string]OnAir{}, subs: map[chan Event]struct{}{}}
}

// View is a consistent copy of the state for rendering one page.
type View struct {
	Snap         *xlxd.Snapshot
	SnapErr      error
	Started      time.Time
	Live         bool
	OnAir        []OnAir
	Reflectors   []callhome.Listed
	ReflectorsAt time.Time
	ReflectorErr error
}

func (s *State) View() View {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v := View{
		Snap: s.snap, SnapErr: s.snapErr, Started: s.started, Live: s.live,
		Reflectors: s.reflectors, ReflectorsAt: s.reflectorsAt, ReflectorErr: s.reflectorErr,
	}
	for _, o := range s.onAir {
		v.OnAir = append(v.OnAir, o)
	}
	sort.Slice(v.OnAir, func(i, j int) bool { return v.OnAir[i].Since.Before(v.OnAir[j].Since) })
	return v
}

// Subscribe returns a channel of events; call the returned func to stop.
func (s *State) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 8)
	s.mu.Lock()
	s.subs[ch] = struct{}{}
	s.mu.Unlock()
	return ch, func() {
		s.mu.Lock()
		delete(s.subs, ch)
		s.mu.Unlock()
	}
}

// publish must be called with s.mu held.
func (s *State) publish(name string) {
	for ch := range s.subs {
		select {
		case ch <- Event{Name: name}:
		default: // slow client: it will catch up on the next event
		}
	}
}

// WatchXML re-reads the status file whenever it changes, and the xlxd
// start time, until ctx ends.
func (s *State) WatchXML(ctx context.Context, xmlPath, pidPath string) {
	var lastMod time.Time
	var lastSize int64 = -1
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		s.checkStart(pidPath)
		fi, err := os.Stat(xmlPath)
		switch {
		case err != nil:
			s.setSnapErr(err)
		case !fi.ModTime().Equal(lastMod) || fi.Size() != lastSize:
			lastMod, lastSize = fi.ModTime(), fi.Size()
			s.readXML(xmlPath)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *State) readXML(path string) {
	b, err := os.ReadFile(path)
	if err != nil {
		s.setSnapErr(err)
		return
	}
	// xlxd truncates and rewrites the file, so a read can land on an
	// empty or half-written file: keep the last good reading.
	snap, err := xlxd.ParseXML(b, time.Local)
	if err != nil {
		if s.hasSnap() {
			return
		}
		s.setSnapErr(err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if bytes.Equal(b, s.raw) && s.snapErr == nil {
		return
	}
	s.snap, s.snapErr, s.raw = snap, nil, b
	s.publish("update")
}

func (s *State) hasSnap() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snap != nil
}

func (s *State) setSnapErr(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.snapErr != nil && s.snapErr.Error() == err.Error() {
		return
	}
	log.Printf("status file: %v", err)
	s.snapErr = err
	s.publish("update")
}

func (s *State) checkStart(pidPath string) {
	t, _ := xlxd.StartTime(pidPath)
	s.mu.Lock()
	defer s.mu.Unlock()
	if !t.Equal(s.started) {
		s.started = t
		s.publish("update")
	}
}

// Monitor handles one message from xlxd's JSON monitor.
func (s *State) Monitor(ev xlxd.MonitorEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case ev.Stations != nil:
		s.lastSeen = ev.Stations
	case ev.OnAir != "":
		o := OnAir{Callsign: ev.OnAir, Since: time.Now()}
		// xlxd sends the station table just before "onair", most
		// recent first, so the module and node come from there.
		for _, st := range s.lastSeen {
			if st.Callsign == ev.OnAir {
				o.Module, o.Node = st.Module, st.Node
				break
			}
		}
		s.onAir[ev.OnAir] = o
		s.publish("onair")
	case ev.OffAir != "":
		if _, ok := s.onAir[ev.OffAir]; ok {
			delete(s.onAir, ev.OffAir)
			s.publish("onair")
		}
	}
}

// SetLive records whether the monitor is delivering. When it stops, who
// is on the air is unknown, so the list is cleared.
func (s *State) SetLive(live bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.live == live {
		return
	}
	s.live = live
	if !live && len(s.onAir) > 0 {
		s.onAir = map[string]OnAir{}
	}
	s.publish("onair")
}

// SetReflectors stores a fetch of the directory's reflector list. On an
// error the previous list is kept.
func (s *State) SetReflectors(list []callhome.Listed, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reflectorErr = err
	if err == nil {
		sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
		s.reflectors, s.reflectorsAt = list, time.Now()
	}
	s.publish("update")
}

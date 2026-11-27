package xlxd

import (
	"context"
	"encoding/json"
	"log"
	"net"
	"strings"
	"time"
)

// MonitorEvent is one message from xlxd's JSON monitor. Exactly one of
// the fields is set.
type MonitorEvent struct {
	OnAir    string           // callsign that started transmitting
	OffAir   string           // callsign that stopped
	Stations []MonitorStation // last-heard table, most recent first
	Nodes    bool             // node table changed
}

type MonitorStation struct {
	Callsign string `json:"callsign"`
	Node     string `json:"node"`
	Module   string `json:"module"`
}

// helloEvery is how often the monitor re-registers. xlxd keeps a single
// listener and sends nothing while idle, so a periodic "hello" is how we
// find our way back after xlxd restarts. Each hello also re-sends the
// tables, which is cheap.
const helloEvery = 60 * time.Second

// RunMonitor connects to xlxd's JSON monitor at addr and calls fn for each
// message until ctx ends. It reconnects by itself. alive is called with
// true when messages arrive and false when the monitor goes quiet for more
// than two hello periods.
//
// xlxd serves one monitor listener at a time: whoever said hello last.
func RunMonitor(ctx context.Context, addr string, fn func(MonitorEvent), alive func(bool)) {
	for ctx.Err() == nil {
		if err := monitorOnce(ctx, addr, fn, alive); err != nil && ctx.Err() == nil {
			log.Printf("monitor %s: %v", addr, err)
		}
		alive(false)
		select {
		case <-ctx.Done():
		case <-time.After(10 * time.Second):
		}
	}
}

func monitorOnce(ctx context.Context, addr string, fn func(MonitorEvent), alive func(bool)) error {
	raddr, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return err
	}
	conn, err := net.DialUDP("udp", nil, raddr)
	if err != nil {
		return err
	}
	defer conn.Close()
	defer conn.Write([]byte("bye"))

	go func() {
		<-ctx.Done()
		conn.SetReadDeadline(time.Now())
	}()

	hello := func() error { _, err := conn.Write([]byte("hello")); return err }
	if err := hello(); err != nil {
		return err
	}
	lastHello, lastMsg := time.Now(), time.Time{}
	buf := make([]byte, 64*1024)
	for ctx.Err() == nil {
		conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		n, err := conn.Read(buf)
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				// nothing to read; fall through to the hello timer
			} else if strings.Contains(err.Error(), "connection refused") {
				// xlxd isn't listening (yet): keep saying hello
			} else if ctx.Err() == nil {
				return err
			}
		} else {
			lastMsg = time.Now()
			alive(true)
			if ev, ok := parseMonitor(buf[:n]); ok {
				fn(ev)
			}
		}
		// Until xlxd answers, keep asking every few seconds.
		every := helloEvery
		if lastMsg.IsZero() {
			every = 5 * time.Second
		}
		if time.Since(lastHello) >= every {
			if err := hello(); err != nil {
				return err
			}
			lastHello = time.Now()
		}
		if !lastMsg.IsZero() && time.Since(lastMsg) > 2*helloEvery+10*time.Second {
			alive(false)
			lastMsg = time.Time{}
		}
	}
	return nil
}

func parseMonitor(b []byte) (MonitorEvent, bool) {
	var m struct {
		OnAir    *string          `json:"onair"`
		OffAir   *string          `json:"offair"`
		Stations []MonitorStation `json:"stations"`
		Nodes    json.RawMessage  `json:"nodes"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return MonitorEvent{}, false
	}
	switch {
	case m.OnAir != nil:
		return MonitorEvent{OnAir: strings.TrimSpace(*m.OnAir)}, true
	case m.OffAir != nil:
		return MonitorEvent{OffAir: strings.TrimSpace(*m.OffAir)}, true
	case m.Stations != nil:
		for i := range m.Stations {
			m.Stations[i].Callsign = strings.TrimSpace(m.Stations[i].Callsign)
			m.Stations[i].Node = NodeName(m.Stations[i].Node)
			m.Stations[i].Module = strings.TrimSpace(m.Stations[i].Module)
		}
		return MonitorEvent{Stations: m.Stations}, true
	case m.Nodes != nil:
		return MonitorEvent{Nodes: true}, true
	}
	return MonitorEvent{}, false
}

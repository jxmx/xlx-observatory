package xlxd

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseXML(t *testing.T) {
	b, err := os.ReadFile("testdata/xlxd.xml")
	if err != nil {
		t.Fatal(err)
	}
	s, err := ParseXML(b, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if s.Reflector != "XLX330" || s.Version != "2.7.0" {
		t.Fatalf("reflector %q version %q", s.Reflector, s.Version)
	}
	if len(s.Nodes) != 2 {
		t.Fatalf("nodes: %+v", s.Nodes)
	}
	n := s.Nodes[1]
	if n.Callsign != "W8WKY" || n.Suffix != "B" || n.LinkedModule != "A" || n.Protocol != "DCS" || n.IP != "203.0.113.5" {
		t.Errorf("node: %+v", n)
	}
	if want := time.Date(2026, 11, 7, 3, 42, 20, 0, time.UTC); !n.ConnectTime.Equal(want) {
		t.Errorf("space-padded day: got %v, want %v", n.ConnectTime, want)
	}

	// N8EI twice (only the latest counts) and "AB" (too short) are dropped.
	if len(s.Stations) != 2 {
		t.Fatalf("stations: %+v", s.Stations)
	}
	st := s.Stations[0]
	if st.Callsign != "N8EI" || st.Suffix != "ID51" || st.ViaNode != "W8WKY-B" || st.Module != "A" || st.ViaPeer != "XLX330" {
		t.Errorf("station: %+v", st)
	}
	if s.Stations[1].Callsign != "K8PJW" || s.Stations[1].ViaPeer != "XLX270" {
		t.Errorf("station 2: %+v", s.Stations[1])
	}

	if len(s.Peers) != 1 || s.Peers[0].Callsign != "XLX270" || s.Peers[0].Modules != "ACD" {
		t.Errorf("peers: %+v", s.Peers)
	}
}

func TestParseXMLEmpty(t *testing.T) {
	if _, err := ParseXML(nil, time.UTC); err == nil {
		t.Error("want an error for an empty file")
	}
}

func TestParseTimeLocal(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip("no tzdata")
	}
	got := ParseTime("Friday Fri Nov 27 03:41:27 2026", ny)
	if want := time.Date(2026, 11, 27, 8, 41, 27, 0, time.UTC); !got.Equal(want) {
		t.Errorf("got %v, want %v", got.UTC(), want)
	}
	if !ParseTime("garbage", ny).IsZero() {
		t.Error("garbage should be zero")
	}
}

func TestParseMonitor(t *testing.T) {
	ev, ok := parseMonitor([]byte(`{"onair":"N8EI"}`))
	if !ok || ev.OnAir != "N8EI" {
		t.Errorf("onair: %+v", ev)
	}
	ev, ok = parseMonitor([]byte(`{"offair":"N8EI"}`))
	if !ok || ev.OffAir != "N8EI" {
		t.Errorf("offair: %+v", ev)
	}
	ev, ok = parseMonitor([]byte(`{"stations":[{"callsign":"N8EI","node":"W8WKY  B","module":"A","time":"Friday Fri Nov 27 03:45:00 2026"}]}`))
	if !ok || len(ev.Stations) != 1 || ev.Stations[0].Module != "A" || ev.Stations[0].Node != "W8WKY-B" {
		t.Errorf("stations: %+v", ev)
	}
	ev, ok = parseMonitor([]byte(`{"nodes":[]}`))
	if !ok || !ev.Nodes {
		t.Errorf("nodes: %+v", ev)
	}
	if _, ok := parseMonitor([]byte(`{"reflector":"XLX330","modules":["A"]}`)); ok {
		t.Error("reflector object should be ignored")
	}
}

func TestProcStartTime(t *testing.T) {
	proc := t.TempDir()
	os.WriteFile(filepath.Join(proc, "stat"), []byte("cpu 1 2 3\nbtime 1764200000\n"), 0o644)
	os.MkdirAll(filepath.Join(proc, "42"), 0o755)
	// starttime (field 22) = 1500 ticks = 15 s after boot
	stat := "42 (xlxd) S 1 42 42 0 -1 4194624 1 0 0 0 1 1 0 0 20 0 6 0 1500 1000 100"
	os.WriteFile(filepath.Join(proc, "42", "stat"), []byte(stat), 0o644)
	got, err := procStartTime(proc, 42)
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Unix(1764200015, 0); !got.Equal(want) {
		t.Errorf("got %v, want %v", got, want)
	}

	os.MkdirAll(filepath.Join(proc, "43"), 0o755)
	os.WriteFile(filepath.Join(proc, "43", "stat"), []byte("43 (bash) S"+stat[len("42 (xlxd) S"):]), 0o644)
	if _, err := procStartTime(proc, 43); err == nil {
		t.Error("a pid that isn't xlxd should fail")
	}
}

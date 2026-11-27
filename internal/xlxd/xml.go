// Package xlxd reads what xlxd publishes about itself: the status XML
// file, the JSON monitor on UDP, and its process start time.
package xlxd

import (
	"errors"
	"regexp"
	"strings"
	"time"
)

// Node is a client linked to the reflector: a repeater, hotspot or dongle.
type Node struct {
	Callsign     string // without the module letter, e.g. W8WKY
	Suffix       string // module letter of the node, e.g. B
	IP           string
	LinkedModule string // reflector module, A-Z
	Protocol     string
	ConnectTime  time.Time
	LastHeard    time.Time
}

// Station is a user heard on the reflector.
type Station struct {
	Callsign  string // e.g. N8EI
	Suffix    string // D-Star suffix after " / ", e.g. ID51
	ViaNode   string
	ViaPeer   string
	Module    string
	LastHeard time.Time
}

// Peer is another reflector linked to this one.
type Peer struct {
	Callsign    string
	IP          string
	Modules     string // shared modules, e.g. ACD
	Protocol    string
	ConnectTime time.Time
	LastHeard   time.Time
}

// Snapshot is one reading of the status XML.
type Snapshot struct {
	Reflector string // e.g. XLX330
	Version   string
	Nodes     []Node
	Stations  []Station
	Peers     []Peer
}

// xlxd writes times with strftime "%A %c" in the server's local time,
// e.g. "Friday Fri Nov 27 03:41:27 2026" ("Nov  7" for single digits).
const timeLayout = "Monday Mon Jan _2 15:04:05 2006"

// ParseTime reads an xlxd timestamp in loc. A time it can't read is zero.
func ParseTime(s string, loc *time.Location) time.Time {
	t, err := time.ParseInLocation(timeLayout, strings.TrimSpace(s), loc)
	if err != nil {
		return time.Time{}
	}
	return t
}

var reflectorTag = regexp.MustCompile(`<(XLX[A-Za-z0-9]{3}) *linked nodes>`)

// ParseXML reads xlxd's status file. It isn't well-formed XML (tags like
// "<XLX330  linked nodes>" and "<Via node>"), so it is read the same
// forgiving way the PHP dashboard did: by matching open and close tags.
func ParseXML(b []byte, loc *time.Location) (*Snapshot, error) {
	s := string(b)
	m := reflectorTag.FindStringSubmatch(s)
	if m == nil {
		return nil, errors.New("no <XLXnnn linked nodes> section")
	}
	snap := &Snapshot{Reflector: m[1], Version: element(s, "Version")}

	// xlxd pads the callsign to 8 characters before "linked ...".
	section := func(name string) string {
		re := regexp.MustCompile(`<` + m[1] + ` *` + name + `>([\s\S]*?)</` + m[1] + ` *` + name + `>`)
		if mm := re.FindStringSubmatch(s); mm != nil {
			return mm[1]
		}
		return ""
	}

	for _, e := range elements(section("linked nodes"), "NODE") {
		cs, suffix := splitNodeCallsign(element(e, "Callsign"))
		snap.Nodes = append(snap.Nodes, Node{
			Callsign:     cs,
			Suffix:       suffix,
			IP:           element(e, "IP"),
			LinkedModule: strings.TrimSpace(element(e, "LinkedModule")),
			Protocol:     element(e, "Protocol"),
			ConnectTime:  ParseTime(element(e, "ConnectTime"), loc),
			LastHeard:    ParseTime(element(e, "LastHeardTime"), loc),
		})
	}

	seen := map[string]bool{}
	for _, e := range elements(section("heard users"), "STATION") {
		cs, suffix := splitStationCallsign(element(e, "Callsign"))
		// Same rules as the PHP dashboard: one row per callsign (xlxd
		// lists the most recent first) and nothing too short to be one.
		if len(cs) <= 3 || seen[cs] {
			continue
		}
		seen[cs] = true
		snap.Stations = append(snap.Stations, Station{
			Callsign:  cs,
			Suffix:    suffix,
			ViaNode:   NodeName(element(e, "Via node")),
			ViaPeer:   strings.TrimSpace(element(e, "Via peer")),
			Module:    strings.TrimSpace(element(e, "On module")),
			LastHeard: ParseTime(element(e, "LastHeardTime"), loc),
		})
	}

	for _, e := range elements(section("linked peers"), "PEER") {
		snap.Peers = append(snap.Peers, Peer{
			Callsign:    strings.TrimSpace(element(e, "Callsign")),
			IP:          element(e, "IP"),
			Modules:     strings.TrimSpace(element(e, "LinkedModule")),
			Protocol:    element(e, "Protocol"),
			ConnectTime: ParseTime(element(e, "ConnectTime"), loc),
			LastHeard:   ParseTime(element(e, "LastHeardTime"), loc),
		})
	}
	return snap, nil
}

// element returns the text of the first <name>...</name> in s, trimmed.
func element(s, name string) string {
	open, close := "<"+name+">", "</"+name+">"
	i := strings.Index(s, open)
	if i < 0 {
		return ""
	}
	rest := s[i+len(open):]
	j := strings.Index(rest, close)
	if j < 0 {
		return ""
	}
	return strings.TrimSpace(rest[:j])
}

// elements returns the bodies of every <name>...</name> in s.
func elements(s, name string) []string {
	open, close := "<"+name+">", "</"+name+">"
	var out []string
	for {
		i := strings.Index(s, open)
		if i < 0 {
			return out
		}
		s = s[i+len(open):]
		j := strings.Index(s, close)
		if j < 0 {
			return out
		}
		out = append(out, s[:j])
		s = s[j+len(close):]
	}
}

// splitNodeCallsign splits "W8WKY   B" into "W8WKY" and "B".
func splitNodeCallsign(s string) (string, string) {
	f := strings.Fields(s)
	switch len(f) {
	case 0:
		return "", ""
	case 1:
		return f[0], ""
	}
	return f[0], strings.Join(f[1:], "")
}

// NodeName writes a node callsign as xlxd's pages and APRS do:
// "W8WKY   B" becomes "W8WKY-B".
func NodeName(s string) string {
	cs, suffix := splitNodeCallsign(s)
	if suffix == "" {
		return cs
	}
	return cs + "-" + suffix
}

// splitStationCallsign splits "N8EI     / ID51" into "N8EI" and "ID51".
func splitStationCallsign(s string) (string, string) {
	cs, suffix, _ := strings.Cut(s, " / ")
	f := strings.Fields(cs)
	if len(f) == 0 {
		return "", strings.TrimSpace(suffix)
	}
	return f[0], strings.TrimSpace(suffix)
}

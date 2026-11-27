// Package web serves the dashboard pages and the live update stream.
package web

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jxmx/xlx-observatory/internal/callhome"
	"github.com/jxmx/xlx-observatory/internal/config"
	"github.com/jxmx/xlx-observatory/internal/flags"
	"github.com/jxmx/xlx-observatory/internal/state"
	"github.com/jxmx/xlx-observatory/internal/xlxd"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

type Server struct {
	cfg     *config.Config
	st      *state.State
	version string
	pages   map[string]*template.Template
	mux     *http.ServeMux
}

func New(cfg *config.Config, st *state.State, version string) (*Server, error) {
	s := &Server{cfg: cfg, st: st, version: version, pages: map[string]*template.Template{}, mux: http.NewServeMux()}
	for _, p := range []string{"users", "repeaters", "peers", "modules", "reflectors"} {
		t, err := template.New("").Funcs(s.funcs()).ParseFS(templateFS, "templates/layout.html", "templates/"+p+".html")
		if err != nil {
			return nil, err
		}
		s.pages[p] = t
	}
	static, _ := fs.Sub(staticFS, "static")
	files := http.FileServerFS(static)
	s.mux.Handle("GET /static/", http.StripPrefix("/static/", cacheFor(24*time.Hour, files)))
	s.mux.HandleFunc("GET /{$}", s.users)
	s.mux.HandleFunc("GET /repeaters", s.repeaters)
	s.mux.HandleFunc("GET /peers", s.peers)
	s.mux.HandleFunc("GET /modules", s.modules)
	s.mux.HandleFunc("GET /reflectors", s.reflectors)
	s.mux.HandleFunc("GET /events", s.events)
	s.mux.HandleFunc("GET /robots.txt", robots)
	s.mux.HandleFunc("GET /logo", s.serveLogo)
	return s, nil
}

// robots lets search engines index the front page, so the reflector can
// be found by name, and keeps them out of everything else: the other
// pages and filtered views are lists of callsigns that change by the
// minute. /static/ stays open so the front page renders for them.
func robots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	fmt.Fprint(w, "User-agent: *\nAllow: /$\nAllow: /static/\nDisallow: /\n")
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
	s.mux.ServeHTTP(w, r)
}

func cacheFor(d time.Duration, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age="+strconv.Itoa(int(d.Seconds())))
		h.ServeHTTP(w, r)
	})
}

// page is what every template gets.
type page struct {
	Title      string
	Active     string
	Reflector  string
	Version    string
	Logo       string // non-empty: show the custom logo, this is its cache key
	Started    time.Time
	Live       bool
	OnAir      []state.OnAir
	NodeCount  int
	PeerCount  int
	Error      string
	CustomText string
	Contact    string
	Banner     template.HTML
	AppVersion string
	Data       any
}

func (s *Server) newPage(v state.View, active, title string) *page {
	p := &page{
		Title: title, Active: active, Reflector: "XLX reflector",
		Started: v.Started, Live: v.Live, OnAir: v.OnAir,
		CustomText: s.cfg.CustomText, Contact: s.cfg.ContactEmail, AppVersion: s.version,
		Logo: s.logoVersion(),
	}
	if v.Snap != nil {
		p.Reflector, p.Version = v.Snap.Reflector, v.Snap.Version
		p.NodeCount, p.PeerCount = len(v.Snap.Nodes), len(v.Snap.Peers)
	}
	if v.SnapErr != nil {
		p.Error = fmt.Sprintf("Can't read the reflector status from %s: %v", s.cfg.XMLPath, v.SnapErr)
	}
	return p
}

func (s *Server) render(w http.ResponseWriter, name string, p *page) {
	var buf bytes.Buffer
	if err := s.pages[name].ExecuteTemplate(&buf, "layout", p); err != nil {
		log.Printf("render %s: %v", name, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(buf.Bytes())
}

// ---------------------------------------------------------------------------
// Users / modules

type stationRow struct {
	xlxd.Station
	N     int
	OnAir bool
	Peer  string // set when heard through another reflector
}

type moduleCol struct {
	Letter string
	Name   string
	Nodes  []string
}

type usersData struct {
	Stations []stationRow
	Modules  []moduleCol
	Call     string
	Module   string
	Filtered bool
	Banner   template.HTML
}

func (s *Server) users(w http.ResponseWriter, r *http.Request) {
	v := s.st.View()
	p := s.newPage(v, "users", "Users")
	d := &usersData{Call: strings.TrimSpace(r.FormValue("call")), Module: strings.TrimSpace(r.FormValue("module"))}
	d.Filtered = d.Call != "" || d.Module != ""
	d.Banner = s.banner()
	if v.Snap != nil {
		onAir := map[string]bool{}
		for _, o := range v.OnAir {
			onAir[o.Callsign] = true
		}
		for i, st := range v.Snap.Stations {
			if !globMatch(d.Call, st.Callsign) || !moduleMatch(d.Module, st.Module) {
				continue
			}
			row := stationRow{Station: st, N: i + 1}
			if v.Live {
				row.OnAir = onAir[st.Callsign]
			} else {
				// without the monitor, the PHP dashboard's guess
				row.OnAir = i == 0 && time.Since(st.LastHeard) < time.Minute
			}
			if st.ViaPeer != "" && st.ViaPeer != v.Snap.Reflector {
				row.Peer = st.ViaPeer
			}
			d.Stations = append(d.Stations, row)
			if len(d.Stations) >= s.cfg.LastHeardLimit {
				break
			}
		}
		byModule := map[string][]string{}
		for _, n := range v.Snap.Nodes {
			if n.LinkedModule == "" {
				continue
			}
			byModule[n.LinkedModule] = append(byModule[n.LinkedModule], nodeName(n))
		}
		for m, nodes := range byModule {
			d.Modules = append(d.Modules, moduleCol{Letter: m, Name: s.cfg.ModuleNames[m], Nodes: nodes})
		}
		sort.Slice(d.Modules, func(i, j int) bool { return d.Modules[i].Letter < d.Modules[j].Letter })
	}
	p.Data = d
	s.render(w, "users", p)
}

// ---------------------------------------------------------------------------
// Repeaters / nodes

type nodeRow struct {
	xlxd.Node
	N    int
	Name string
	Band string
	IP   string
}

type repeatersData struct {
	Nodes    []nodeRow
	ShowIP   bool
	Call     string
	Protocol string
	Module   string
	Filtered bool
}

func (s *Server) repeaters(w http.ResponseWriter, r *http.Request) {
	v := s.st.View()
	p := s.newPage(v, "repeaters", "Repeaters & nodes")
	d := &repeatersData{
		ShowIP:   s.cfg.NodesIPMode != config.IPHide,
		Call:     strings.TrimSpace(r.FormValue("call")),
		Protocol: strings.TrimSpace(r.FormValue("protocol")),
		Module:   strings.TrimSpace(r.FormValue("module")),
	}
	d.Filtered = d.Call != "" || d.Protocol != "" || d.Module != ""
	if v.Snap != nil {
		for i, n := range v.Snap.Nodes {
			if !globMatch(d.Call, n.Callsign) || !moduleMatch(d.Module, n.LinkedModule) ||
				(d.Protocol != "" && !strings.EqualFold(d.Protocol, n.Protocol)) {
				continue
			}
			d.Nodes = append(d.Nodes, nodeRow{Node: n, N: i + 1, Name: nodeName(n), Band: band(n), IP: maskIP(n.IP, s.cfg.NodesIPMode, s.cfg.MaskChar)})
			if len(d.Nodes) >= s.cfg.NodesLimit {
				break
			}
		}
	}
	p.Data = d
	s.render(w, "repeaters", p)
}

// nodeName is "W8WKY-B", or "W8WKY" without a module letter.
func nodeName(n xlxd.Node) string {
	if n.Suffix == "" {
		return n.Callsign
	}
	return n.Callsign + "-" + n.Suffix
}

// band follows the PHP dashboard: links to other reflectors by prefix,
// D-Star repeater modules by suffix.
func band(n xlxd.Node) string {
	if n.Suffix != "" && len(n.Callsign) >= 3 {
		switch strings.ToUpper(n.Callsign[:3]) {
		case "REF":
			return "REF link"
		case "XRF":
			return "XRF link"
		}
	}
	switch n.Suffix {
	case "A":
		return "23 cm"
	case "B":
		return "70 cm"
	case "C":
		return "2 m"
	case "D":
		return "Dongle"
	case "G":
		return "Internet gateway"
	}
	return ""
}

func maskIP(ip string, mode config.IPMode, mask string) string {
	b := strings.Split(ip, ".")
	if len(b) != 4 {
		if mode == config.IPFull {
			return ip
		}
		return ""
	}
	keep := map[config.IPMode]int{config.IPFull: 4, config.IPLast3: 3, config.IPLast2: 2, config.IPLast1: 1}[mode]
	for i := 0; i < 4-keep; i++ {
		b[i] = mask
	}
	return strings.Join(b, ".")
}

// ---------------------------------------------------------------------------
// Peers

type peerRow struct {
	xlxd.Peer
	N            int
	DashboardURL string
	IP           string
}

type peersData struct {
	Peers  []peerRow
	ShowIP bool
}

func (s *Server) peers(w http.ResponseWriter, r *http.Request) {
	v := s.st.View()
	p := s.newPage(v, "peers", "Peers")
	d := &peersData{ShowIP: s.cfg.PeersIPMode != config.IPHide}
	urls := map[string]string{}
	for _, l := range v.Reflectors {
		urls[l.Name] = l.DashboardURL
	}
	if v.Snap != nil {
		for i, pr := range v.Snap.Peers {
			d.Peers = append(d.Peers, peerRow{Peer: pr, N: i + 1, DashboardURL: safeURL(urls[pr.Callsign]), IP: maskIP(pr.IP, s.cfg.PeersIPMode, s.cfg.MaskChar)})
			if len(d.Peers) >= s.cfg.PeersLimit {
				break
			}
		}
	}
	p.Data = d
	s.render(w, "peers", p)
}

// ---------------------------------------------------------------------------
// Modules list

type moduleRow struct {
	Letter                         string
	Name                           string
	Users                          int
	DPlus, DExtra, DCS             string
	DPlusDTMF, DExtraDTMF, DCSDTMF string
	DMR, YSF                       int
}

func (s *Server) modules(w http.ResponseWriter, r *http.Request) {
	v := s.st.View()
	p := s.newPage(v, "modules", "Modules")
	num := ""
	if v.Snap != nil && len(v.Snap.Reflector) == 6 {
		num = v.Snap.Reflector[3:]
	}
	n, numErr := strconv.Atoi(num)
	users := map[string]int{}
	if v.Snap != nil {
		for _, nd := range v.Snap.Nodes {
			users[nd.LinkedModule]++
		}
	}
	var rows []moduleRow
	for i := 1; i <= s.cfg.NumberOfModules; i++ {
		m := string(rune('A' + i - 1))
		row := moduleRow{
			Letter: m, Name: s.cfg.ModuleNames[m], Users: users[m],
			DPlus: "REF" + num + m + "L", DExtra: "XRF" + num + m + "L", DCS: "DCS" + num + m + "L",
			DMR: 4000 + i, YSF: 9 + i,
		}
		// Same DTMF codes as the PHP dashboard: only for numeric
		// reflectors, module letter for A-D, two digits after that.
		if numErr == nil {
			tail := m
			if i > 4 {
				tail = fmt.Sprintf("%02d", i)
			}
			row.DPlusDTMF = fmt.Sprintf("*%d%s", n, tail)
			row.DExtraDTMF = fmt.Sprintf("B%d%s", n, tail)
			row.DCSDTMF = fmt.Sprintf("D%d%s", n, tail)
		}
		rows = append(rows, row)
	}
	p.Data = rows
	s.render(w, "modules", p)
}

// ---------------------------------------------------------------------------
// Reflectors list

type reflectorRow struct {
	callhome.Listed
	Up           bool
	DashboardURL string
}

type reflectorsData struct {
	Rows      []reflectorRow
	UpdatedAt time.Time
	Error     string
}

func (s *Server) reflectors(w http.ResponseWriter, r *http.Request) {
	v := s.st.View()
	p := s.newPage(v, "reflectors", "Reflectors")
	d := &reflectorsData{UpdatedAt: v.ReflectorsAt}
	if v.ReflectorErr != nil {
		d.Error = "Couldn't update the reflector list: " + v.ReflectorErr.Error()
	}
	now := time.Now()
	for _, l := range v.Reflectors {
		d.Rows = append(d.Rows, reflectorRow{Listed: l, Up: l.Up(now), DashboardURL: safeURL(l.DashboardURL)})
	}
	p.Data = d
	s.render(w, "reflectors", p)
}

// ---------------------------------------------------------------------------
// Live updates: server-sent events

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no") // nginx: don't buffer the stream
	ch, stop := s.st.Subscribe()
	defer stop()

	fmt.Fprint(w, "retry: 5000\n\n")
	if err := rc.Flush(); err != nil {
		return
	}
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-ch:
			fmt.Fprintf(w, "event: %s\ndata: {}\n\n", ev.Name)
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
		}
		if err := rc.Flush(); err != nil {
			return
		}
	}
}

// ---------------------------------------------------------------------------
// helpers

// globMatch is the PHP dashboard's callsign filter: shell wildcards,
// case-insensitive, and "*x*" when no wildcard is given.
func globMatch(pattern, s string) bool {
	if pattern == "" {
		return true
	}
	if !strings.ContainsAny(pattern, "*?") {
		pattern = "*" + pattern + "*"
	}
	ok, err := path.Match(strings.ToUpper(pattern), strings.ToUpper(s))
	return err == nil && ok
}

func moduleMatch(filter, m string) bool {
	return filter == "" || strings.EqualFold(filter, m)
}

// safeURL keeps only http(s) links from the public directory.
func safeURL(u string) string {
	l := strings.ToLower(strings.TrimSpace(u))
	if strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://") {
		return strings.TrimSpace(u)
	}
	return ""
}

// banner is the admin's HTML snippet shown above the users table. It is
// read on each request, so edits show up without a restart.
// Header logo: LOGO_PATH, if it is an image and not too big. Checked on
// each page view, so a replaced file shows on the next reload.

const maxLogoBytes = 1 << 20

var logoTypes = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".svg": true}

// logo returns the logo file's details, or ok false to use the built-in mark.
func (s *Server) logo() (fi os.FileInfo, ok bool) {
	if s.cfg.LogoPath == "" || !logoTypes[strings.ToLower(path.Ext(s.cfg.LogoPath))] {
		return nil, false
	}
	fi, err := os.Stat(s.cfg.LogoPath)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxLogoBytes {
		return nil, false
	}
	return fi, true
}

// logoVersion changes when the file does, so browsers fetch the new one.
func (s *Server) logoVersion() string {
	fi, ok := s.logo()
	if !ok {
		return ""
	}
	return strconv.FormatInt(fi.ModTime().Unix(), 36) + "-" + strconv.FormatInt(fi.Size(), 36)
}

func (s *Server) serveLogo(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.logo(); !ok {
		http.NotFound(w, r)
		return
	}
	// An SVG opened on its own mustn't run scripts.
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeFile(w, r, s.cfg.LogoPath)
}

func (s *Server) banner() template.HTML {
	if s.cfg.BannerPath == "" {
		return ""
	}
	b, err := os.ReadFile(s.cfg.BannerPath)
	if err != nil {
		return ""
	}
	return template.HTML(b) // trusted: written by the admin
}

func (s *Server) funcs() template.FuncMap {
	return template.FuncMap{
		// ts renders a time for the browser to show in local time. The
		// text inside is UTC, for readers without JavaScript.
		"ts": func(t time.Time) template.HTML {
			if t.IsZero() {
				return "–"
			}
			u := t.UTC()
			return template.HTML(fmt.Sprintf(`<time datetime="%s" data-local>%s UTC</time>`,
				u.Format(time.RFC3339), u.Format("2006-01-02 15:04")))
		},
		// since renders a running duration, kept current by the browser.
		"since": func(t time.Time) template.HTML {
			if t.IsZero() {
				return "–"
			}
			return template.HTML(fmt.Sprintf(`<span data-since="%s">%s</span>`,
				t.UTC().Format(time.RFC3339), formatDuration(time.Since(t))))
		},
		"flag": func(callsign string) template.HTML {
			c, ok := flags.Lookup(callsign)
			if !ok || c.ISO == "" {
				return ""
			}
			if _, err := fs.Stat(staticFS, "static/flags/"+c.ISO+".png"); err != nil {
				return ""
			}
			n := template.HTMLEscapeString(c.Name)
			return template.HTML(fmt.Sprintf(`<img class="flag" src="static/flags/%s.png" alt="%s" title="%s" height="15">`, c.ISO, n, n))
		},
		"moduleName": func(m string) string { return s.cfg.ModuleNames[m] },
		"lower":      strings.ToLower,
	}
}

func formatDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	sec := int64(d.Seconds())
	days := sec / 86400
	return fmt.Sprintf("%dd %02d:%02d:%02d", days, sec/3600%24, sec/60%60, sec%60)
}

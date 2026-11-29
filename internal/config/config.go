// Package config reads xlx-observatory.ini.
//
// The file uses the same INI style as xlxd.ini: [Section] headers,
// KEY=VALUE lines, and # or ; comments. Section and key names are not
// case-sensitive. Anything left out keeps its default.
package config

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// IPMode controls how much of a node or peer IP address the pages show.
type IPMode string

const (
	IPFull  IPMode = "full"
	IPLast3 IPMode = "last3" // *.2.3.4
	IPLast2 IPMode = "last2" // *.*.3.4
	IPLast1 IPMode = "last1" // *.*.*.4
	IPHide  IPMode = "hide"
)

type Config struct {
	// [Server]
	Listen string

	// [Reflector]
	XMLPath       string
	PIDPath       string
	MonitorAddr   string // xlxd JSON monitor, host:port; empty disables it
	InterlinkPath string

	// [Page]
	ContactEmail    string
	CustomText      string
	BannerPath      string
	LogoPath        string
	HeaderLogoPath  string
	HeaderName      string
	CustomCSSPath   string
	NumberOfModules int
	LastHeardLimit  int
	NodesLimit      int
	PeersLimit      int
	NodesIPMode     IPMode
	PeersIPMode     IPMode
	MaskChar        string

	// [Modules]
	ModuleNames map[string]string

	// [CallingHome]
	CallHomeEnable   bool
	DashboardURL     string
	ServerURL        string
	CallHomeInterval time.Duration
	Country          string
	Comment          string
	OverrideIP       string
	HashPath         string
	ImportHashPath   string

	// [ReflectorList]
	ReflectorListInterval time.Duration
}

func Default() *Config {
	return &Config{
		Listen:                "127.0.0.1:8090",
		XMLPath:               "/var/log/xlxd.xml",
		PIDPath:               "/run/xlxd/xlxd.pid",
		MonitorAddr:           "127.0.0.1:10001",
		InterlinkPath:         "/etc/xlxd/xlxd.interlink",
		NumberOfModules:       10,
		LastHeardLimit:        40,
		NodesLimit:            100,
		PeersLimit:            100,
		NodesIPMode:           IPFull,
		PeersIPMode:           IPFull,
		MaskChar:              "*",
		CustomCSSPath:         "/etc/xlx-observatory/custom.css",
		ModuleNames:           map[string]string{},
		ServerURL:             "http://xlxapi.rlx.lu/api.php",
		CallHomeInterval:      10 * time.Minute,
		HashPath:              "/etc/xlx-observatory/callinghome.hash",
		ImportHashPath:        "/etc/xlxd/callinghome.php",
		ReflectorListInterval: 10 * time.Minute,
	}
}

// Load reads path over the defaults.
func Load(path string) (*Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	c := Default()
	sc := bufio.NewScanner(f)
	section := ""
	line := 0
	for sc.Scan() {
		line++
		s := strings.TrimSpace(sc.Text())
		if s == "" || s[0] == '#' || s[0] == ';' {
			continue
		}
		if s[0] == '[' && s[len(s)-1] == ']' {
			section = strings.ToLower(strings.TrimSpace(s[1 : len(s)-1]))
			continue
		}
		k, v, ok := strings.Cut(s, "=")
		if !ok {
			return nil, fmt.Errorf("%s:%d: expected KEY=VALUE", path, line)
		}
		k = strings.ToUpper(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		if err := c.set(section, k, v); err != nil {
			return nil, fmt.Errorf("%s:%d: %v", path, line, err)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Config) set(section, k, v string) error {
	var err error
	switch section + "." + k {
	case "server.LISTEN":
		c.Listen = v

	case "reflector.XML_PATH":
		c.XMLPath = v
	case "reflector.PID_PATH":
		c.PIDPath = v
	case "reflector.MONITOR":
		c.MonitorAddr = v
	case "reflector.INTERLINK_PATH":
		c.InterlinkPath = v

	case "page.CONTACT_EMAIL":
		c.ContactEmail = v
	case "page.CUSTOM_TEXT":
		c.CustomText = v
	case "page.BANNER_PATH":
		c.BannerPath = v
	case "page.LOGO_PATH":
		c.LogoPath = v
	case "page.HEADER_LOGO_PATH":
		c.HeaderLogoPath = v
	case "page.HEADER_NAME":
		c.HeaderName = v
	case "page.CUSTOM_CSS_PATH":
		c.CustomCSSPath = v
	case "page.NUMBER_OF_MODULES":
		c.NumberOfModules, err = intIn(v, 1, 26)
	case "page.LASTHEARD_LIMIT":
		c.LastHeardLimit, err = intIn(v, 1, 1000)
	case "page.NODES_LIMIT":
		c.NodesLimit, err = intIn(v, 1, 10000)
	case "page.PEERS_LIMIT":
		c.PeersLimit, err = intIn(v, 1, 10000)
	case "page.NODES_IP":
		c.NodesIPMode, err = ipMode(v)
	case "page.PEERS_IP":
		c.PeersIPMode, err = ipMode(v)
	case "page.MASK_CHAR":
		c.MaskChar = v

	case "callinghome.ENABLE":
		c.CallHomeEnable, err = boolean(v)
	case "callinghome.DASHBOARD_URL":
		c.DashboardURL = v
	case "callinghome.SERVER_URL":
		c.ServerURL = v
	case "callinghome.INTERVAL":
		c.CallHomeInterval, err = seconds(v, 60)
	case "callinghome.COUNTRY":
		c.Country = v
	case "callinghome.COMMENT":
		c.Comment = v
	case "callinghome.OVERRIDE_IP":
		c.OverrideIP = v
	case "callinghome.HASH_PATH":
		c.HashPath = v
	case "callinghome.IMPORT_HASH_PATH":
		c.ImportHashPath = v

	case "reflectorlist.INTERVAL":
		c.ReflectorListInterval, err = seconds(v, 60)

	default:
		if section == "modules" && len(k) == 1 && k[0] >= 'A' && k[0] <= 'Z' {
			c.ModuleNames[k] = v
			return nil
		}
		return fmt.Errorf("unknown setting %s in [%s]", k, section)
	}
	return err
}

func intIn(v string, lo, hi int) (int, error) {
	n, err := strconv.Atoi(v)
	if err != nil || n < lo || n > hi {
		return 0, fmt.Errorf("%q: want a number from %d to %d", v, lo, hi)
	}
	return n, nil
}

func seconds(v string, min int) (time.Duration, error) {
	n, err := intIn(v, min, 86400)
	return time.Duration(n) * time.Second, err
}

func boolean(v string) (bool, error) {
	switch strings.ToLower(v) {
	case "1", "yes", "true", "on":
		return true, nil
	case "0", "no", "false", "off":
		return false, nil
	}
	return false, fmt.Errorf("%q: want 1 or 0", v)
}

func ipMode(v string) (IPMode, error) {
	switch m := IPMode(strings.ToLower(v)); m {
	case IPFull, IPLast3, IPLast2, IPLast1, IPHide:
		return m, nil
	}
	return "", fmt.Errorf("%q: want full, last3, last2, last1 or hide", v)
}

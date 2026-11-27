// Package flags maps callsign prefixes to countries, using the prefix
// table from the XLX PHP dashboard (country.csv).
package flags

import (
	"bufio"
	_ "embed"
	"strings"
)

//go:embed country.csv
var countryCSV string

type Country struct {
	Name string
	ISO  string // lower case, names the flag image
}

var byPrefix = load()

// country.csv lines are "Name;ISO;PREFIX-PREFIX-...".
func load() map[string]Country {
	m := map[string]Country{}
	sc := bufio.NewScanner(strings.NewReader(countryCSV))
	sc.Buffer(make([]byte, 64*1024), 64*1024)
	for sc.Scan() {
		f := strings.Split(sc.Text(), ";")
		if len(f) < 3 {
			continue
		}
		c := Country{Name: strings.TrimSpace(f[0]), ISO: strings.ToLower(strings.TrimSpace(f[1]))}
		for _, p := range strings.Split(f[2], "-") {
			if p = strings.ToUpper(strings.TrimSpace(p)); p != "" {
				m[p] = c
			}
		}
	}
	return m
}

// Lookup returns the country for a callsign, matching its first 4, then
// 3, then 2 characters against the prefix table.
func Lookup(callsign string) (Country, bool) {
	cs := strings.ToUpper(strings.TrimSpace(callsign))
	for n := 4; n >= 2; n-- {
		if len(cs) < n {
			continue
		}
		if c, ok := byPrefix[cs[:n]]; ok {
			return c, true
		}
	}
	return Country{}, false
}

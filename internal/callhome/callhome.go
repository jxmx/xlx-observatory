// Package callhome talks to the XLX reflector directory (xlxapi.rlx.lu):
// it registers this reflector ("calling home") and fetches the list of
// all registered reflectors.
package callhome

import (
	"bufio"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var client = &http.Client{Timeout: 30 * time.Second}

const hashChars = "1234567890abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"

var phpHash = regexp.MustCompile(`\$Hash\s*=\s*"([^"]+)"`)

// LoadHash returns the reflector's directory hash, its private key on
// xlxapi. It reads hashPath; failing that, it imports the hash from the
// PHP dashboard's callinghome.php at importPath; failing that, it makes a
// new one. An imported or new hash is saved to hashPath (mode 0600).
//
// Keep the hash: a reflector that calls home with a different one is
// rejected by the directory until the old registration expires.
func LoadHash(hashPath, importPath string) (hash, source string, err error) {
	if b, err := os.ReadFile(hashPath); err == nil {
		if h := strings.TrimSpace(string(b)); h != "" {
			return h, hashPath, nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", "", err
	}

	source = "new"
	if importPath != "" {
		if b, err := os.ReadFile(importPath); err == nil {
			if m := phpHash.FindSubmatch(b); m != nil {
				hash, source = string(m[1]), "imported from "+importPath
			}
		}
	}
	if hash == "" {
		var sb strings.Builder
		for range 16 {
			n, err := rand.Int(rand.Reader, big.NewInt(int64(len(hashChars))))
			if err != nil {
				return "", "", err
			}
			sb.WriteByte(hashChars[n.Int64()])
		}
		hash = sb.String()
	}
	if err := os.MkdirAll(filepath.Dir(hashPath), 0o700); err != nil {
		return "", "", err
	}
	if err := os.WriteFile(hashPath, []byte(hash+"\n"), 0o600); err != nil {
		return "", "", err
	}
	return hash, source, nil
}

// Interlink is one XLX peering line from xlxd.interlink.
type Interlink struct {
	Name, Address, Modules string
}

// ReadInterlinks returns the XLX peerings in xlxd.interlink. YSF, NXDN,
// M17 and P25 peerings are left out: the directory only maps XLX links.
func ReadInterlinks(path string) ([]Interlink, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Interlink
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fl := strings.Fields(sc.Text())
		if len(fl) < 2 || strings.HasPrefix(fl[0], "#") || !strings.HasPrefix(strings.ToUpper(fl[0]), "XLX") {
			continue
		}
		il := Interlink{Name: fl[0], Address: fl[1]}
		if len(fl) > 2 {
			il.Modules = fl[2]
		}
		out = append(out, il)
	}
	return out, sc.Err()
}

// Registration is what the reflector tells the directory about itself.
type Registration struct {
	Reflector    string
	Version      string
	Uptime       time.Duration
	Hash         string
	DashboardURL string
	Country      string
	Comment      string
	OverrideIP   string
	Interlinks   []Interlink
}

// XML builds the CallingHome document, in the layout the PHP dashboard
// sent.
func (r *Registration) XML() string {
	e := xmlEscape
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n")
	b.WriteString("<query>CallingHome</query>\n<reflector>\n")
	fmt.Fprintf(&b, "   <name>%s</name>\n", e(r.Reflector))
	fmt.Fprintf(&b, "   <uptime>%d</uptime>\n", int64(r.Uptime.Seconds()))
	fmt.Fprintf(&b, "   <hash>%s</hash>\n", e(r.Hash))
	fmt.Fprintf(&b, "   <url>%s</url>\n", e(r.DashboardURL))
	fmt.Fprintf(&b, "   <country>%s</country>\n", e(r.Country))
	fmt.Fprintf(&b, "   <comment>%s</comment>\n", e(truncate(r.Comment, 100)))
	fmt.Fprintf(&b, "   <ip>%s</ip>\n", e(r.OverrideIP))
	fmt.Fprintf(&b, "   <reflectorversion>%s</reflectorversion>\n", e(r.Version))
	b.WriteString("</reflector>\n<interlinks>\n")
	for _, il := range r.Interlinks {
		fmt.Fprintf(&b, "   <interlink>\n      <name>%s</name>\n      <address>%s</address>\n      <modules>%s</modules>\n   </interlink>\n",
			e(il.Name), e(il.Address), e(il.Modules))
	}
	b.WriteString("</interlinks>")
	return b.String()
}

// Send posts the registration to the directory at serverURL.
func Send(ctx context.Context, serverURL string, r *Registration) error {
	form := url.Values{"xml": {r.XML()}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, serverURL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", serverURL, resp.Status)
	}
	return nil
}

// Listed is one reflector in the directory.
type Listed struct {
	Name         string
	Country      string
	Comment      string
	DashboardURL string
	LastContact  time.Time
}

// Up is the PHP dashboard's rule: the directory heard from the reflector
// in the last 30 minutes.
func (l Listed) Up(now time.Time) bool {
	return now.Sub(l.LastContact) < 30*time.Minute
}

// FetchList downloads the directory's reflector list.
func FetchList(ctx context.Context, serverURL string) ([]Listed, error) {
	u, err := url.Parse(serverURL)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("do", "GetReflectorList")
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", u, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	return parseList(string(b)), nil
}

func parseList(s string) []Listed {
	var out []Listed
	for _, r := range elements(element(s, "reflectorlist"), "reflector") {
		l := Listed{
			Name:         xmlUnescape(element(r, "name")),
			Country:      xmlUnescape(element(r, "country")),
			Comment:      xmlUnescape(element(r, "comment")),
			DashboardURL: xmlUnescape(element(r, "dashboardurl")),
		}
		if n, err := strconv.ParseInt(element(r, "lastcontact"), 10, 64); err == nil {
			l.LastContact = time.Unix(n, 0)
		}
		if l.Name != "" {
			out = append(out, l)
		}
	}
	return out
}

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

var xmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")
var xmlUnescaper = strings.NewReplacer("&lt;", "<", "&gt;", ">", "&quot;", `"`, "&apos;", "'", "&amp;", "&")

func xmlEscape(s string) string   { return xmlEscaper.Replace(s) }
func xmlUnescape(s string) string { return xmlUnescaper.Replace(s) }

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

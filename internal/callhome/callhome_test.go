package callhome

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadHashImport(t *testing.T) {
	dir := t.TempDir()
	php := filepath.Join(dir, "callinghome.php")
	os.WriteFile(php, []byte("<?php\n\n$Hash = \"abcDEF1234567890\";\n\n?>"), 0o644)
	hp := filepath.Join(dir, "state", "callinghome.hash")

	h, src, err := LoadHash(hp, php)
	if err != nil || h != "abcDEF1234567890" || !strings.HasPrefix(src, "imported") {
		t.Fatalf("import: %q %q %v", h, src, err)
	}
	if fi, _ := os.Stat(hp); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
	// once saved, the saved hash wins
	os.WriteFile(php, []byte(`$Hash = "other";`), 0o644)
	if h2, src, _ := LoadHash(hp, php); h2 != h || src != hp {
		t.Errorf("reload: %q %q", h2, src)
	}
}

func TestLoadHashNew(t *testing.T) {
	hp := filepath.Join(t.TempDir(), "h")
	h, src, err := LoadHash(hp, "/nonexistent")
	if err != nil || len(h) != 16 || src != "new" {
		t.Fatalf("%q %q %v", h, src, err)
	}
}

func TestReadInterlinks(t *testing.T) {
	p := filepath.Join(t.TempDir(), "xlxd.interlink")
	os.WriteFile(p, []byte("# comment\n\nXLX270 158.64.26.132 ACD\nYSF12345 ysf.example.com:42000 B\nXLX999 192.0.2.1\n"), 0o644)
	l, err := ReadInterlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(l) != 2 || l[0] != (Interlink{"XLX270", "158.64.26.132", "ACD"}) || l[1].Name != "XLX999" {
		t.Errorf("%+v", l)
	}
}

func TestRegistrationXML(t *testing.T) {
	r := &Registration{Reflector: "XLX330", Version: "2.7.0", Uptime: 90 * time.Second, Hash: "h",
		DashboardURL: "https://xlx.example.org/", Country: "USA", Comment: "Ohio <&> test",
		Interlinks: []Interlink{{"XLX270", "158.64.26.132", "ACD"}}}
	x := r.XML()
	for _, want := range []string{"<query>CallingHome</query>", "<name>XLX330</name>", "<uptime>90</uptime>",
		"<comment>Ohio &lt;&amp;&gt; test</comment>", "<reflectorversion>2.7.0</reflectorversion>",
		"<modules>ACD</modules>"} {
		if !strings.Contains(x, want) {
			t.Errorf("missing %q in\n%s", want, x)
		}
	}
}

func TestParseList(t *testing.T) {
	l := parseList(`<?xml version="1.0"?><reflectorlist><reflector><name>XLX330</name><lastip>x</lastip>` +
		`<dashboardurl>https://xlx.example.org/</dashboardurl><uptime>1</uptime><lastcontact>1764200000</lastcontact>` +
		`<country>USA</country><comment>A &amp; B</comment></reflector><reflector><name></name></reflector></reflectorlist>`)
	if len(l) != 1 || l[0].Name != "XLX330" || l[0].Comment != "A & B" || l[0].LastContact.Unix() != 1764200000 {
		t.Fatalf("%+v", l)
	}
	if !l[0].Up(time.Unix(1764200000+60, 0)) || l[0].Up(time.Unix(1764200000+3600, 0)) {
		t.Error("up/down")
	}
}

package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.ini")
	os.WriteFile(p, []byte(`
# comment
[Server]
listen = 127.0.0.1:9000
[Page]
NODES_IP=last2
LASTHEARD_LIMIT=25
; another comment
[Modules]
A=International
d=Local
[CallingHome]
ENABLE=1
INTERVAL=900
`), 0o644)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != "127.0.0.1:9000" || c.NodesIPMode != IPLast2 || c.LastHeardLimit != 25 {
		t.Errorf("%+v", c)
	}
	if c.ModuleNames["A"] != "International" || c.ModuleNames["D"] != "Local" {
		t.Errorf("modules %v", c.ModuleNames)
	}
	if !c.CallHomeEnable || c.CallHomeInterval != 15*time.Minute {
		t.Errorf("callhome %v %v", c.CallHomeEnable, c.CallHomeInterval)
	}
	if c.XMLPath != "/var/log/xlxd.xml" {
		t.Errorf("default lost: %q", c.XMLPath)
	}
}

func TestLoadErrors(t *testing.T) {
	for _, body := range []string{"[Page]\nNODES_IP=some\n", "[Page]\nBOGUS=1\n", "[Server]\nLISTEN\n", "[CallingHome]\nINTERVAL=5\n"} {
		p := filepath.Join(t.TempDir(), "x.ini")
		os.WriteFile(p, []byte(body), 0o644)
		if _, err := Load(p); err == nil {
			t.Errorf("want an error for %q", body)
		}
	}
}

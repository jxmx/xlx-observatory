package flags

import "testing"

func TestLookup(t *testing.T) {
	for cs, iso := range map[string]string{"N8EI": "us", "W8WKY": "us", "LX3JL": "lu", "DL1ABC": "de", "G4XYZ": "en"} {
		c, ok := Lookup(cs)
		if !ok || c.ISO != iso {
			t.Errorf("%s: got %+v, want %s", cs, c, iso)
		}
	}
	if _, ok := Lookup("?"); ok {
		t.Error("? should not match")
	}
}

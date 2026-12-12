package main

import (
	"strings"
	"testing"
)

func TestIntegrityFlags(t *testing.T) {
	a := parse([]string{"integrity", "verify", "--manifest", "m.json", "--pub", "k.pub", "--json"})
	if strings.Join(a.pos, " ") != "integrity verify" || a.s("manifest", "") != "m.json" || a.s("pub", "") != "k.pub" || !a.b("json") {
		t.Fatalf("parse: %+v", a)
	}
	if a := parse([]string{"integrity", "build", "--key", "secret://env/X", "--out", "o.json"}); a.s("key", "") != "secret://env/X" || a.s("out", "") != "o.json" {
		t.Fatalf("parse build: %+v", a)
	}
	for _, h := range []string{"integrity build", "integrity verify", "integrity keygen", "meta [PATH...]"} {
		if !strings.Contains(ayuda, h) {
			t.Fatalf("%q missing from help", h)
		}
	}
}

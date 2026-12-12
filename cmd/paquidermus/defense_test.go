package main

import (
	"strings"
	"testing"
)

func TestDefenseCommandHelp(t *testing.T) {
	if !strings.Contains(ayuda, "defense [--json]") || !strings.Contains(ayuda, "memory_defense: off|redact|block") {
		t.Fatal("defense missing from help")
	}
}

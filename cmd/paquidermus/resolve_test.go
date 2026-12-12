package main

import (
	"testing"

	"paquidermus/internal/indice"
)

func TestSalidaResolve(t *testing.T) {
	r := func(st ...string) []indice.Resolution {
		var out []indice.Resolution
		for _, s := range st {
			out = append(out, indice.Resolution{Status: s})
		}
		return out
	}
	for _, c := range []struct {
		rs   []indice.Resolution
		want int
	}{
		{r("ok", "ok"), 0},
		{r("ok", "stale"), 5},
		{r("missing"), 5},
		{r("invalid"), 1},
		{r("invalid", "stale"), 5},
	} {
		if got := salidaResolve(c.rs); got != c.want {
			t.Errorf("%v → %d, quiero %d", c.rs, got, c.want)
		}
	}
}

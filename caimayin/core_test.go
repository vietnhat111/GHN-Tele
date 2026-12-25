package main

import (
	"strings"
	"testing"
)

func TestPickDriver(t *testing.T) {
	have := []string{"Microsoft Print To PDF", "LPQ80(ESC)", "HPRT LPQ80", "HP LaserJet 1020"}
	for want, exp := range map[string]string{"HPRT LPQ80": "HPRT LPQ80", "LPQ80": "HPRT LPQ80", "LPQ80(ESC)": "LPQ80(ESC)", "": "HPRT LPQ80", "Xprinter XP-365B": ""} {
		if got := pickDriver(have, want); got != exp {
			t.Errorf("%q → %q, cần %q", want, got, exp)
		}
	}
	if got := pickDriver([]string{"LPQ80(ESC)"}, "HPRT LPQ80"); got != "" {
		t.Error("khác ngôn ngữ máy in thì không dùng thay:", got)
	}
}

func TestScript(t *testing.T) {
	s := scriptInstall("HPRT 'X’")
	if !strings.Contains(s, "'127.0.0.1' -PortNumber 47881") || !strings.Contains(s, "'HPRT ''X’’'") {
		t.Error(s)
	}
}

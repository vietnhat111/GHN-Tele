package main

import (
	"strings"
	"testing"
)

func TestScript(t *testing.T) {
	s := scriptInstall("HPRT 'X’")
	if !strings.Contains(s, "'127.0.0.1' -PortNumber 47881") || !strings.Contains(s, "'HPRT ''X’’'") {
		t.Error(s)
	}
}

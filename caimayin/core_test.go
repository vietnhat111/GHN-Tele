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

func TestScriptForm(t *testing.T) {
	if scriptForm("", 800, 825) != "" || !strings.Contains(scriptForm("New Stock1", 800, 825), "$f = 'New Stock1'; $fw = 80000; $fh = 82500") {
		t.Error(scriptForm("New Stock1", 800, 825))
	}
}

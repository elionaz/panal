package main

import (
	"strings"
	"testing"

	"github.com/elionaz/panal/internal/protocol"
)

func TestTeardownLine(t *testing.T) {
	if got := teardownLine(nil); got != "" {
		t.Errorf("nil = %q", got)
	}
	if got := teardownLine(&protocol.TeardownInfo{Command: "dropdb x", Trusted: true, File: "/r/.panal.yaml"}); got != "would run first: dropdb x" {
		t.Errorf("trusted = %q", got)
	}
	if got := teardownLine(&protocol.TeardownInfo{Command: "dropdb x", File: "/r/.panal.yaml"}); !strings.Contains(got, "dropdb x") || !strings.Contains(got, "--trust-teardown") {
		t.Errorf("untrusted = %q", got)
	}
	got := teardownLine(&protocol.TeardownInfo{File: "/r/.panal.yaml", Error: "yaml: line 1: did not find expected node content"})
	if !strings.Contains(got, "/r/.panal.yaml can't be read") || !strings.Contains(got, "did not find expected") ||
		!strings.Contains(got, "--no-teardown") || strings.Contains(got, "--trust-teardown") {
		t.Errorf("unreadable = %q", got)
	}
}

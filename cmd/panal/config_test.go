package main

import (
	"testing"

	"github.com/elionaz/panal/internal/protocol"
)

func TestParseImportFlags(t *testing.T) {
	f, err := parseImportFlags([]string{"--mode=replace", "--path", "app=/x/app", "--path=lib=~/lib", "--dry-run", "-y", "cfg.json"})
	if err != nil {
		t.Fatal(err)
	}
	if f.file != "cfg.json" || f.mode != protocol.ConfigReplace || !f.dryRun || !f.yes ||
		f.paths["app"] != "/x/app" || f.paths["lib"] != "~/lib" {
		t.Fatalf("%+v", f)
	}
	for _, bad := range [][]string{
		{}, {"--mode", "both", "f"}, {"--path", "app", "f"}, {"--nope", "f"}, {"a", "b"}, {"--mode"},
	} {
		if _, err := parseImportFlags(bad); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
	b := protocol.ConfigBundle{Projects: []protocol.ConfigProject{{ID: "id1", Name: "app"}}}
	if m, err := bundlePaths(b, map[string]string{"app": "/d"}); err != nil || m["id1"] != "/d" {
		t.Fatalf("%v %v", m, err)
	}
	if _, err := bundlePaths(b, map[string]string{"nope": "/d"}); err == nil {
		t.Fatal("unknown project accepted")
	}
}

package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amackera/lazersword/internal/config"
	"github.com/amackera/lazersword/internal/proto"
	"github.com/amackera/lazersword/internal/updates"
)

func TestUpdatesListing(t *testing.T) {
	rows := []hostUpdates{
		{Host: "local", UpdatesResult: proto.UpdatesResult{Updates: []updates.Result{
			{Profile: "claude", Installed: "2.0.0", Available: "2.0.0", Method: "automatic"},
			{Profile: "codex", Installed: "0.9.0", Available: "0.10.0", Outdated: true, Method: "codex update"},
		}}},
		{Host: "box", UpdatesResult: proto.UpdatesResult{Updates: []updates.Result{
			{Profile: "codex", Method: "unmanaged", Detail: "not installed"},
		}}},
	}
	var b bytes.Buffer
	if err := printUpdates(&b, rows, false); err != nil {
		t.Fatal(err)
	}
	flat := strings.Join(strings.Fields(b.String()), " ")
	for _, want := range []string{"local claude 2.0.0 current automatic", "local codex 0.9.0 0.10.0 codex update", "box codex - - unmanaged not installed"} {
		if !strings.Contains(flat, want) {
			t.Fatalf("missing %q in %q", want, flat)
		}
	}
	b.Reset()
	rows = append(rows, hostUpdates{Host: "missing", Error: "unreachable"})
	if printUpdates(&b, rows, true) == nil {
		t.Fatal("unreachable host should give a nonzero exit status")
	}
	var got []hostUpdates
	if err := json.Unmarshal(b.Bytes(), &got); err != nil || len(got) != 3 || !got[0].Updates[1].Outdated || got[2].Error != "unreachable" {
		t.Fatalf("JSON: %s (%v)", b.String(), err)
	}
}

func TestUpdateTargetsAndOutcomes(t *testing.T) {
	cfg := config.Default()
	cfg.Paths.Socket = t.TempDir() + "/unused"
	for _, args := range [][]string{nil, {"shell"}, {"--all", "codex"}, {"codex", "-a"}, {"-a"}, {"claude", "codex"}} {
		if err := cmdUpdate(t.Context(), cfg, args); err == nil || !strings.Contains(err.Error(), "usage:") {
			t.Fatalf("invalid target %q: %v", args, err)
		}
	}
	var b bytes.Buffer
	err := printOutcomes(&b, "box", []proto.UpdateOutcome{{Profile: "claude", Message: "failed", Failed: true}, {Profile: "codex", Message: "current"}})
	if err == nil || b.String() != "box claude: failed\nbox codex: current\n" {
		t.Fatalf("partial failure: %v, %q", err, b.String())
	}
}

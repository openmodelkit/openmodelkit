package main

import (
	"testing"

	"github.com/openmodelkit/openmodelkit/internal/machine"
)

func TestNeedPhrase(t *testing.T) {
	cases := map[string]string{
		"memory":     "at least 24 GB of memory",
		"GPU memory": "a GPU with at least 24 GB",
	}
	for what, want := range cases {
		if got := needPhrase(machine.Check{What: what, Need: "24 GB"}); got != want {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
}

func TestIsYes(t *testing.T) {
	for in, want := range map[string]bool{"": true, "y": true, "Yes": true, "sì": true, "n": false, "no": false, "x": false} {
		if isYes(in, true) != want {
			t.Errorf("isYes(%q, true) = %v", in, !want)
		}
	}
	if isYes("", false) {
		t.Error("empty answer must take the default")
	}
}

func TestSaveDestinationPutsTheLatestFirst(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"acme/a-OMK", "acme/b-OMK", "ACME/a-OMK"} {
		if err := saveDestination(dir, n); err != nil {
			t.Fatal(err)
		}
	}
	got := savedDestinations(dir)
	if len(got) != 2 || got[0] != "ACME/a-OMK" || got[1] != "acme/b-OMK" {
		t.Errorf("saved %v", got)
	}
}

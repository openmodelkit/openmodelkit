package main

import "testing"

func TestNewer(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"0.2.0", "0.1.9", true}, {"0.1.0", "0.1.0", false}, {"0.1.0", "0.2.0", false},
		{"1.0.0", "1.0.0-rc1", true}, {"1.0.0-rc1", "1.0.0", false}, {"v0.10.0", "0.9.0", true},
	}
	for _, c := range cases {
		if got := newer(c.a, c.b); got != c.want {
			t.Errorf("newer(%s, %s) = %v", c.a, c.b, got)
		}
	}
}

func TestTagFromLocation(t *testing.T) {
	if got := tagFromLocation("https://github.com/openmodelkit/openmodelkit/releases/tag/v0.2.0"); got != "0.2.0" {
		t.Errorf("got %q", got)
	}
	if got := tagFromLocation("https://github.com/openmodelkit/openmodelkit/releases"); got != "" {
		t.Errorf("no release should give no tag, got %q", got)
	}
}

package proto

import "testing"

func TestVersionAtLeast(t *testing.T) {
	cases := []struct {
		v, min string
		want   bool
	}{{"0.3.0", "0.3.0", true}, {"0.10.0", "0.3.0", true}, {"0.2.9", "0.3.0", false}, {"1.0.0-rc1", "0.3.0", true}, {"", "0.3.0", false}, {"0.3", "0.3.0", true}}
	for _, c := range cases {
		if got := VersionAtLeast(c.v, c.min); got != c.want {
			t.Fatalf("%q >= %q: %v", c.v, c.min, got)
		}
	}
}

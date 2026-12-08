package buildinfo

import (
	"runtime/debug"
	"testing"
)

func TestResolveVersion(t *testing.T) {
	module := func(v string) func() (*debug.BuildInfo, bool) {
		return func() (*debug.BuildInfo, bool) {
			return &debug.BuildInfo{Main: debug.Module{Version: v}}, true
		}
	}
	noInfo := func() (*debug.BuildInfo, bool) { return nil, false }

	cases := []struct {
		name    string
		stamped string
		read    func() (*debug.BuildInfo, bool)
		want    string
	}{
		{"release build stamps the version", "0.1.0", module("v9.9.9"), "0.1.0"},
		{"go install of a tag reports the tag", devVersion, module("v0.1.0"), "0.1.0"},
		{"go install of a commit stays dev", devVersion, module("v0.0.0-20261208105832-23951c4bac7f"), devVersion},
		{"build in a git checkout stays dev", devVersion, module("v0.0.0-20261208111044-6002d078bde7+dirty"), devVersion},
		{"pre-release tag after a pseudo base stays dev", devVersion, module("v0.1.1-0.20261208111044-6002d078bde7"), devVersion},
		{"go install of a pre-release tag reports it", devVersion, module("v0.2.0-rc.1"), "0.2.0-rc.1"},
		{"source build without a module version stays dev", devVersion, module("(devel)"), devVersion},
		{"no build info stays dev", devVersion, noInfo, devVersion},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolve(tc.stamped, tc.read); got != tc.want {
				t.Fatalf("resolve = %q, want %q", got, tc.want)
			}
		})
	}
}

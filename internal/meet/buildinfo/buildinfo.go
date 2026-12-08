package buildinfo

import (
	"regexp"
	"runtime/debug"
	"strings"
)

const devVersion = "0.0.0-dev"

var Version = devVersion

var pseudoVersion = regexp.MustCompile(`[-.][0-9]{14}-[0-9a-f]{12}$`)

type Info struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

func Current() Info {
	return Info{Name: "meetcrawl", Version: resolve(Version, debug.ReadBuildInfo)}
}

func resolve(stamped string, read func() (*debug.BuildInfo, bool)) string {
	if stamped != devVersion {
		return stamped
	}
	info, ok := read()
	if !ok || !isRelease(info.Main.Version) {
		return stamped
	}
	return strings.TrimPrefix(info.Main.Version, "v")
}

func isRelease(v string) bool {
	return strings.HasPrefix(v, "v") && !strings.Contains(v, "+") && !pseudoVersion.MatchString(v)
}

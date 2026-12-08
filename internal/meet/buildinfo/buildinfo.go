package buildinfo

import (
	"runtime/debug"
	"strings"
)

const devVersion = "0.0.0-dev"

var Version = devVersion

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
	if !ok || info.Main.Version == "" || info.Main.Version == "(devel)" {
		return stamped
	}
	return strings.TrimPrefix(info.Main.Version, "v")
}

package version

import (
	"regexp"
	"runtime/debug"
	"strings"
)

// Release builds replace Version via -ldflags. Source builds remain identifiable.
const developmentVersion = "0.2.0-dev"

var Version = developmentVersion

func buildVersion(configured string, info *debug.BuildInfo) string {
	if configured != developmentVersion {
		return configured
	}
	if info == nil {
		return developmentVersion
	}
	if info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	revision, dirty := "", false
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			revision = setting.Value
		case "vcs.modified":
			dirty = setting.Value == "true"
		}
	}
	result := developmentVersion
	if len(revision) >= 12 && strings.Trim(revision, "0123456789abcdef") == "" {
		result += "." + revision[:12]
	}
	if dirty {
		result += ".dirty"
	}
	return result
}
func init() {
	if info, ok := debug.ReadBuildInfo(); ok {
		Version = buildVersion(Version, info)
	}
}

var pluginSemver = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:-[A-Za-z0-9.-]+)?(?:\+[A-Za-z0-9.-]+)?$`)

func Plugin() string {
	v := strings.TrimPrefix(Version, "v")
	if pluginSemver.MatchString(v) {
		return v
	}
	return developmentVersion
}

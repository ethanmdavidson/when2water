// Package common contains constants and/or functions that are used across multiple
// packages. Be careful what you put in here, overusing 'util' packages
// like this one is a common anti-pattern. Sometimes copy+paste is better.
package common

import (
	"debug/buildinfo"
	"runtime/debug"

	"github.com/rs/zerolog/log"
)

// BuildInfo exposes debug.BuildInfo, not sure if this is useful or not
var BuildInfo, ok = debug.ReadBuildInfo()

// VersionString contains info about the version of the code this was built from
var VersionString = initVersionString(BuildInfo, ok)

// initVersionString parses build info and returns a version string
func initVersionString(info *buildinfo.BuildInfo, ok bool) string {
	if !ok {
		log.Fatal().Msg("Unable to determine version")
	}
	result := getBuildSettingsValue(info.Settings, "vcs.revision")
	if getBuildSettingsValue(info.Settings, "vcs.modified") == "true" {
		result += "-dirty"
	}
	return result
}

// getBuildSettingsValue returns the value of the given key, or empty string if not found
func getBuildSettingsValue(settings []debug.BuildSetting, key string) string {
	for _, v := range settings {
		if v.Key == key {
			return v.Value
		}
	}
	return ""
}

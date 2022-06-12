package common

import (
	"debug/buildinfo"
	"log"
	"runtime/debug"
)

/* Common constants and/or functions that are used across multiple
packages. Be careful what you put in here, overusing 'util' packages
like this one is a common anti-pattern. Sometimes copy+paste is better.
*/

// LogFlags set of logging flags that should be used for every logger in this application
const LogFlags = log.LstdFlags | log.Lmicroseconds | log.LUTC | log.Lshortfile | log.Lmsgprefix

var BuildInfo, ok = debug.ReadBuildInfo()

// VersionString contains info about the version of the code this was built from
var VersionString = initVersionString(BuildInfo, ok)

// initVersionString parses build info and returns a version string
func initVersionString(info *buildinfo.BuildInfo, ok bool) string {
	if !ok {
		return "err"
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

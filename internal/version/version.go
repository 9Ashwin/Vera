package version

import (
	"fmt"
	"runtime/debug"
)

var (
	// Version is the semantic release version, overridden via -ldflags at build time.
	Version = "dev"
	// CommitHash is the git commit SHA, overridden via -ldflags at build time.
	CommitHash = ""
	// BuildTime is the UTC RFC3339 build timestamp, overridden via -ldflags at build time.
	BuildTime = ""
)

// Info is the structured version metadata exposed on /healthz and --version.
type Info struct {
	Version   string `json:"version"`
	Commit    string `json:"commit,omitempty"`
	BuildTime string `json:"build_time,omitempty"`
	GoVersion string `json:"go_version,omitempty"`
}

// EnsureBuildInfo populates CommitHash and BuildTime from Go VCS build info when unset.
func EnsureBuildInfo() {
	if CommitHash != "" && BuildTime != "" {
		return
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return
	}
	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" && CommitHash == "" {
			CommitHash = setting.Value
		}
		if setting.Key == "vcs.time" && BuildTime == "" {
			BuildTime = setting.Value
		}
	}
}

// ShortCommitHash returns up to 7 hex characters of CommitHash.
func ShortCommitHash() string {
	EnsureBuildInfo()
	if len(CommitHash) > 7 {
		return CommitHash[:7]
	}
	return CommitHash
}

// GetInfo returns a human-readable version string like "v0.1.0 (76c4c75)".
func GetInfo() string {
	EnsureBuildInfo()
	if h := ShortCommitHash(); h != "" {
		return fmt.Sprintf("%s (%s)", Version, h)
	}
	return Version
}

// Current returns structured version metadata for HTTP health/version endpoints.
func Current() Info {
	EnsureBuildInfo()
	goVer := ""
	if bi, ok := debug.ReadBuildInfo(); ok {
		goVer = bi.GoVersion
	}
	return Info{
		Version:   Version,
		Commit:    ShortCommitHash(),
		BuildTime: BuildTime,
		GoVersion: goVer,
	}
}

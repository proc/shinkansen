package bot

import (
	"runtime/debug"
	"sync"
)

// BuildInfo says which source a binary was built from. Go records it when
// building inside a git checkout; it is empty otherwise (go run, tarballs).
type BuildInfo struct {
	Commit   string `json:"commit,omitempty"`   // short hash
	Time     string `json:"time,omitempty"`     // commit time, RFC 3339
	Modified bool   `json:"modified,omitempty"` // built with uncommitted changes
}

var Build = sync.OnceValue(func() BuildInfo {
	var b BuildInfo
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return b
	}
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			b.Commit = s.Value
			if len(b.Commit) > 7 {
				b.Commit = b.Commit[:7]
			}
		case "vcs.time":
			b.Time = s.Value
		case "vcs.modified":
			b.Modified = s.Value == "true"
		}
	}
	return b
})

// VersionString is the version with the build's commit, e.g.
// "1.1.0 (9df76e4)" or "1.1.0 (9df76e4, modified)".
func VersionString() string {
	b := Build()
	if b.Commit == "" {
		return Version
	}
	s := Version + " (" + b.Commit
	if b.Modified {
		s += ", modified"
	}
	return s + ")"
}

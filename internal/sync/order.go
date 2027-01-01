package sync

import (
	"regexp"
	"strings"

	"golang.org/x/mod/semver"
)

// Order says how the running cg compares with the cg that last wrote a
// workspace's framework content.
type Order int

const (
	// OrderUnknown: one side has no plain version, so nothing can be said.
	OrderUnknown Order = iota
	// OrderOlder: the running cg is older. Its content must not replace the
	// workspace's.
	OrderOlder
	// OrderSame: both have the same version.
	OrderSame
	// OrderNewer: the running cg is newer.
	OrderNewer
)

// plainVersion is a released version: nothing may follow X.Y.Z. A build from
// source is named after the last tag (v2.15.2-1-gabc1234), which semver orders
// before that tag although it comes after it. A longer number than cg prints in
// a version (versionLike in cmd) is damage, not a newer release.
var plainVersion = regexp.MustCompile(`^v?(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`) //nolint:gocritic // \d says less about which digits count

// IsPlainVersion reports whether v is X.Y.Z, with or without a leading "v".
func IsPlainVersion(v string) bool { return plainVersion.MatchString(v) }

// CompareVersions compares the running cg's version with the workspace's:
// recorded, the manifest's frameworkVersion, or config, the version in .cg.json,
// when nothing is recorded. A plain config higher than cg's version makes cg
// older whatever is recorded, so that no release version is ever lowered. It also returns
// the workspace version that decided.
func CompareVersions(cg, recorded, config string) (order Order, workspaceVersion string) {
	if IsPlainVersion(cg) && IsPlainVersion(config) && comparePlain(cg, config) < 0 &&
		(!IsPlainVersion(recorded) || comparePlain(recorded, config) < 0) {
		return OrderOlder, config
	}
	workspaceVersion = recorded
	if workspaceVersion == "" {
		workspaceVersion = config
	}
	if !IsPlainVersion(cg) || !IsPlainVersion(workspaceVersion) {
		return OrderUnknown, workspaceVersion
	}
	switch c := comparePlain(cg, workspaceVersion); {
	case c < 0:
		return OrderOlder, workspaceVersion
	case c > 0:
		return OrderNewer, workspaceVersion
	default:
		return OrderSame, workspaceVersion
	}
}

// SameMajor reports whether two plain versions have the same major version.
func SameMajor(a, b string) bool {
	return IsPlainVersion(a) && IsPlainVersion(b) &&
		semver.Major("v"+strings.TrimPrefix(a, "v")) == semver.Major("v"+strings.TrimPrefix(b, "v"))
}

func comparePlain(a, b string) int {
	return semver.Compare("v"+strings.TrimPrefix(a, "v"), "v"+strings.TrimPrefix(b, "v"))
}

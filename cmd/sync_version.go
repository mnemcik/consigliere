package cmd

import (
	"fmt"
	"regexp"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/extension"
	"github.com/mnemcik/consigliere/internal/manifest"
	syncpkg "github.com/mnemcik/consigliere/internal/sync"
	"github.com/mnemcik/consigliere/internal/workspace"
)

const (
	applyCommand = "cg sync --apply"
	// applyUnreleased applies although the versions have no order.
	applyUnreleased = applyCommand + " --unreleased"
)

// applyFor is the command that applies in a workspace with this order.
func applyFor(order syncpkg.Order) string {
	if order == syncpkg.OrderUnknown {
		return applyUnreleased
	}
	return applyCommand
}

// versionOrder compares this cg with the cg that last wrote the workspace. Both
// records can be nil.
func versionOrder(mf *manifest.Manifest, cfg *workspace.Config) (order syncpkg.Order, workspaceVer string) {
	var recorded, config string
	if mf != nil {
		recorded = mf.FrameworkVersion
	}
	if cfg != nil {
		config = cfg.Version
	}
	return syncpkg.CompareVersions(Version, recorded, config)
}

// olderReason says that this cg is older than the workspace.
func olderReason(workspaceVer string) string {
	return fmt.Sprintf("this cg (%s) is older than the one that last wrote this workspace's framework content (%s)",
		shownVersion(Version), shownVersion(workspaceVer))
}

// errOlder refuses a command of an older cg that would write older content.
func errOlder(workspaceVer string) error {
	return cgerr.New(cgerr.ExitUsage, "%s, so nothing was changed. %s", olderReason(workspaceVer), extension.UpdateHint)
}

// unknownReason says why cg can't tell which side is newer.
func unknownReason(workspaceVer string) string {
	cg, ws := syncpkg.IsPlainVersion(Version), syncpkg.IsPlainVersion(workspaceVer)
	who := fmt.Sprintf("this cg (%s) has no release version", shownVersion(Version))
	switch {
	case cg:
		who = fmt.Sprintf("the cg that last wrote this workspace (%s) has no release version", shownVersion(workspaceVer))
	case !ws:
		who = fmt.Sprintf("neither this cg (%s) nor the one that last wrote this workspace (%s) has a release version",
			shownVersion(Version), shownVersion(workspaceVer))
	}
	return who + ", so cg can't tell which of the two is newer"
}

// askedOnce is what to add when the next sync isn't asked again: this cg has a
// release version, which it records.
func askedOnce() string {
	if !syncpkg.IsPlainVersion(Version) {
		return ""
	}
	return " cg asks this once: after that sync the workspace has a release version again."
}

// errUnknownOrder asks for --unreleased.
func errUnknownOrder(workspaceVer string) error {
	return cgerr.New(cgerr.ExitUsage, "%s. Nothing is broken, and nothing was changed. If this cg is the newer one, run `%s`.%s",
		unknownReason(workspaceVer), applyUnreleased, askedOnce())
}

// versionLike matches what a build of cg can call itself: dev, a version with or
// without a suffix, or the bare commit that `git describe --always` prints. The
// versions come from files that someone else can have written, and Claude reads
// what cg prints about them, so a suffix has only numbers, commits and the
// words listed here.
var versionLike = regexp.MustCompile(`^(dev|v?[0-9]{1,9}(\.[0-9]{1,9}){2}([-+.](alpha|beta|rc|next|SNAPSHOT|dirty|[0-9]{1,14}|(rc|g)?[0-9a-f]{1,40})){0,6}|[0-9a-f]{7,40}(-dirty)?)$`)

// shownVersion is v for a message, or a fixed text for what can't be a version.
func shownVersion(v string) string {
	switch {
	case v == "":
		return "no version recorded"
	case !versionLike.MatchString(v):
		return "an unreadable version"
	}
	return v
}

// printOlderReport is the whole report of an older cg. A list would call the
// workspace's newer content safe to update.
func printOlderReport(workspaceVer string) {
	printVersions(workspaceVer)
	_, _ = fmt.Fprintf(stdout(), "Nothing can be synced: %s.\n%s\n", olderReason(workspaceVer), extension.UpdateHint)
}

func printVersions(workspaceVer string) {
	_, _ = fmt.Fprintf(stdout(), "Workspace framework version: %s\n", shownVersion(workspaceVer))
	_, _ = fmt.Fprintf(stdout(), "This cg binary ships:        %s\n\n", Version)
}

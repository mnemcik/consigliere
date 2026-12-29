package autoupdate

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/mnemcik/consigliere/internal/jsonx"
	"github.com/mnemcik/consigliere/internal/nofollow"
	"github.com/mnemcik/consigliere/internal/session"
)

// PrintUpdatedNoticeIfAny prints a one-line "cg updated to vX" notice on the first
// command after the background worker installed an update, for the cg of that
// version. Written to w (stderr by convention, so it never contaminates a
// command's stdout). The session start shows the same update on its own
// (SessionNotice).
func PrintUpdatedNoticeIfAny(w io.Writer, version string) {
	if m, ok := takeUpdated(version, shownCommandPath()); ok {
		_, _ = fmt.Fprintln(w, m.line())
	}
}

// SessionNotice returns what the session-start hook says about an update of cg
// that no session start has shown: a line for the user, and a text for Claude.
// Both are "" when there is none. The update counts as shown from then on.
func SessionNotice(version string) (user, claude string) {
	m, ok := takeUpdated(version, shownSessionPath())
	if !ok {
		return "", ""
	}
	return m.line(), fmt.Sprintf("cg, the program that this workspace's hooks and commands use, updated itself to %s%s. "+
		"The user was shown one line about it. Don't raise it yourself. If they ask what changed, the release notes are at %s",
		session.Neutralise(m.ToVersion), m.from(), session.Neutralise(changelogURL(Repo(), m.ToVersion)))
}

func (m *updatedMarker) line() string {
	return fmt.Sprintf("✅ cg updated to %s%s", session.Neutralise(m.ToVersion), m.from())
}

// plainVersion has no room for other text, which semver allows after a "-" or "+".
var plainVersion = regexp.MustCompile(`^v?[0-9]{1,6}\.[0-9]{1,6}\.[0-9]{1,6}$`)

// from is "" for anything but a plain version: Claude is told it.
func (m *updatedMarker) from() string {
	if !plainVersion.MatchString(m.FromVersion) {
		return ""
	}
	return fmt.Sprintf(" (from %s)", m.FromVersion)
}

// takeUpdated returns the marker of the last update, unless the running version is
// another one or the place that keeps its copy in the file shown has shown it. The
// copy is written first: a place that can't remember what it showed shows nothing,
// instead of the same line at every run. The marker stays for the other place, and
// the next update replaces it. Silenced by CONSIGLIERE_NO_UPDATE_NOTICE=1, which
// uses nothing up. Errors are swallowed: the notice is cosmetic.
func takeUpdated(version, shown string) (*updatedMarker, bool) {
	if os.Getenv("CONSIGLIERE_NO_UPDATE_NOTICE") == "1" {
		return nil, false
	}
	raw, err := readSmall(UpdatedMarkerPath())
	if err != nil {
		return nil, false
	}
	var m updatedMarker
	if jsonx.Unmarshal(raw, &m) != nil || !IsReleaseVersion(m.ToVersion) || Normalize(m.ToVersion) != Normalize(version) {
		return nil, false
	}
	if last, err := readSmall(shown); err == nil && bytes.Equal(last, raw) {
		return nil, false
	}
	if err := replaceFile(shown, raw); err != nil {
		return nil, false
	}
	return &m, true
}

// maxMarkerBytes is far more than a marker has.
const maxMarkerBytes = 64 << 10

// readSmall reads a file of the notice: a regular one, not through a link.
func readSmall(path string) ([]byte, error) {
	f, err := nofollow.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, maxMarkerBytes+1))
	if err == nil && len(raw) > maxMarkerBytes {
		err = errors.New("the file is too big")
	}
	return raw, err
}

// replaceFile puts a new file at path, so a link there isn't written through.
func replaceFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}

// PrintMajorNoticeIfAny emits a persistent, warn-only two-line notice when a
// major (breaking) release is available that the worker declined to auto-install.
// Unlike the updated notice it shows on every run — it keeps nudging
// until the user upgrades, ignores, or snoozes. Silenced by a future-dated
// snooze and by CONSIGLIERE_NO_UPDATE_NOTICE=1. Written to stderr.
func PrintMajorNoticeIfAny(w io.Writer) {
	if os.Getenv("CONSIGLIERE_NO_UPDATE_NOTICE") == "1" {
		return
	}
	m, ok := readMajorMarker()
	if !ok {
		return
	}
	if m.SnoozeUntil != "" {
		if until, err := time.Parse(time.RFC3339, m.SnoozeUntil); err == nil && time.Now().Before(until) {
			return
		}
	}
	_, _ = fmt.Fprintf(w, "⚠ cg %s is available (major release — review the changelog: %s)\n", session.Neutralise(m.ToVersion), session.Neutralise(m.ChangelogURL))
	_, _ = fmt.Fprintln(w, "  Upgrade with: cg update upgrade   (or: cg update snooze --major / cg update ignore --major)")
}

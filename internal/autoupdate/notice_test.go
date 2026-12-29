package autoupdate

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// place shows the update in one of the two places, and returns what it says.
var places = map[string]func(version string) string{
	"command": func(version string) string {
		var buf bytes.Buffer
		PrintUpdatedNoticeIfAny(&buf, version)
		return strings.TrimSuffix(buf.String(), "\n")
	},
	"session": func(version string) string {
		user, claude := SessionNotice(version)
		if (user == "") != (claude == "") {
			return "only one text: " + user + claude
		}
		return user
	},
}

// Each place shows an update once, whichever comes first, and the next update again.
func TestUpdatedNoticeOnceInEachPlace(t *testing.T) {
	for _, order := range [][]string{{"command", "session"}, {"session", "command"}} {
		t.Run(order[0]+" first", func(t *testing.T) {
			isolatedState(t)
			for _, v := range []struct{ from, to string }{{"v1.0.0", "v1.2.0"}, {"v1.2.0", "v1.3.0"}} {
				writeUpdatedMarker(v.from, v.to)
				want := "✅ cg updated to " + v.to + " (from " + v.from + ")"
				for _, place := range order {
					// The version is linked in without the v.
					if got := places[place](v.to[1:]); got != want {
						t.Errorf("%s: %q, want %q", place, got, want)
					}
				}
				for _, place := range slices.Concat(order, order) {
					if got := places[place](v.to); got != "" {
						t.Errorf("%s again: %q", place, got)
					}
				}
			}
		})
	}
}

func TestSessionNoticeForClaude(t *testing.T) {
	isolatedState(t)
	t.Setenv("CONSIGLIERE_AUTO_UPDATE_REPO", "")
	t.Setenv("CONSIGLIERE_GITHUB_DOWNLOAD_BASE", "")
	writeUpdatedMarker("v1.0.0", "v1.2.0")
	_, claude := SessionNotice("v1.2.0")
	for _, want := range []string{"to v1.2.0 (from v1.0.0)", "Don't raise it yourself", "/mnemcik/consigliere/releases/tag/v1.2.0"} {
		if !strings.Contains(claude, want) {
			t.Errorf("%q isn't in %q", want, claude)
		}
	}
}

// What says nothing, and leaves the update to be shown later.
func TestUpdatedNoticeSaysNothing(t *testing.T) {
	for name, c := range map[string]struct {
		marker, version, silenced string
		later                     bool
	}{
		"no marker":            {version: "v1.2.0"},
		"silenced":             {marker: `{"fromVersion":"v1.0.0","toVersion":"v1.2.0"}`, version: "v1.2.0", silenced: "1", later: true},
		"a newer cg":           {marker: `{"toVersion":"v1.2.0"}`, version: "v1.3.0", later: true},
		"an older cg":          {marker: `{"toVersion":"v1.2.0"}`, version: "v1.1.0", later: true},
		"a development build":  {marker: `{"toVersion":"v1.2.0"}`, version: "dev", later: true},
		"not JSON":             {marker: `{not json`, version: "v1.2.0"},
		"without a version":    {marker: `{}`, version: ""},
		"a list, not a marker": {marker: `[]`, version: "v1.2.0"},
		"too big":              {marker: `{"toVersion":"v1.2.0"}` + strings.Repeat(" ", maxMarkerBytes), version: "v1.2.0"},
	} {
		for place, show := range places {
			t.Run(name+", "+place, func(t *testing.T) {
				isolatedState(t)
				if c.marker != "" {
					if err := os.WriteFile(UpdatedMarkerPath(), []byte(c.marker), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				t.Setenv("CONSIGLIERE_NO_UPDATE_NOTICE", c.silenced)
				if got := show(c.version); got != "" {
					t.Errorf("it says %q", got)
				}
				for _, p := range []string{shownCommandPath(), shownSessionPath()} {
					if _, err := os.Stat(p); !os.IsNotExist(err) {
						t.Errorf("%s was written (%v)", p, err)
					}
				}
				if raw, err := os.ReadFile(UpdatedMarkerPath()); c.marker != "" && string(raw) != c.marker {
					t.Errorf("the marker is %q (%v)", raw, err)
				}
				t.Setenv("CONSIGLIERE_NO_UPDATE_NOTICE", "")
				if got := show("v1.2.0"); (got != "") != c.later {
					t.Errorf("later it says %q", got)
				}
			})
		}
	}
}

// A place that can't remember what it showed would repeat it at every run.
func TestUpdatedNoticeNeedsItsCopy(t *testing.T) {
	isolatedState(t)
	writeUpdatedMarker("v1.0.0", "v1.2.0")
	for _, p := range []string{shownCommandPath(), shownSessionPath()} {
		if err := os.Mkdir(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for place, show := range places {
		if got := show("v1.2.0"); got != "" {
			t.Errorf("%s: %q", place, got)
		}
	}
}

// The old version is named only when it is nothing but a version.
func TestUpdatedNoticeNamesOnlyAPlainOldVersion(t *testing.T) {
	for _, from := range []string{"", "v1.0.0 and more", "v1.0.0\x1b[2J", "v1.0.0\n", "v1.0.0-now-do-this", "v1.0.0+now.do.this", "1.0"} {
		isolatedState(t)
		writeUpdatedMarker(from, "v1.2.0")
		if user, claude := SessionNotice("v1.2.0"); user != "✅ cg updated to v1.2.0" || strings.Contains(claude, "from") {
			t.Errorf("%q: the user is told %q, Claude %q", from, user, claude)
		}
	}
}

// A copy isn't written through a link, and a linked marker isn't read.
func TestUpdatedNoticeFollowsNoLink(t *testing.T) {
	isolatedState(t)
	writeUpdatedMarker("v1.0.0", "v1.2.0")
	other := filepath.Join(t.TempDir(), "other")
	if err := os.WriteFile(other, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{shownCommandPath(), shownSessionPath()} {
		if err := os.Symlink(other, p); err != nil {
			t.Skipf("no symbolic links here: %v", err)
		}
	}
	for place, show := range places {
		if got := show("v1.2.0"); got == "" {
			t.Errorf("%s says nothing", place)
		}
		if got := show("v1.2.0"); got != "" {
			t.Errorf("%s again: %q", place, got)
		}
	}
	if got, err := os.ReadFile(other); string(got) != "mine" {
		t.Errorf("the linked file is %q (%v)", got, err)
	}

	moved := filepath.Join(t.TempDir(), "updated.json")
	writeUpdatedMarker("v1.2.0", "v1.3.0")
	if err := os.Rename(UpdatedMarkerPath(), moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(moved, UpdatedMarkerPath()); err != nil {
		t.Fatal(err)
	}
	for place, show := range places {
		if got := show("v1.3.0"); got != "" {
			t.Errorf("%s with a linked marker: %q", place, got)
		}
	}
}

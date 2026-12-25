package session

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestActiveProjects(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	active := 4 * time.Hour
	dirty := 48 * time.Hour

	mk := func(id, content string, age time.Duration) {
		writeCtx(t, root, id, content)
		mt := now.Add(-age)
		if err := os.Chtimes(ContextFile(root, id), mt, mt); err != nil {
			t.Fatal(err)
		}
	}
	// fresh clean → active
	mk("s1", `{"area":"a1","project":"p1","dirty":false}`, 1*time.Hour)
	// clean but old → stale (beyond 4h)
	mk("s2", `{"area":"a2","project":"p2","dirty":false}`, 10*time.Hour)
	// dirty and within 48h → active
	mk("s3", `{"area":"a3","project":"p3","dirty":true}`, 10*time.Hour)
	// dirty but beyond 48h → stale
	mk("s4", `{"area":"a4","project":"p4","dirty":true}`, 60*time.Hour)
	// no project → skipped
	mk("s5", `{"area":"a5","dirty":false}`, 1*time.Hour)

	got, _, err := ActiveProjects(root, ActiveOptions{Now: now, ActiveWindow: active, DirtyWindow: dirty})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"p1": true, "p3": true}
	if len(got) != len(want) {
		t.Fatalf("expected %d active, got %d: %+v", len(want), len(got), got)
	}
	for _, s := range got {
		if !want[s.Project] {
			t.Errorf("unexpected active project %q", s.Project)
		}
	}
}

func TestActiveProjectsPausedAndExcluded(t *testing.T) {
	root := t.TempDir()
	ws := t.TempDir()
	now := time.Now()
	opts := ActiveOptions{WorkspaceRoot: ws, Now: now, ActiveWindow: 4 * time.Hour, DirtyWindow: 48 * time.Hour}

	mk := func(id, content string, age time.Duration) {
		writeCtx(t, root, id, content)
		touch(t, ContextFile(root, id), now.Add(-age))
	}

	// Paused project with its pausing badge, older than the dirty window:
	// still listed, as paused.
	writeResume(t, ws, "paused-old", now.Add(-59*time.Hour))
	mk("pauser", `{"area":"a","project":"paused-old","dirty":true,"paused":true}`, 60*time.Hour)
	// Paused project whose badge is gone: listed from resume.md alone.
	writeResume(t, ws, "paused-bare", now.Add(-time.Hour))
	// Paused project that a session resumed (its resume.md is not deleted
	// yet): the resumer carries no marker, so it is live, and the project is
	// not also listed as paused.
	writeResume(t, ws, "resumed", now.Add(-2*time.Hour))
	mk("resumer", `{"area":"a","project":"resumed","dirty":false}`, time.Hour)
	// Live project, and the caller's own session.
	mk("other", `{"area":"a","project":"live","dirty":false}`, time.Hour)
	mk("me", `{"area":"a","project":"mine","dirty":false}`, time.Minute)

	opts.ExcludeSessionID = "me"
	got, _, err := ActiveProjects(root, opts)
	if err != nil {
		t.Fatal(err)
	}
	type key struct{ project, state, sid string }
	want := map[key]bool{
		{"live", StateLive, "other"}:          true,
		{"paused-bare", StatePaused, ""}:      true,
		{"paused-old", StatePaused, "pauser"}: true,
		{"resumed", StateLive, "resumer"}:     true,
	}
	if len(got) != len(want) {
		t.Fatalf("got %d entries, want %d: %+v", len(got), len(want), got)
	}
	for _, s := range got {
		if !want[key{s.Project, s.State, s.SessionID}] {
			t.Errorf("unexpected entry %+v", s)
		}
	}
}

// #290 criteria 1 and 5: with All, every badge is listed (without a project,
// the caller's own, outside its window as stale), paused detection is
// unchanged, and a stale badge doesn't hide its project's paused entry.
func TestActiveProjectsAll(t *testing.T) {
	root := t.TempDir()
	ws := t.TempDir()
	now := time.Now()
	opts := ActiveOptions{
		WorkspaceRoot: ws, Now: now, ActiveWindow: 4 * time.Hour, DirtyWindow: 48 * time.Hour,
		ExcludeSessionID: "me", All: true,
	}
	mk := func(id, content string, age time.Duration) {
		writeCtx(t, root, id, content)
		touch(t, ContextFile(root, id), now.Add(-age))
	}
	mk("live", `{"area":"a","project":"p-live","dirty":false,"worktree":"/w/wt"}`, time.Hour)
	mk("old", `{"area":"a","project":"p-stale","dirty":false}`, 10*time.Hour)
	mk("np-live", `{"area":"a","dirty":false}`, time.Hour)
	mk("np-old", `{"dirty":false}`, 10*time.Hour)
	mk("np-dirty", `{"dirty":true}`, 10*time.Hour) // criterion 5: outside the clean window, within the dirty one
	mk("me", `{"area":"a","project":"mine","dirty":false}`, time.Minute)
	writeResume(t, ws, "p-paused", now.Add(-59*time.Hour))
	mk("pauser", `{"area":"a","project":"p-paused","dirty":true,"paused":true}`, 60*time.Hour)
	writeResume(t, ws, "p-bare", now.Add(-time.Hour))
	// A stale, unmarked badge on a paused project: listed as stale, and the
	// project keeps its paused entry from resume.md.
	writeResume(t, ws, "p-hidden", now.Add(-time.Hour))
	mk("lingerer", `{"area":"a","project":"p-hidden","dirty":false}`, 10*time.Hour)

	got, _, err := ActiveProjects(root, opts)
	if err != nil {
		t.Fatal(err)
	}
	type key struct{ project, state, sid string }
	keys := make([]key, 0, len(got))
	for _, s := range got {
		keys = append(keys, key{s.Project, s.State, s.SessionID})
	}
	want := []key{ // sorted: project, state, session ID; no project first
		{"", StateLive, "np-dirty"},
		{"", StateLive, "np-live"},
		{"", StateStale, "np-old"},
		{"mine", StateLive, "me"},
		{"p-bare", StatePaused, ""},
		{"p-hidden", StatePaused, ""},
		{"p-hidden", StateStale, "lingerer"},
		{"p-live", StateLive, "live"},
		{"p-paused", StatePaused, "pauser"},
		{"p-stale", StateStale, "old"},
	}
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("All listing:\n got %v\nwant %v", keys, want)
	}
	for _, s := range got {
		wantWT := ""
		if s.SessionID == "live" {
			wantWT = filepath.FromSlash("/w/wt")
		}
		if s.Worktree != wantWT {
			t.Errorf("%s: Worktree = %q, want %q", s.SessionID, s.Worktree, wantWT)
		}
	}

	// #290 A4: the same badges without All give today's listing.
	opts.All = false
	got, _, err = ActiveProjects(root, opts)
	if err != nil {
		t.Fatal(err)
	}
	keys = make([]key, 0, len(got))
	for _, s := range got {
		keys = append(keys, key{s.Project, s.State, s.SessionID})
	}
	want = []key{
		{"p-bare", StatePaused, ""},
		{"p-hidden", StatePaused, ""},
		{"p-live", StateLive, "live"},
		{"p-paused", StatePaused, "pauser"},
	}
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("listing without All:\n got %v\nwant %v", keys, want)
	}
}

// Only regular files are read as badges: a link named like a badge (to a
// regular badge elsewhere) and a directory named like one are skipped, and
// the regular badge beside them is still listed with its own time.
func TestActiveProjectsReadsOnlyRegularBadges(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	opts := ActiveOptions{Now: now, ActiveWindow: 4 * time.Hour, DirtyWindow: 48 * time.Hour, All: true}

	writeCtx(t, root, "real", `{"area":"a","project":"p-real","dirty":false}`)
	mt := now.Add(-time.Hour).Truncate(time.Second)
	touch(t, ContextFile(root, "real"), mt)

	if err := os.Mkdir(ContextFile(root, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "elsewhere.json")
	if err := os.WriteFile(target, []byte(`{"area":"a","project":"p-linked","dirty":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	linked := true
	if err := os.Symlink(target, ContextFile(root, "linked")); err != nil {
		linked = false // e.g. Windows without the symlink privilege
		t.Logf("symlink not created, link case not checked: %v", err)
	}
	unread := map[string]bool{}
	opts.Unreadable = func(id string, _ error) { unread[id] = true }

	got, _, err := ActiveProjects(root, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].SessionID != "real" || got[0].Project != "p-real" {
		t.Fatalf("got %+v, want only the regular badge %q (link checked: %t)", got, "real", linked)
	}
	if !got[0].MTime.Equal(mt) {
		t.Errorf("MTime = %v, want %v", got[0].MTime, mt)
	}
	if !unread["dir"] || unread["linked"] != linked || unread["real"] {
		t.Errorf("reported as unreadable: %v (link checked: %t)", unread, linked)
	}
}

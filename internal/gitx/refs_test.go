package gitx

import (
	"context"
	"strings"
	"testing"
)

// The branches HEAD and origin/HEAD name are read by their full names, whatever tags
// are called like them.
func TestBranchNamesBesideTags(t *testing.T) {
	ctx, dir := initRepo(t)
	mustRun(t, ctx, dir, "update-ref", OriginRef("main"), "HEAD")
	mustRun(t, ctx, dir, "symbolic-ref", OriginRef("HEAD"), OriginRef("main"))
	for _, tag := range []string{"main", "origin/main", "heads/main"} {
		mustRun(t, ctx, dir, "tag", tag)
	}
	if b, err := HeadBranch(ctx, dir); err != nil || b != "main" {
		t.Errorf("HeadBranch = %q, %v", b, err)
	}
	if b := DefaultBranch(ctx, dir); b != "main" {
		t.Errorf("DefaultBranch = %q", b)
	}
}

func TestDefaultBranchFallsBack(t *testing.T) {
	ctx, dir := initRepo(t)
	if b := DefaultBranch(ctx, dir); b != "main" {
		t.Errorf("DefaultBranch = %q", b)
	}
}

func TestBranchNamesAreExact(t *testing.T) {
	const name = "x\u00a0"
	ctx, dir := initRepo(t)
	mustRun(t, ctx, dir, "switch", "--quiet", "-c", name)
	mustRun(t, ctx, dir, "update-ref", OriginRef(name), "HEAD")
	mustRun(t, ctx, dir, "symbolic-ref", OriginRef("HEAD"), OriginRef(name))
	if b, err := HeadBranch(ctx, dir); err != nil || b != name {
		t.Errorf("HeadBranch = %q, %v", b, err)
	}
	if b, err := RemoteHead(ctx, dir); err != nil || b != name {
		t.Errorf("RemoteHead = %q, %v", b, err)
	}
	list, err := WorktreeList(ctx, dir)
	if err != nil || len(list) != 1 || list[0].Branch != name || list[0].Misread {
		t.Errorf("WorktreeList = %+v, %v", list, err)
	}
	if err := branchUnused(ctx, dir, BranchRef(name)); err == nil {
		t.Error("the checked-out branch counts as unused")
	}
	if err := branchUnused(ctx, dir, BranchRef("x")); err != nil {
		t.Errorf("another branch counts as used: %v", err)
	}
}

func TestRefTip(t *testing.T) {
	ctx, dir := initRepo(t)
	at := mustRun(t, ctx, dir, "rev-parse", "HEAD")
	mustRun(t, ctx, dir, "symbolic-ref", "refs/heads/alias", "refs/heads/main")
	mustRun(t, ctx, dir, "tag", "refs/heads/tagged")
	for ref, want := range map[string]string{"refs/heads/main": at, "refs/heads/alias": at, "refs/heads/tagged": "", "refs/heads/none": ""} {
		if got, err := RefTip(ctx, dir, ref); err != nil || got != want {
			t.Errorf("RefTip(%s) = %q, %v, want %q", ref, got, err, want)
		}
		if got := RefExists(ctx, dir, ref); got != (want != "") {
			t.Errorf("RefExists(%s) = %v", ref, got)
		}
	}
	if got, err := RefTarget(ctx, dir, "refs/heads/alias"); err != nil || got != "refs/heads/main" {
		t.Errorf("RefTarget = %q", got)
	}
	if _, err := RefTip(context.Background(), dir, "refs/heads/a\nb"); err == nil {
		t.Error("a name with a line break was accepted")
	}
}

func TestHistoryErrorIsGitsOwn(t *testing.T) {
	ctx, dir := initRepo(t)
	_, err := LogOneline(ctx, dir, "nothing..HEAD")
	if err == nil || strings.Contains(err.Error(), "hint:") {
		t.Errorf("error = %v", err)
	}
	if _, err := LogOneline(ctx, dir, "HEAD"); err != nil {
		t.Error(err)
	}
}

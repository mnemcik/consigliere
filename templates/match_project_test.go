package templates

import (
	"io/fs"
	"strings"
	"testing"
)

// /match-project hands the user's prompt to cg match. Claude Code inserts
// $ARGUMENTS as typed, with no quoting, so a shell fence holding it would
// let the shell break on an apostrophe or expand $, $( … ), backticks and
// globs in the prompt. The prompt goes in as one single-quoted
// argument, each quote in it closed, escaped and reopened (#397).
func TestMatchProjectQuotesThePrompt(t *testing.T) {
	data, err := fs.ReadFile(FS, "commands/match-project.md")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	for _, problem := range checkMatchProject(string(data)) {
		t.Error(problem)
	}
}

// checkMatchProject returns what keeps the prompt from reaching cg match as
// one literal argument in match-project.md.
func checkMatchProject(doc string) []string {
	var found []string
	fences, _, _ := splitFences(doc)
	quoted := false
	for _, f := range fences {
		if !shellFences[f.lang] {
			continue
		}
		if strings.Contains(f.body, "$ARGUMENTS") {
			found = append(found, "a shell fence holds $ARGUMENTS: "+strings.TrimSpace(f.body))
		}
		if strings.TrimSpace(f.body) == "cg match '<prompt>'" {
			quoted = true
		}
	}
	if !quoted {
		found = append(found, "no shell fence runs cg match '<prompt>'")
	}
	if !strings.Contains(doc, "`'\\''`") {
		found = append(found, "the rule to write ' as '\\'' is missing")
	}
	return found
}

func TestCheckMatchProject(t *testing.T) {
	good := "Prompt:\n\n$ARGUMENTS\n\n```bash\ncg match '<prompt>'\n```\n\nWrite every `'` as `'\\''`.\n"
	if found := checkMatchProject(good); len(found) != 0 {
		t.Errorf("reported the fixed form: %v", found)
	}
	const rule = "\n\nWrite every `'` as `'\\''`.\n"
	const quotedFence = "```bash\ncg match '<prompt>'\n```\n"
	// Each case names the problem it must be reported for.
	bad := []struct{ name, doc, want string }{
		{"unquoted (the old Step 1)", "```bash\ncg match $ARGUMENTS\n```" + rule, "holds $ARGUMENTS"},
		{"double quotes", "```bash\ncg match \"$ARGUMENTS\"\n```" + rule, "holds $ARGUMENTS"},
		{"quoted fence plus an unquoted one", quotedFence + "```bash\ncg match $ARGUMENTS\n```" + rule, "holds $ARGUMENTS"},
		{"no quoted fence", "Run cg match." + rule, "no shell fence runs"},
		{"no escape rule", quotedFence, "rule to write"},
		{"fence not a shell fence", "```text\ncg match '<prompt>'\n```" + rule, "no shell fence runs"},
	}
	for _, c := range bad {
		found := checkMatchProject(c.doc)
		if !strings.Contains(strings.Join(found, "\n"), c.want) {
			t.Errorf("%s: want a problem containing %q, got %v", c.name, c.want, found)
		}
	}
}

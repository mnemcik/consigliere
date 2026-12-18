package templates

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

// /cg-init passes nothing the user typed to the shell. Claude Code inserts
// $ARGUMENTS as typed, with no quoting, so the command offers exactly two
// fixed commands, cg init and cg init --force, and the user's text stays
// outside every fence as data (#408).
func TestCgInitRunsOnlyFixedCommands(t *testing.T) {
	data, err := fs.ReadFile(FS, "commands/cg-init.md")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	for _, problem := range checkCgInit(string(data)) {
		t.Error(problem)
	}
}

// cgInitCommands are the only shell fence bodies cg-init.md may hold.
var cgInitCommands = []string{"cg init", "cg init --force"}

// Claude Code's indexed argument placeholders, substituted as unquoted as
// $ARGUMENTS: $ARGUMENTS[N] and $N.
var otherPlaceholder = regexp.MustCompile(`\$ARGUMENTS\[|\$[0-9]`)

// An inline code span holding $ARGUMENTS.
var argumentsInCode = regexp.MustCompile("`[^`\n]*\\$ARGUMENTS[^`\n]*`")

// checkCgInit returns what lets the user's text, or a command other than
// the two fixed ones, reach the shell in cg-init.md.
func checkCgInit(doc string) []string {
	var found []string
	fences, rest, bad := splitFences(doc)
	if bad {
		found = append(found, "the fences don't parse")
	}
	if m := otherPlaceholder.FindString(doc); m != "" {
		found = append(found, "the file holds another argument placeholder: "+m)
	}
	if argumentsInCode.MatchString(rest) {
		found = append(found, "an inline code span holds $ARGUMENTS")
	}
	dataLines := 0
	for _, line := range strings.Split(rest, "\n") {
		if strings.TrimSpace(line) == "$ARGUMENTS" {
			dataLines++
		}
	}
	if strings.Count(rest, "$ARGUMENTS") != 1 || dataLines != 1 {
		found = append(found, "$ARGUMENTS does not appear exactly once outside the fences, on a line of its own")
	}
	count := map[string]int{}
	for _, f := range fences {
		body := strings.TrimSpace(f.body)
		if strings.Contains(f.body, "$ARGUMENTS") {
			found = append(found, "a fence holds $ARGUMENTS: "+body)
		}
		if f.lang == "x" { // splitFences' name for a fence with no info string
			found = append(found, "an untagged fence: "+body)
			continue
		}
		if shellFences[f.lang] {
			if body != cgInitCommands[0] && body != cgInitCommands[1] {
				found = append(found, "a shell fence runs something other than cg init or cg init --force: "+body)
				continue
			}
			count[body]++
			continue
		}
		for _, line := range strings.Split(f.body, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "cg") || strings.HasPrefix(line, "$ cg") {
				found = append(found, "a fence that is not a shell fence holds a cg command: "+line)
				break
			}
		}
	}
	for _, c := range cgInitCommands {
		switch n := count[c]; {
		case n == 0:
			found = append(found, "no shell fence runs "+c)
		case n > 1:
			found = append(found, "more than one shell fence runs "+c)
		}
	}
	return found
}

func TestCheckCgInit(t *testing.T) {
	const initFence = "```bash\ncg init\n```\n"
	const forceFence = "```bash\ncg init --force\n```\n"
	good := "Text:\n\n$ARGUMENTS\n\n" + initFence + "\n" + forceFence
	if found := checkCgInit(good); len(found) != 0 {
		t.Errorf("reported the fixed form: %v", found)
	}
	// Each case names the problem it must be reported for.
	bad := []struct{ name, doc, want string }{
		{"unquoted (the old step)", "```bash\ncg init $ARGUMENTS\n```\n", "holds $ARGUMENTS"},
		{"double quotes", "```bash\ncg init \"$ARGUMENTS\"\n```\n" + initFence + forceFence, "holds $ARGUMENTS"},
		{"a third shell fence", initFence + forceFence + "```bash\ncg init --wizard\n```\n", "something other than"},
		{"no --force fence", initFence, "no shell fence runs cg init --force"},
		{"duplicated fence", initFence + initFence + forceFence, "more than one shell fence runs cg init\n"},
		{"both commands in one fence", "```bash\ncg init\ncg init --force\n```\n", "something other than"},
		{"text fences", "```text\ncg init\n```\n```text\ncg init --force\n```\n", "not a shell fence holds a cg command"},
		{"untagged fence with the old step", initFence + forceFence + "```\ncg init $ARGUMENTS\n```\n", "holds $ARGUMENTS"},
		{"untagged fence, not a cg line", initFence + forceFence + "```\necho $ARGUMENTS\n```\n", "holds $ARGUMENTS"},
		{"prompt-prefixed cg in a text fence", initFence + forceFence + "```text\n$ cg init --wizard\n```\n", "not a shell fence holds a cg command"},
		{"unclosed fence", initFence + forceFence + "```bash\ncg init\n", "don't parse"},
		{"no data line", initFence + forceFence, "does not appear exactly once"},
		{"data line twice", "$ARGUMENTS\n\n$ARGUMENTS\n\n" + initFence + forceFence, "does not appear exactly once"},
		{"data line not on its own", "Text: $ARGUMENTS\n\n" + initFence + forceFence, "does not appear exactly once"},
		{"$ARGUMENTS in inline code", "$ARGUMENTS\n\nRun `cg init $ARGUMENTS` now.\n\n" + initFence + forceFence, "inline code span holds $ARGUMENTS"},
		{"$0 in prose", "$ARGUMENTS\n\nThe flag is $0.\n\n" + initFence + forceFence, "another argument placeholder: $0"},
		{"$1 in inline code", "$ARGUMENTS\n\nRun `cg init $1`.\n\n" + initFence + forceFence, "another argument placeholder: $1"},
		{"$ARGUMENTS[0] in a fence", "$ARGUMENTS\n\n" + initFence + forceFence + "```text\nsh -c $ARGUMENTS[0]\n```\n", "another argument placeholder: $ARGUMENTS["},
		{"untagged fence with $0", "$ARGUMENTS\n\n" + initFence + forceFence + "```\necho $0\n```\n", "an untagged fence"},
	}
	for _, c := range bad {
		found := checkCgInit(c.doc)
		if !strings.Contains(strings.Join(found, "\n")+"\n", c.want) {
			t.Errorf("%s: want a problem containing %q, got %v", c.name, c.want, found)
		}
	}
}

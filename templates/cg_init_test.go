package templates

import (
	"io/fs"
	"strings"
	"testing"
)

// /cg-init passes nothing the user typed to the shell. Claude Code inserts
// $ARGUMENTS as typed, with no quoting, so the command offers exactly two
// fixed commands, cg init and cg init --force, and the user's text stays on
// a line of its own, outside every fence, as data (#408).
func TestCgInitRunsOnlyFixedCommands(t *testing.T) {
	data, err := fs.ReadFile(FS, "commands/cg-init.md")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	for _, problem := range checkCgInit(string(data)) {
		t.Error(problem)
	}
}

// cgInitCommands are the only fence bodies cg-init.md may hold, each in a
// bash fence.
var cgInitCommands = []string{"cg init", "cg init --force"}

// cgInitKeys are the only frontmatter keys cg-init.md may have. An
// arguments key would declare named placeholders ($name).
var cgInitKeys = map[string]bool{"description": true, "allowed-tools": true, "argument-hint": true}

// checkCgInit returns what cg-init.md holds beyond what it may: the check
// is an allowlist, because Claude Code has more ways to insert arguments
// ($ARGUMENTS[N], $N, $name) and to run commands (!`…`, ```! fences) than a
// list of forms to refuse would keep up with.
func checkCgInit(doc string) []string {
	var found []string
	doc = strings.ReplaceAll(doc, "\r\n", "\n")
	fences, _, bad := splitFences(doc)
	if bad {
		found = append(found, "the fences don't parse")
	}

	for _, key := range frontmatterKeys(doc) {
		if !cgInitKeys[key] {
			found = append(found, "a frontmatter key other than description, allowed-tools and argument-hint: "+key)
		}
	}

	count := map[string]int{}
	for _, f := range fences {
		body := strings.TrimSpace(f.body)
		if f.lang != "bash" || (body != cgInitCommands[0] && body != cgInitCommands[1]) {
			found = append(found, "a fence other than a bash fence running cg init or cg init --force: "+body)
			continue
		}
		count[body]++
	}
	for _, c := range cgInitCommands {
		switch n := count[c]; {
		case n == 0:
			found = append(found, "no bash fence runs "+c)
		case n > 1:
			found = append(found, "more than one bash fence runs "+c)
		}
	}

	// The only $ in the file is the data line: exactly $ARGUMENTS, with a
	// blank line before and after it. A data line inside a fence is
	// reported by the fence rule above.
	lines := strings.Split(doc, "\n")
	data := 0
	for i, line := range lines {
		if line == "$ARGUMENTS" && i > 0 && i+1 < len(lines) &&
			strings.TrimSpace(lines[i-1]) == "" && strings.TrimSpace(lines[i+1]) == "" {
			data++
		}
	}
	if data != 1 || strings.Count(doc, "$") != 1 {
		found = append(found, "the file holds a $ other than the one $ARGUMENTS data line on its own between blank lines")
	}

	if strings.Contains(doc, "!`") {
		found = append(found, "the file holds !` (dynamic context, which runs a command)")
	}
	return found
}

// frontmatterKeys returns the top-level keys of the YAML frontmatter that
// opens doc, or none if it has none.
func frontmatterKeys(doc string) []string {
	if !strings.HasPrefix(doc, "---\n") {
		return nil
	}
	end := strings.Index(doc[4:], "\n---\n")
	if end < 0 {
		return []string{"(frontmatter not closed)"}
	}
	var keys []string
	for _, line := range strings.Split(doc[4:4+end], "\n") {
		if line == "" || line[0] == ' ' || line[0] == '\t' || line[0] == '#' {
			continue
		}
		key, _, _ := strings.Cut(line, ":")
		keys = append(keys, strings.TrimSpace(key))
	}
	return keys
}

func TestCheckCgInit(t *testing.T) {
	const front = "---\ndescription: >-\n  Bootstrap.\nallowed-tools: Bash\nargument-hint: \"[--force]\"\n---\n\n"
	const data = "Text:\n\n$ARGUMENTS\n\nEnd of the user's text.\n\n"
	const initFence = "```bash\ncg init\n```\n"
	const forceFence = "```bash\ncg init --force\n```\n"
	const both = initFence + "\n" + forceFence
	good := front + data + both
	if found := checkCgInit(good); len(found) != 0 {
		t.Errorf("reported the fixed form: %v", found)
	}
	if found := checkCgInit(strings.ReplaceAll(good, "\n", "\r\n")); len(found) != 0 {
		t.Errorf("reported the fixed form with CRLF line endings: %v", found)
	}
	// Each case names the problem it must be reported for.
	bad := []struct{ name, doc, want string }{
		{"unquoted (the old step)", front + "```bash\ncg init $ARGUMENTS\n```\n", "a fence other than"},
		{"double quotes", front + "```bash\ncg init \"$ARGUMENTS\"\n```\n" + both, "a fence other than"},
		{"a third bash fence", front + data + both + "```bash\ncg init --wizard\n```\n", "a fence other than"},
		{"sh instead of bash", front + data + "```sh\ncg init\n```\n" + forceFence, "a fence other than"},
		{"no --force fence", front + data + initFence, "no bash fence runs cg init --force\n"},
		{"duplicated fence", front + data + initFence + both, "more than one bash fence runs cg init\n"},
		{"both commands in one fence", front + data + "```bash\ncg init\ncg init --force\n```\n", "a fence other than"},
		{"text fences", front + data + "```text\ncg init\n```\n```text\ncg init --force\n```\n", "a fence other than"},
		{"untagged fence", front + data + both + "```\necho hi\n```\n", "a fence other than"},
		{"{} fence", front + data + both + "```{}\necho hi\n```\n", "a fence other than"},
		{"! fence", front + data + both + "```!\necho hi\n```\n", "a fence other than"},
		{"~~~ fence", front + data + both + "~~~\necho hi\n~~~\n", "a fence other than"},
		{"unclosed fence", front + data + both + "```bash\ncg init\n", "don't parse"},
		{"inline !`", front + data + both + "Today: !`date`\n", "holds !`"},
		{"arguments key", "---\narguments: [flag]\n---\n\n" + data + both, "frontmatter key other than"},
		{"named placeholder", "---\narguments: [flag]\n---\n\n" + data + "Run `cg init $flag`.\n\n" + both, "holds a $ other than"},
		{"$0 in prose", front + data + "The flag is $0.\n\n" + both, "holds a $ other than"},
		{"$1 in inline code", front + data + "Run `cg init $1`.\n\n" + both, "holds a $ other than"},
		{"$ARGUMENTS[0]", front + data + "Run `cg init $ARGUMENTS[0]`.\n\n" + both, "holds a $ other than"},
		{"$ARGUMENTS in inline code", front + data + "Run `cg init $ARGUMENTS` now.\n\n" + both, "holds a $ other than"},
		{"multi-line code span around the data line", front + "Text: `\n$ARGUMENTS\n`\n\n" + both, "holds a $ other than"},
		{"no data line", front + both, "holds a $ other than"},
		{"data line twice", front + data + data + both, "holds a $ other than"},
		{"data line not on its own", front + "Text: $ARGUMENTS\n\n" + both, "holds a $ other than"},
		{"$ARGUMENTS in an untagged fence", front + data + both + "```\ncg init $ARGUMENTS\n```\n", "a fence other than"},
	}
	for _, c := range bad {
		found := checkCgInit(c.doc)
		if !strings.Contains(strings.Join(found, "\n")+"\n", c.want) {
			t.Errorf("%s: want a problem containing %q, got %v", c.name, c.want, found)
		}
	}
}

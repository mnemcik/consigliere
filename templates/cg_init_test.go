package templates

import (
	"io/fs"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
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
	fences, rest, bad := splitFences(doc)
	if bad {
		found = append(found, "the fences don't parse")
	}
	// Code that splitFences doesn't take as a fence is still code: an
	// indented code block, or a line that looks like a fence opener but
	// isn't one (a backtick in its info string, for example).
	for _, line := range strings.Split(rest, "\n") {
		trimmed := strings.TrimLeft(line, " \t")
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			found = append(found, "a line opens a fence that is not read as one: "+line)
		} else if trimmed != "" && (strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "\t")) {
			found = append(found, "an indented code block: "+line)
		}
	}

	keys, problem := frontmatterKeys(doc)
	if problem != "" {
		found = append(found, problem)
	}
	for _, key := range keys {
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
// opens doc, parsed as YAML so that indented keys count too. A file that
// doesn't open with a line that is exactly --- (a BOM or trailing space
// included), or whose frontmatter isn't closed or doesn't parse, is a
// problem rather than a file without frontmatter: the check fails closed.
func frontmatterKeys(doc string) ([]string, string) {
	if !strings.HasPrefix(doc, "---\n") {
		return nil, "the file does not open with a frontmatter line that is exactly ---"
	}
	end := strings.Index(doc[4:], "\n---\n")
	if end < 0 {
		return nil, "the frontmatter is not closed by a line that is exactly ---"
	}
	var front map[string]any
	if err := yaml.Unmarshal([]byte(doc[4:4+end+1]), &front); err != nil {
		return nil, "the frontmatter does not parse: " + err.Error()
	}
	var keys []string
	for key := range front {
		keys = append(keys, key)
	}
	return keys, ""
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
		{"indented code block", front + data + both + "Then:\n\n    cg init --wizard\n", "an indented code block"},
		{"opener with a backtick in its info string", front + data + "```bash `\nrm -rf x\n" + both, "not read as one"},
		{"hooks key", "---\nallowed-tools: Bash\nhooks: {}\n---\n\n" + data + both, "frontmatter key other than"},
		{"indented keys", "---\n  allowed-tools: Bash\n  hooks: {}\n---\n\n" + data + both, "frontmatter key other than"},
		{"opener with a trailing space", "--- \nhooks: {}\n---\n\n" + data + both, "does not open with"},
		{"BOM before the opener", "\ufeff---\nhooks: {}\n---\n\n" + data + both, "does not open with"},
		{"no frontmatter", data + both, "does not open with"},
		{"frontmatter not closed", "---\nallowed-tools: Bash\n" + data + both, "not closed"},
		{"frontmatter not YAML", "---\n: : :\n\t- x\n---\n\n" + data + both, "does not parse"},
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
		{"echo $ARGUMENTS in an untagged fence", front + data + both + "```\necho $ARGUMENTS\n```\n", "a fence other than"},
		{"echo $0 in an untagged fence", front + data + both + "```\necho $0\n```\n", "holds a $ other than"},
		{"$1 in a fence", front + data + both + "```text\nsh -c $1\n```\n", "holds a $ other than"},
		{"$ARGUMENTS[0] in a fence", front + data + both + "```text\nsh -c $ARGUMENTS[0]\n```\n", "holds a $ other than"},
	}
	for _, c := range bad {
		found := checkCgInit(c.doc)
		if !strings.Contains(strings.Join(found, "\n")+"\n", c.want) {
			t.Errorf("%s: want a problem containing %q, got %v", c.name, c.want, found)
		}
	}
}

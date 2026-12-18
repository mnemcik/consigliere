package cmd

import (
	"bytes"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/mnemcik/consigliere/internal/extension"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// No command prints a repo or registry value with its credentials: not in
// its own output, its --json, or its errors, including git's error text that
// quotes the value. Every remote here is unreachable (127.0.0.1:1), so each
// command fails as it reaches the network.
func TestNoCommandPrintsRepoCredentials(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
	t.Setenv("CONSIGLIERE_EXTENSIONS_REGISTRY", "")
	const secret = "s3cr3t"
	cfgHome := t.TempDir()
	root, _ := shareWorkspace(t)
	cfg, err := workspace.Detect(root)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Share.Audiences["team"] = workspace.ShareAudience{
		Repo:     gitx.NewRepo("https://user:" + secret + "@127.0.0.1:1/share.git"),
		Projects: cfg.Share.Audiences["team"].Projects,
	}
	cfg.Registries = map[string]gitx.Repo{
		"raw": gitx.NewRepo("https://user:" + secret + "@127.0.0.1:1/index.json"),
		"git": gitx.NewRepo("https://user:" + secret + "@127.0.0.1:1/registry.git"),
	}
	cfg.Extensions = []workspace.ExtensionRef{
		{Name: "p", Version: "0.1.0", Source: workspace.ExtSourceDirect,
			Repo: gitx.NewRepo("https://user:" + secret + "@127.0.0.1:1/p.git")},
		{Name: "q", Version: "0.1.0", Source: workspace.ExtSourceDirect,
			Repo: gitx.NewRepo("x::user:" + secret + "@127.0.0.1:1/q")},
	}
	if err := cfg.Save(root); err != nil {
		t.Fatal(err)
	}

	// Each run, and the text that shows it reached the step that reads the
	// value (so a command failing earlier can't pass).
	runs := []struct {
		args  []string
		stage string
	}{
		{[]string{"extension", "list"}, "https://***@127.0.0.1:1/p.git"},
		{[]string{"extension", "list", "--json"}, `"x::***"`},
		{[]string{"extension", "install", "https://user:" + secret + "@127.0.0.1:1/x.git"}, "fetching https://***@"},
		{[]string{"extension", "install", "x::https://user:" + secret + "@127.0.0.1:1/x"}, "fetching x::***"},
		{[]string{"extension", "install", "raw/foo"}, "fetching registry https://***@"},
		{[]string{"extension", "install", "git/foo"}, "cloning registry https://***@"},
		{[]string{"extension", "update", "p"}, `fetching "p"`},
		{[]string{"extension", "update", "q"}, `fetching "q"`},
		{[]string{"share", "status"}, "reading share repo https://***@"},
	}
	for _, r := range runs {
		var out string
		var err error
		if r.args[0] == "share" {
			out, err = runShare(t, root, r.args[1:]...)
		} else {
			out, err = runExtCfg(t, cfgHome, root, r.args[1:]...)
		}
		text := out
		if err != nil {
			text += "\nerror: " + err.Error()
		}
		if strings.Contains(text, secret) {
			t.Errorf("cg %s printed a credential:\n%s", strings.Join(r.args, " "), text)
		}
		if !strings.Contains(text, r.stage) {
			t.Errorf("cg %s didn't reach %q:\n%s", strings.Join(r.args, " "), r.stage, text)
		}
	}
}

// The install summary's source line hides the repo's credentials.
func TestInstallSummaryHidesRepoCredentials(t *testing.T) {
	buf := new(bytes.Buffer)
	c := &cobra.Command{}
	c.SetOut(buf)
	m := &extension.Manifest{Name: "p", Version: "0.1.0", Description: "d"}
	for _, alias := range []string{"", "priv"} {
		printInstallSummary(c, m, "/tmp/p", workspace.ExtSourceDirect, alias, gitx.NewRepo("https://user:s3cr3t@h/p.git"), "")
	}
	if strings.Contains(buf.String(), "s3cr3t") || !strings.Contains(buf.String(), "https://***@h/p.git") {
		t.Errorf("summary:\n%s", buf)
	}
}

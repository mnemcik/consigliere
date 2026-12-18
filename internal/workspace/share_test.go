package workspace

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/share"
)

func TestShareConfigRoundTrips(t *testing.T) {
	dir := t.TempDir()
	cfg := &Config{
		Type:    TypeConsigliere,
		Version: "1.0.0",
		Share: &ShareConfig{
			Owner:    "Ada Owner",
			Denylist: []string{"acme"},
			Audiences: map[string]ShareAudience{
				"team-a": {
					Repo:        gitx.NewRepo("git@github.com:org/share.git"),
					AuthorEmail: "ada@example.com",
					Projects: map[string]ShareProject{
						"pilot": {Include: []string{"log.md"}, Acknowledged: []ShareAck{{Rule: "local-path", Hash: "6c54c54b471a3e54"}}},
					},
				},
			},
		},
	}
	if err := cfg.Save(dir); err != nil {
		t.Fatal(err)
	}
	got, err := Detect(dir)
	if err != nil || got == nil {
		t.Fatalf("Detect: %v %v", got, err)
	}
	if !reflect.DeepEqual(got.Share, cfg.Share) {
		t.Errorf("share block did not round-trip:\ngot  %+v\nwant %+v", got.Share, cfg.Share)
	}
	if got.Share.Audiences["team-a"].BranchOrDefault() != DefaultShareBranch {
		t.Errorf("empty branch must default to %s", DefaultShareBranch)
	}
}

func TestShareConfigOmittedWhenNil(t *testing.T) {
	dir := t.TempDir()
	if err := (&Config{Type: TypeConsigliere, Version: "1.0.0"}).Save(dir); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, ConfigFile))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "share") {
		t.Errorf("a nil share block must not be written:\n%s", data)
	}
}

func TestShareConfigValidate(t *testing.T) {
	ok := ShareProject{}
	cases := map[string]struct {
		cfg     *ShareConfig
		wantErr string
	}{
		"nil is valid":   {nil, ""},
		"valid":          {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("r"), Projects: map[string]ShareProject{"p": ok}}}}, ""},
		"bad name":       {&ShareConfig{Audiences: map[string]ShareAudience{"Team A": {Repo: gitx.NewRepo("r"), Projects: map[string]ShareProject{"p": ok}}}}, "names are lowercase"},
		"no repo":        {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Projects: map[string]ShareProject{"p": ok}}}}, "has no repo"},
		"no projects":    {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("r")}}}, "shares no projects"},
		"bad slug":       {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("r"), Projects: map[string]ShareProject{"../x": ok}}}}, "not a project slug"},
		"incomplete ack": {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("r"), Projects: map[string]ShareProject{"p": {Acknowledged: []ShareAck{{Rule: "token"}}}}}}}, "needs both rule and hash"},
		"blank repo":     {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("   "), Projects: map[string]ShareProject{"p": ok}}}}, "has no repo"},
		"dash branch":    {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("r"), Branch: "-x", Projects: map[string]ShareProject{"p": ok}}}}, "not a usable branch"},
		"space branch":   {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("r"), Branch: "a b", Projects: map[string]ShareProject{"p": ok}}}}, "not a usable branch"},
		"dotdot branch":  {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("r"), Branch: "a..b", Projects: map[string]ShareProject{"p": ok}}}}, "not a usable branch"},
		"empty include":  {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("r"), Projects: map[string]ShareProject{"p": {Include: []string{" "}}}}}}, "empty entry"},
		"same target": {&ShareConfig{Audiences: map[string]ShareAudience{
			"a": {Repo: gitx.NewRepo("git@github.com:org/share.git"), Projects: map[string]ShareProject{"p": ok}},
			"b": {Repo: gitx.NewRepo("git@github.com:Org/Share"), Branch: "main", Projects: map[string]ShareProject{"q": ok}},
		}}, "same repo and branch"},
		"option repo": {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("--upload-pack=x"), Projects: map[string]ShareProject{"p": ok}}}}, "cannot start with '-'"},
		// #406 S1, S2 (A1): control characters anywhere, whitespace only where a URL's userinfo is.
		"space in userinfo": {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("https://user:se cret@example.com/r.git"), Projects: map[string]ShareProject{"p": ok}}}}, "no whitespace, '?' or '#' before its path"},
		"space in scheme":   {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("https ://user:token@example.com/r.git"), Projects: map[string]ShareProject{"p": ok}}}}, "needs a scheme"},
		"tab in host":       {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("ssh://u@exa\tmple.com/r"), Projects: map[string]ShareProject{"p": ok}}}}, "whitespace before its path"},
		"newline in repo":   {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("https://u:p@example.com/r\n"), Projects: map[string]ShareProject{"p": ok}}}}, "control characters"},
		"control in path":   {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("/srv/sh\x7fare.git"), Projects: map[string]ShareProject{"p": ok}}}}, "control characters"},
		// #412 V1: the URL forms the redaction would not read as one URL.
		"empty scheme":       {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("://user:tok@host/r"), Projects: map[string]ShareProject{"p": ok}}}}, "needs a scheme"},
		"digit scheme":       {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("1http://user:tok@host/r"), Projects: map[string]ShareProject{"p": ok}}}}, "needs a scheme"},
		"invisible scheme":   {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("http\u200b://user:tok@host/r"), Projects: map[string]ShareProject{"p": ok}}}}, "needs a scheme"},
		"query before creds": {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("https://host?user:tok@x/r"), Projects: map[string]ShareProject{"p": ok}}}}, "needs a scheme"},
		"hash before creds":  {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("https://host#user:tok@x/r"), Projects: map[string]ShareProject{"p": ok}}}}, "needs a scheme"},
		"no host":            {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("https:///user:tok@host/r"), Projects: map[string]ShareProject{"p": ok}}}}, "a host after it (only file:// may have none)"},
		"path with scheme":   {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("/srv/a://b"), Projects: map[string]ShareProject{"p": ok}}}}, "needs a scheme"},
		// git's <transport>::<address> form, with and without a URL address.
		"transport form":     {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("ext::user:tok@host/r"), Projects: map[string]ShareProject{"p": ok}}}}, "<transport>::<address> form is not supported"},
		"transport with url": {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("x::https://user:tok@host/r"), Projects: map[string]ShareProject{"p": ok}}}}, "<transport>::<address> form is not supported"},
		"query after path":   {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("https://host/r.git?x=1"), Projects: map[string]ShareProject{"p": ok}}}}, ""},
		"ssh url with port":  {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("ssh://git@host:22/r.git"), Projects: map[string]ShareProject{"p": ok}}}}, ""},
		"userinfo repo":      {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("https://user:token@example.com/r.git"), Projects: map[string]ShareProject{"p": ok}}}}, ""},
		"spaced local path":  {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("/Users/me/My Drive/share.git"), Projects: map[string]ShareProject{"p": ok}}}}, ""},
		"spaced windows dir": {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo(`C:\Users\Jane Doe\share`), Projects: map[string]ShareProject{"p": ok}}}}, ""},
		"spaced file url":    {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("file:///Volumes/My Drive/s.git"), Projects: map[string]ShareProject{"p": ok}}}}, ""},
		"spaced url path":    {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("https://example.com/my repo.git"), Projects: map[string]ShareProject{"p": ok}}}}, ""},
		"double slash":       {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("r"), Branch: "a//b", Projects: map[string]ShareProject{"p": ok}}}}, "not a usable branch"},
		"lock branch":        {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("r"), Branch: "a.lock", Projects: map[string]ShareProject{"p": ok}}}}, "not a usable branch"},
		"dot component":      {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("r"), Branch: "a/.b", Projects: map[string]ShareProject{"p": ok}}}}, "not a usable branch"},
		"HEAD branch":        {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("r"), Branch: "HEAD", Projects: map[string]ShareProject{"p": ok}}}}, "not a usable branch"},
		"release branch":     {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("r"), Branch: "release/1.0", Projects: map[string]ShareProject{"p": ok}}}}, ""},
		"reserved slug":      {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("r"), Projects: map[string]ShareProject{"readme.md": ok}}}}, "reserved"},
		"lock component":     {&ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo("r"), Branch: "foo.lock/bar", Projects: map[string]ShareProject{"p": ok}}}}, "not a usable branch"},
		"local paths differ by case": {&ShareConfig{Audiences: map[string]ShareAudience{
			"a": {Repo: gitx.NewRepo("/srv/Share"), Projects: map[string]ShareProject{"p": ok}},
			"b": {Repo: gitx.NewRepo("/srv/share"), Projects: map[string]ShareProject{"q": ok}},
		}}, ""},
		"same repo, other branch": {&ShareConfig{Audiences: map[string]ShareAudience{
			"a": {Repo: gitx.NewRepo("r"), Projects: map[string]ShareProject{"p": ok}},
			"b": {Repo: gitx.NewRepo("r"), Branch: "team-b", Projects: map[string]ShareProject{"q": ok}},
		}}, ""},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			err := tc.cfg.Validate()
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Fatalf("want error containing %q, got %v", tc.wantErr, err)
			}
		})
	}
}

func TestNormalizeRepo(t *testing.T) {
	for in, want := range map[string]string{
		"git@github.com:Org/Repo.git":  "git@github.com:org/repo",
		"github-work:Org/Repo":         "github-work:org/repo",
		"https://GitHub.com/Org/Repo/": "https://github.com/org/repo",
		"/srv/Share.git":               "/srv/Share",
		"file:///srv/Share":            "file:///srv/Share",
		`C:\Share`:                     `C:\Share`,
	} {
		if got := NormalizeRepo(in); got != want {
			t.Errorf("NormalizeRepo(%q) = %q, want %q", in, got, want)
		}
	}
}

// #412 P1: every repo the check accepts has its credentials hidden by the
// redaction cg prints repos through. The secret in each value is "s3cr3t".
func TestShareRepoAcceptedOnlyWhenRedacted(t *testing.T) {
	ok := ShareProject{}
	accepted := 0
	for _, repo := range []string{
		// The forms of #412 (scheme not well-formed; '?' or '#' before the credentials).
		"://user:s3cr3t@host/r", "1://user:s3cr3t@host/r", "1http://user:s3cr3t@host/r", "é://user:s3cr3t@host/r",
		"http\u200b://user:s3cr3t@host/r", "+://user:s3cr3t@host/r", "-x://user:s3cr3t@host/r",
		"https:///user:s3cr3t@host/r", "https:////user:s3cr3t@host/r", "ssh:///s3cr3t@host/r",
		"https://host?user:s3cr3t@x/r", "https://host#user:s3cr3t@x/r", "https://user?x:s3cr3t@host/r",
		"https://user#x:s3cr3t@host/r", "https://host?s3cr3t@x", "https://host#s3cr3t@x",
		// Whitespace in the scheme or before the path (#406 S1).
		"https ://user:s3cr3t@host/r", "https:// user:s3cr3t@host/r", "https://user:s3 cr3t@host/r",
		"https://user:s3cr3t\u00a0@host/r", "https://user:s3cr3t\t@host/r",
		// Well-formed URLs with credentials.
		"https://user:s3cr3t@example.com/r.git", "https://s3cr3t@github.com/o/r", "https://user:p@s3cr3t@host/x",
		"ssh://s3cr3t@host:22/r.git", "git+https://u:s3cr3t@host/r", "HTTPS://u:s3cr3t@host/r",
		"https://u:s3cr3t@host", "https://u:s3cr3t@host?x", "https://u:s3cr3t@host/r?x=y#z",
		// git's <transport>::<address> form, with and without a URL address.
		"ext::user:s3cr3t@host/r", "x::user:s3cr3t@host/r", "x::https://user:s3cr3t@host/r",
		"git+ssh::s3cr3t@host/r", " x::s3cr3t@host/r", "C::s3cr3t@host",
		"1x::user:s3cr3t@host/r", "0::s3cr3t@host", "::user:s3cr3t@host/r", "+x::user:s3cr3t@host/r",
		// Values that are not scheme URLs (#406 S2, #412 V3): nothing to redact, still accepted.
		"/Users/me/My Drive/share.git", `C:\Users\Jane Doe\share`, "file:///Volumes/My Drive/s.git",
		"git@github.com:org/r.git", "github-work:Org/Repo",
	} {
		cfg := &ShareConfig{Audiences: map[string]ShareAudience{"team": {Repo: gitx.NewRepo(repo), Projects: map[string]ShareProject{"p": ok}}}}
		if cfg.Validate() != nil {
			continue
		}
		accepted++
		if got := share.RedactURL(repo); strings.Contains(got, "s3cr3t") {
			t.Errorf("repo %q is accepted but printed as %q", repo, got)
		}
	}
	if accepted == 0 {
		t.Fatal("no value accepted; the table no longer tests the redaction")
	}
}

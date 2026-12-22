package gitx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// policyAlways is git's protocol policy for a transport it always allows.
const policyAlways = "always"

// allowedProtocols are the transports cg clones and fetches over, each with
// the policy git itself gives it when nothing is configured.
var allowedProtocols = []struct{ name, policy string }{
	{"https", policyAlways},
	{"ssh", policyAlways},
	{"git", policyAlways},
	{"file", "user"},
}

// protocolAllow is git's policy for the transports with no setting of their own.
const protocolAllow = "protocol.allow"

// readsRemote reports whether a git command line is one that reads from a
// remote. In a partial clone other commands can too, by fetching a missing
// object: RunLimited is for those in a clone cg makes. A workspace that is
// itself a partial clone fetches from its own remote, which its owner chose.
//
// A push is left out on purpose: options given with -c reach every process git
// starts, so a workspace's own pre-push hook would run under cg's policy too.
// The limited commands have the same effect on a hook git runs during them (a
// post-checkout one from a global core.hooksPath), which can't be avoided.
func readsRemote(args []string) bool {
	switch subcommand(args) {
	case gitClone, "fetch", "ls-remote", "pull":
		return true
	}
	return false
}

// protocolArgs returns the -c options that limit a git command run in dir to
// allowedProtocols. A repo value can come from a registry or an argument, and
// git runs the program git-remote-<x> for `<x>::<address>` and for a URL whose
// scheme it doesn't know, so without the limit the value picks the program.
//
// -c outranks every config file, so the user's own protocol settings are read
// first and kept: a protocol.<name>.allow they set is left to git, whether it
// refuses one of cg's transports or allows another one, and their
// protocol.allow, if any, still decides cg's transports. It never decides
// other transports: those need a protocol.<name>.allow of their own.
//
// Only the settings that apply in dir are read. One that only another
// repository gets isn't kept: a new clone's (from an includeIf on its path or
// its remote's URL, or from the git template directory), which can't be seen
// before it exists, or a submodule's own, when a fetch goes on into submodules.
//
// env is the environment the command runs in, nil for the process's own. A -c,
// -C or --git-dir in args isn't followed; no remote read in cg passes one that
// matters here.
func protocolArgs(ctx context.Context, dir string, env, args []string) ([]string, error) {
	user, err := userProtocolConfig(ctx, dir, env, subcommand(args) == gitClone)
	if err != nil {
		return nil, err
	}
	fallback, hasFallback := user[protocolAllow]
	if hasFallback && !hasVar(env, "GIT_ALLOW_PROTOCOL") {
		// Passed on under other keys below, so git would blame one of those.
		// With GIT_ALLOW_PROTOCOL set, git doesn't look at the value.
		switch strings.ToLower(fallback) {
		case policyAlways, "never", "user":
		default:
			return nil, fmt.Errorf("your git config sets %s to %q; git accepts always, never or user", protocolAllow, fallback)
		}
	}
	opts := []string{"-c", protocolAllow + "=never"}
	for _, p := range allowedProtocols {
		key := "protocol." + p.name + ".allow"
		if _, set := user[key]; set {
			continue
		}
		policy := p.policy
		if hasFallback {
			policy = fallback
		}
		opts = append(opts, "-c", key+"="+policy)
	}
	return opts, nil
}

// hasVar reports whether env, or the process environment if env is nil, has a
// variable called name, even an empty one.
func hasVar(env []string, name string) bool {
	if env == nil {
		env = os.Environ()
	}
	return slices.ContainsFunc(env, func(kv string) bool { return strings.HasPrefix(kv, name+"=") })
}

// userProtocolConfig returns the protocol.allow and protocol.<name>.allow
// settings a git command run in dir sees. A clone doesn't read the config of
// the repository it is started in, so for one that is left out here too.
//
// Only "nothing matched" (exit 1) means none are set. Any other failure is an
// error: going on without the user's settings could override a stricter one.
func userProtocolConfig(ctx context.Context, dir string, env []string, clone bool) (map[string]string, error) {
	if env == nil {
		env = os.Environ()
	}
	cmd := command(ctx, dir, "config", "-z", "--get-regexp", `^protocol\.(.*\.)?allow$`)
	// GIT_CONFIG names a file only git config reads, instead of the usual ones.
	drop := []string{"GIT_CONFIG"}
	if clone {
		drop = append(drop, "GIT_DIR")
	}
	cmd.Env = withoutVars(env, drop)
	if clone {
		// Nothing can exist below the null device, so git finds no repository.
		cmd.Env = append(cmd.Env, "GIT_DIR="+filepath.Join(os.DevNull, "none"))
	}
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := run(cmd); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return nil, nil
		}
		return nil, fmt.Errorf("reading git's protocol settings: %w: %s", err, strings.TrimSpace(errb.String()))
	}
	set := map[string]string{}
	for _, entry := range strings.Split(out.String(), "\x00") {
		if key, value, _ := strings.Cut(entry, "\n"); key != "" {
			set[key] = value // the last value wins, as in git
		}
	}
	return set, nil
}

// redirectRefused matches libcurl's message for a redirect to a transport git
// doesn't allow, such as `Protocol "http" disabled (in redirect)`. The wording
// differs between versions, so only its fixed parts are matched; the end keeps
// out a server's own "protocol is disabled" text.
var redirectRefused = regexp.MustCompile(`(?i)protocol "?([a-z0-9+.-]+)"? .*disabled.* \(?in (redirect|libcurl)`)

// protocolHint explains git's refusal of a transport, or is "" when stderr
// shows none.
func protocolHint(stderr string) string {
	const allowed = "cg clones and fetches only over https, ssh, git and file (in lower case), unless your git config sets protocol.<name>.allow for another transport"
	if m := redirectRefused.FindStringSubmatch(stderr); m != nil {
		name := strings.ToLower(m[1])
		if name == "https" && strings.EqualFold(m[2], "redirect") {
			return refusedByUser(name)
		}
		if isAllowedProtocol(name) {
			// Either git can't use it here, or an older libcurl reports the
			// user's own refusal of a redirect this way: the text doesn't say.
			return ""
		}
		return "the remote redirects to a transport that isn't allowed: " + allowed
	}
	_, rest, ok := strings.Cut(stderr, "transport '")
	if !ok {
		return ""
	}
	name, _, ok := strings.Cut(rest, "' not allowed")
	if !ok || strings.ContainsAny(name, "'\n") {
		return ""
	}
	if isAllowedProtocol(name) {
		return refusedByUser(name)
	}
	return allowed
}

func refusedByUser(name string) string {
	return "cg allows this transport, but your git config (protocol.allow or protocol." + name + ".allow) or GIT_ALLOW_PROTOCOL refuses it"
}

func isAllowedProtocol(name string) bool {
	for _, p := range allowedProtocols {
		if p.name == name {
			return true
		}
	}
	return false
}

package gitx

import (
	"context"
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

// readsRemote reports whether a git command line reads from a remote.
//
// A push is left out on purpose: options given with -c reach every process git
// starts, so a workspace's own pre-push hook would run under cg's policy too.
func readsRemote(args []string) bool {
	switch subcommand(args) {
	case "clone", "fetch", "ls-remote", "pull":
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
func protocolArgs(ctx context.Context, dir string) []string {
	user := userProtocolConfig(ctx, dir)
	fallback, hasFallback := user["protocol.allow"]
	args := []string{"-c", "protocol.allow=never"}
	for _, p := range allowedProtocols {
		key := "protocol." + p.name + ".allow"
		if _, set := user[key]; set {
			continue
		}
		policy := p.policy
		if hasFallback {
			policy = fallback
		}
		args = append(args, "-c", key+"="+policy)
	}
	return args
}

// userProtocolConfig returns the protocol.allow and protocol.<name>.allow
// settings git sees in dir. A failed read counts as none set: git exits
// non-zero when there are none, and a config it can't read fails the command
// itself as well.
func userProtocolConfig(ctx context.Context, dir string) map[string]string {
	out, err := RunRaw(ctx, dir, "config", "-z", "--get-regexp", `^protocol\.(.*\.)?allow$`)
	if err != nil {
		return nil
	}
	set := map[string]string{}
	for _, entry := range strings.Split(string(out), "\x00") {
		if key, value, _ := strings.Cut(entry, "\n"); key != "" {
			set[key] = value // the last value wins, as in git
		}
	}
	return set
}

// protocolHint explains git's refusal of a transport, or is "" when stderr
// shows none.
func protocolHint(stderr string) string {
	_, rest, ok := strings.Cut(stderr, "transport '")
	if !ok {
		return ""
	}
	name, _, ok := strings.Cut(rest, "' not allowed")
	if !ok || strings.ContainsAny(name, "'\n") {
		return ""
	}
	return "cg clones and fetches only over https, ssh, git and file, unless your git config sets protocol.<name>.allow for another transport"
}

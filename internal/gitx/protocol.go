package gitx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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

// protocolSetting is one of git's protocol.* settings.
type protocolSetting struct{ key, value string }

// readsRemote reports whether a git command line is one that reads from a
// remote. In a partial clone other commands can too, by fetching a missing
// object: LimitTransports covers the partial clones cg makes.
//
// A push is left out on purpose: options given with -c reach every process git
// starts, so a workspace's own pre-push hook would run under cg's policy too.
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
func protocolArgs(ctx context.Context, dir string, args []string) ([]string, error) {
	settings, err := protocolSettings(ctx, dir, subcommand(args) == gitClone)
	if err != nil {
		return nil, err
	}
	opts := make([]string, 0, 2*len(settings))
	for _, s := range settings {
		opts = append(opts, "-c", s.key+"="+s.value)
	}
	return opts, nil
}

// LimitTransports writes the limit that remote reads get (protocolArgs) into
// the config of the repository at dir. A partial clone needs it: there any
// command, a checkout for one, can fetch missing objects from the remote.
func LimitTransports(ctx context.Context, dir string) error {
	settings, err := protocolSettings(ctx, dir, false)
	if err != nil {
		return err
	}
	for _, s := range settings {
		if _, err := Run(ctx, dir, "config", "--local", s.key, s.value); err != nil {
			return err
		}
	}
	return nil
}

// protocolSettings returns the settings that limit git to allowedProtocols.
//
// They outrank the user's config files, so the user's own protocol settings
// are read first and kept: a protocol.<name>.allow they set is left to git,
// whether it refuses one of cg's transports or allows another one, and their
// protocol.allow, if any, still decides cg's transports. It never decides
// other transports: those need a protocol.<name>.allow of their own.
//
// A setting in a file git includes only for the new repository of a clone (an
// includeIf on its path or its remote's URL) can't be seen before the clone
// exists, so it isn't kept.
func protocolSettings(ctx context.Context, dir string, clone bool) ([]protocolSetting, error) {
	user, err := userProtocolConfig(ctx, dir, clone)
	if err != nil {
		return nil, err
	}
	fallback, hasFallback := user[protocolAllow]
	settings := []protocolSetting{{protocolAllow, "never"}}
	for _, p := range allowedProtocols {
		key := "protocol." + p.name + ".allow"
		if _, set := user[key]; set {
			continue
		}
		policy := p.policy
		if hasFallback {
			policy = fallback
		}
		settings = append(settings, protocolSetting{key, policy})
	}
	return settings, nil
}

// userProtocolConfig returns the protocol.allow and protocol.<name>.allow
// settings a git command run in dir sees. A clone doesn't read the config of
// the repository it is started in, so for one that is left out here too.
//
// Only "nothing matched" (exit 1) means none are set. Any other failure is an
// error: going on without the user's settings could override a stricter one.
func userProtocolConfig(ctx context.Context, dir string, clone bool) (map[string]string, error) {
	cmd := command(ctx, dir, "config", "-z", "--get-regexp", `^protocol\.(.*\.)?allow$`)
	// GIT_CONFIG names a file only git config reads, instead of the usual ones.
	drop := []string{"GIT_CONFIG"}
	if clone {
		drop = append(drop, "GIT_DIR")
	}
	cmd.Env = withoutVars(os.Environ(), drop)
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
	for _, p := range allowedProtocols {
		if p.name == name {
			return "cg allows this transport, but your git config (protocol.allow or protocol." + name + ".allow) or GIT_ALLOW_PROTOCOL refuses it"
		}
	}
	return "cg clones and fetches only over https, ssh, git and file (in lower case), unless your git config sets protocol.<name>.allow for another transport"
}

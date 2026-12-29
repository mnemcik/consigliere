package cmd

import (
	"io"
	"os"

	"github.com/mnemcik/consigliere/internal/autoupdate"
	"github.com/mnemcik/consigliere/internal/session"
	"github.com/spf13/cobra"
)

// Version is set at build time via ldflags
var Version = "dev"

// Command names, shared between cobra Use fields and the bootstrap skip logic.
const (
	cmdUpdate  = "update"
	cmdVersion = "version"
	cmdHelp    = "help"
	cmdCheck   = "check"
)

// noAutoUpdate is bound to the persistent --no-auto-update flag.
var noAutoUpdate bool

var rootCmd = &cobra.Command{
	Use:     "cg",
	Short:   "Consigliere — personal workspace management",
	Long:    "Consigliere (cg) is a personal workspace management framework.\nIt provides structure, templates, and conventions for organizing projects, ideas, notes, areas, and insights.",
	Version: Version,
	// Runs before every subcommand: surface a one-shot "updated" notice from a
	// prior background install, then fire off the detached freshness check. Nobody
	// sees what a hook or a completion request writes to stderr, so they don't use
	// the notice up.
	PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
		if !isHookCommand(cmd) {
			autoupdate.PrintUpdatedNoticeIfAny(cmd.ErrOrStderr(), Version)
		}
		bootstrap(autoUpdateDisabled(cmd))
		return nil
	},
	// After the command's own output, surface the persistent major-available
	// nudge (skipped for version/help and the update commands themselves).
	PersistentPostRunE: func(cmd *cobra.Command, _ []string) error {
		if !autoUpdateDisabled(cmd) {
			autoupdate.PrintMajorNoticeIfAny(cmd.ErrOrStderr())
		}
		return nil
	},
}

// bootstrap is a variable for a test.
var bootstrap = autoupdate.Bootstrap

// annotationHook marks a command that neither a person nor an agent starts: the
// body of a hook or of the status line, or a run that one of them leaves behind.
const annotationHook = "cg:hook"

// hookMark is the Annotations of such a command.
func hookMark() map[string]string { return map[string]string{annotationHook: "yes"} }

// isHookCommand is true for a shell's completion request too. cobra adds that command
// while it runs, so it has no mark; its variant without descriptions is an alias.
func isHookCommand(cmd *cobra.Command) bool {
	return cmd.Annotations[annotationHook] != "" || cmd.Name() == cobra.ShellCompRequestCmd
}

func init() {
	rootCmd.InitDefaultVersionFlag()
	if f := rootCmd.Flags().Lookup("version"); f != nil {
		f.Shorthand = "v"
	}
	rootCmd.PersistentFlags().BoolVar(&noAutoUpdate, "no-auto-update", false,
		"skip the background check for newer cg releases this run")
}

// autoUpdateDisabled decides whether to skip the background update check for
// this invocation. It is suppressed for dev builds, when the user opts out, and
// for commands where a background spawn would be surprising (version/help and
// the update subcommands themselves).
func autoUpdateDisabled(cmd *cobra.Command) bool {
	if noAutoUpdate || !autoupdate.IsReleaseVersion(Version) {
		return true
	}
	switch cmd.Name() {
	case cmdVersion, cmdHelp, cmdUpdate:
		return true
	}
	if p := cmd.Parent(); p != nil && p.Name() == cmdUpdate {
		return true
	}
	return false
}

// termOut and termErr are the process's stdout and stderr behind the
// OutputWriter that Execute installs; nil until then (tests, which set
// rootCmd's writers themselves).
var termOut, termErr *session.OutputWriter

// stdout is where a command that has no cobra command at hand prints: the
// filtered stdout Execute installs, else os.Stdout.
func stdout() io.Writer {
	if termOut != nil {
		return termOut
	}
	return os.Stdout
}

// stderr is stdout's counterpart for os.Stderr.
func stderr() io.Writer {
	if termErr != nil {
		return termErr
	}
	return os.Stderr
}

func Execute() error {
	// When invoked as the detached worker, run the update check and exit
	// without dispatching any user command.
	if autoupdate.IsWorkerInvocation() {
		autoupdate.RunWorker(Version)
		return nil
	}
	// Everything cg prints goes through one filter (session.OutputWriter),
	// errors included: cobra prints them to it, each line neutralised with
	// the line breaks kept. JSON and the status line write past it
	// (session.RawWriter).
	termOut, termErr = session.NewOutputWriter(os.Stdout), session.NewOutputWriter(os.Stderr)
	defer func() { _ = termOut.Flush(); _ = termErr.Flush() }()
	rootCmd.SetOut(termOut)
	rootCmd.SetErr(termErr)
	// Extension commands: if the first arg isn't a built-in cg command but an
	// installed extension declares a command in its namespace (or, failing
	// that, $PATH provides cg-<namespace>), run it. Built-ins always take
	// precedence.
	run, err := externalDispatch(os.Args[1:])
	if err != nil {
		rootCmd.PrintErrln("Error:", err)
		return err
	}
	if run != nil {
		return run.run()
	}
	args, err := argsForStart(os.Args[1:])
	if err != nil {
		rootCmd.PrintErrln("Error:", err)
		return err
	}
	if err := misplacedNamesApply(args); err != nil {
		rootCmd.PrintErrln("Error:", err)
		return err
	}
	rootCmd.SetArgs(args)
	err = rootCmd.Execute()
	if hint := unknownCommandHint(err); hint != "" {
		rootCmd.PrintErrln(hint)
	}
	return err
}

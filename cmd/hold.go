package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/mnemcik/consigliere/internal/session"
)

var holdSessionID string

func init() {
	holdCmd.Flags().StringVar(&holdSessionID, "session-id", "", "session ID (see below for defaults)")
	rootCmd.AddCommand(holdCmd)
}

// holdClear is the word that ends a hold.
const holdClear = "clear"

const holdUsage = "use cg hold <session|person|sleep> [note], or cg hold clear"

var holdCmd = &cobra.Command{
	Use:   "hold <session|person|sleep|clear> [note]",
	Short: "Mark the session as waiting or set aside",
	Long: `Records in the session's badge file that the open session isn't being worked in:

  session   it waits for another session
  person    it waits for a person
  sleep     it was set aside on purpose
  clear     ends the hold

The status line shows the hold with its note, and cg active lists the session,
whatever its age, with the hold and since when.

Typed as a prompt in a session, on one line, the same text costs no model turn:
the session-start gate runs it and the prompt goes no further. There, everything
after the first word is the note, and flags aren't recognised. In the VS Code
extension the prompt can reach the model, when Claude Code puts the open file or
the selected text before it: run the command in a terminal there.

On the command line, a note with a word that starts with - goes after --.

The next prompt in the session ends the hold, except a slash command and the
other prompts the gate lets through. So does a prompt that the agent's program
starts by itself, for example when a background task ends or another session
sends a message. cg session set-context with an area and project, cg session
pause and the end of the session's claim end it too.

The session must have recorded its project (cg session set-context).

` + sessionIDHelp,
	Example: `  cg hold person Alex, contract review
  cg hold session waits for the test results
  cg hold person -- back in -5 min
  cg hold clear`,
	RunE: runHold,
}

func runHold(cmd *cobra.Command, args []string) error {
	clearSessionGitEnv(cmd)
	cmd.SilenceUsage = true
	id := resolveSessionID(holdSessionID)
	if !session.ValidSessionID(id) {
		return fmt.Errorf("invalid or missing session ID %q (pass --session-id or set CG_SESSION_ID)", id)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	view := viewSession(cwd, commandProject())
	view.note(cmd.ErrOrStderr())
	root, wsRoot, _ := rootsOf(cmd.Context(), view.commands)
	if wsRoot == "" || root == "" {
		return fmt.Errorf("not inside a Consigliere workspace: %s", session.Neutralise(cwd))
	}
	var word, note string
	if len(args) > 0 {
		word, note = args[0], strings.Join(args[1:], " ")
	}
	line, err := hold(cmd.Context(), &view, root, id, word, note)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintln(cmd.OutOrStdout(), line)
	return nil
}

// hold does what cg hold <word> <note> says for the session, whose badge is
// under root, and returns the line that says what it did. clear also reaches the
// badge in the session's own workspace.
func hold(ctx context.Context, view *sessionView, root, id, word, note string) (string, error) {
	switch word {
	case session.HoldSession, session.HoldPerson, session.HoldSleep:
		h, err := session.SetHold(root, id, word, note, time.Now())
		if errors.Is(err, session.ErrNoProject) {
			return "", fmt.Errorf("%w; run cg session set-context --session-id %s --area <area-slug> --project <project-slug> first", err, id)
		}
		if err != nil {
			return "", err
		}
		return "Session on hold: " + h.String() + ". The next prompt in it ends the hold.", nil
	case holdClear:
		if strings.TrimSpace(note) != "" {
			return "", fmt.Errorf("clear takes no note; %s", holdUsage)
		}
		cleared, err := session.ClearHold(root, id)
		if own := ownHoldRoot(ctx, view, root); own != "" {
			there, ownErr := session.ClearHold(own, id)
			cleared = cleared || there
			if err != nil && ownErr != nil {
				err = fmt.Errorf("%w; %w", err, ownErr) // on one line, for the gate's answer
			} else if ownErr != nil {
				err = ownErr
			}
		}
		if err != nil {
			return "", err
		}
		if !cleared {
			return "The session isn't on hold", nil
		}
		return "The session is no longer on hold", nil
	case "":
		return "", errors.New(holdUsage)
	}
	return "", fmt.Errorf("unknown word %s; %s", session.Quote(word), holdUsage)
}

// ownHoldRoot is the badge root of the session's own workspace when the agent is
// in another one, else "". A hold can be in the badge there, too. It is "" as well
// when that is root, the one the caller handles: two workspaces of one repository
// share their badges.
func ownHoldRoot(ctx context.Context, view *sessionView, root string) string {
	if view.repo == "" || view.repo == view.commands {
		return ""
	}
	badge, _, _ := rootsOf(ctx, view.repo)
	if badge == root || samePath(badge, root) {
		return ""
	}
	return badge
}

// endOwnHold ends the session's hold in its own workspace, for an agent that is
// in another one: session.Gate ends only the hold there. A failure leaves it.
func endOwnHold(ctx context.Context, view *sessionView, root, id string) {
	if own := ownHoldRoot(ctx, view, root); own != "" && session.ValidSessionID(id) {
		_, _ = session.ClearHold(own, id)
	}
}

// answerHoldPrompt runs a cg hold prompt in the gate, for the session whose
// badges are under root, and blocks it: the user sees the outcome, the model
// isn't called.
func answerHoldPrompt(ctx context.Context, w io.Writer, view *sessionView, root, id, word, note string) {
	line, err := "", error(nil)
	switch {
	case !session.ValidSessionID(id):
		err = errors.New("the hook's session ID isn't one cg accepts")
	case root == "":
		err = errors.New("not inside a Consigliere workspace")
	default:
		line, err = hold(ctx, view, root, id, word, note)
	}
	if err != nil {
		line = "cg hold: " + session.Neutralise(err.Error())
	}
	data, err := json.Marshal(struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}{"block", line})
	if err != nil {
		return
	}
	_, _ = fmt.Fprintln(session.RawWriter(w), string(data))
}

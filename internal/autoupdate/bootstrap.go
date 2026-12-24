package autoupdate

import (
	"os"

	"github.com/mnemcik/consigliere/internal/detach"
)

// workerEnvFlag marks a cg invocation as the detached auto-update worker so it
// takes the worker codepath instead of dispatching the user's command.
const workerEnvFlag = "CONSIGLIERE_AUTO_UPDATE_WORKER"

// IsWorkerInvocation reports whether this process is the detached worker.
func IsWorkerInvocation() bool {
	return os.Getenv(workerEnvFlag) == "1"
}

// Bootstrap spawns a detached background copy of cg that runs the auto-update
// worker, then returns immediately — the child's stdio is /dev/null and its
// lifecycle is decoupled from ours. Best-effort: any failure is swallowed so it
// can never break the user's actual command.
//
// It no-ops when disabled (caller's --no-auto-update / dev build / skipped
// command), when CONSIGLIERE_AUTO_UPDATE=0, or when already inside the worker.
func Bootstrap(disabled bool) {
	if disabled || os.Getenv("CONSIGLIERE_AUTO_UPDATE") == "0" || IsWorkerInvocation() {
		return
	}

	_, _ = detach.Start("", []string{workerEnvFlag + "=1"})
}

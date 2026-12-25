// Command failinggit stands in for git in tests. It runs the git at the path in
// CG_TEST_GIT, except that one call fails: the one with the number in
// CG_TEST_GIT_FAIL, or each with the arguments in it. It writes each call to the
// file in CG_TEST_GIT_LOG. It is a program of its own because the test binary,
// which could do the same, takes long to start when built with the race detector.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

func main() { os.Exit(run()) }

func run() int {
	args, log := strings.Join(os.Args[1:], " "), os.Getenv("CG_TEST_GIT_LOG")
	f, err := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return 70
	}
	_, werr := fmt.Fprintln(f, args)
	calls, rerr := os.ReadFile(log)
	if errors.Join(werr, f.Close(), rerr) != nil {
		return 70
	}
	if fail := os.Getenv("CG_TEST_GIT_FAIL"); fail == strconv.Itoa(strings.Count(string(calls), "\n")) || fail == args {
		fmt.Fprintln(os.Stderr, "git was made to fail")
		return 66
	}
	cmd := exec.Command(os.Getenv("CG_TEST_GIT"), os.Args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err = cmd.Run()
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		return exit.ExitCode()
	case err != nil:
		return 70
	}
	return 0
}

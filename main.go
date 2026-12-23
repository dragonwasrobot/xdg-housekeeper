// Package main relocates the entries in the home directory into the XDG base
// directories they belong in.
package main

import (
	"bufio"
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"strings"

	"github.com/samber/lo"

	"github.com/dragonwasrobot/xdg-housekeeper/internal/domain/plan"
	"github.com/dragonwasrobot/xdg-housekeeper/internal/domain/xdg"
	"github.com/dragonwasrobot/xdg-housekeeper/internal/infra/catalog"
	"github.com/dragonwasrobot/xdg-housekeeper/internal/infra/cli"
	"github.com/dragonwasrobot/xdg-housekeeper/internal/infra/fsys"
	"github.com/dragonwasrobot/xdg-housekeeper/internal/infra/report"
)

const (
	// exitSuccess reports that nothing the run attempted failed, including a
	// run that stopped because the answer declined its plan.
	exitSuccess = 0

	// exitFailure reports that the run failed after it began carrying out its
	// plan, whether an action failed or its outcomes could not be reported.
	exitFailure = 1

	// exitNotStarted reports that the run failed before it began carrying out
	// its plan, so nothing on disk was touched at all.
	exitNotStarted = 2
)

// appFiles holds the app files the tool ships with, under apps/.
//
//go:embed apps/*.json
var appFiles embed.FS

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// run carries out one run of the tool, from the arguments it was invoked with
// through to the exit code it returns, reporting to the specified streams.
func run(
	args []string,
	stdin io.Reader,
	stdout io.Writer,
	stderr io.Writer,
) int {
	options, err := cli.Parse(args)
	if err != nil {
		errMessage := errorLine(err) + "\n" + cli.Usage()
		return reportFailure(stderr, errMessage, exitNotStarted)
	}

	var applied bool

	switch options := options.(type) {
	case cli.Help:
		err = writeOut(stdout, cli.Usage())

	case cli.Housekeeping:
		applied, err = runHousekeeping(options, stdin, stdout)
	}

	if err != nil {
		return reportFailure(stderr, errorLine(err), exitCodeFor(applied))
	}

	return exitSuccess
}

// exitCodeFor returns the code a run ends on when it could not fully succeed.
func exitCodeFor(applied bool) int {
	if applied {
		return exitFailure
	}

	return exitNotStarted
}

// reportFailure presents the user with an error message and exit code.
func reportFailure(stderr io.Writer, message string, code int) int {
	if err := writeOut(stderr, message); err != nil {
		slog.Warn("could not report the failure", "err", err)
	}

	return code
}

// errorLine renders the one line the dispatcher names a failure on.
func errorLine(err error) string {
	return fmt.Sprintf("xdg-housekeeper: %v\n", err)
}

// runHousekeeping cleans up home, reporting/applying the plan. It reports the
// outcome of the run and any failures.
func runHousekeeping(
	options cli.Housekeeping,
	stdin io.Reader,
	stdout io.Writer,
) (bool, error) {
	home := homePath(options.Home())

	switch confirmation := options.Confirmation(); confirmation {
	case cli.ConfirmationWithheld:
		return false, runPlan(home, stdout)

	case cli.ConfirmationAsked:
		askUser := func() (bool, error) { return confirm(stdin, stdout) }

		return runApply(home, askUser, stdout)

	case cli.ConfirmationGiven:
		return runApply(home, confirmedUpFront, stdout)

	default:
		panic(fmt.Sprintf("undefined confirmation %q", confirmation))
	}
}

// runPlan reports the plan the run would carry out, changing nothing on disk.
func runPlan(home string, stdout io.Writer) error {
	actions, baseDirs, err := planFor(home)
	if err != nil {
		return err
	}

	return writeOut(stdout, report.Plan(actions, home, baseDirs))
}

// actionsFailedError reports the number of failed actions of a plan.
type actionsFailedError struct {
	count int
}

// Error implements error.
func (e actionsFailedError) Error() string {
	if e.count == 1 {
		return "1 action failed"
	}

	return fmt.Sprintf("%d actions failed", e.count)
}

// runApply reports the plan, carries it out once confirmed, and reports what
// came of it. It reports whether it got as far as carrying the plan out.
func runApply(
	home string,
	confirmed func() (bool, error),
	stdout io.Writer,
) (bool, error) {
	actions, baseDirs, err := planFor(home)
	if err != nil {
		return false, err
	}

	listing := report.Applying(actions, home, baseDirs)
	if err := writeOut(stdout, listing); err != nil {
		return false, err
	}

	approved, err := confirmed()
	if err != nil {
		return false, err
	}

	if !approved {
		return false, writeOut(stdout, report.Declined(actions))
	}

	outcomes := applyActions(actions)

	if err := writeOut(stdout, report.Outcomes(actions, outcomes)); err != nil {
		return true, err
	}

	if failures := plan.Failures(outcomes); len(failures) > 0 {
		return true, actionsFailedError{count: len(failures)}
	}

	return true, nil
}

// confirm asks whether to carry out the plan, and reports the answer.
func confirm(stdin io.Reader, stdout io.Writer) (bool, error) {
	if err := writeOut(stdout, "\nContinue? [y/N] "); err != nil {
		return false, err
	}

	answer, err := bufio.NewReader(stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, fmt.Errorf("read confirmation: %w", err)
	}

	answer = strings.ToLower(strings.TrimSpace(answer))

	return answer == "y" || answer == "yes", nil
}

// confirmedUpFront approves the plan without asking, as the --yes flag does.
func confirmedUpFront() (bool, error) { return true, nil }

// planFor derives a plan for the entries in the home directory, along with the
// base directories every target was resolved against.
func planFor(home string) (plan.Plan, xdg.BaseDirs, error) {
	baseDirs, err := xdg.Resolve(environment(home))
	if err != nil {
		return nil, xdg.BaseDirs{}, err
	}

	actions, err := buildPlan(home, baseDirs)
	if err != nil {
		return nil, xdg.BaseDirs{}, err
	}

	return actions, baseDirs, nil
}

// applyActions carries out every relocation the plan holds, leaving the
// entries it skips where they are, and reports the outcome of each relocation.
//
// A failed action doesn't stop the process half as relocations are independent.
func applyActions(actions plan.Plan) []plan.Outcome {
	asRelocating := func(action plan.Action, _ int) (plan.Relocating, bool) {
		relocating, relocates := action.(plan.Relocating)
		return relocating, relocates
	}

	return lo.Map(lo.FilterMap(actions, asRelocating), outcomeOf)
}

// outcomeOf carries out one relocating action and reports what came of it.
func outcomeOf(action plan.Relocating, _ int) plan.Outcome {
	if err := applyAction(action); err != nil {
		return plan.Failed{Action: action, Err: err}
	}

	return plan.Relocated{Action: action}
}

// applyAction carries out one relocating action.
func applyAction(action plan.Relocating) error {
	switch action := action.(type) {
	case plan.Move:
		return fsys.Move(action.Entry().Path, action.Target())

	case plan.Symlink:
		return fsys.Symlink(action.Entry().Path, action.Target())
	}

	panic(fmt.Sprintf("undefined relocation %T", action))
}

// homePath returns the home directory for the run.
func homePath(override string) string {
	if override != "" {
		return override
	}

	return os.Getenv("HOME")
}

// environment reads the raw values every base directory is resolved from.
func environment(home string) xdg.Environment {
	return xdg.Environment{
		Home:       home,
		ConfigHome: os.Getenv("XDG_CONFIG_HOME"),
		DataHome:   os.Getenv("XDG_DATA_HOME"),
		StateHome:  os.Getenv("XDG_STATE_HOME"),
		CacheHome:  os.Getenv("XDG_CACHE_HOME"),
	}
}

// buildPlan surveys the entries in home against the rule table the tool ships
// with, and derives the action each one calls for, probing what stands in the
// way of their targets in between.
func buildPlan(home string, baseDirs xdg.BaseDirs) (plan.Plan, error) {
	table, err := catalog.Load(shippedApps())
	if err != nil {
		return nil, fmt.Errorf("load rule table: %w", err)
	}

	entries, err := fsys.Traverse(home, baseDirs)
	if err != nil {
		return nil, err
	}

	survey := plan.Claim(entries, table, baseDirs)

	states, err := fsys.Probe(survey.Targets())
	if err != nil {
		return nil, err
	}

	return plan.Build(survey, states), nil
}

// shippedApps returns the directory of app files the tool ships with.
func shippedApps() fs.FS {
	// appsDir is the directory appFiles holds the app files under.
	const appsDir = "apps"

	apps, err := fs.Sub(appFiles, appsDir)
	if err != nil {
		// Sub fails only on an invalid path, and this one is fixed.
		panic(fmt.Sprintf("sub %q: %v", appsDir, err))
	}

	return apps
}

// writeOut writes user-facing text to the stream a run reports on.
func writeOut(w io.Writer, text string) error {
	if _, err := io.WriteString(w, text); err != nil {
		return fmt.Errorf("write output: %w", err)
	}

	return nil
}

// Package plan turns the entries found in home into a housekeeping plan: which
// entries can be relocated, how should they be relocated, which are skipped.
package plan

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/samber/lo"

	"github.com/dragonwasrobot/xdg-housekeeper/internal/domain/rules"
	"github.com/dragonwasrobot/xdg-housekeeper/internal/domain/xdg"
)

// Entry is one dot-prefixed file or directory existing in home. Path is
// absolute; obtained from traversing the home directory.
type Entry struct {
	Path string
}

// Name returns the entry's name in home, which a rule uses to claim it.
func (e Entry) Name() string {
	return filepath.Base(e.Path)
}

// candidate pairs the entry a rule claims with the app owning it, how the rule
// relocates it, and the target the rule resolved to. A candidate only exists
// for a rule whose entry is present in home.
type candidate struct {
	app        string
	entry      Entry
	relocation rules.Relocation
	target     xdg.Target
}

// Survey is every entry found in home, split by whether the plan still needs a
// probe to settle it: a candidate where a rule claims the entry, and an action
// already settled where an unsupported app owns it or nothing claims it.
type Survey struct {
	candidates []candidate
	settled    []Action
}

// Targets returns the target every candidate resolved to.
func (s Survey) Targets() []xdg.Target {
	return lo.Map(s.candidates, func(c candidate, _ int) xdg.Target {
		return c.target
	})
}

// Claim surveys the entries in home against the rule table, pairing each entry
// a rule claims with its candidate and settling the rest: an unsupported app's
// entry by its obstacle, and an unmanaged app by its lack of a table mention.
func Claim(entries []Entry, table rules.Table, baseDirs xdg.BaseDirs) Survey {
	survey := Survey{candidates: make([]candidate, 0, len(entries))}

	for _, entry := range entries {
		declaration, declared := table.Declaration(entry.Name())
		if !declared {
			unmanaged := Unmanaged{entry: entry}
			survey.settled = append(survey.settled, unmanaged)

			continue
		}

		switch declaration := declaration.(type) {
		case rules.Rule:
			candidate := candidateFor(entry, declaration, baseDirs)
			survey.candidates = append(survey.candidates, candidate)

		case rules.UnsupportedEntry:
			unsupported := Unsupported{
				app:      declaration.App,
				entry:    entry,
				obstacle: declaration.Obstacle,
			}
			survey.settled = append(survey.settled, unsupported)
		}
	}

	return survey
}

// candidateFor pairs the entry with the rule claiming it and the target the
// rule resolves to.
func candidateFor(
	entry Entry, rule rules.Rule, baseDirs xdg.BaseDirs,
) candidate {
	return candidate{
		app:        rule.App,
		entry:      entry,
		relocation: rule.Relocation,
		target:     baseDirs.Target(rule.RelPath, rule.Location),
	}
}

// Plan is the ordered set of actions covering every entry found in home.
type Plan []Action

// Action is what a plan does for a given entry. If the entry is claimed by a
// rule it becomes a Managed action, otherwise it becomes an Unmanaged action.
// A Managed action is a Relocating action when it moves the entry to its
// target; every other action leaves the entry where it is. This gives us the
// following type hierarchy:
//
//	Action             Entry()
//	├── Managed        + App()
//	│   ├── Relocating + Target()
//	│   │   ├── Move
//	│   │   └── Symlink
//	│   ├── Occupied
//	│   ├── Blocked
//	│   └── Unsupported
//	└── Unmanaged
//
//sumtype:decl
type Action interface {
	isAction()

	// Entry returns the entry in home this action covers.
	Entry() Entry
}

// Managed is an action whose entry an app owns.
//
//sumtype:decl
type Managed interface {
	Action

	// App returns the app that owns the entry.
	App() string
}

// Relocating is an action that moves its entry to a target.
//
//sumtype:decl
type Relocating interface {
	Managed

	// Target returns the path the entry relocates to.
	Target() xdg.Target
}

// Move relocates the entry to its target, leaving nothing behind.
type Move struct {
	app    string
	entry  Entry
	target xdg.Target
}

// isAction implements Action.
func (Move) isAction() {}

// App implements Managed.
func (m Move) App() string { return m.app }

// Entry implements Action.
func (m Move) Entry() Entry { return m.entry }

// Target implements Relocating.
func (m Move) Target() xdg.Target { return m.target }

// Symlink relocates the entry to its target and leaves a link at the old path,
// so an app that cannot be pointed at the new location keeps working.
type Symlink struct {
	app    string
	entry  Entry
	target xdg.Target
	note   string
}

// isAction implements Action.
func (Symlink) isAction() {}

// App implements Managed.
func (s Symlink) App() string { return s.app }

// Entry implements Action. Its path is also where the link is left behind.
func (s Symlink) Entry() Entry { return s.entry }

// Target implements Relocating.
func (s Symlink) Target() xdg.Target { return s.target }

// Note returns what the user has to do to make the link redundant.
func (s Symlink) Note() (string, bool) { return s.note, s.note != "" }

// Occupied skips the entry, because something already exists at its target.
type Occupied struct {
	app    string
	entry  Entry
	target xdg.Target
}

// isAction implements Action.
func (Occupied) isAction() {}

// App implements Managed.
func (o Occupied) App() string { return o.app }

// Entry implements Action.
func (o Occupied) Entry() Entry { return o.entry }

// OccupiedTarget returns the target something already sits at.
func (o Occupied) OccupiedTarget() xdg.Target { return o.target }

// Blocked skips the entry, because a non-directory exists on the path where the
// target's parent directories need to be.
type Blocked struct {
	app     string
	entry   Entry
	blocker string
}

// isAction implements Action.
func (Blocked) isAction() {}

// App implements Managed.
func (b Blocked) App() string { return b.app }

// Entry implements Action.
func (b Blocked) Entry() Entry { return b.entry }

// Blocker returns the file standing between the entry and its target.
func (b Blocked) Blocker() string { return b.blocker }

// Unsupported captures an entry that cannot be relocated.
type Unsupported struct {
	app      string
	entry    Entry
	obstacle string
}

// isAction implements Action.
func (Unsupported) isAction() {}

// App implements Managed. An unsupported app still owns its entries.
func (u Unsupported) App() string { return u.app }

// Entry implements Action.
func (u Unsupported) Entry() Entry { return u.entry }

// Obstacle returns what stands in the way of relocating the app at all.
func (u Unsupported) Obstacle() string { return u.obstacle }

// Unmanaged skips the entry, because no rule claims it.
type Unmanaged struct {
	entry Entry
}

// isAction implements Action.
func (Unmanaged) isAction() {}

// Entry implements Action.
func (u Unmanaged) Entry() Entry { return u.entry }

// TargetState is what a probe found standing between an entry and its target.
//
//sumtype:decl
type TargetState interface {
	isTargetState()
}

// TargetFree reports that nothing stands in the way of relocating.
type TargetFree struct{}

// isTargetState implements TargetState.
func (TargetFree) isTargetState() {}

// TargetOccupied reports that something already exists at the target.
type TargetOccupied struct{}

// isTargetState implements TargetState.
func (TargetOccupied) isTargetState() {}

// TargetBlocked reports that a non-directory exists where one of the target's
// parent directories would have to be, with Blocker naming that file.
type TargetBlocked struct {
	Blocker string
}

// isTargetState implements TargetState.
func (TargetBlocked) isTargetState() {}

// Build derives the action every candidate in the survey calls for, using the
// probed states to tell the entries with a free target from the ones the plan
// has to skip, and orders them alongside the actions the survey settled.
func Build(survey Survey, states map[xdg.Target]TargetState) Plan {
	relocatingActions := relocations(survey, states)
	relocatingActions = append(relocatingActions, survey.settled...)

	return ordered(relocatingActions)
}

// relocations derives the action for every entry covered by a candidate.
func relocations(survey Survey, states map[xdg.Target]TargetState) []Action {
	actionFor := func(c candidate, _ int) Action {
		if skip, skipped := checkRelocationSkip(c, states); skipped {
			return skip
		}

		return relocationFor(c)
	}

	return lo.Map(survey.candidates, actionFor)
}

// checkRelocationSkip returns the corresponding skip action when a probe state
// for the candidate has found something that stops it from relocating.
func checkRelocationSkip(
	c candidate, states map[xdg.Target]TargetState,
) (Action, bool) {
	state := states[c.target]

	switch state := state.(type) {
	case TargetFree:
		return nil, false

	case TargetOccupied:
		return Occupied{app: c.app, entry: c.entry, target: c.target}, true

	case TargetBlocked:
		return Blocked{app: c.app, entry: c.entry, blocker: state.Blocker}, true
	}

	panic(fmt.Sprintf("undefined target state %T", state))
}

// relocationFor returns the action for the relocation the candidate's rule
// declares. It panics on a rule declaring no relocation.
func relocationFor(c candidate) Action {
	switch relocation := c.relocation.(type) {
	case rules.RelocationMove:
		return Move{app: c.app, entry: c.entry, target: c.target}

	case rules.RelocationSymlink:
		return Symlink{
			app:    c.app,
			entry:  c.entry,
			target: c.target,
			note:   relocation.Note,
		}
	}

	panic(fmt.Sprintf("rule for %q declares no relocation", c.app))
}

// ordered deterministically sorts the plan, first by the app that owns an
// action, then by entry, with the unmanaged entries placed at the end.
func ordered(actions []Action) Plan {
	managed := ManagedActions(actions)
	unmanaged := lo.Reject(actions, ownedByApp)

	slices.SortStableFunc(managed, byAppThenEntry)
	slices.SortStableFunc(unmanaged, byEntry)

	asAction := func(action Managed, _ int) Action { return action }

	return append(lo.Map(managed, asAction), unmanaged...)
}

// ManagedActions returns the actions an app owns, which is every action but
// Unmanaged.
func ManagedActions(actions []Action) []Managed {
	return lo.FilterMap(actions, asManaged)
}

// ownedByApp reports whether an app owns the entry the action covers.
func ownedByApp(action Action, index int) bool {
	_, owned := asManaged(action, index)

	return owned
}

// asManaged returns the action as a Managed, and whether an app owns it.
func asManaged(action Action, _ int) (Managed, bool) {
	managed, owned := action.(Managed)

	return managed, owned
}

// byAppThenEntry orders two actions by the app that owns them, breaking a tie
// on the entry so an app owning several entries sorts the same way every run.
func byAppThenEntry(a Managed, b Managed) int {
	if byApp := strings.Compare(a.App(), b.App()); byApp != 0 {
		return byApp
	}

	return byEntry(a, b)
}

// byEntry orders two actions by the entry they cover.
func byEntry(a Action, b Action) int {
	return strings.Compare(a.Entry().Path, b.Entry().Path)
}

// Outcome is the result of carrying out one relocation of a plan: the entry was
// relocated, or the relocation failed.
//
//sumtype:decl
type Outcome interface {
	isOutcome()
}

// Relocated reports that the relocating action was carried out.
type Relocated struct {
	Action Relocating
}

// isOutcome implements Outcome.
func (Relocated) isOutcome() {}

// Failed reports that the relocating action could not be carried out, and why.
type Failed struct {
	Action Relocating
	Err    error
}

// isOutcome implements Outcome.
func (Failed) isOutcome() {}

// Failures returns the outcomes of the relocations that failed.
func Failures(outcomes []Outcome) []Failed {
	asFailed := func(outcome Outcome, _ int) (Failed, bool) {
		failed, isFailed := outcome.(Failed)

		return failed, isFailed
	}

	return lo.FilterMap(outcomes, asFailed)
}

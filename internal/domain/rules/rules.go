// Package rules defines the rule table: the rules saying where each app's
// entries belong, along with the entries of unsupported apps.
package rules

import (
	"errors"
	"fmt"

	"github.com/samber/lo"

	"github.com/dragonwasrobot/xdg-housekeeper/internal/domain/xdg"
)

// Declaration says what becomes of one app's entry: a rule relocating it, or
// an unsupported entry keeping it in place.
type Declaration struct {
	App       string
	EntryName string
	Handling  Handling
}

// Handling specifies what becomes of the entry a declaration names.
//
//sumtype:decl
type Handling interface {
	isHandling()
}

// Rule captures where an entry belongs and how it gets there.
type Rule struct {
	Location   xdg.Location
	RelPath    string
	Relocation Relocation
}

// isHandling implements Handling.
func (Rule) isHandling() {}

// Relocation specifies how a rule may relocate an entry it claims.
//
//sumtype:decl
type Relocation interface {
	isRelocation()
}

// RelocationMove moves the entry to its target, leaving nothing behind.
type RelocationMove struct{}

// isRelocation implements Relocation.
func (RelocationMove) isRelocation() {}

// RelocationSymlink moves the entry to its target and leaves a link at the old
// path.
type RelocationSymlink struct {
	// Note details what the user needs to do to make the link redundant.
	Note string
}

// isRelocation implements Relocation.
func (RelocationSymlink) isRelocation() {}

// UnsupportedEntry captures the obstacle keeping an unsupported app's entry in
// place.
type UnsupportedEntry struct {
	Obstacle string
}

// isHandling implements Handling.
func (UnsupportedEntry) isHandling() {}

// Table is the rule table: every declaration, keyed by the name of the entry
// it declares, no two of them contradicting.
type Table struct {
	declarations map[string]Declaration
}

// Declaration returns the declaration naming the entry, and whether the table
// holds one.
func (t Table) Declaration(entryName string) (Declaration, bool) {
	declaration, declared := t.declarations[entryName]

	return declaration, declared
}

// Declarations returns every declaration in the table, in no particular
// order.
func (t Table) Declarations() []Declaration {
	return lo.Values(t.declarations)
}

// ErrDuplicateDeclaration reports that two declarations name the same entry,
// which leaves no single answer to what becomes of it.
var ErrDuplicateDeclaration = errors.New("duplicate declaration")

// BuildTable builds the rule table from every declaration, refusing a set in
// which two declarations name the same entry.
func BuildTable(declarations []Declaration) (Table, error) {
	if earlier, later, duplicated := duplicateName(declarations); duplicated {
		return Table{}, fmt.Errorf("entry %q declared by %q and again by %q: %w",
			earlier.EntryName, earlier.App, later.App, ErrDuplicateDeclaration)
	}

	byEntryName := lo.KeyBy(declarations, func(declaration Declaration) string {
		return declaration.EntryName
	})

	return Table{declarations: byEntryName}, nil
}

// duplicateName returns a declaration naming the same entry as one before it,
// along with that earlier one, and whether there is such a pair.
func duplicateName(
	declarations []Declaration,
) (earlier, later Declaration, duplicated bool) {
	seen := make(map[string]Declaration, len(declarations))

	for _, declaration := range declarations {
		if first, named := seen[declaration.EntryName]; named {
			return first, declaration, true
		}

		seen[declaration.EntryName] = declaration
	}

	return Declaration{}, Declaration{}, false
}

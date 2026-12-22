// Package rules defines the rule table: the rules saying where each app's
// entries belong, along with the entries of unsupported apps.
package rules

import (
	"errors"
	"fmt"

	"github.com/samber/lo"

	"github.com/dragonwasrobot/xdg-housekeeper/internal/domain/xdg"
)

// Declaration says what becomes of one app's entry, named by the entry's name:
// a rule relocating it, or an unsupported entry keeping it in place.
//
//sumtype:decl
type Declaration interface {
	isDeclaration()

	// naming returns the app that owns the declared entry, and the entry's
	// name.
	naming() (app string, entryName string)
}

// Rule declares where one app's entry belongs and how it gets there.
type Rule struct {
	App        string
	EntryName  string
	Location   xdg.Location
	RelPath    xdg.RelPath
	Relocation Relocation
}

// isDeclaration implements Declaration.
func (Rule) isDeclaration() {}

// naming implements Declaration.
func (r Rule) naming() (string, string) { return r.App, r.EntryName }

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

// UnsupportedEntry declares one entry an unsupported app owns, along with the
// obstacle keeping it in place.
type UnsupportedEntry struct {
	App       string
	EntryName string
	Obstacle  string
}

// isDeclaration implements Declaration.
func (UnsupportedEntry) isDeclaration() {}

// naming implements Declaration.
func (u UnsupportedEntry) naming() (string, string) {
	return u.App, u.EntryName
}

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

// ErrDuplicateDeclaration reports that two declarations name the same entry,
// which leaves no single answer to what becomes of it.
var ErrDuplicateDeclaration = errors.New("duplicate declaration")

// BuildTable builds the rule table from every declaration, refusing a set in
// which two declarations name the same entry.
func BuildTable(declarations []Declaration) (Table, error) {
	if earlier, later, duplicated := duplicateName(declarations); duplicated {
		earlierApp, entryName := earlier.naming()
		laterApp, _ := later.naming()

		return Table{}, fmt.Errorf("entry %q declared by %q and again by %q: %w",
			entryName, earlierApp, laterApp, ErrDuplicateDeclaration)
	}

	byEntryName := lo.KeyBy(declarations, entryNameOf)

	return Table{declarations: byEntryName}, nil
}

// duplicateName returns a declaration naming the same entry as one before it,
// along with that earlier one, and whether there is such a pair.
func duplicateName(
	declarations []Declaration,
) (earlier, later Declaration, duplicated bool) {
	seen := make(map[string]Declaration, len(declarations))

	for _, declaration := range declarations {
		entryName := entryNameOf(declaration)

		if first, named := seen[entryName]; named {
			return first, declaration, true
		}

		seen[entryName] = declaration
	}

	return nil, nil, false
}

// entryNameOf returns the name of the entry the declaration names.
func entryNameOf(declaration Declaration) string {
	_, entryName := declaration.naming()

	return entryName
}

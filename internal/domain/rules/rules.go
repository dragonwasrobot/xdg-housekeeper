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

// ErrDuplicateTarget reports that two rules relocate their entries to the same
// target, so relocating one would overwrite the other.
var ErrDuplicateTarget = errors.New("duplicate target")

// ErrNestedTarget reports that one rule's target lies inside the target of
// another rule, so the two relocations would collide.
var ErrNestedTarget = errors.New("nested target")

// BuildTable builds the rule table from every declaration, refusing a set in
// which two declarations name the same entry.
func BuildTable(declarations []Declaration) (Table, error) {
	if earlier, later, duplicated := duplicateName(declarations); duplicated {
		earlierApp, entryName := earlier.naming()
		laterApp, _ := later.naming()

		return Table{}, fmt.Errorf("entry %q declared by %q and again by %q: %w",
			entryName, earlierApp, laterApp, ErrDuplicateDeclaration)
	}

	if earlier, later, duplicated := duplicateTarget(declarations); duplicated {
		return Table{}, fmt.Errorf("%q and %q relocate to one target: %w",
			earlier.EntryName, later.EntryName, ErrDuplicateTarget)
	}

	if outer, inner, nested := nestedTarget(declarations); nested {
		return Table{}, fmt.Errorf("%q relocates inside the target of %q: %w",
			inner.EntryName, outer.EntryName, ErrNestedTarget)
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

// ruleTarget is a rule's target as the rule gives it, before any base
// directory is resolved: two rules give the same target only if both parts
// match.
type ruleTarget struct {
	location xdg.Location
	relPath  xdg.RelPath
}

// duplicateTarget returns a rule giving the same target as one before it,
// along with that earlier one, and whether there is such a pair.
func duplicateTarget(
	declarations []Declaration,
) (earlier, later Rule, duplicated bool) {
	seen := map[ruleTarget]Rule{}

	for _, rule := range lo.FilterMap(declarations, asRule) {
		target := ruleTarget{location: rule.Location, relPath: rule.RelPath}

		if first, taken := seen[target]; taken {
			return first, rule, true
		}

		seen[target] = rule
	}

	return Rule{}, Rule{}, false
}

// nestedTarget returns two rules, the target of one lying inside the target of
// the other, and whether there is such a pair.
func nestedTarget(
	declarations []Declaration,
) (outer, inner Rule, nested bool) {
	declaredRules := lo.FilterMap(declarations, asRule)

	for i, later := range declaredRules {
		sameLocation := func(earlier Rule, _ int) bool {
			return earlier.Location == later.Location
		}

		for _, earlier := range lo.Filter(declaredRules[:i], sameLocation) {
			switch {
			case earlier.RelPath.Contains(later.RelPath):
				return earlier, later, true

			case later.RelPath.Contains(earlier.RelPath):
				return later, earlier, true
			}
		}
	}

	return Rule{}, Rule{}, false
}

// asRule returns the declaration as a Rule, and whether it is one.
func asRule(declaration Declaration, _ int) (Rule, bool) {
	rule, isRule := declaration.(Rule)

	return rule, isRule
}

// entryNameOf returns the name of the entry the declaration names.
func entryNameOf(declaration Declaration) string {
	_, entryName := declaration.naming()

	return entryName
}

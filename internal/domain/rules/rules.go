// Package rules defines the rule table: the rules saying where each app's
// entries belong, along with the entries of unsupported apps.
package rules

import (
	"errors"
	"fmt"

	"github.com/samber/lo"

	"github.com/dragonwasrobot/xdg-housekeeper/internal/domain/xdg"
)

// Declaration says what happens to one app's entry: either a rule relocates it,
// or an unsupported entry keeps it in place.
//
//sumtype:decl
type Declaration interface {
	isDeclaration()

	// naming returns the app that owns the declared entry and the entry's name.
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

// Table is the rule table containing every declaration.
type Table struct {
	declarations map[string]Declaration
}

// Declaration returns the declaration for the given entry, if one exists.
func (t Table) Declaration(entryName string) (Declaration, bool) {
	declaration, declared := t.declarations[entryName]

	return declaration, declared
}

// ErrDuplicateDeclaration reports that two declarations name the same entry,
// which makes its future outcome ambiguous.
var ErrDuplicateDeclaration = errors.New("duplicate declaration")

// ErrDuplicateTarget reports that two rules relocate their entries to the same
// target, so relocating one would overwrite the other.
var ErrDuplicateTarget = errors.New("duplicate target")

// ErrNestedTarget reports that one rule's target lies inside the target of
// another rule, so the two relocations would collide.
var ErrNestedTarget = errors.New("nested target")

// BuildTable builds the rule table from every declaration, refusing a set in
// which two declarations name the same entry, two rules relocate to one
// target, or one rule relocates inside the target of another.
func BuildTable(declarations []Declaration) (Table, error) {
	earlier, later, duplicated := firstDuplicateBy(declarations, entryNameOf)
	if duplicated {
		earlierApp, entryName := earlier.naming()
		laterApp, _ := later.naming()

		return Table{}, fmt.Errorf("entry %q declared by %q and again by %q: %w",
			entryName, earlierApp, laterApp, ErrDuplicateDeclaration)
	}

	declaredRules := lo.FilterMap(declarations, asRule)

	earlierRule, laterRule, shared := firstDuplicateBy(declaredRules, targetOf)
	if shared {
		return Table{}, fmt.Errorf("%q and %q relocate to one target: %w",
			earlierRule.EntryName, laterRule.EntryName, ErrDuplicateTarget)
	}

	if outer, inner, nested := nestedTarget(declaredRules); nested {
		return Table{}, fmt.Errorf("%q relocates inside the target of %q: %w",
			inner.EntryName, outer.EntryName, ErrNestedTarget)
	}

	byEntryName := lo.KeyBy(declarations, entryNameOf)

	return Table{declarations: byEntryName}, nil
}

// firstDuplicateBy returns the first item whose key matches the key of an item
// before it, along with that earlier item, and whether there is such a pair.
func firstDuplicateBy[T any, K comparable](
	items []T, key func(T) K,
) (earlier, later T, duplicated bool) {
	seen := make(map[K]T, len(items))

	for _, item := range items {
		k := key(item)

		if first, taken := seen[k]; taken {
			return first, item, true
		}

		seen[k] = item
	}

	var zero T

	return zero, zero, false
}

// ruleTarget is a rule's target as the rule gives it, before any base
// directory is resolved: two rules give the same target only if both parts
// match.
type ruleTarget struct {
	location xdg.Location
	relPath  xdg.RelPath
}

// targetOf returns the target the rule gives, before any base directory is
// resolved.
func targetOf(rule Rule) ruleTarget {
	return ruleTarget{location: rule.Location, relPath: rule.RelPath}
}

// nestedTarget returns two rules, the target of one lying inside the target of
// the other, and whether there is such a pair.
func nestedTarget(declaredRules []Rule) (outer, inner Rule, nested bool) {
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

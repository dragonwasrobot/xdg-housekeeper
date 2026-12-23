package rules

import (
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	. "github.com/onsi/ginkgo/v2/dsl/core"
	"github.com/onsi/ginkgo/v2/dsl/table"
	. "github.com/onsi/gomega"

	"github.com/dragonwasrobot/xdg-housekeeper/internal/domain/xdg"
)

var _ = Describe("BuildTable", func() {
	Context("when each entry is named only once", func() {
		It("should hold every rule and unsupported entry", func() {
			// Given a rule and an unsupported entry naming different entries
			declarations := []Declaration{gitRule(), bashrcEntry()}

			// When building the rule table
			table, err := BuildTable(declarations)

			// Then the table holds both declarations, each by its entry's name
			Expect(err).NotTo(HaveOccurred())
			Expect(table).To(BeComparableTo(
				Table{declarations: map[string]Declaration{
					".gitconfig": gitRule(),
					".bashrc":    bashrcEntry(),
				}},
				cmp.AllowUnexported(Table{}),
				cmpopts.EquateComparable(xdg.RelPath{}),
			))
		})
	})

	Context("when two declarations name the same entry", func() {
		table.DescribeTable("should refuse to build the table",
			func(first Declaration, second Declaration) {
				// Given two declarations naming one entry
				declarations := []Declaration{first, second}

				// When building the rule table
				_, err := BuildTable(declarations)

				// Then the table is refused for declaring the entry twice
				Expect(err).To(MatchError(ErrDuplicateDeclaration))
			},
			table.Entry("for two rules, each with a target of its own",
				gitRule(),
				Rule{
					App:        "git-lfs",
					EntryName:  ".gitconfig",
					Location:   xdg.LocationConfig,
					RelPath:    relPath("git-lfs/config"),
					Relocation: RelocationMove{},
				}),
			table.Entry("for a rule and an unsupported entry",
				gitRule(),
				UnsupportedEntry{
					App:       "git",
					EntryName: ".gitconfig",
					Obstacle:  "read from a fixed path before any variable applies",
				}),
			table.Entry("for two unsupported entries, each with an obstacle of its own",
				bashrcEntry(),
				UnsupportedEntry{
					App:       "bash",
					EntryName: ".bashrc",
					Obstacle:  "sourced by every interactive shell",
				}),
		)
	})

	Context("when two rules give their entries the same target", func() {
		It("should refuse to build the table", func() {
			// Given two rules relocating different entries to one target
			rival := gitRule()
			rival.App = "git-lfs"
			rival.EntryName = ".lfsconfig"

			// When building the rule table
			_, err := BuildTable([]Declaration{gitRule(), rival})

			// Then the table is refused for relocating both to one place
			Expect(err).To(MatchError(ErrDuplicateTarget))
		})
	})

	Context("when two rules give the same path in different locations", func() {
		It("should accept both rules", func() {
			// Given two rules sharing a path, each in a location of its own
			rival := gitRule()
			rival.App = "git-lfs"
			rival.EntryName = ".lfsconfig"
			rival.Location = xdg.LocationData

			// When building the rule table
			_, err := BuildTable([]Declaration{gitRule(), rival})

			// Then the table is built, since the two targets differ
			Expect(err).NotTo(HaveOccurred())
		})
	})

	Context("when one rule's target lies inside another's", func() {
		table.DescribeTable("should refuse to build the table",
			func(first Declaration, second Declaration) {
				// Given two rules, one relocating inside the target of the other
				declarations := []Declaration{first, second}

				// When building the rule table
				_, err := BuildTable(declarations)

				// Then the table is refused for relocating one inside the other
				Expect(err).To(MatchError(ErrNestedTarget))
			},
			table.Entry("for the outer rule declared first",
				gitRule(), lfsRule()),
			table.Entry("for the inner rule declared first",
				lfsRule(), gitRule()),
		)
	})

	Context("when one rule's path lies inside another's in a different location", func() {
		It("should accept both rules", func() {
			// Given two rules, one path inside the other, in separate locations
			rival := lfsRule()
			rival.Location = xdg.LocationData

			// When building the rule table
			_, err := BuildTable([]Declaration{gitRule(), rival})

			// Then the table is built, since neither target holds the other
			Expect(err).NotTo(HaveOccurred())
		})
	})
})

// gitRule returns a rule claiming .gitconfig, which relocates by moving.
func gitRule() Rule {
	return Rule{
		App:        "git",
		EntryName:  ".gitconfig",
		Location:   xdg.LocationConfig,
		RelPath:    relPath("git/config"),
		Relocation: RelocationMove{},
	}
}

// lfsRule returns a rule claiming .lfsconfig, whose target lies inside the
// target of gitRule.
func lfsRule() Rule {
	return Rule{
		App:        "git-lfs",
		EntryName:  ".lfsconfig",
		Location:   xdg.LocationConfig,
		RelPath:    relPath("git/config/lfs"),
		Relocation: RelocationMove{},
	}
}

// relPath returns raw as a relative path, failing the spec if it is invalid.
func relPath(raw string) xdg.RelPath {
	GinkgoHelper()

	path, err := xdg.ParseRelPath(raw)
	Expect(err).NotTo(HaveOccurred())

	return path
}

// bashrcEntry returns the unsupported entry naming .bashrc.
func bashrcEntry() UnsupportedEntry {
	return UnsupportedEntry{
		App:       "bash",
		EntryName: ".bashrc",
		Obstacle:  "read from a fixed path before any variable applies",
	}
}

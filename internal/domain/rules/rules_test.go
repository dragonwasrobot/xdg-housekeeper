package rules

import (
	"github.com/google/go-cmp/cmp"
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
				Declaration{
					App:       "git-lfs",
					EntryName: ".gitconfig",
					Handling: Rule{
						Location:   xdg.LocationConfig,
						RelPath:    "git-lfs/config",
						Relocation: RelocationMove{},
					},
				}),
			table.Entry("for a rule and an unsupported entry",
				gitRule(),
				Declaration{
					App:       "git",
					EntryName: ".gitconfig",
					Handling: UnsupportedEntry{
						Obstacle: "read from a fixed path before any variable applies",
					},
				}),
			table.Entry("for two unsupported entries, each with an obstacle of its own",
				bashrcEntry(),
				Declaration{
					App:       "bash",
					EntryName: ".bashrc",
					Handling: UnsupportedEntry{
						Obstacle: "sourced by every interactive shell",
					},
				}),
		)
	})
})

// gitRule returns a rule claiming .gitconfig, which relocates by moving.
func gitRule() Declaration {
	return Declaration{
		App:       "git",
		EntryName: ".gitconfig",
		Handling: Rule{
			Location:   xdg.LocationConfig,
			RelPath:    "git/config",
			Relocation: RelocationMove{},
		},
	}
}

// bashrcEntry returns the unsupported entry naming .bashrc.
func bashrcEntry() Declaration {
	return Declaration{
		App:       "bash",
		EntryName: ".bashrc",
		Handling: UnsupportedEntry{
			Obstacle: "read from a fixed path before any variable applies",
		},
	}
}

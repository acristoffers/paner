package cli

import (
	"fmt"
	"strings"

	"github.com/acristoffers/paner/internal/config"
	"github.com/spf13/cobra"
)

// The commands of this file look at the YAML files without running them.

var validateCmd = &cobra.Command{
	Use:   "validate [PATH...]",
	Short: "Checks the YAML files without running anything",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := load(args)
		if err != nil {
			return exitError{code: 1, msg: err.Error()}
		}
		fmt.Printf("%d steps in %d files: OK\n", len(cfg.Steps), len(cfg.Files))
		return nil
	},
}

var listCmd = &cobra.Command{
	Use:   "list [PATH...]",
	Short: "Lists the steps by dependency level: each level runs after the previous one",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := load(args)
		if err != nil {
			return exitError{code: 1, msg: err.Error()}
		}
		levels, err := config.Levels(cfg.Steps)
		if err != nil {
			return err
		}
		for i, level := range levels {
			fmt.Printf("Level %d\n", i+1)
			for _, s := range level {
				var tags []string
				if s.Privileged {
					tags = append(tags, "privileged")
				}
				if len(s.Locks) > 0 {
					tags = append(tags, "locks: "+strings.Join(s.Locks, ", "))
				}
				if len(s.Needs) > 0 {
					tags = append(tags, "needs: "+strings.Join(s.Needs, ", "))
				}
				line := fmt.Sprintf("  %-24s %s", s.ID, s.Title())
				if len(tags) > 0 {
					line += "  [" + strings.Join(tags, "; ") + "]"
				}
				fmt.Println(line)
			}
		}
		return nil
	},
}

package main

import (
	"fmt"

	"github.com/carlosneir4/tu-agent/internal/docsite"
	"github.com/spf13/cobra"
)

var docsCmd = &cobra.Command{
	GroupID: "graph",
	Use:     "docs",
	Short:   "Check the visual documentation of this repository",
}

var docsCheckCmd = &cobra.Command{
	Use:   "check",
	Short: "List every mistake in docs/wiki/source, and write nothing",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		report, err := docsite.Check(cmd.Context(), repoRoot())
		if err != nil {
			return fmt.Errorf("docs check: %w", err)
		}
		fmt.Fprint(cmd.OutOrStdout(), report.Format())
		if len(report.Problems) > 0 {
			return fmt.Errorf("docs check: the documentation source has mistakes")
		}
		return nil
	},
}

func init() {
	docsCmd.AddCommand(docsCheckCmd)
	rootCmd.AddCommand(docsCmd)
}

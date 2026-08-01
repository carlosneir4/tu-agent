package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/carlosneir4/tu-agent/internal/memory"
)

var (
	memArchiveScope        string
	memArchiveSupersededBy string
)

// requireResolvedSupersededBy errors when supersededBy is non-empty but does
// not resolve to any existing local topic key — mirroring resolveVictimsTx's
// own unknown-topic guard for `memory save --supersedes` (store.go). Storing
// an unresolved supersededBy verbatim would be misleading provenance a human
// could later trust as pointing somewhere real; this runs BEFORE Store.Archive
// is ever called, so a bad topic aborts with no archive applied at all — not
// a partial state. Shared by the CLI and mem_archive (MCP) so both surfaces
// reject the same input identically.
func requireResolvedSupersededBy(s *memory.Store, supersededBy string) error {
	if supersededBy == "" {
		return nil
	}
	rows, err := s.ByTopicKey(supersededBy)
	if err != nil {
		return fmt.Errorf("requireResolvedSupersededBy: %w", err)
	}
	if len(rows) == 0 {
		return fmt.Errorf("memory archive: superseded-by topic %q not found", supersededBy)
	}
	return nil
}

// memoryArchiveCmd is the confirmation surface for every candidate class
// `memory doctor` reports: doctor only derives and lists, never mutates, so
// nothing existed for a human to act on until this command. Addressing is
// positional (like `memory show <topic>`), and only --scope's DEFAULT
// mirrors memoryDeleteCmd's own — the two commands otherwise address their
// single (topicKey, scope) row independently.
var memoryArchiveCmd = &cobra.Command{
	Use:   "archive <topic>",
	Short: "Archive an observation (demote, never destroy) by topic key",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		topic := args[0]
		return withMemStore(repoRoot(), func(s *memory.Store) error {
			if err := requireResolvedSupersededBy(s, memArchiveSupersededBy); err != nil {
				return err
			}
			obs, err := s.Archive(topic, memArchiveScope, "", memArchiveSupersededBy)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "archived %s\n", obs.TopicKey)
			return nil
		})
	},
}

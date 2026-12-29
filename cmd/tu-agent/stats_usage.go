package main

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"time"

	"github.com/spf13/cobra"

	"github.com/carlosneir4/tu-agent/internal/usage"
)

// usageDir holds one token summary per Claude Code session.
func usageDir(root string) string {
	return filepath.Join(tuAgentDir(root), "logs", "usage")
}

// sessionUsageCmd is the SessionEnd hook target.
var sessionUsageCmd = &cobra.Command{
	Use:    "session-usage",
	Short:  "SessionEnd hook: save the session's token totals (full telemetry level only)",
	Hidden: true,
	Args:   cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		start := time.Now()
		err := saveSessionUsage(cmd.InOrStdin())
		recordHook("session-usage", time.Since(start), err)
		return nil // a hook must never fail the session
	},
}

// saveSessionUsage summarizes the transcript named in a hook payload.
func saveSessionUsage(r io.Reader) error {
	if telemetryLevel() != "full" {
		return nil
	}
	var payload struct {
		TranscriptPath string `json:"transcript_path"`
	}
	if err := json.NewDecoder(r).Decode(&payload); err != nil {
		return fmt.Errorf("saveSessionUsage: payload: %w", err)
	}
	if payload.TranscriptPath == "" {
		return fmt.Errorf("saveSessionUsage: payload has no transcript_path")
	}
	s, err := usage.Summarize(payload.TranscriptPath)
	if err != nil {
		return fmt.Errorf("saveSessionUsage: %w", err)
	}
	if err := usage.Save(usageDir(repoRoot()), s); err != nil {
		return fmt.Errorf("saveSessionUsage: %w", err)
	}
	return nil
}

// runStatsSessions brings the session summaries up to date and hands them to
// print. since, when not zero, leaves out sessions that ended before it.
func runStatsSessions(out io.Writer, root string, since time.Time, print func(io.Writer, []usage.Session)) error {
	transcripts, err := usage.TranscriptsDir(root)
	if err != nil {
		return fmt.Errorf("stats sessions: %w", err)
	}
	// Preview saves nothing, which is what telemetry level "minimal" asks for.
	sessions := usage.Preview
	if telemetryLevel() == "full" {
		sessions = syncUsage
	}
	all, err := sessions(transcripts, usageDir(root))
	if err != nil {
		return fmt.Errorf("stats sessions: %w", err)
	}
	recent := make([]usage.Session, 0, len(all))
	unreadable := 0
	for _, s := range all {
		// An unreadable session has no dates: keep it, so the warning shows.
		if !s.End.IsZero() && s.End.Before(since) {
			continue
		}
		unreadable += s.Unreadable
		if len(s.Rows) > 0 {
			recent = append(recent, s)
		}
	}
	if len(recent) == 0 {
		fmt.Fprintln(out, "No Claude Code session data found for this repo.")
	} else {
		print(out, recent)
	}
	if unreadable > 0 {
		fmt.Fprintf(out, "\nWARNING: %d transcript lines could not be read, so these totals are too low.\nClaude Code may have changed its transcript format.\n", unreadable)
	}
	return nil
}

// syncUsage saves the summaries that are out of date and returns them all.
func syncUsage(transcripts, dir string) ([]usage.Session, error) {
	if _, err := usage.Sync(transcripts, dir); err != nil {
		return nil, err
	}
	return usage.Load(dir)
}

func printUsage(out io.Writer, sessions []usage.Session) {
	total := usage.GroupBy(sessions, func(usage.Key) string { return "" })[""]
	fmt.Fprintf(out, "Claude Code usage: %s\n", sessionSpan(sessions))
	fmt.Fprintf(out, "Estimated cost   : $%.2f at API list prices ($%.2f per session); a subscription is not billed this way\n",
		total.CostUSD, total.CostUSD/float64(len(sessions)))
	if total.Unpriced > 0 {
		fmt.Fprintf(out, "Not in the cost  : %d replies from models without a known price\n", total.Unpriced)
	}

	printUsageTable(out, "By model", usage.GroupBy(sessions, modelOf))
	printUsageTable(out, "By skill", usage.GroupBy(sessions, skillOf))
	printUsageTable(out, "By agent", usage.GroupBy(sessions, agentOf))
}

// sessionSpan describes a non-empty set of sessions: how many, and from when.
func sessionSpan(sessions []usage.Session) string {
	first, last := sessions[0].Start, sessions[0].End
	for _, s := range sessions {
		if s.Start.Before(first) {
			first = s.Start
		}
		if s.End.After(last) {
			last = s.End
		}
	}
	return fmt.Sprintf("%d sessions, %s to %s",
		len(sessions), first.Local().Format("2006-01-02"), last.Local().Format("2006-01-02"))
}

// skillOf and agentOf name a Key's group in the reports.
func skillOf(k usage.Key) string {
	if k.Skill == "" {
		return "(no skill)"
	}
	return k.Skill
}

func agentOf(k usage.Key) string {
	if k.Agent == "" {
		return "(main conversation)"
	}
	return k.Agent
}

func modelOf(k usage.Key) string { return k.Model }

func printUsageTable(out io.Writer, title string, groups map[string]usage.Totals) {
	names := make([]string, 0, len(groups))
	for name := range groups {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		a, b := groups[names[i]], groups[names[j]]
		if a.CostUSD != b.CostUSD {
			return a.CostUSD > b.CostUSD
		}
		return names[i] < names[j]
	})
	fmt.Fprintf(out, "\n%-34s %8s %12s %12s %14s %10s\n", title, "replies", "input", "output", "cache read", "cost")
	for _, name := range names {
		t := groups[name]
		cost := fmt.Sprintf("$%.2f", t.CostUSD)
		if t.Unpriced == t.Replies {
			cost = "unknown"
		}
		// Cache writes are input that was sent for the first time.
		input := t.Tokens.Input + t.Tokens.CacheWrite5m + t.Tokens.CacheWrite1h
		fmt.Fprintf(out, "%-34s %8d %12d %12d %14d %10s\n", name, t.Replies, input, t.Tokens.Output, t.Tokens.CacheRead, cost)
	}
}

func init() {
	hookCmd.AddCommand(sessionUsageCmd)
}

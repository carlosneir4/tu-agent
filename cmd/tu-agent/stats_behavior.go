package main

import (
	"fmt"
	"io"
	"sort"

	"github.com/carlosneir4/tu-agent/internal/usage"
)

// behaviorLatest is how many of the most recent signals the report lists.
const behaviorLatest = 10

// minRateCalls is the fewest tool calls a rate is worth printing for.
const minRateCalls = 50

// printBehavior reports the signals found in sessions.
func printBehavior(out io.Writer, sessions []usage.Session) {
	type located struct {
		usage.Event
		session string
	}
	var events []located
	counts := map[usage.Signal]int{}
	for _, s := range sessions {
		for _, e := range s.Events {
			events = append(events, located{e, s.ID})
			counts[e.Signal]++
		}
	}
	total := usage.GroupBy(sessions, func(usage.Key) string { return "" })[""]
	fmt.Fprintf(out, "Claude Code behavior: %s\n", sessionSpan(sessions))
	fmt.Fprintf(out, "Signs that something went wrong: %d in %d tool calls. They are reasons to look, not proof.\n\n", len(events), total.ToolCalls)
	for _, sig := range usage.Signals {
		fmt.Fprintf(out, "%6d  %-17s %s\n", counts[sig.Name], sig.Name, sig.Meaning)
	}
	if len(events) == 0 {
		return
	}

	table := func(title string, of func(usage.Key) string) {
		n := map[string]int{}
		for _, e := range events {
			n[of(e.Key)]++
		}
		printBehaviorTable(out, title, n, usage.GroupBy(sessions, of))
	}
	table("By model", modelOf)
	table("By skill", skillOf)
	table("By agent", agentOf)

	sort.SliceStable(events, func(i, j int) bool { return events[i].Time.After(events[j].Time) })
	fmt.Fprintln(out, "\nLatest")
	for i, e := range events {
		if i == behaviorLatest {
			break
		}
		fmt.Fprintf(out, "  %s  %-17s %-12s session %s\n", e.Time.Local().Format("2006-01-02 15:04"), e.Signal, e.Tool, e.session)
	}
}

func printBehaviorTable(out io.Writer, title string, signals map[string]int, totals map[string]usage.Totals) {
	names := make([]string, 0, len(totals))
	for name := range totals {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		if a, b := signals[names[i]], signals[names[j]]; a != b {
			return a > b
		}
		return names[i] < names[j]
	})
	fmt.Fprintf(out, "\n%-34s %8s %11s %14s\n", title, "signs", "tool calls", "per 100 calls")
	for _, name := range names {
		calls, rate := totals[name].ToolCalls, "too few calls"
		if calls >= minRateCalls {
			rate = fmt.Sprintf("%.1f", 100*float64(signals[name])/float64(calls))
		}
		fmt.Fprintf(out, "%-34s %8d %11d %14s\n", name, signals[name], calls, rate)
	}
}

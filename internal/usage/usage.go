// Package usage measures Claude Code sessions: what they consumed (tokens and
// estimated cost by model, skill and agent) and where the model may have gone
// wrong (see Signal). It reads the transcripts Claude Code
// keeps locally and stores only the totals, never message text.
//
// The transcript format is internal to Claude Code and may change without
// notice. Replies that cannot be read are counted as Unreadable, so a format
// change shows up as missing data instead of as a low number.
package usage

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Tokens counts tokens by how they are billed.
type Tokens struct {
	Input        int64 `json:"input"`
	Output       int64 `json:"output"`
	CacheRead    int64 `json:"cache_read"`
	CacheWrite5m int64 `json:"cache_write_5m"`
	CacheWrite1h int64 `json:"cache_write_1h"`
}

func (t *Tokens) add(o Tokens) {
	t.Input += o.Input
	t.Output += o.Output
	t.CacheRead += o.CacheRead
	t.CacheWrite5m += o.CacheWrite5m
	t.CacheWrite1h += o.CacheWrite1h
}

// Totals is the consumption of a group of replies.
type Totals struct {
	Replies   int    `json:"replies"`
	ToolCalls int    `json:"tool_calls"`
	Tokens    Tokens `json:"tokens"`
	// CostUSD is an estimate at list price. It leaves out Unpriced replies.
	CostUSD  float64 `json:"cost_usd"`
	Unpriced int     `json:"unpriced,omitempty"`
}

func (t *Totals) add(o Totals) {
	t.Replies += o.Replies
	t.ToolCalls += o.ToolCalls
	t.Tokens.add(o.Tokens)
	t.CostUSD += o.CostUSD
	t.Unpriced += o.Unpriced
}

// Key is what consumption is grouped by.
type Key struct {
	Model string `json:"model"`
	Skill string `json:"skill,omitempty"` // empty: no skill was active
	Agent string `json:"agent,omitempty"` // empty: the main conversation
}

// Row is the consumption of one Key.
type Row struct {
	Key
	Totals
}

// summaryVersion changes when Summarize learns to read more, so that Sync redoes
// older summaries while their transcripts still exist.
const summaryVersion = 2

// Session is the summary of one Claude Code session and its subagents.
type Session struct {
	Version    int       `json:"version"` // summaryVersion that wrote it
	ID         string    `json:"id"`
	Start      time.Time `json:"start"`
	End        time.Time `json:"end"`
	Rows       []Row     `json:"rows"`
	Events     []Event   `json:"events,omitempty"`
	Unreadable int       `json:"unreadable,omitempty"`
}

// entry is the part of a transcript line this package reads.
type entry struct {
	Type             string    `json:"type"`
	Timestamp        time.Time `json:"timestamp"`
	SessionID        string    `json:"sessionId"`
	RequestSessionID string    `json:"requestSessionId"`
	Skill            string    `json:"attributionSkill"`
	Agent            string    `json:"attributionAgent"`
	Message          struct {
		ID         string          `json:"id"`
		Model      string          `json:"model"`
		StopReason string          `json:"stop_reason"`
		Content    json.RawMessage `json:"content"`
		Usage      *struct {
			Input         *int64 `json:"input_tokens"`
			Output        *int64 `json:"output_tokens"`
			CacheRead     int64  `json:"cache_read_input_tokens"`
			CacheWrite    int64  `json:"cache_creation_input_tokens"`
			CacheCreation struct {
				M5 int64 `json:"ephemeral_5m_input_tokens"`
				H1 int64 `json:"ephemeral_1h_input_tokens"`
			} `json:"cache_creation"`
			Speed string `json:"speed"`
			Geo   string `json:"inference_geo"`
		} `json:"usage"`
	} `json:"message"`
}

// sources lists the files of a session, the transcript first and then those of
// its subagents, which live in a folder named after it, and when the newest of
// them changed.
func sources(transcript string) (files []string, changed time.Time, err error) {
	info, err := os.Stat(transcript)
	if err != nil {
		return nil, time.Time{}, err
	}
	files, changed = []string{transcript}, info.ModTime()
	subagents := filepath.Join(strings.TrimSuffix(transcript, ".jsonl"), "subagents")
	err = filepath.WalkDir(subagents, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || filepath.Ext(path) != ".jsonl" {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		files = append(files, path)
		if info.ModTime().After(changed) {
			changed = info.ModTime()
		}
		return nil
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, time.Time{}, fmt.Errorf("subagents: %w", err)
	}
	return files, changed, nil
}

// Summarize reads a session transcript and those of its subagents.
func Summarize(transcript string) (Session, error) {
	s := Session{Version: summaryVersion, ID: strings.TrimSuffix(filepath.Base(transcript), ".jsonl")}
	files, _, err := sources(transcript)
	if err != nil {
		return Session{}, fmt.Errorf("usage.Summarize: %w", err)
	}

	rows := map[Key]*Totals{}
	seen := map[string]bool{}
	for i, file := range files {
		if err := s.read(file, i > 0, rows, seen); err != nil {
			return Session{}, fmt.Errorf("usage.Summarize: %w", err)
		}
	}
	for k, t := range rows {
		s.Rows = append(s.Rows, Row{Key: k, Totals: *t})
	}
	sort.Slice(s.Rows, func(i, j int) bool {
		a, b := s.Rows[i].Key, s.Rows[j].Key
		if a.Model != b.Model {
			return a.Model < b.Model
		}
		if a.Skill != b.Skill {
			return a.Skill < b.Skill
		}
		return a.Agent < b.Agent
	})
	return s, nil
}

// read adds one transcript file to rows. seen holds the reply IDs already
// counted: a reply takes one line per content block, all with the same usage.
func (s *Session) read(path string, subagent bool, rows map[Key]*Totals, seen map[string]bool) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open transcript: %w", err)
	}
	defer f.Close()

	// Not a bufio.Scanner: a line with a large tool result has no upper bound.
	r := bufio.NewReaderSize(f, 1<<20)
	w := newWatcher()
	for {
		line, err := r.ReadBytes('\n')
		if bytes.Contains(line, []byte(`"assistant"`)) || bytes.Contains(line, []byte(`"is_error"`)) ||
			bytes.Contains(line, []byte(interruptedPrefix)) {
			s.addLine(line, subagent, rows, seen, w)
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read transcript: %w", err)
		}
	}
}

// extend widens the session's dates to include t.
func (s *Session) extend(t time.Time) {
	if t.IsZero() {
		return
	}
	if s.Start.IsZero() || t.Before(s.Start) {
		s.Start = t
	}
	if t.After(s.End) {
		s.End = t
	}
}

func (s *Session) addLine(line []byte, subagent bool, rows map[Key]*Totals, seen map[string]bool, w *watcher) {
	var e entry
	if err := json.Unmarshal(line, &e); err != nil {
		// Other line types may shape these fields differently, and a half-written
		// last line is normal while the session is open. Only a whole reply that
		// does not fit is a format change.
		var kind struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(line, &kind) == nil && kind.Type == "assistant" {
			s.Unreadable++
		}
		return
	}
	if e.Type == "user" {
		w.user(s, &e)
		return
	}
	if e.Type != "assistant" || e.Message.Model == "<synthetic>" {
		return
	}
	// A forked session starts with a copy of its parent's replies, which the
	// parent's own summary already counts.
	if e.RequestSessionID != "" && e.RequestSessionID != e.SessionID {
		return
	}
	u := e.Message.Usage
	if e.Message.ID == "" || e.Message.Model == "" || u == nil || u.Input == nil || u.Output == nil {
		s.Unreadable++
		return
	}
	k := Key{Model: e.Message.Model, Skill: e.Skill, Agent: e.Agent}
	if subagent && k.Agent == "" {
		k.Agent = "(unnamed agent)"
	}
	if rows[k] == nil {
		rows[k] = &Totals{}
	}
	rows[k].ToolCalls += w.reply(s, &e, k)
	if seen[e.Message.ID] {
		return
	}
	seen[e.Message.ID] = true

	s.extend(e.Timestamp)
	t := Tokens{
		Input: *u.Input, Output: *u.Output, CacheRead: u.CacheRead,
		CacheWrite5m: u.CacheCreation.M5, CacheWrite1h: u.CacheCreation.H1,
	}
	if rest := u.CacheWrite - t.CacheWrite5m - t.CacheWrite1h; rest > 0 {
		t.CacheWrite5m += rest // no breakdown: assume the default cache
	}
	reply := Totals{Replies: 1, Tokens: t}
	if usd, ok := cost(k.Model, u.Speed, u.Geo, t); ok {
		reply.CostUSD = usd
	} else {
		reply.Unpriced = 1
	}
	rows[k].add(reply)
}

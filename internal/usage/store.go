package usage

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Save writes a session summary to dir, one file per session, so saving the same
// session again replaces it and concurrent sessions never touch the same file.
func Save(dir string, s Session) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("usage.Save: %w", err)
	}
	data, err := json.Marshal(s)
	if err != nil {
		return fmt.Errorf("usage.Save: %w", err)
	}
	tmp, err := os.CreateTemp(dir, "tmp-*")
	if err != nil {
		return fmt.Errorf("usage.Save: %w", err)
	}
	defer os.Remove(tmp.Name()) // a no-op once renamed
	_, werr := tmp.Write(data)
	if err := errors.Join(werr, tmp.Close()); err != nil {
		return fmt.Errorf("usage.Save: %w", err)
	}
	if err := os.Rename(tmp.Name(), summaryPath(dir, s.ID)); err != nil {
		return fmt.Errorf("usage.Save: %w", err)
	}
	return nil
}

func summaryPath(dir, id string) string { return filepath.Join(dir, id+".json") }

// Load reads every summary in dir. A missing dir yields none.
func Load(dir string) ([]Session, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, fmt.Errorf("usage.Load: %w", err)
	}
	out := make([]Session, 0, len(files))
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return nil, fmt.Errorf("usage.Load: %w", err)
		}
		var s Session
		if err := json.Unmarshal(data, &s); err != nil {
			return nil, fmt.Errorf("usage.Load: %s: %w", f, err)
		}
		out = append(out, s)
	}
	return out, nil
}

// current reports whether a saved summary is newer than its transcripts and was
// written by this version of Summarize.
func current(path string, changed time.Time) bool {
	info, err := os.Stat(path)
	if err != nil || info.ModTime().Before(changed) {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var s struct {
		Version int `json:"version"`
	}
	return json.Unmarshal(data, &s) == nil && s.Version == summaryVersion
}

// Sync summarizes the transcripts whose summary is missing or out of date:
// sessions older than the hook, or closed without running it. It returns how
// many it read.
func Sync(transcripts, dir string) (int, error) {
	read := 0
	err := refresh(transcripts, dir, func(s Session) error {
		read++
		return Save(dir, s)
	})
	if err != nil {
		return read, fmt.Errorf("usage.Sync: %w", err)
	}
	return read, nil
}

// Preview returns what Load would return after Sync, without writing anything.
func Preview(transcripts, dir string) ([]Session, error) {
	saved, err := Load(dir)
	if err != nil {
		return nil, fmt.Errorf("usage.Preview: %w", err)
	}
	at := make(map[string]int, len(saved))
	for i, s := range saved {
		at[s.ID] = i
	}
	err = refresh(transcripts, dir, func(s Session) error {
		if i, ok := at[s.ID]; ok {
			saved[i] = s
		} else {
			saved = append(saved, s)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("usage.Preview: %w", err)
	}
	return saved, nil
}

// refresh hands keep a new summary of every session whose saved one is missing,
// older than any of its transcripts, or written by another version.
func refresh(transcripts, dir string, keep func(Session) error) error {
	files, err := filepath.Glob(filepath.Join(transcripts, "*.jsonl"))
	if err != nil {
		return err
	}
	for _, f := range files {
		_, changed, err := sources(f)
		if errors.Is(err, fs.ErrNotExist) {
			continue // Claude Code deleted it as expired
		}
		if err != nil {
			return err
		}
		id := strings.TrimSuffix(filepath.Base(f), ".jsonl")
		if current(summaryPath(dir, id), changed) {
			continue
		}
		s, err := Summarize(f)
		if err != nil {
			return err
		}
		if err := keep(s); err != nil {
			return err
		}
	}
	return nil
}

var notAlnum = regexp.MustCompile(`[^A-Za-z0-9]`)

// TranscriptsDir is where Claude Code keeps the transcripts of the sessions
// started in root.
func TranscriptsDir(root string) (string, error) {
	base := os.Getenv("CLAUDE_CONFIG_DIR")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("usage.TranscriptsDir: %w", err)
		}
		base = filepath.Join(home, ".claude")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("usage.TranscriptsDir: %w", err)
	}
	return filepath.Join(base, "projects", notAlnum.ReplaceAllString(abs, "-")), nil
}

// GroupBy totals the rows of every session by the name of returns.
func GroupBy(sessions []Session, of func(Key) string) map[string]Totals {
	out := map[string]Totals{}
	for _, s := range sessions {
		for _, r := range s.Rows {
			t := out[of(r.Key)]
			t.add(r.Totals)
			out[of(r.Key)] = t
		}
	}
	return out
}

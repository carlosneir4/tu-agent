package docsite

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

func requireWorkTree(ctx context.Context, root string) error {
	out, err := runGit(ctx, root, "rev-parse", "--is-inside-work-tree")
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return fmt.Errorf("docsite.requireWorkTree: the folder must be inside a git repository: %w", err)
		}
		return fmt.Errorf("docsite.requireWorkTree: %w", err)
	}
	// A bare repository or the .git folder answers "false" without failing.
	if strings.TrimSpace(out) != "true" {
		return errors.New("docsite.requireWorkTree: the folder is not a git work tree")
	}
	return nil
}

// trackedModes returns the git mode of every tracked file under root. The
// paths are relative to root and use "/".
func trackedModes(ctx context.Context, root string) (map[string]string, error) {
	out, err := runGit(ctx, root, "ls-files", "-s", "-z")
	if err != nil {
		return nil, fmt.Errorf("docsite.trackedModes: %w", err)
	}
	modes := map[string]string{}
	for entry := range strings.SplitSeq(strings.TrimSuffix(out, "\x00"), "\x00") {
		if entry == "" {
			continue
		}
		// Each entry is "<mode> <object> <stage>\t<path>".
		info, name, ok := strings.Cut(entry, "\t")
		if !ok {
			return nil, fmt.Errorf("docsite.trackedModes: unexpected answer from git: %q", entry)
		}
		modes[name], _, _ = strings.Cut(info, " ")
	}
	return modes, nil
}

func runGit(ctx context.Context, root string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(string(exit.Stderr)))
		}
		return "", fmt.Errorf("running git: %w", err)
	}
	return string(out), nil
}

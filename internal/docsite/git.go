package docsite

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

func requireWorkTree(ctx context.Context, root string) error {
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--is-inside-work-tree")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return fmt.Errorf("docsite.requireWorkTree: the folder must be inside a git repository: %w: %s",
				err, strings.TrimSpace(string(exit.Stderr)))
		}
		return fmt.Errorf("docsite.requireWorkTree: running git: %w", err)
	}
	// A bare repository or the .git folder answers "false" without failing.
	if strings.TrimSpace(string(out)) != "true" {
		return errors.New("docsite.requireWorkTree: the folder is not a git work tree")
	}
	return nil
}

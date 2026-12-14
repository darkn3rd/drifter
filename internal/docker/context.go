package docker

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
)

func EnsureContext(ctx context.Context, name, sockPath string) error {
	if _, err := exec.LookPath("docker"); err != nil {
		return nil
	}
	endpoint := fmt.Sprintf("host=unix://%s", sockPath)
	if contextExists(ctx, name) {
		if err := runDocker(ctx, "context", "update", "--docker", endpoint, name); err != nil {
			return err
		}
	} else {
		if err := runDocker(ctx, "context", "create", "--description", "drifter managed VM", "--docker", endpoint, name); err != nil {
			return err
		}
	}
	return runDocker(ctx, "context", "use", name)
}

func RemoveContext(ctx context.Context, name string) error {
	if _, err := exec.LookPath("docker"); err != nil {
		return nil
	}
	if !contextExists(ctx, name) {
		return nil
	}
	_ = runDocker(ctx, "context", "use", "default")
	return runDocker(ctx, "context", "rm", "-f", name)
}

func contextExists(ctx context.Context, name string) bool {
	return runDocker(ctx, "context", "inspect", name) == nil
}

func runDocker(ctx context.Context, args ...string) error {
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("docker %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

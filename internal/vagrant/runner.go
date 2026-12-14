package vagrant

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

type Runner struct {
	Dir    string
	Stdout io.Writer
	Stderr io.Writer
}

func NewRunner(dir string) *Runner {
	return &Runner{
		Dir:    dir,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
	}
}

func (r *Runner) cmd(ctx context.Context, args ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, "vagrant", args...)
	c.Dir = r.Dir
	c.Env = append(os.Environ(), "VAGRANT_CWD="+r.Dir)
	return c
}

func (r *Runner) Up(ctx context.Context, provider string) error {
	args := []string{"up"}
	if provider != "" {
		args = append(args, "--provider", provider)
	}
	c := r.cmd(ctx, args...)
	c.Stdout = r.Stdout
	c.Stderr = r.Stderr
	return c.Run()
}

func (r *Runner) Halt(ctx context.Context, force bool) error {
	args := []string{"halt"}
	if force {
		args = append(args, "--force")
	}
	c := r.cmd(ctx, args...)
	c.Stdout = r.Stdout
	c.Stderr = r.Stderr
	return c.Run()
}

func (r *Runner) Destroy(ctx context.Context) error {
	c := r.cmd(ctx, "destroy", "-f")
	c.Stdout = r.Stdout
	c.Stderr = r.Stderr
	return c.Run()
}

func (r *Runner) SSHConfig(ctx context.Context) (string, error) {
	var out, errBuf bytes.Buffer
	c := r.cmd(ctx, "ssh-config")
	c.Stdout = &out
	c.Stderr = &errBuf
	if err := c.Run(); err != nil {
		return "", fmt.Errorf("vagrant ssh-config: %w: %s", err, strings.TrimSpace(errBuf.String()))
	}
	return out.String(), nil
}

func (r *Runner) Status(ctx context.Context) (string, error) {
	var out, errBuf bytes.Buffer
	c := r.cmd(ctx, "status", "--machine-readable")
	c.Stdout = &out
	c.Stderr = &errBuf
	if err := c.Run(); err != nil {
		return "unknown", fmt.Errorf("vagrant status: %w: %s", err, strings.TrimSpace(errBuf.String()))
	}
	for _, line := range strings.Split(out.String(), "\n") {
		parts := strings.Split(line, ",")
		if len(parts) >= 4 && parts[2] == "state" {
			return strings.TrimSpace(parts[3]), nil
		}
	}
	return "not_created", nil
}

func (r *Runner) SSH(ctx context.Context, extraArgs []string) error {
	args := []string{"ssh"}
	if len(extraArgs) > 0 {
		args = append(args, "--")
		args = append(args, extraArgs...)
	}
	c := r.cmd(ctx, args...)
	c.Stdin = os.Stdin
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	return c.Run()
}

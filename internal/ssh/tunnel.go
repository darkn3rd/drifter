package ssh

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

const DefaultHost = "default"

type Tunnel struct {
	SSHConfigPath   string
	ControlSocket   string
	LocalDockerSock string
	RemoteDocker    string
	TCPPort         int
	Host            string
}

func NewTunnel(sshConfig, controlSock, localDockerSock string, tcpPort int) *Tunnel {
	return &Tunnel{
		SSHConfigPath:   sshConfig,
		ControlSocket:   controlSock,
		LocalDockerSock: localDockerSock,
		RemoteDocker:    "/var/run/docker.sock",
		TCPPort:         tcpPort,
		Host:            DefaultHost,
	}
}

func (t *Tunnel) StartArgs() []string {
	args := []string{
		"-F", t.SSHConfigPath,
		"-M",
		"-S", t.ControlSocket,
		"-N",
		"-f",
		"-o", "ExitOnForwardFailure=yes",
		"-o", "ServerAliveInterval=15",
		"-o", "ServerAliveCountMax=3",
		"-o", "ControlPersist=no",
		"-L", fmt.Sprintf("%s:%s", t.LocalDockerSock, t.RemoteDocker),
	}
	if t.TCPPort > 0 {
		args = append(args, "-L", fmt.Sprintf("127.0.0.1:%d:%s", t.TCPPort, t.RemoteDocker))
	}
	args = append(args, t.host())
	return args
}

func (t *Tunnel) ControlArgs(op string, extra ...string) []string {
	args := []string{
		"-F", t.SSHConfigPath,
		"-S", t.ControlSocket,
		"-O", op,
	}
	args = append(args, extra...)
	args = append(args, t.host())
	return args
}

func (t *Tunnel) Start(ctx context.Context) error {
	_ = os.Remove(t.LocalDockerSock)
	_ = os.Remove(t.ControlSocket)
	return runSSH(ctx, t.StartArgs()...)
}

func (t *Tunnel) Check(ctx context.Context) bool {
	return runSSH(ctx, t.ControlArgs("check")...) == nil
}

func (t *Tunnel) ForwardPort(ctx context.Context, hostBind string, hostPort, guestPort int) error {
	spec := fmt.Sprintf("%s:%d:127.0.0.1:%d", hostBind, hostPort, guestPort)
	return runSSH(ctx, t.ControlArgs("forward", "-L", spec)...)
}

func (t *Tunnel) CancelPort(ctx context.Context, hostBind string, hostPort, guestPort int) error {
	spec := fmt.Sprintf("%s:%d:127.0.0.1:%d", hostBind, hostPort, guestPort)
	return runSSH(ctx, t.ControlArgs("cancel", "-L", spec)...)
}

func (t *Tunnel) Stop(ctx context.Context) error {
	err := runSSH(ctx, t.ControlArgs("exit")...)
	_ = os.Remove(t.LocalDockerSock)
	_ = os.Remove(t.ControlSocket)
	return err
}

func (t *Tunnel) host() string {
	if t.Host == "" {
		return DefaultHost
	}
	return t.Host
}

func runSSH(ctx context.Context, args ...string) error {
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "ssh", args...)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return fmt.Errorf("ssh %s: %w: %s", strings.Join(args, " "), err, msg)
		}
		return fmt.Errorf("ssh %s: %w", strings.Join(args, " "), err)
	}
	return nil
}

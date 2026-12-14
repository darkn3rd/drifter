package agent

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"drifter/internal/config"
	"drifter/internal/docker"
	"drifter/internal/ssh"
)

func RunningPID(cfg *config.Config) int {
	pidPath, err := cfg.AgentPIDPath()
	if err != nil {
		return 0
	}
	data, err := os.ReadFile(pidPath)
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 {
		return 0
	}
	if err := syscall.Kill(pid, 0); err != nil {
		return 0
	}
	return pid
}

func StartDetached(cfg *config.Config) error {
	if RunningPID(cfg) > 0 {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	logPath, err := cfg.AgentLogPath()
	if err != nil {
		return err
	}
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer logFile.Close()

	cmd := exec.Command(exe, "-p", cfg.Profile, "_agent")
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start drifter agent: %w", err)
	}
	_ = cmd.Process.Release()

	sockPath, err := cfg.DockerSocketPath()
	if err != nil {
		return err
	}
	client := docker.NewClient(sockPath)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return client.WaitReady(ctx, 20*time.Second)
}

func Stop(cfg *config.Config) error {
	pidPath, _ := cfg.AgentPIDPath()
	if pid := RunningPID(cfg); pid > 0 {
		_ = syscall.Kill(pid, syscall.SIGTERM)
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if syscall.Kill(pid, 0) != nil {
				break
			}
			time.Sleep(150 * time.Millisecond)
		}
		if syscall.Kill(pid, 0) == nil {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	}
	if pidPath != "" {
		_ = os.Remove(pidPath)
	}

	sshCfg, _ := cfg.SSHConfigPath()
	ctrlSock, _ := cfg.ControlSocketPath()
	dockerSock, _ := cfg.DockerSocketPath()
	tunnel := ssh.NewTunnel(sshCfg, ctrlSock, dockerSock, cfg.Docker.TCPPort)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = tunnel.Stop(ctx)
	return nil
}

func Run(cfg *config.Config) error {
	pidPath, err := cfg.AgentPIDPath()
	if err != nil {
		return err
	}
	if err := os.WriteFile(pidPath, []byte(strconv.Itoa(os.Getpid())+"\n"), 0o644); err != nil {
		return err
	}
	defer os.Remove(pidPath)

	sshCfg, err := cfg.SSHConfigPath()
	if err != nil {
		return err
	}
	ctrlSock, err := cfg.ControlSocketPath()
	if err != nil {
		return err
	}
	dockerSock, err := cfg.DockerSocketPath()
	if err != nil {
		return err
	}

	logger := log.New(os.Stdout, fmt.Sprintf("[drifter:%s] ", cfg.Profile), log.LstdFlags)
	tunnel := ssh.NewTunnel(sshCfg, ctrlSock, dockerSock, cfg.Docker.TCPPort)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := tunnel.Start(ctx); err != nil {
		return fmt.Errorf("start SSH tunnel: %w", err)
	}
	logger.Printf("SSH ControlMaster active; forwarding %s -> /var/run/docker.sock", dockerSock)

	client := docker.NewClient(dockerSock)
	pm := docker.NewPortManager(client, tunnel, logger)

	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		pm.CancelAll(shutdownCtx)
		_ = tunnel.Stop(shutdownCtx)
		logger.Printf("agent stopped")
	}()

	if err := client.WaitReady(ctx, 15*time.Second); err != nil {
		logger.Printf("warning: docker daemon not immediately ready: %v", err)
	}

	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if !tunnel.Check(ctx) {
					logger.Printf("SSH tunnel dropped; reconnecting...")
					if err := tunnel.Start(ctx); err != nil {
						logger.Printf("reconnect failed: %v", err)
						continue
					}
					logger.Printf("SSH tunnel restored; resyncing port forwards")
					if cfg.Docker.AutoPortForward {
						pm.Resync(ctx)
					}
				}
			}
		}
	}()

	if !cfg.Docker.AutoPortForward {
		<-ctx.Done()
		return nil
	}

	for {
		if ctx.Err() != nil {
			return nil
		}
		if err := pm.Reconcile(ctx); err != nil {
			logger.Printf("reconcile containers: %v", err)
		}
		if err := client.StreamEvents(ctx, func(ev docker.Event) {
			pm.HandleEvent(ctx, ev)
		}); err != nil && ctx.Err() == nil {
			logger.Printf("docker event stream ended (%v); retrying in 2s", err)
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(2 * time.Second):
			}
		}
	}
}

package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"drifter/internal/agent"
	"drifter/internal/config"
	"drifter/internal/docker"
	"drifter/internal/vagrant"
)

const version = "0.1.0-dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "drifter: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	profile := config.DefaultProfile
	for len(args) > 0 {
		if args[0] == "-p" || args[0] == "--profile" {
			if len(args) < 2 {
				return fmt.Errorf("%s requires a profile name", args[0])
			}
			profile = args[1]
			args = args[2:]
		} else if strings.HasPrefix(args[0], "--profile=") {
			profile = strings.TrimPrefix(args[0], "--profile=")
			args = args[1:]
		} else {
			break
		}
	}

	if len(args) == 0 {
		usage()
		return nil
	}

	cmd := args[0]
	rest := args[1:]

	switch cmd {
	case "start":
		return cmdStart(profile, rest)
	case "stop":
		return cmdStop(profile, rest)
	case "restart":
		if err := cmdStop(profile, nil); err != nil {
			return err
		}
		return cmdStart(profile, rest)
	case "delete":
		return cmdDelete(profile)
	case "status":
		return cmdStatus(profile)
	case "list", "ls":
		return cmdList()
	case "ssh":
		return cmdSSH(profile, rest)
	case "config":
		return cmdConfig(profile, rest)
	case "version", "--version", "-v":
		fmt.Printf("drifter %s\n", version)
		return nil
	case "_agent":
		cfg, _, err := config.LoadOrDefault(profile)
		if err != nil {
			return err
		}
		return agent.Run(cfg)
	case "help", "-h", "--help":
		usage()
		return nil
	default:
		return fmt.Errorf("unknown command %q (run 'drifter help')", cmd)
	}
}

func usage() {
	fmt.Print(`drifter — Colima-like Docker runtime backed by Vagrant

Usage:
  drifter [-p <profile>] <command> [flags]

Commands:
  start      Generate Vagrantfile, boot VM, start SSH/Docker tunnel & port forwarder
  stop       Stop SSH tunnel/port forwarder and halt the VM
  restart    Stop and start the VM
  delete     Stop tunnel, destroy VM, remove Docker context and profile directory
  status     Show VM, tunnel, and Docker context status
  list       List all drifter profiles
  ssh        Open an SSH shell into the VM
  config     Show or locate the profile's drifter.yaml
  version    Print drifter version
`)
}

func cmdStart(profile string, args []string) error {
	cfg, existed, err := config.LoadOrDefault(profile)
	if err != nil {
		return err
	}

	fs := flag.NewFlagSet("start", flag.ContinueOnError)
	provider := fs.String("provider", "", "Vagrant provider (e.g. vz, virtualbox, libvirt, qemu)")
	box := fs.String("box", "", "Vagrant box name")
	boxURL := fs.String("box-url", "", "Vagrant box catalog/file URL")
	cpus := fs.Int("cpus", 0, "Virtual CPUs")
	memory := fs.Int("memory", 0, "Memory in MiB")
	diskSize := fs.Int("disk", 0, "Disk size in GiB")
	network := fs.String("network", "", "VZ network backend (nat, gvproxy)")
	rosettaFlag := fs.String("rosetta", "", "Enable Rosetta on Apple Silicon (true/false)")
	tcpPort := fs.Int("tcp-port", -1, "Optional localhost TCP port forwarding to Docker daemon (0 to disable)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if *provider != "" {
		cfg.Provider = *provider
	}
	if *box != "" {
		cfg.Box = *box
	}
	if *boxURL != "" {
		cfg.BoxURL = *boxURL
	}
	if *cpus > 0 {
		cfg.CPUs = *cpus
	}
	if *memory > 0 {
		cfg.Memory = *memory
	}
	if *diskSize > 0 {
		cfg.DiskSize = *diskSize
	}
	if *network != "" {
		cfg.Network = *network
	}
	if *rosettaFlag != "" {
		b := strings.EqualFold(*rosettaFlag, "true") || *rosettaFlag == "1"
		cfg.Rosetta = config.BoolPtr(b)
	}
	if *tcpPort >= 0 {
		cfg.Docker.TCPPort = *tcpPort
	}

	if err := cfg.Validate(); err != nil {
		return err
	}
	if !existed || len(args) > 0 {
		if err := cfg.Save(); err != nil {
			return err
		}
	}

	dir, err := cfg.Dir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	vfContent, err := vagrant.RenderVagrantfile(cfg)
	if err != nil {
		return err
	}
	vfPath, err := cfg.VagrantfilePath()
	if err != nil {
		return err
	}
	if err := os.WriteFile(vfPath, []byte(vfContent), 0o644); err != nil {
		return err
	}

	ctx := context.Background()
	runner := vagrant.NewRunner(dir)
	fmt.Printf("Starting drifter profile %q (provider=%s, cpus=%d, memory=%dMiB, disk=%dGiB)...\n",
		cfg.Profile, cfg.Provider, cfg.CPUs, cfg.Memory, cfg.DiskSize)
	if err := runner.Up(ctx, cfg.Provider); err != nil {
		return err
	}

	sshCfg, err := runner.SSHConfig(ctx)
	if err != nil {
		return err
	}
	sshCfgPath, err := cfg.SSHConfigPath()
	if err != nil {
		return err
	}
	if err := os.WriteFile(sshCfgPath, []byte(sshCfg), 0o600); err != nil {
		return err
	}

	if err := agent.StartDetached(cfg); err != nil {
		return err
	}

	sockPath, err := cfg.DockerSocketPath()
	if err != nil {
		return err
	}
	if err := docker.EnsureContext(ctx, cfg.Docker.ContextName, sockPath); err != nil {
		fmt.Fprintf(os.Stderr, "warning: could not configure docker context %q: %v\n", cfg.Docker.ContextName, err)
	}

	fmt.Printf("drifter profile %q is ready.\n", cfg.Profile)
	fmt.Printf("  Docker socket:  unix://%s\n", sockPath)
	fmt.Printf("  Docker context: %s\n", cfg.Docker.ContextName)
	return nil
}

func cmdStop(profile string, args []string) error {
	cfg, _, err := config.LoadOrDefault(profile)
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("stop", flag.ContinueOnError)
	force := fs.Bool("force", false, "Force halt the VM")
	if err := fs.Parse(args); err != nil {
		return err
	}

	_ = agent.Stop(cfg)
	dir, err := cfg.Dir()
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, "Vagrantfile")); os.IsNotExist(err) {
		fmt.Printf("Profile %q is not initialized.\n", cfg.Profile)
		return nil
	}
	return vagrant.NewRunner(dir).Halt(context.Background(), *force)
}

func cmdDelete(profile string) error {
	cfg, _, err := config.LoadOrDefault(profile)
	if err != nil {
		return err
	}
	_ = agent.Stop(cfg)

	ctx := context.Background()
	dir, err := cfg.Dir()
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, "Vagrantfile")); err == nil {
		if err := vagrant.NewRunner(dir).Destroy(ctx); err != nil {
			return err
		}
	}
	_ = docker.RemoveContext(ctx, cfg.Docker.ContextName)
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	fmt.Printf("Deleted drifter profile %q.\n", cfg.Profile)
	return nil
}

func cmdStatus(profile string) error {
	cfg, existed, err := config.LoadOrDefault(profile)
	if err != nil {
		return err
	}
	if !existed {
		fmt.Printf("Profile %q: not created\n", cfg.Profile)
		return nil
	}
	dir, _ := cfg.Dir()
	state, _ := vagrant.NewRunner(dir).Status(context.Background())
	pid := agent.RunningPID(cfg)
	sockPath, _ := cfg.DockerSocketPath()

	fmt.Printf("Profile:        %s\n", cfg.Profile)
	fmt.Printf("Provider:       %s\n", cfg.Provider)
	fmt.Printf("VM State:       %s\n", state)
	if pid > 0 {
		fmt.Printf("Tunnel Agent:   running (pid %d)\n", pid)
	} else {
		fmt.Printf("Tunnel Agent:   stopped\n")
	}
	fmt.Printf("Docker Socket:  unix://%s\n", sockPath)
	fmt.Printf("Docker Context: %s\n", cfg.Docker.ContextName)
	return nil
}

func cmdList() error {
	base, err := config.HomeDir()
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(base)
	if os.IsNotExist(err) {
		fmt.Println("No drifter profiles found.")
		return nil
	}
	if err != nil {
		return err
	}
	fmt.Printf("%-16s %-12s %-14s %-10s\n", "PROFILE", "PROVIDER", "VM STATE", "AGENT")
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		cfg, existed, err := config.LoadOrDefault(e.Name())
		if err != nil || !existed {
			continue
		}
		dir, _ := cfg.Dir()
		state, _ := vagrant.NewRunner(dir).Status(context.Background())
		agentState := "stopped"
		if agent.RunningPID(cfg) > 0 {
			agentState = "running"
		}
		fmt.Printf("%-16s %-12s %-14s %-10s\n", cfg.Profile, cfg.Provider, state, agentState)
	}
	return nil
}

func cmdSSH(profile string, args []string) error {
	cfg, _, err := config.LoadOrDefault(profile)
	if err != nil {
		return err
	}
	dir, err := cfg.Dir()
	if err != nil {
		return err
	}
	return vagrant.NewRunner(dir).SSH(context.Background(), args)
}

func cmdConfig(profile string, args []string) error {
	cfg, _, err := config.LoadOrDefault(profile)
	if err != nil {
		return err
	}
	if len(args) > 0 && args[0] == "path" {
		p, err := cfg.ConfigPath()
		if err != nil {
			return err
		}
		fmt.Println(p)
		return nil
	}
	fmt.Print(config.MarshalYAML(cfg))
	return nil
}

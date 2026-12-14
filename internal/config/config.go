package config

import (
	"bufio"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

const (
	DefaultProfile  = "default"
	DefaultBox      = "hako/ubuntu-drifter-26.04"
	DefaultCPUs     = 4
	DefaultMemory   = 4096
	DefaultDiskSize = 60
)

type Mount struct {
	Location   string
	MountPoint string
	Type       string
	Writable   bool
}

type DockerConfig struct {
	ContextName     string
	TCPPort         int
	AutoPortForward bool
}

type Config struct {
	Profile      string
	Provider     string
	Box          string
	BoxURL       string
	CPUs         int
	Memory       int
	DiskSize     int
	Network      string
	Rosetta      *bool
	Mounts       []Mount
	Docker       DockerConfig
	ExtraVagrant string
}

func BoolPtr(v bool) *bool { return &v }

func HomeDir() (string, error) {
	if env := os.Getenv("DRIFTER_HOME"); env != "" {
		return env, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".drifter"), nil
}

func ProfileDir(profile string) (string, error) {
	if profile == "" {
		profile = DefaultProfile
	}
	base, err := HomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, profile), nil
}

func DefaultConfig(profile string) (*Config, error) {
	if profile == "" {
		profile = DefaultProfile
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}

	provider := "libvirt"
	if runtime.GOOS == "darwin" {
		provider = "vz"
	}

	rosetta := runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" && provider == "vz"
	ctxName := "drifter"
	if profile != DefaultProfile {
		ctxName = "drifter-" + profile
	}

	return &Config{
		Profile:  profile,
		Provider: provider,
		Box:      DefaultBox,
		CPUs:     DefaultCPUs,
		Memory:   DefaultMemory,
		DiskSize: DefaultDiskSize,
		Network:  "nat",
		Rosetta:  BoolPtr(rosetta),
		Mounts: []Mount{
			{
				Location:   home,
				MountPoint: home,
				Writable:   true,
			},
		},
		Docker: DockerConfig{
			ContextName:     ctxName,
			TCPPort:         0,
			AutoPortForward: true,
		},
	}, nil
}

func (c *Config) RosettaEnabled() bool {
	if c.Rosetta == nil {
		return runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" && c.Provider == "vz"
	}
	return *c.Rosetta
}

func (c *Config) Validate() error {
	if c.Profile == "" {
		return fmt.Errorf("profile name cannot be empty")
	}
	if strings.ContainsAny(c.Profile, "/\\ \t") {
		return fmt.Errorf("invalid profile name %q", c.Profile)
	}
	if c.Provider == "" {
		return fmt.Errorf("provider cannot be empty")
	}
	if c.Box == "" {
		return fmt.Errorf("box cannot be empty")
	}
	if c.CPUs <= 0 {
		return fmt.Errorf("cpus must be positive (got %d)", c.CPUs)
	}
	if c.Memory < 256 {
		return fmt.Errorf("memory must be at least 256 MiB (got %d)", c.Memory)
	}
	if c.DiskSize <= 0 {
		return fmt.Errorf("disk_size must be positive GiB (got %d)", c.DiskSize)
	}
	if c.Docker.TCPPort < 0 || c.Docker.TCPPort > 65535 {
		return fmt.Errorf("docker.tcp_port must be 0 or 1-65535 (got %d)", c.Docker.TCPPort)
	}
	return nil
}

func (c *Config) Dir() (string, error) {
	return ProfileDir(c.Profile)
}

func (c *Config) ConfigPath() (string, error) {
	dir, err := c.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "drifter.yaml"), nil
}

func (c *Config) VagrantfilePath() (string, error) {
	dir, err := c.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Vagrantfile"), nil
}

func (c *Config) SSHConfigPath() (string, error) {
	dir, err := c.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "ssh.config"), nil
}

func (c *Config) DockerSocketPath() (string, error) {
	dir, err := c.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "docker.sock"), nil
}

// ControlSocketPath returns the OpenSSH ControlMaster socket path, falling back
// to /tmp when the profile directory path would exceed macOS's 104-byte Unix
// socket limit.
func (c *Config) ControlSocketPath() (string, error) {
	dir, err := c.Dir()
	if err != nil {
		return "", err
	}
	candidate := filepath.Join(dir, "ssh-control.sock")
	if len(candidate) < 96 {
		return candidate, nil
	}
	sum := sha1.Sum([]byte(dir))
	return filepath.Join(os.TempDir(), fmt.Sprintf("drifter-%s-ssh.sock", hex.EncodeToString(sum[:6]))), nil
}

func (c *Config) AgentPIDPath() (string, error) {
	dir, err := c.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "drifter-agent.pid"), nil
}

func (c *Config) AgentLogPath() (string, error) {
	dir, err := c.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "drifter-agent.log"), nil
}

func LoadOrDefault(profile string) (*Config, bool, error) {
	cfg, err := DefaultConfig(profile)
	if err != nil {
		return nil, false, err
	}
	path, err := cfg.ConfigPath()
	if err != nil {
		return nil, false, err
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return cfg, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if err := UnmarshalYAML(data, cfg); err != nil {
		return nil, false, fmt.Errorf("parse %s: %w", path, err)
	}
	return cfg, true, nil
}

func (c *Config) Save() error {
	dir, err := c.Dir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path, err := c.ConfigPath()
	if err != nil {
		return err
	}
	return os.WriteFile(path, []byte(MarshalYAML(c)), 0o644)
}

func MarshalYAML(c *Config) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Drifter configuration for profile %q\n", c.Profile)
	fmt.Fprintf(&b, "provider: %s\n", yamlScalar(c.Provider))
	fmt.Fprintf(&b, "box: %s\n", yamlScalar(c.Box))
	if c.BoxURL != "" {
		fmt.Fprintf(&b, "box_url: %s\n", yamlScalar(c.BoxURL))
	}
	fmt.Fprintf(&b, "cpus: %d\n", c.CPUs)
	fmt.Fprintf(&b, "memory: %d\n", c.Memory)
	fmt.Fprintf(&b, "disk_size: %d\n", c.DiskSize)
	if c.Network != "" {
		fmt.Fprintf(&b, "network: %s\n", yamlScalar(c.Network))
	}
	fmt.Fprintf(&b, "rosetta: %t\n", c.RosettaEnabled())

	b.WriteString("mounts:\n")
	for _, m := range c.Mounts {
		fmt.Fprintf(&b, "  - location: %s\n", yamlScalar(m.Location))
		if m.MountPoint != "" {
			fmt.Fprintf(&b, "    mount_point: %s\n", yamlScalar(m.MountPoint))
		}
		if m.Type != "" {
			fmt.Fprintf(&b, "    type: %s\n", yamlScalar(m.Type))
		}
		fmt.Fprintf(&b, "    writable: %t\n", m.Writable)
	}

	b.WriteString("docker:\n")
	fmt.Fprintf(&b, "  context_name: %s\n", yamlScalar(c.Docker.ContextName))
	fmt.Fprintf(&b, "  tcp_port: %d\n", c.Docker.TCPPort)
	fmt.Fprintf(&b, "  auto_port_forward: %t\n", c.Docker.AutoPortForward)

	if c.ExtraVagrant != "" {
		b.WriteString("extra_vagrant: |\n")
		for _, line := range strings.Split(c.ExtraVagrant, "\n") {
			fmt.Fprintf(&b, "  %s\n", line)
		}
	}
	return b.String()
}

func yamlScalar(s string) string {
	if s == "" || strings.ContainsAny(s, ":#{}[]&*!|>'\"%@` ") {
		return strconv.Quote(s)
	}
	return s
}

func unquoteYAML(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		if u, err := strconv.Unquote(s); err == nil {
			return u
		}
	}
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'")
	}
	return s
}

func UnmarshalYAML(data []byte, cfg *Config) error {
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	section := ""
	sawMounts := false
	var curMount *Mount
	inExtraBlock := false
	var extraLines []string

	flushMount := func() {
		if curMount != nil {
			if curMount.MountPoint == "" {
				curMount.MountPoint = curMount.Location
			}
			cfg.Mounts = append(cfg.Mounts, *curMount)
			curMount = nil
		}
	}

	lineNo := 0
	for scanner.Scan() {
		lineNo++
		raw := scanner.Text()

		if inExtraBlock {
			if strings.HasPrefix(raw, "  ") || strings.TrimSpace(raw) == "" {
				extraLines = append(extraLines, strings.TrimPrefix(raw, "  "))
				continue
			}
			inExtraBlock = false
			cfg.ExtraVagrant = strings.TrimRight(strings.Join(extraLines, "\n"), "\n")
		}

		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		indent := len(raw) - len(strings.TrimLeft(raw, " "))
		if indent == 0 {
			flushMount()
			section = ""
			k, v, ok := splitKV(trimmed)
			if !ok {
				return fmt.Errorf("line %d: expected key: value", lineNo)
			}
			switch k {
			case "provider":
				cfg.Provider = unquoteYAML(v)
			case "box":
				cfg.Box = unquoteYAML(v)
			case "box_url":
				cfg.BoxURL = unquoteYAML(v)
			case "cpus":
				n, err := strconv.Atoi(unquoteYAML(v))
				if err != nil {
					return fmt.Errorf("line %d: invalid cpus: %w", lineNo, err)
				}
				cfg.CPUs = n
			case "memory":
				n, err := strconv.Atoi(unquoteYAML(v))
				if err != nil {
					return fmt.Errorf("line %d: invalid memory: %w", lineNo, err)
				}
				cfg.Memory = n
			case "disk_size":
				n, err := strconv.Atoi(unquoteYAML(v))
				if err != nil {
					return fmt.Errorf("line %d: invalid disk_size: %w", lineNo, err)
				}
				cfg.DiskSize = n
			case "network":
				cfg.Network = unquoteYAML(v)
			case "rosetta":
				b, err := strconv.ParseBool(unquoteYAML(v))
				if err != nil {
					return fmt.Errorf("line %d: invalid rosetta: %w", lineNo, err)
				}
				cfg.Rosetta = BoolPtr(b)
			case "mounts":
				section = "mounts"
				if !sawMounts {
					cfg.Mounts = nil
					sawMounts = true
				}
			case "docker":
				section = "docker"
			case "extra_vagrant":
				if v == "|" {
					inExtraBlock = true
					extraLines = nil
				} else {
					cfg.ExtraVagrant = unquoteYAML(v)
				}
			}
			continue
		}

		switch section {
		case "mounts":
			if strings.HasPrefix(trimmed, "- ") {
				flushMount()
				curMount = &Mount{Writable: true}
				k, v, ok := splitKV(strings.TrimPrefix(trimmed, "- "))
				if !ok {
					return fmt.Errorf("line %d: expected mount key: value", lineNo)
				}
				if err := applyMountField(curMount, k, v, lineNo); err != nil {
					return err
				}
			} else if curMount != nil {
				k, v, ok := splitKV(trimmed)
				if !ok {
					return fmt.Errorf("line %d: expected mount key: value", lineNo)
				}
				if err := applyMountField(curMount, k, v, lineNo); err != nil {
					return err
				}
			}
		case "docker":
			k, v, ok := splitKV(trimmed)
			if !ok {
				return fmt.Errorf("line %d: expected docker key: value", lineNo)
			}
			switch k {
			case "context_name":
				cfg.Docker.ContextName = unquoteYAML(v)
			case "tcp_port":
				n, err := strconv.Atoi(unquoteYAML(v))
				if err != nil {
					return fmt.Errorf("line %d: invalid tcp_port: %w", lineNo, err)
				}
				cfg.Docker.TCPPort = n
			case "auto_port_forward":
				b, err := strconv.ParseBool(unquoteYAML(v))
				if err != nil {
					return fmt.Errorf("line %d: invalid auto_port_forward: %w", lineNo, err)
				}
				cfg.Docker.AutoPortForward = b
			}
		}
	}

	if inExtraBlock {
		cfg.ExtraVagrant = strings.TrimRight(strings.Join(extraLines, "\n"), "\n")
	}
	flushMount()
	return scanner.Err()
}

func splitKV(s string) (string, string, bool) {
	idx := strings.IndexByte(s, ':')
	if idx < 0 {
		return "", "", false
	}
	return strings.TrimSpace(s[:idx]), strings.TrimSpace(s[idx+1:]), true
}

func applyMountField(m *Mount, k, v string, lineNo int) error {
	switch k {
	case "location":
		m.Location = expandTilde(unquoteYAML(v))
	case "mount_point":
		m.MountPoint = expandTilde(unquoteYAML(v))
	case "type":
		m.Type = unquoteYAML(v)
	case "writable":
		b, err := strconv.ParseBool(unquoteYAML(v))
		if err != nil {
			return fmt.Errorf("line %d: invalid writable: %w", lineNo, err)
		}
		m.Writable = b
	}
	return nil
}

func expandTilde(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

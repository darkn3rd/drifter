package ssh

import (
	"strings"
	"testing"
)

func TestTunnelStartArgs(t *testing.T) {
	tun := NewTunnel("/tmp/ssh.config", "/tmp/ctrl.sock", "/tmp/docker.sock", 2375)
	got := strings.Join(tun.StartArgs(), " ")
	for _, want := range []string{
		"-F /tmp/ssh.config",
		"-M -S /tmp/ctrl.sock",
		"-o ExitOnForwardFailure=yes",
		"-L /tmp/docker.sock:/var/run/docker.sock",
		"-L 127.0.0.1:2375:/var/run/docker.sock",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("StartArgs missing %q in %q", want, got)
		}
	}
}

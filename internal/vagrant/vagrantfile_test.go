package vagrant

import (
	"strings"
	"testing"

	"drifter/internal/config"
)

func TestRenderVagrantfileVZ(t *testing.T) {
	cfg, err := config.DefaultConfig("default")
	if err != nil {
		t.Fatalf("DefaultConfig: %v", err)
	}
	cfg.Provider = "vz"
	cfg.Network = "nat"
	cfg.Rosetta = config.BoolPtr(true)
	cfg.Mounts = []config.Mount{
		{Location: "/Users/joaquin", MountPoint: "/Users/joaquin", Writable: true},
	}

	out, err := RenderVagrantfile(cfg)
	if err != nil {
		t.Fatalf("RenderVagrantfile: %v", err)
	}

	checks := []string{
		`config.vm.box = "hako/ubuntu-drifter-26.04"`,
		`config.vm.synced_folder ".", "/vagrant", disabled: true`,
		`config.vm.synced_folder "/Users/joaquin", "/Users/joaquin", type: "virtiofs"`,
		`config.vm.provider :vz do |vz|`,
		`vz.network = :nat`,
		`vz.rosetta = true`,
		`vz.rosetta_install = true`,
	}
	for _, want := range checks {
		if !strings.Contains(out, want) {
			t.Errorf("Vagrantfile missing %q:\n%s", want, out)
		}
	}
}

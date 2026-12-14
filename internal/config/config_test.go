package config

import "testing"

func TestRoundTripYAML(t *testing.T) {
	cfg, err := DefaultConfig("work")
	if err != nil {
		t.Fatalf("DefaultConfig: %v", err)
	}
	cfg.Provider = "vz"
	cfg.Network = "gvproxy"
	cfg.CPUs = 6
	cfg.Memory = 8192
	cfg.DiskSize = 80
	cfg.Rosetta = BoolPtr(true)
	cfg.Docker.TCPPort = 2375
	cfg.Mounts = []Mount{
		{Location: "/Users/alice", MountPoint: "/Users/alice", Type: "virtiofs", Writable: true},
		{Location: "/tmp/shared", MountPoint: "/mnt/shared", Writable: false},
	}

	raw := MarshalYAML(cfg)
	got, err := DefaultConfig("work")
	if err != nil {
		t.Fatalf("DefaultConfig: %v", err)
	}
	if err := UnmarshalYAML([]byte(raw), got); err != nil {
		t.Fatalf("UnmarshalYAML: %v", err)
	}

	if got.Provider != "vz" || got.Network != "gvproxy" || got.CPUs != 6 || got.Memory != 8192 || got.DiskSize != 80 {
		t.Fatalf("unexpected scalar fields: %+v", got)
	}
	if !got.RosettaEnabled() {
		t.Fatalf("expected rosetta enabled")
	}
	if got.Docker.TCPPort != 2375 || !got.Docker.AutoPortForward {
		t.Fatalf("unexpected docker config: %+v", got.Docker)
	}
	if len(got.Mounts) != 2 || got.Mounts[1].Writable != false || got.Mounts[1].MountPoint != "/mnt/shared" {
		t.Fatalf("unexpected mounts: %+v", got.Mounts)
	}
}

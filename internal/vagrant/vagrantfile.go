package vagrant

import (
	"fmt"
	"strconv"
	"strings"

	"drifter/internal/config"
)

func RenderVagrantfile(cfg *config.Config) (string, error) {
	if err := cfg.Validate(); err != nil {
		return "", err
	}

	var b strings.Builder
	b.WriteString("# Managed by drifter — edit drifter.yaml instead.\n")
	b.WriteString("Vagrant.configure(\"2\") do |config|\n")
	fmt.Fprintf(&b, "  config.vm.box = %s\n", strconv.Quote(cfg.Box))
	if cfg.BoxURL != "" {
		fmt.Fprintf(&b, "  config.vm.box_url = %s\n", strconv.Quote(cfg.BoxURL))
	}
	fmt.Fprintf(&b, "  config.vm.hostname = %s\n", strconv.Quote("drifter-"+cfg.Profile))
	b.WriteString("  config.vm.synced_folder \".\", \"/vagrant\", disabled: true\n")

	for _, m := range cfg.Mounts {
		guest := m.MountPoint
		if guest == "" {
			guest = m.Location
		}
		opts := []string{}
		mtype := m.Type
		if mtype == "" && cfg.Provider == "vz" {
			mtype = "virtiofs"
		}
		if mtype != "" {
			opts = append(opts, fmt.Sprintf("type: %s", strconv.Quote(mtype)))
		}
		if !m.Writable && mtype == "virtiofs" {
			opts = append(opts, `mount_options: ["ro"]`)
		}
		if len(opts) > 0 {
			fmt.Fprintf(&b, "  config.vm.synced_folder %s, %s, %s\n",
				strconv.Quote(m.Location), strconv.Quote(guest), strings.Join(opts, ", "))
		} else {
			fmt.Fprintf(&b, "  config.vm.synced_folder %s, %s\n",
				strconv.Quote(m.Location), strconv.Quote(guest))
		}
	}

	b.WriteString("\n")
	switch cfg.Provider {
	case "vz":
		b.WriteString("  config.vm.provider :vz do |vz|\n")
		fmt.Fprintf(&b, "    vz.cpus = %d\n", cfg.CPUs)
		fmt.Fprintf(&b, "    vz.memory = %d\n", cfg.Memory)
		fmt.Fprintf(&b, "    vz.disk_size = %d\n", cfg.DiskSize)
		if cfg.Network != "" {
			fmt.Fprintf(&b, "    vz.network = :%s\n", cfg.Network)
		}
		fmt.Fprintf(&b, "    vz.rosetta = %t\n", cfg.RosettaEnabled())
		if cfg.RosettaEnabled() {
			b.WriteString("    vz.rosetta_install = true\n")
		}
		b.WriteString("  end\n")
	case "virtualbox":
		b.WriteString("  config.vm.provider :virtualbox do |vb|\n")
		fmt.Fprintf(&b, "    vb.cpus = %d\n", cfg.CPUs)
		fmt.Fprintf(&b, "    vb.memory = %d\n", cfg.Memory)
		b.WriteString("  end\n")
	case "libvirt":
		b.WriteString("  config.vm.provider :libvirt do |lv|\n")
		fmt.Fprintf(&b, "    lv.cpus = %d\n", cfg.CPUs)
		fmt.Fprintf(&b, "    lv.memory = %d\n", cfg.Memory)
		fmt.Fprintf(&b, "    lv.machine_virtual_size = %d\n", cfg.DiskSize)
		b.WriteString("  end\n")
	case "qemu":
		b.WriteString("  config.vm.provider :qemu do |qe|\n")
		fmt.Fprintf(&b, "    qe.cpus = %d\n", cfg.CPUs)
		fmt.Fprintf(&b, "    qe.memory = %d\n", cfg.Memory)
		b.WriteString("  end\n")
	default:
		fmt.Fprintf(&b, "  config.vm.provider %s do |p|\n", strconv.Quote(cfg.Provider))
		fmt.Fprintf(&b, "    p.cpus = %d if p.respond_to?(:cpus=)\n", cfg.CPUs)
		fmt.Fprintf(&b, "    p.memory = %d if p.respond_to?(:memory=)\n", cfg.Memory)
		b.WriteString("  end\n")
	}

	if cfg.ExtraVagrant != "" {
		b.WriteString("\n")
		for _, line := range strings.Split(cfg.ExtraVagrant, "\n") {
			fmt.Fprintf(&b, "  %s\n", line)
		}
	}

	b.WriteString("end\n")
	return b.String(), nil
}

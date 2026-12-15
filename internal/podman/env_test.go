package podman

import (
	"testing"

	"github.com/containers/podman/v5/libpod/define"
)

func TestEnvironmentUpdateSpecPreservesLaunchConfiguration(t *testing.T) {
	original := &define.InspectContainerData{
		ID:   "abc1234567890123456789",
		Name: "/web",
		Config: &define.InspectContainerConfig{
			Cmd:        []string{"serve", "--port", "8080"},
			Entrypoint: []string{"/entrypoint.sh"},
			Env:        []string{"OLD=value"},
			User:       "1000:1000",
			WorkingDir: "/srv/app",
			Labels:     map[string]string{"com.example.role": "web"},
			Tty:        true,
			OpenStdin:  true,
		},
		HostConfig: &define.InspectContainerHostConfig{
			NetworkMode: "bridge",
			PortBindings: map[string][]define.InspectHostPort{
				"8080/tcp": {{HostIP: "127.0.0.1", HostPort: "18080"}},
			},
			RestartPolicy:  &define.InspectRestartPolicy{Name: "always"},
			Binds:          []string{"/host/data:/data:rw"},
			ReadonlyRootfs: true,
		},
		Mounts: []define.InspectMount{
			{Type: "bind", Source: "/host/data", Destination: "/data", RW: true, Mode: "rw,z", Options: []string{"rprivate"}},
			{Type: "volume", Name: "database-data", Source: "/var/lib/containers/storage/volumes/database-data/_data", Destination: "/var/lib/db", RW: false, Mode: "ro"},
		},
		NetworkSettings: &define.InspectNetworkSettings{
			Networks: map[string]*define.InspectAdditionalNetwork{
				"frontend": {InspectBasicNetworkConfig: define.InspectBasicNetworkConfig{IPAddress: "10.10.0.5"}, Aliases: []string{"web", "frontend-app"}},
			},
		},
	}
	desired := map[string]string{"NEW": "value=with-equals", "PATH": "/usr/bin"}
	spec, err := environmentUpdateSpec(original, "localhost/servlab-env-backup:web-snapshot", "web", desired)
	if err != nil {
		t.Fatalf("build recreate spec: %v", err)
	}
	if spec.Image != "localhost/servlab-env-backup:web-snapshot" || spec.Name != "web" {
		t.Fatalf("image/name = %q/%q", spec.Image, spec.Name)
	}
	if spec.Env["NEW"] != "value=with-equals" || len(spec.Env) != 2 || spec.UnsetEnvAll == nil || !*spec.UnsetEnvAll {
		t.Fatalf("environment not applied exactly: %#v", spec.Env)
	}
	if len(spec.Command) != 3 || spec.Command[0] != "serve" || spec.WorkDir != "/srv/app" || spec.User != "1000:1000" {
		t.Fatalf("launch args not preserved: %#v", spec)
	}
	if len(spec.PortMappings) != 1 || spec.PortMappings[0].HostIP != "127.0.0.1" || spec.PortMappings[0].HostPort != 18080 || spec.PortMappings[0].ContainerPort != 8080 || spec.PortMappings[0].Protocol != "tcp" {
		t.Fatalf("port mapping not preserved: %#v", spec.PortMappings)
	}
	if len(spec.Networks) != 1 || spec.Networks["frontend"].Aliases[1] != "frontend-app" {
		t.Fatalf("network config not preserved: %#v", spec.Networks)
	}
	if len(spec.Mounts) != 1 || spec.Mounts[0].Source != "/host/data" || spec.Mounts[0].Destination != "/data" {
		t.Fatalf("bind mount not preserved: %#v", spec.Mounts)
	}
	if len(spec.Volumes) != 1 || spec.Volumes[0].Name != "database-data" || spec.Volumes[0].Dest != "/var/lib/db" {
		t.Fatalf("named volume not preserved: %#v", spec.Volumes)
	}
	if spec.RestartPolicy != "always" || spec.ReadOnlyFilesystem == nil || !*spec.ReadOnlyFilesystem || spec.Terminal == nil || !*spec.Terminal {
		t.Fatalf("host settings not preserved: %#v", spec)
	}
	if spec.Networks["frontend"].StaticIPs != nil && len(spec.Networks["frontend"].StaticIPs) > 0 {
		t.Fatal("dynamic address was incorrectly frozen as a static IP")
	}
}

func TestHasCreateFlag(t *testing.T) {
	if !hasCreateFlag([]string{"podman", "run", "--ip=10.0.0.4"}, "--ip", "--ip6") {
		t.Fatal("did not detect equals-form flag")
	}
	if !hasCreateFlag([]string{"podman", "run", "--mac-address", "02:00:00:00:00:01"}, "--mac-address") {
		t.Fatal("did not detect value-form flag")
	}
	if hasCreateFlag([]string{"podman", "run", "--network", "bridge"}, "--ip", "--ip6") {
		t.Fatal("detected absent pinning flag")
	}
}

func TestValidateEnvironment(t *testing.T) {
	valid := map[string]string{"PATH": "/bin:/usr/bin", "DATA": "a=b"}
	if err := validateEnvironment(valid); err != nil {
		t.Fatalf("valid environment rejected: %v", err)
	}
	for name, env := range map[string]map[string]string{
		"empty key":     {"": "value"},
		"equals in key": {"BAD=KEY": "value"},
		"nul value":     {"BAD": "value\x00"},
	} {
		t.Run(name, func(t *testing.T) {
			if err := validateEnvironment(env); err == nil {
				t.Fatalf("expected invalid environment to fail")
			}
		})
	}
}

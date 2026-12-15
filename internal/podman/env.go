package podman

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	nettypes "github.com/containers/common/libnetwork/types"
	"github.com/containers/podman/v5/libpod/define"
	"github.com/containers/podman/v5/pkg/bindings/containers"
	podmansignal "github.com/containers/podman/v5/pkg/signal"
	"github.com/containers/podman/v5/pkg/specgen"
	"github.com/opencontainers/runtime-spec/specs-go"
)

const envBackupContainerPrefix = "servlab-env-backup-"

// EnvUpdateResult describes the new container and the safety snapshot kept for rollback.
type EnvUpdateResult struct {
	ContainerID       string `json:"containerId"`
	BackupContainerID string `json:"backupContainerId"`
	BackupImage       string `json:"backupImage"`
	BackupName        string `json:"backupName"`
	OriginalName      string `json:"originalName"`
	WasRunning        bool   `json:"wasRunning"`
	WasPaused         bool   `json:"wasPaused"`
}

// UpdateContainerEnv commits the current writable layer, keeps the original
// container stopped under a private backup name, and recreates the container
// from the committed image with the requested environment and launch settings.
func (c *Client) UpdateContainerEnv(ctx context.Context, id string, env map[string]string) (result EnvUpdateResult, returnErr error) {
	if err := validateEnvironment(env); err != nil {
		return result, err
	}
	original, err := c.InspectContainer(ctx, id)
	if err != nil {
		return result, err
	}
	if original.Config == nil || original.HostConfig == nil {
		return result, errors.New("container inspect did not include configuration; refusing to recreate it")
	}
	if original.IsInfra || original.Pod != "" {
		return result, errors.New("containers that belong to a Pod cannot be recreated by the environment editor")
	}
	if original.HostConfig.AutoRemove {
		return result, errors.New("auto-remove containers cannot be recreated safely")
	}
	if len(original.HostConfig.Devices) > 0 || original.HostConfig.IDMappings != nil {
		return result, errors.New("container uses host devices or custom ID mappings that cannot be safely reproduced through the remote Podman API")
	}
	if hasCreateFlag(original.Config.CreateCommand, "--ip", "--ip6", "--mac-address") {
		return result, errors.New("container has a manually pinned network address or MAC; update refused to avoid changing its network identity")
	}
	if strings.HasPrefix(strings.TrimPrefix(original.Name, "/"), envBackupContainerPrefix) {
		return result, errors.New("internal environment backup containers cannot be edited")
	}
	originalName := strings.TrimPrefix(original.Name, "/")
	for _, namespace := range []string{original.HostConfig.NetworkMode, original.HostConfig.PidMode, original.HostConfig.IpcMode, original.HostConfig.UTSMode, original.HostConfig.UsernsMode} {
		if strings.HasPrefix(namespace, "container:") {
			reference := strings.TrimPrefix(namespace, "container:")
			if reference == original.ID || strings.TrimPrefix(reference, "/") == originalName {
				return result, errors.New("container cannot share its own namespace")
			}
		}
	}
	for _, source := range original.HostConfig.VolumesFrom {
		if strings.TrimPrefix(strings.SplitN(source, ":", 2)[0], "/") == original.ID || strings.TrimPrefix(strings.SplitN(source, ":", 2)[0], "/") == strings.TrimPrefix(original.Name, "/") {
			return result, errors.New("container cannot use itself as a volumes-from source")
		}
	}

	wasRunning := original.State != nil && original.State.Running
	wasPaused := original.State != nil && original.State.Paused
	if originalName == "" {
		return result, errors.New("container has no reusable name; refusing to recreate it")
	}
	spec, err := environmentUpdateSpec(original, "localhost/servlab-env-backup:pending", originalName, env)
	if err != nil {
		return result, fmt.Errorf("container launch configuration cannot be safely recreated: %w", err)
	}

	idPrefix := original.ID
	if len(idPrefix) > 12 {
		idPrefix = idPrefix[:12]
	}
	tag := fmt.Sprintf("%s-%s", idPrefix, time.Now().UTC().Format("20060102t150405.000000000"))
	backupImage := "localhost/servlab-env-backup:" + tag
	connectionCtx, finish := c.requestContext(ctx)
	pauseForCommit := wasRunning && !wasPaused
	commit, err := containers.Commit(connectionCtx, original.ID, new(containers.CommitOptions).
		WithRepo("localhost/servlab-env-backup").WithTag(tag).WithPause(pauseForCommit).
		WithComment("ServLab automatic safety snapshot before environment update"))
	finish()
	if err != nil {
		return result, fmt.Errorf("commit writable layer before environment update: %w", err)
	}
	if backupImage == "" || commit.ID == "" {
		return result, errors.New("Podman committed a backup image without returning its identity")
	}

	spec.Image = backupImage
	spec.RawImageName = backupImage
	backupName := fmt.Sprintf("%s%s-%s", envBackupContainerPrefix, sanitizeContainerName(originalName), strings.ReplaceAll(tag, ".", "-"))
	result = EnvUpdateResult{
		BackupContainerID: original.ID,
		BackupImage:       backupImage,
		BackupName:        backupName,
		OriginalName:      originalName,
		WasRunning:        wasRunning,
		WasPaused:         wasPaused,
	}

	// Keep the prior container itself as an additional rollback path; the
	// committed image remains a durable copy if this container is later lost.
	if wasPaused {
		if err := c.UnpauseContainer(ctx, original.ID); err != nil {
			return result, fmt.Errorf("unpause container to recreate it: %w (backup image %s was retained)", err, backupImage)
		}
	}
	if wasRunning || wasPaused {
		if err := c.StopContainer(ctx, original.ID); err != nil {
			if wasPaused {
				_ = c.PauseContainer(ctx, original.ID)
			}
			return result, fmt.Errorf("stop container to recreate it: %w (backup image %s was retained)", err, backupImage)
		}
	}
	if err := c.RenameContainer(ctx, original.ID, backupName); err != nil {
		if wasRunning {
			_ = c.StartContainer(ctx, original.ID)
			if wasPaused {
				_ = c.PauseContainer(ctx, original.ID)
			}
		}
		return result, fmt.Errorf("move original container aside: %w (backup image %s was retained)", err, backupImage)
	}

	connectionCtx, finish = c.requestContext(ctx)
	created, createErr := containers.CreateWithSpec(connectionCtx, spec, nil)
	finish()
	if createErr != nil {
		restoreErr := c.restoreOriginalAfterFailedUpdate(ctx, original.ID, backupName, originalName, wasRunning, wasPaused)
		return result, errors.Join(fmt.Errorf("create replacement container: %w", createErr), restoreErr)
	}
	result.ContainerID = created.ID
	if wasRunning {
		if err := c.StartContainer(ctx, created.ID); err != nil {
			removeErr := c.RemoveContainer(ctx, created.ID)
			restoreErr := c.restoreOriginalAfterFailedUpdate(ctx, original.ID, backupName, originalName, wasRunning, wasPaused)
			return result, errors.Join(fmt.Errorf("start replacement container: %w", err), wrapIfError("remove failed replacement", removeErr), restoreErr)
		}
		if wasPaused {
			if err := c.PauseContainer(ctx, created.ID); err != nil {
				stopErr := c.StopContainer(ctx, created.ID)
				removeErr := c.RemoveContainer(ctx, created.ID)
				restoreErr := c.restoreOriginalAfterFailedUpdate(ctx, original.ID, backupName, originalName, wasRunning, wasPaused)
				return result, errors.Join(fmt.Errorf("restore paused state for replacement: %w", err), wrapIfError("stop failed replacement", stopErr), wrapIfError("remove failed replacement", removeErr), restoreErr)
			}
		}
	}
	return result, nil
}

func (c *Client) restoreOriginalAfterFailedUpdate(ctx context.Context, oldID, backupName, originalName string, wasRunning, wasPaused bool) error {
	if err := c.RenameContainer(ctx, oldID, originalName); err != nil {
		return fmt.Errorf("restore original container name %q: %w", originalName, err)
	}
	if wasRunning {
		if err := c.StartContainer(ctx, oldID); err != nil {
			return fmt.Errorf("restart original container after failed update: %w", err)
		}
		if wasPaused {
			if err := c.PauseContainer(ctx, oldID); err != nil {
				return fmt.Errorf("restore original paused state: %w", err)
			}
		}
	}
	return nil
}

// RollbackContainerEnv swaps the running replacement with its retained previous
// container. It leaves the backup image intact for manual recovery if needed.
func (c *Client) RollbackContainerEnv(ctx context.Context, currentID string, backup EnvBackupRecord) (string, error) {
	current, err := c.InspectContainer(ctx, currentID)
	if err != nil {
		return "", err
	}
	previous, err := c.InspectContainer(ctx, backup.BackupContainerID)
	if err != nil {
		return "", fmt.Errorf("inspect retained pre-update container: %w; backup image %s remains available", err, backup.BackupImage)
	}
	currentName := strings.TrimPrefix(current.Name, "/")
	if current.ID != backup.CurrentContainerID || strings.TrimPrefix(previous.Name, "/") != backup.BackupName || currentName == "" {
		return "", errors.New("environment backup does not match the current container; refusing rollback")
	}
	currentWasRunning := current.State != nil && current.State.Running
	currentWasPaused := current.State != nil && current.State.Paused
	if currentWasPaused {
		if err := c.UnpauseContainer(ctx, current.ID); err != nil {
			return "", fmt.Errorf("unpause current container before rollback: %w", err)
		}
	}
	if currentWasRunning || currentWasPaused {
		if err := c.StopContainer(ctx, current.ID); err != nil {
			if currentWasPaused {
				_ = c.PauseContainer(ctx, current.ID)
			}
			return "", fmt.Errorf("stop current container before rollback: %w", err)
		}
	}
	currentPrefix := current.ID
	if len(currentPrefix) > 12 {
		currentPrefix = currentPrefix[:12]
	}
	currentTempName := fmt.Sprintf("servlab-env-current-%s-%d", currentPrefix, time.Now().UTC().UnixNano())
	if err := c.RenameContainer(ctx, current.ID, currentTempName); err != nil {
		if currentWasRunning {
			_ = c.StartContainer(ctx, current.ID)
			if currentWasPaused {
				_ = c.PauseContainer(ctx, current.ID)
			}
		}
		return "", fmt.Errorf("move current container aside for rollback: %w", err)
	}
	if err := c.RenameContainer(ctx, previous.ID, currentName); err != nil {
		restoreErr := c.restoreOriginalAfterFailedUpdate(ctx, current.ID, currentTempName, currentName, currentWasRunning, currentWasPaused)
		return "", errors.Join(fmt.Errorf("restore previous container name: %w", err), restoreErr)
	}
	if backup.WasRunning {
		if err := c.StartContainer(ctx, previous.ID); err != nil {
			renameErr := c.RenameContainer(ctx, previous.ID, backup.BackupName)
			restoreErr := c.restoreOriginalAfterFailedUpdate(ctx, current.ID, currentTempName, currentName, currentWasRunning, currentWasPaused)
			return "", errors.Join(fmt.Errorf("start restored container: %w", err), wrapIfError("move previous container back to backup name", renameErr), restoreErr)
		}
		if backup.WasPaused {
			if err := c.PauseContainer(ctx, previous.ID); err != nil {
				stopErr := c.StopContainer(ctx, previous.ID)
				renameErr := c.RenameContainer(ctx, previous.ID, backup.BackupName)
				restoreErr := c.restoreOriginalAfterFailedUpdate(ctx, current.ID, currentTempName, currentName, currentWasRunning, currentWasPaused)
				return "", errors.Join(fmt.Errorf("restore previous paused state: %w", err), wrapIfError("stop restored container", stopErr), wrapIfError("move previous container back to backup name", renameErr), restoreErr)
			}
		}
	}
	if err := c.RemoveContainer(ctx, current.ID); err != nil {
		return previous.ID, fmt.Errorf("rollback completed to %s, but the replaced container remains as %s: %w", previous.ID, currentTempName, err)
	}
	return previous.ID, nil
}

// EnvBackupRecord is kept separate from SQLite's store type to avoid coupling
// Podman operations to persistence.
type EnvBackupRecord struct {
	CurrentContainerID string
	BackupContainerID  string
	BackupImage        string
	BackupName         string
	OriginalName       string
	WasRunning         bool
	WasPaused          bool
}

func validateEnvironment(env map[string]string) error {
	if len(env) > 256 {
		return errors.New("environment contains more than 256 variables")
	}
	total := 0
	for key, value := range env {
		if key == "" || strings.ContainsAny(key, "=\x00") || strings.ContainsRune(value, '\x00') {
			return fmt.Errorf("invalid environment variable name or value for %q", key)
		}
		total += len(key) + len(value) + 1
	}
	if total > 128*1024 {
		return errors.New("environment exceeds the 128 KiB limit")
	}
	return nil
}

func environmentUpdateSpec(original *define.InspectContainerData, image, name string, env map[string]string) (*specgen.SpecGenerator, error) {
	cfg, host := original.Config, original.HostConfig
	if cfg.DomainName != "" || cfg.StdinOnce {
		return nil, errors.New("container uses a domain name or stdin-once setting that the remote create API cannot faithfully reproduce")
	}
	if host.BlkioWeight != 0 || len(host.BlkioWeightDevice) > 0 || len(host.BlkioDeviceReadBps) > 0 || len(host.BlkioDeviceWriteBps) > 0 || len(host.BlkioDeviceReadIOps) > 0 || len(host.BlkioDeviceWriteIOps) > 0 {
		return nil, errors.New("container uses block-I/O limits that the recreate path cannot faithfully reproduce")
	}
	s := specgen.NewSpecGenerator(image, false)
	s.RawImageName = image
	s.Name = name
	s.Env = cloneStringMap(env)
	s.UnsetEnvAll = boolPointer(true)
	s.Command = append([]string(nil), cfg.Cmd...)
	s.Entrypoint = append([]string(nil), cfg.Entrypoint...)
	s.User = cfg.User
	s.Hostname = cfg.Hostname
	s.WorkDir = cfg.WorkingDir
	s.Labels = cloneStringMap(cfg.Labels)
	s.Annotations = cloneStringMap(cfg.Annotations)
	s.Terminal = boolPointer(cfg.Tty)
	s.Stdin = boolPointer(cfg.OpenStdin)
	s.Timeout = cfg.Timeout
	s.Timezone = cfg.Timezone
	s.Umask = cfg.Umask
	if cfg.StopTimeout > 0 {
		s.StopTimeout = uintPointer(cfg.StopTimeout)
	}
	s.Passwd = cfg.Passwd
	s.ChrootDirs = append([]string(nil), cfg.ChrootDirs...)
	s.SdNotifyMode = cfg.SdNotifyMode
	if cfg.SystemdMode {
		s.Systemd = "always"
	} else {
		s.Systemd = "false"
	}
	s.HealthConfig = cfg.Healthcheck
	if cfg.HealthcheckOnFailureAction != "" {
		action, err := define.ParseHealthCheckOnFailureAction(cfg.HealthcheckOnFailureAction)
		if err != nil {
			return nil, fmt.Errorf("preserve healthcheck failure action: %w", err)
		}
		s.HealthCheckOnFailureAction = action
	}
	for _, secret := range cfg.Secrets {
		if secret != nil {
			s.Secrets = append(s.Secrets, specgen.Secret{Source: secret.Name, Target: secret.Name, UID: secret.UID, GID: secret.GID, Mode: secret.Mode})
		}
	}
	s.Init = boolPointer(host.Init)
	s.PublishExposedPorts = boolPointer(host.PublishAllPorts)
	s.CgroupParent = host.CgroupParent
	s.CgroupsMode = host.Cgroups
	s.CgroupConf = cloneStringMap(host.CgroupConf)
	s.Privileged = boolPointer(host.Privileged)
	s.ReadOnlyFilesystem = boolPointer(host.ReadonlyRootfs)
	s.CapAdd = append([]string(nil), host.CapAdd...)
	s.CapDrop = append([]string(nil), host.CapDrop...)
	s.Groups = append([]string(nil), host.GroupAdd...)
	for _, option := range host.SecurityOpt {
		key, value, found := strings.Cut(option, "=")
		if !found {
			if option == "no-new-privileges" {
				s.NoNewPrivileges = boolPointer(true)
			}
			continue
		}
		switch strings.ToLower(key) {
		case "seccomp":
			if value == "unconfined" {
				s.SeccompProfilePath = "unconfined"
			} else if value != "" {
				s.SeccompProfilePath = value
			}
		case "apparmor":
			s.ApparmorProfile = value
		case "label":
			s.SelinuxOpts = append(s.SelinuxOpts, value)
		case "no-new-privileges":
			s.NoNewPrivileges = boolPointer(value == "true" || value == "1")
		case "mask":
			s.Mask = append(s.Mask, value)
		case "unmask":
			s.Unmask = append(s.Unmask, value)
		case "proc-opts":
			s.ProcOpts = append(s.ProcOpts, splitOptions(value)...)
		default:
			return nil, fmt.Errorf("security option %q cannot be safely reproduced", key)
		}
	}
	s.DNSSearch = append([]string(nil), host.DnsSearch...)
	s.DNSOptions = append([]string(nil), host.DnsOptions...)
	s.HostAdd = append([]string(nil), host.ExtraHosts...)
	s.VolumesFrom = append([]string(nil), host.VolumesFrom...)
	s.OOMScoreAdj = intPointer(host.OomScoreAdj)
	if host.LogConfig != nil {
		logConfig := &specgen.LogConfig{Driver: host.LogConfig.Type, Path: host.LogConfig.Path, Options: cloneStringMap(host.LogConfig.Config)}
		if host.LogConfig.Size != "" {
			parsed, err := strconv.ParseInt(host.LogConfig.Size, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("preserve log size %q: %w", host.LogConfig.Size, err)
			}
			logConfig.Size = parsed
		}
		if host.LogConfig.Tag != "" {
			logConfig.Options["tag"] = host.LogConfig.Tag
		}
		s.LogConfiguration = logConfig
	}
	for _, limit := range host.Ulimits {
		soft, hard := uint64(limit.Soft), uint64(limit.Hard)
		if limit.Soft < 0 {
			soft = ^uint64(0)
		}
		if limit.Hard < 0 {
			hard = ^uint64(0)
		}
		s.Rlimits = append(s.Rlimits, specs.POSIXRlimit{Type: limit.Name, Soft: soft, Hard: hard})
	}
	if cfg.StopSignal != "" {
		signal, err := podmansignal.ParseSignalNameOrNumber(cfg.StopSignal)
		if err != nil {
			return nil, fmt.Errorf("preserve stop signal %q: %w", cfg.StopSignal, err)
		}
		s.StopSignal = &signal
	}
	if host.RestartPolicy != nil {
		s.RestartPolicy = host.RestartPolicy.Name
		if host.RestartPolicy.MaximumRetryCount > 0 {
			s.RestartRetries = uintPointer(host.RestartPolicy.MaximumRetryCount)
		}
	}

	if host.Memory != 0 || host.MemorySwap != 0 || host.MemoryReservation != 0 || host.KernelMemory != 0 || host.MemorySwappiness >= 0 || host.OomKillDisable || host.CpuQuota > 0 || host.NanoCpus > 0 || host.CpuRealtimePeriod > 0 || host.CpuRealtimeRuntime > 0 || host.CpuShares > 0 || host.CpusetCpus != "" || host.CpusetMems != "" || host.PidsLimit != 0 {
		limits := &specs.LinuxResources{}
		if host.Memory != 0 || host.MemorySwap != 0 || host.MemoryReservation != 0 || host.KernelMemory != 0 || host.MemorySwappiness >= 0 || host.OomKillDisable {
			memory := &specs.LinuxMemory{}
			if host.Memory != 0 {
				memory.Limit = &host.Memory
			}
			if host.MemorySwap != 0 {
				memory.Swap = &host.MemorySwap
			}
			if host.MemoryReservation != 0 {
				memory.Reservation = &host.MemoryReservation
			}
			if host.KernelMemory != 0 {
				memory.Kernel = &host.KernelMemory
			}
			if host.MemorySwappiness >= 0 {
				value := uint64(host.MemorySwappiness)
				memory.Swappiness = &value
			}
			if host.OomKillDisable {
				memory.DisableOOMKiller = boolPointer(true)
			}
			limits.Memory = memory
		}
		if host.CpuQuota > 0 || host.NanoCpus > 0 || host.CpuRealtimePeriod > 0 || host.CpuRealtimeRuntime > 0 || host.CpuShares > 0 || host.CpusetCpus != "" || host.CpusetMems != "" {
			cpu := &specs.LinuxCPU{}
			if host.CpuQuota > 0 {
				cpu.Quota = &host.CpuQuota
			} else if host.NanoCpus > 0 {
				quota := (host.NanoCpus/1_000_000_000)*100_000 + (host.NanoCpus%1_000_000_000)*100_000/1_000_000_000
				cpu.Quota = &quota
				period := uint64(100_000)
				cpu.Period = &period
			}
			if host.CpuPeriod > 0 && cpu.Period == nil {
				cpu.Period = &host.CpuPeriod
			}
			if host.CpuShares > 0 {
				cpu.Shares = &host.CpuShares
			}
			if host.CpuRealtimePeriod > 0 {
				cpu.RealtimePeriod = &host.CpuRealtimePeriod
			}
			if host.CpuRealtimeRuntime > 0 {
				cpu.RealtimeRuntime = &host.CpuRealtimeRuntime
			}
			if host.CpusetCpus != "" {
				cpu.Cpus = host.CpusetCpus
			}
			if host.CpusetMems != "" {
				cpu.Mems = host.CpusetMems
			}
			limits.CPU = cpu
		}
		if host.PidsLimit != 0 {
			limits.Pids = &specs.LinuxPids{Limit: host.PidsLimit}
		}
		s.ResourceLimits = limits
	}

	if host.ShmSize > 0 {
		s.ShmSize = &host.ShmSize
	}
	if host.Tmpfs != nil {
		for destination, options := range host.Tmpfs {
			s.Mounts = append(s.Mounts, specs.Mount{Type: "tmpfs", Source: "tmpfs", Destination: destination, Options: splitOptions(options)})
		}
	}
	for _, mount := range original.Mounts {
		options := append(splitOptions(mount.Mode), mount.Options...)
		if mount.RW {
			options = appendUnique(options, "rw")
		} else {
			options = appendUnique(options, "ro")
		}
		switch strings.ToLower(mount.Type) {
		case "volume":
			name := mount.Name
			if name == "" {
				name = mount.Source
			}
			s.Volumes = append(s.Volumes, &specgen.NamedVolume{Name: name, Dest: mount.Destination, Options: options})
		case "bind":
			s.Mounts = append(s.Mounts, specs.Mount{Type: "bind", Source: mount.Source, Destination: mount.Destination, Options: options})
		default:
			return nil, fmt.Errorf("mount type %q at %s is not supported for a safe recreate", mount.Type, mount.Destination)
		}
	}

	if err := copyEnvironmentNetworkConfig(s, original); err != nil {
		return nil, err
	}
	if host.NetworkMode == "host" {
		s.NetNS = specgen.Namespace{NSMode: specgen.Host}
	} else if host.NetworkMode == "none" {
		s.NetNS = specgen.Namespace{NSMode: specgen.NoNetwork}
	} else if host.NetworkMode == "private" {
		s.NetNS = specgen.Namespace{NSMode: specgen.Private}
	} else if strings.HasPrefix(host.NetworkMode, "slirp4netns") {
		s.NetNS = specgen.Namespace{NSMode: specgen.Slirp, Value: strings.TrimPrefix(strings.TrimPrefix(host.NetworkMode, "slirp4netns"), ":")}
	} else if host.NetworkMode == "pasta" {
		s.NetNS = specgen.Namespace{NSMode: specgen.Pasta}
	} else if strings.HasPrefix(host.NetworkMode, "pasta:") {
		return nil, errors.New("container uses custom pasta network options that cannot be safely reproduced")
	} else if strings.HasPrefix(host.NetworkMode, "container:") {
		s.NetNS = specgen.Namespace{NSMode: specgen.FromContainer, Value: strings.TrimPrefix(host.NetworkMode, "container:")}
	} else if strings.HasPrefix(host.NetworkMode, "ns:") {
		ns, err := specgen.ParseNamespace(host.NetworkMode)
		if err != nil {
			return nil, fmt.Errorf("preserve network namespace: %w", err)
		}
		s.NetNS = ns
	} else {
		s.NetNS = specgen.Namespace{NSMode: specgen.Bridge}
	}
	if host.PidMode != "" {
		ns, err := specgen.ParseNamespace(host.PidMode)
		if err != nil {
			return nil, fmt.Errorf("preserve PID namespace: %w", err)
		}
		s.PidNS = ns
	}
	if host.IpcMode != "" {
		ns, err := specgen.ParseIPCNamespace(host.IpcMode)
		if err != nil {
			return nil, fmt.Errorf("preserve IPC namespace: %w", err)
		}
		s.IpcNS = ns
	}
	if host.UTSMode != "" {
		ns, err := specgen.ParseNamespace(host.UTSMode)
		if err != nil {
			return nil, fmt.Errorf("preserve UTS namespace: %w", err)
		}
		s.UtsNS = ns
	}
	if host.UsernsMode != "" {
		ns, err := specgen.ParseUserNamespace(host.UsernsMode)
		if err != nil {
			return nil, fmt.Errorf("preserve user namespace: %w", err)
		}
		s.UserNS = ns
	}
	if host.CgroupMode != "" {
		ns, err := specgen.ParseCgroupNamespace(host.CgroupMode)
		if err != nil {
			return nil, fmt.Errorf("preserve cgroup namespace: %w", err)
		}
		s.CgroupNS = ns
	}
	return s, nil
}

func copyEnvironmentNetworkConfig(s *specgen.SpecGenerator, original *define.InspectContainerData) error {
	host := original.HostConfig
	s.Networks = make(map[string]nettypes.PerNetworkOptions)
	for _, dns := range host.Dns {
		ip := net.ParseIP(dns)
		if ip == nil {
			return fmt.Errorf("cannot preserve invalid DNS server %q", dns)
		}
		s.DNSServers = append(s.DNSServers, ip)
	}
	if original.NetworkSettings != nil {
		for name, network := range original.NetworkSettings.Networks {
			options := nettypes.PerNetworkOptions{}
			if network != nil {
				options.Aliases = append([]string(nil), network.Aliases...)
			}
			s.Networks[name] = options
		}
	}
	mode := strings.TrimSpace(host.NetworkMode)
	if mode != "" && mode != "bridge" && mode != "default" && mode != "host" && mode != "none" && mode != "private" && !strings.HasPrefix(mode, "slirp4netns") && mode != "pasta" && !strings.HasPrefix(mode, "pasta:") && !strings.Contains(mode, ":") {
		if _, exists := s.Networks[mode]; !exists {
			s.Networks[mode] = nettypes.PerNetworkOptions{}
		}
	}
	for key, bindings := range host.PortBindings {
		containerPortProtocol := strings.SplitN(key, "/", 2)
		port, err := strconv.ParseUint(containerPortProtocol[0], 10, 16)
		if err != nil || port == 0 {
			return fmt.Errorf("cannot preserve invalid container port mapping %q", key)
		}
		protocol := "tcp"
		if len(containerPortProtocol) == 2 && containerPortProtocol[1] != "" {
			protocol = containerPortProtocol[1]
		}
		for _, binding := range bindings {
			hostPort := uint64(0)
			if binding.HostPort != "" {
				hostPort, err = strconv.ParseUint(binding.HostPort, 10, 16)
				if err != nil {
					return fmt.Errorf("cannot preserve invalid host port %q", binding.HostPort)
				}
			}
			s.PortMappings = append(s.PortMappings, nettypes.PortMapping{HostIP: binding.HostIP, HostPort: uint16(hostPort), ContainerPort: uint16(port), Protocol: protocol, Range: 1})
		}
	}
	// Guard against invalid host IP values returned by an incompatible API before Podman sees the spec.
	for _, mapping := range s.PortMappings {
		if mapping.HostIP != "" && net.ParseIP(mapping.HostIP) == nil {
			return fmt.Errorf("cannot preserve invalid host IP %q", mapping.HostIP)
		}
	}
	return nil
}

func splitOptions(raw string) []string {
	var out []string
	for _, item := range strings.Split(raw, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = appendUnique(out, item)
		}
	}
	return out
}

func appendUnique(values []string, value string) []string {
	for _, current := range values {
		if current == value {
			return values
		}
	}
	return append(values, value)
}

func cloneStringMap(source map[string]string) map[string]string {
	result := make(map[string]string, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func boolPointer(value bool) *bool { return &value }
func uintPointer(value uint) *uint { return &value }
func intPointer(value int) *int    { return &value }

func hasCreateFlag(args []string, flags ...string) bool {
	for _, arg := range args {
		for _, flag := range flags {
			if arg == flag || strings.HasPrefix(arg, flag+"=") {
				return true
			}
		}
	}
	return false
}

func sanitizeContainerName(name string) string {
	name = strings.ToLower(name)
	var b strings.Builder
	for _, r := range name {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-._")
	if out == "" {
		return "container"
	}
	if len(out) > 40 {
		return out[:40]
	}
	return out
}

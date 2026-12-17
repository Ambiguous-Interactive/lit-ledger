//go:build supervisor_integration

package supervisor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/moby/moby/client"
)

func dockerReachable(t *testing.T) *client.Client {
	t.Helper()
	cli, err := client.New(client.FromEnv)
	if err != nil {
		t.Skipf("docker SDK not constructible: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := cli.Ping(ctx, client.PingOptions{}); err != nil {
		_ = cli.Close()
		t.Skipf("docker daemon not reachable: %v", err)
	}
	return cli
}

func TestDockerDriver_Integration_CalibrePinnedImageSpec(t *testing.T) {
	cli := dockerReachable(t)
	defer func() { _ = cli.Close() }()

	calibreConfigDir := t.TempDir()
	networkName := fmt.Sprintf("lit-ledger-supervisor-it-%d", time.Now().UnixNano())
	ollamaVolumeName := fmt.Sprintf("lit-ledger-ollama-it-%d", time.Now().UnixNano())

	t.Setenv("SUPERVISOR_CALIBRE_CONFIG_HOST_PATH", calibreConfigDir)
	t.Setenv("SUPERVISOR_OLLAMA_STORAGE_MODE", ollamaStorageModeVolume)
	t.Setenv("SUPERVISOR_OLLAMA_DATA_VOLUME_NAME", ollamaVolumeName)
	t.Setenv("SUPERVISOR_NETWORK_NAME", networkName)

	networkCtx, networkCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer networkCancel()
	if _, err := cli.NetworkCreate(networkCtx, networkName, client.NetworkCreateOptions{Driver: "bridge"}); err != nil {
		t.Fatalf("NetworkCreate(%q): %v", networkName, err)
	}
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, _ = cli.VolumeRemove(cleanupCtx, ollamaVolumeName, client.VolumeRemoveOptions{Force: true})
		_, _ = cli.NetworkRemove(cleanupCtx, networkName, client.NetworkRemoveOptions{})
	}()

	driver, err := NewDockerDriver()
	if err != nil {
		t.Fatalf("NewDockerDriver: %v", err)
	}
	defer func() {
		_ = driver.Stop(context.Background(), CalibreDepID)
		_ = driver.Close()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	running, _, endpoint, err := driver.Ensure(ctx, CalibreDepID)
	if err != nil {
		t.Fatalf("Ensure(calibre): %v", err)
	}
	if !running {
		t.Fatal("Ensure(calibre) returned running=false")
	}
	if endpoint != "https://lit-ledger-calibre:8181" {
		t.Fatalf("Ensure(calibre) endpoint = %q, want https://lit-ledger-calibre:8181", endpoint)
	}

	if err := waitForCalibreHealthy(ctx, driver); err != nil {
		t.Fatal(err)
	}

	inspected, err := cli.ContainerInspect(ctx, "lit-ledger-calibre", client.ContainerInspectOptions{})
	if err != nil {
		t.Fatalf("ContainerInspect(calibre): %v", err)
	}
	inspect := inspected.Container
	if len(inspect.Mounts) != 1 {
		t.Fatalf("calibre mounts = %#v, want exactly one /config bind mount", inspect.Mounts)
	}
	mount := inspect.Mounts[0]
	if mount.Source != calibreConfigDir || mount.Destination != "/config" {
		t.Fatalf("calibre mount = %s -> %s, want %s -> /config", mount.Source, mount.Destination, calibreConfigDir)
	}
	if inspect.Config == nil || inspect.Config.Healthcheck == nil || len(inspect.Config.Healthcheck.Test) != 2 {
		t.Fatalf("calibre healthcheck = %#v, want CMD-SHELL curl probe", inspect.Config)
	}
	if got := inspect.Config.Healthcheck.Test[1]; got != "curl -kfsS https://localhost:8181/ || exit 1" {
		t.Fatalf("calibre healthcheck probe = %q, want curl -kfsS https://localhost:8181/ || exit 1", got)
	}
	if inspect.HostConfig == nil {
		t.Fatal("calibre host config missing from inspect")
	}
	if inspect.HostConfig.ReadonlyRootfs {
		t.Fatal("calibre host config unexpectedly kept read-only rootfs")
	}
	if inspect.HostConfig.ShmSize != 1<<30 {
		t.Fatalf("calibre shm size = %d, want %d", inspect.HostConfig.ShmSize, 1<<30)
	}
	if len(inspect.HostConfig.SecurityOpt) != 1 || inspect.HostConfig.SecurityOpt[0] != "seccomp=unconfined" {
		t.Fatalf("calibre security opt = %v, want [seccomp=unconfined]", inspect.HostConfig.SecurityOpt)
	}

	if _, err := os.Stat(filepath.Join(calibreConfigDir, "Calibre Library")); err != nil {
		t.Fatalf("expected Calibre runtime to materialize %q: %v", filepath.Join(calibreConfigDir, "Calibre Library"), err)
	}
}

func waitForCalibreHealthy(ctx context.Context, driver *DockerDriver) error {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		running, _, endpoint, err := driver.Status(ctx, CalibreDepID)
		if err == nil && running && endpoint == "https://lit-ledger-calibre:8181" {
			return nil
		}
		if ctx.Err() != nil {
			if err != nil {
				return fmt.Errorf("waiting for calibre healthy timed out: last status error: %w", err)
			}
			return fmt.Errorf("waiting for calibre healthy timed out before endpoint became ready")
		}

		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
}

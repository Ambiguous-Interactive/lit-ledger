package supervisor

// sdkAdapter wraps the production *client.Client to satisfy the dockerAPI
// interface used by DockerDriver. Splitting this off keeps dockerdriver.go
// focused on lifecycle logic rather than method-by-method delegation, and
// makes it obvious that the only "magic" of the production code path is
// the Ping signature shim (the SDK returns types.Ping, but we only care
// about reachability for /health).

import (
	"context"
	"io"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/image"
	networktypes "github.com/docker/docker/api/types/network"
	"github.com/docker/docker/client"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

type sdkAdapter struct {
	cli *client.Client
}

func (a sdkAdapter) ContainerCreate(ctx context.Context, config *container.Config, hostConfig *container.HostConfig, networkingConfig *networktypes.NetworkingConfig, platform *ocispec.Platform, name string) (container.CreateResponse, error) {
	return a.cli.ContainerCreate(ctx, config, hostConfig, networkingConfig, platform, name)
}

func (a sdkAdapter) ContainerInspect(ctx context.Context, id string) (container.InspectResponse, error) {
	return a.cli.ContainerInspect(ctx, id)
}

func (a sdkAdapter) ContainerList(ctx context.Context, opts container.ListOptions) ([]container.Summary, error) {
	return a.cli.ContainerList(ctx, opts)
}

func (a sdkAdapter) ContainerStart(ctx context.Context, id string, opts container.StartOptions) error {
	return a.cli.ContainerStart(ctx, id, opts)
}

func (a sdkAdapter) ContainerStop(ctx context.Context, id string, opts container.StopOptions) error {
	return a.cli.ContainerStop(ctx, id, opts)
}

func (a sdkAdapter) ContainerRestart(ctx context.Context, id string, opts container.StopOptions) error {
	return a.cli.ContainerRestart(ctx, id, opts)
}

func (a sdkAdapter) ContainerRemove(ctx context.Context, id string, opts container.RemoveOptions) error {
	return a.cli.ContainerRemove(ctx, id, opts)
}

func (a sdkAdapter) ContainerLogs(ctx context.Context, id string, opts container.LogsOptions) (io.ReadCloser, error) {
	return a.cli.ContainerLogs(ctx, id, opts)
}

func (a sdkAdapter) ImageInspect(ctx context.Context, imageID string) (image.InspectResponse, error) {
	return a.cli.ImageInspect(ctx, imageID)
}

func (a sdkAdapter) ImagePull(ctx context.Context, refStr string, opts image.PullOptions) (io.ReadCloser, error) {
	return a.cli.ImagePull(ctx, refStr, opts)
}

// Ping discards the SDK Ping body. The supervisor only consumes the
// "could we reach the daemon" signal; the SDK's response struct (API
// version, OS type, builder version) would only widen the surface
// without adding value to /health's pass/fail decision.
func (a sdkAdapter) Ping(ctx context.Context) error {
	_, err := a.cli.Ping(ctx)
	return err
}

func (a sdkAdapter) Close() error { return a.cli.Close() }

package supervisor

// sdkAdapter wraps the production *client.Client to satisfy the dockerAPI
// interface used by DockerDriver. This keeps lifecycle logic focused and
// confines Moby's request and response wrappers to the production adapter.

import (
	"context"
	"io"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	networktypes "github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

type sdkAdapter struct {
	cli *client.Client
}

func (a sdkAdapter) ContainerCreate(ctx context.Context, config *container.Config, hostConfig *container.HostConfig, networkingConfig *networktypes.NetworkingConfig, platform *ocispec.Platform, name string) (container.CreateResponse, error) {
	created, err := a.cli.ContainerCreate(ctx, client.ContainerCreateOptions{
		Config:           config,
		HostConfig:       hostConfig,
		NetworkingConfig: networkingConfig,
		Platform:         platform,
		Name:             name,
	})
	return container.CreateResponse{ID: created.ID, Warnings: created.Warnings}, err
}

func (a sdkAdapter) ContainerInspect(ctx context.Context, id string) (container.InspectResponse, error) {
	inspected, err := a.cli.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	return inspected.Container, err
}

func (a sdkAdapter) ContainerList(ctx context.Context, opts client.ContainerListOptions) ([]container.Summary, error) {
	listed, err := a.cli.ContainerList(ctx, opts)
	return listed.Items, err
}

func (a sdkAdapter) ContainerStart(ctx context.Context, id string, opts client.ContainerStartOptions) error {
	_, err := a.cli.ContainerStart(ctx, id, opts)
	return err
}

func (a sdkAdapter) ContainerStop(ctx context.Context, id string, opts client.ContainerStopOptions) error {
	_, err := a.cli.ContainerStop(ctx, id, opts)
	return err
}

func (a sdkAdapter) ContainerRestart(ctx context.Context, id string, opts client.ContainerStopOptions) error {
	_, err := a.cli.ContainerRestart(ctx, id, client.ContainerRestartOptions(opts))
	return err
}

func (a sdkAdapter) ContainerRemove(ctx context.Context, id string, opts client.ContainerRemoveOptions) error {
	_, err := a.cli.ContainerRemove(ctx, id, opts)
	return err
}

func (a sdkAdapter) ContainerLogs(ctx context.Context, id string, opts client.ContainerLogsOptions) (io.ReadCloser, error) {
	return a.cli.ContainerLogs(ctx, id, opts)
}

func (a sdkAdapter) ImageInspect(ctx context.Context, imageID string) (image.InspectResponse, error) {
	inspected, err := a.cli.ImageInspect(ctx, imageID)
	return inspected.InspectResponse, err
}

func (a sdkAdapter) ImagePull(ctx context.Context, refStr string, opts client.ImagePullOptions) (io.ReadCloser, error) {
	return a.cli.ImagePull(ctx, refStr, opts)
}

// Ping discards the SDK Ping body. The supervisor only consumes the
// "could we reach the daemon" signal; the SDK's response struct (API
// version, OS type, builder version) would only widen the surface
// without adding value to /health's pass/fail decision.
func (a sdkAdapter) Ping(ctx context.Context) error {
	_, err := a.cli.Ping(ctx, client.PingOptions{})
	return err
}

func (a sdkAdapter) Close() error { return a.cli.Close() }

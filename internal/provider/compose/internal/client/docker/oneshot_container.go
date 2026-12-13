// Copyright 2026 Greenmask Inc.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package docker

import (
	"context"
	"fmt"
	"io"

	composemodel "github.com/greenmaskio/arcave/internal/provider/compose/internal/model"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
	"github.com/rs/zerolog"
)

// oneShotContainer is a throwaway container arcave created, with its attach once made.
type oneShotContainer struct {
	api      dockerAPI
	id       string
	image    string
	role     string // names it in a log line: "one-shot", "volume holder"
	attached client.HijackedResponse
	removed  bool // the daemon has removed it
}

// createOneShotContainer creates a throwaway container in role. The create
// outlives a cancelled ctx, bounded by createTimeout: the daemon finishes a create
// its client abandoned, so only its answer names the container to remove.
func createOneShotContainer(
	ctx context.Context, api dockerAPI, role string, cfg *container.Config, hostCfg *container.HostConfig,
) (*oneShotContainer, error) {
	createCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), createTimeout)
	defer cancel()
	created, err := api.ContainerCreate(createCtx, client.ContainerCreateOptions{Config: cfg, HostConfig: hostCfg})
	if err != nil {
		return nil, fmt.Errorf("create %s container: %w", cfg.Image, err)
	}
	c := &oneShotContainer{
		api:   api,
		id:    created.ID,
		image: cfg.Image,
		role:  role,
	}
	if ctx.Err() != nil {
		c.remove(ctx)
		return nil, fmt.Errorf("create %s container: %w", cfg.Image, context.Cause(ctx))
	}
	return c, nil
}

// copyFiles writes files into the created container, as one archive extracted
// at its root, every entry owned by root.
func (c *oneShotContainer) copyFiles(ctx context.Context, files []composemodel.OneShotFile) error {
	archive, err := newOneShotArchive(files)
	if err != nil {
		return err
	}
	if _, err := c.api.CopyToContainer(ctx, c.id, client.CopyToContainerOptions{DestinationPath: "/", Content: archive}); err != nil {
		return fmt.Errorf("copy files into container %s: %w", c.id, err)
	}
	return nil
}

// attach attaches to the container's streams that options name.
func (c *oneShotContainer) attach(ctx context.Context, options client.ContainerAttachOptions) error {
	attached, err := c.api.ContainerAttach(ctx, c.id, options)
	if err != nil {
		return fmt.Errorf("attach to %s container: %w", c.image, err)
	}
	c.attached = attached.HijackedResponse
	return nil
}

// watchRemoval registers a wait for the container's removal. It goes before the
// start: a wait on a container already gone never returns.
func (c *oneShotContainer) watchRemoval(ctx context.Context) client.ContainerWaitResult {
	return c.api.ContainerWait(ctx, c.id, client.ContainerWaitOptions{Condition: container.WaitConditionRemoved})
}

// start starts the container.
func (c *oneShotContainer) start(ctx context.Context) error {
	if _, err := c.api.ContainerStart(ctx, c.id, client.ContainerStartOptions{}); err != nil {
		return fmt.Errorf("start %s container: %w", c.image, err)
	}
	return nil
}

// closeStdin half-closes the attach, so the guard reads EOF and takes the work down.
func (c *oneShotContainer) closeStdin(ctx context.Context) {
	if err := c.attached.CloseWrite(); err != nil {
		zerolog.Ctx(ctx).Debug().Err(err).Str("image", c.image).Msg("half-close one-shot container stdin")
	}
}

// serveExec starts exec and runs exec.Serve on its stream in the background.
// The returned stop closes the stream and waits for Serve, logging its error.
func (c *oneShotContainer) serveExec(ctx context.Context, exec composemodel.OneShotExec) (func(), error) {
	stream, err := openExecStream(ctx, c.api, c.id, exec)
	if err != nil {
		return nil, err
	}

	served := make(chan error, 1)
	go func() { served <- exec.Serve(ctx, stream) }()
	// Serve may not watch ctx; closing the stream ends it either way.
	stopOnCancel := context.AfterFunc(ctx, stream.release)

	return func() {
		stopOnCancel()
		stream.release()
		err := <-served
		if err == nil {
			return
		}
		level := zerolog.WarnLevel
		if ctx.Err() != nil {
			level = zerolog.DebugLevel
		}
		zerolog.Ctx(ctx).WithLevel(level).Err(err).Str("container", c.id).Str("image", c.image).
			Msg("serve one-shot container exec")
	}, nil
}

// readOutput demultiplexes the container's output into stdout and stderr until
// the container exits, keeping the tail of what the caller does not read as data:
// stderr always, stdout when the caller takes none. A nil receiver is one the
// caller does not take.
func (c *oneShotContainer) readOutput(ctx context.Context, stdout, stderr io.Writer, tail io.Writer) error {
	if stdout == nil {
		stdout = tail
	}
	if stderr == nil {
		stderr = tail
	} else {
		stderr = io.MultiWriter(stderr, tail)
	}
	if _, err := stdcopy.StdCopy(stdout, stderr, c.attached.Reader); err != nil {
		// A cancelled run breaks its own connection; report the cause, not the symptom.
		if ctx.Err() != nil {
			return fmt.Errorf("%s container run cancelled: %w", c.image, context.Cause(ctx))
		}
		return fmt.Errorf("read %s container output: %w", c.image, err)
	}
	if ctx.Err() != nil {
		return fmt.Errorf("%s container run cancelled: %w", c.image, context.Cause(ctx))
	}
	return nil
}

// awaitRemoval waits for the wait watchRemoval registered: the container's exit
// status, once the daemon has removed it.
func (c *oneShotContainer) awaitRemoval(ctx context.Context, wait client.ContainerWaitResult) (int64, error) {
	select {
	case err := <-wait.Error:
		if ctx.Err() != nil {
			return 0, fmt.Errorf("%s container run cancelled: %w", c.image, context.Cause(ctx))
		}
		return 0, fmt.Errorf("wait for %s container: %w", c.image, err)
	case status := <-wait.Result:
		if status.Error != nil && status.Error.Message != "" {
			return 0, fmt.Errorf("wait for %s container: %s", c.image, status.Error.Message)
		}
		c.removed = true
		return status.StatusCode, nil
	}
}

// remove force-removes the container unless the daemon already has, logging a
// failure under its role. The removal outlives a cancelled run: on the run's own
// ctx the daemon would refuse it, leaving the container behind with nobody to
// remove it.
func (c *oneShotContainer) remove(ctx context.Context) {
	if c.removed {
		return
	}
	if err := removeContainer(context.WithoutCancel(ctx), c.api, c.id); err != nil {
		zerolog.Ctx(ctx).Error().Err(err).Str("container", c.id).Str("image", c.image).
			Msgf("remove %s container", c.role)
	}
}

// closeAttach closes the attach.
func (c *oneShotContainer) closeAttach() {
	c.attached.Close()
}

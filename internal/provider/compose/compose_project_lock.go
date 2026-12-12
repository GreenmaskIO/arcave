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

package compose

import (
	"context"
	"errors"
	"fmt"

	"github.com/moby/moby/client"

	"github.com/greenmaskio/arcave/internal/model"
	"github.com/greenmaskio/arcave/internal/provider/compose/internal/client/docker"
)

// oneShotDaemon is what removing a compose project's one-shot containers asks of the daemon.
type oneShotDaemon interface {
	ContainerList(ctx context.Context, options client.ContainerListOptions) (client.ContainerListResult, error)
	ContainerRemove(ctx context.Context, containerID string, options client.ContainerRemoveOptions) (client.ContainerRemoveResult, error)
}

// sweepingComposeProjectLocker takes a compose project's lock on the daemon, then removes the one-shot
// containers of that compose project: every workflow that runs one holds the lock, so none has a
// live owner. A process killed in the window between a create and a start leaves one behind.
type sweepingComposeProjectLocker struct {
	locker         model.ComposeProjectLocker
	daemon         oneShotDaemon
	composeProject model.DockerComposeProjectName
}

// newSweepingComposeProjectLocker removes composeProject's one-shot containers through daemon under each
// lock locker takes.
func newSweepingComposeProjectLocker(
	locker model.ComposeProjectLocker, daemon oneShotDaemon, composeProject model.DockerComposeProjectName,
) sweepingComposeProjectLocker {
	return sweepingComposeProjectLocker{
		locker:         locker,
		daemon:         daemon,
		composeProject: composeProject,
	}
}

// Lock takes the lock and removes the compose project's one-shot containers under it; a removal
// the daemon refuses releases the lock and fails the Lock.
func (s sweepingComposeProjectLocker) Lock(
	ctx context.Context, operation model.ComposeProjectLockOperation,
) (context.Context, model.GrantedComposeProjectLock, error) {
	lockCtx, granted, err := s.locker.Lock(ctx, operation)
	if err != nil {
		return nil, nil, err
	}
	if err := docker.RemoveOneShots(lockCtx, s.daemon, s.composeProject.String()); err != nil {
		if unlockErr := granted.Unlock(context.WithoutCancel(ctx)); unlockErr != nil {
			err = errors.Join(err, fmt.Errorf("unlock compose project %s: %w", s.composeProject, unlockErr))
		}
		return nil, nil, err
	}
	return lockCtx, granted, nil
}

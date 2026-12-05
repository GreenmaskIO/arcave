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

package test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	"github.com/greenmaskio/arcave/internal/model"
	"github.com/greenmaskio/arcave/internal/provider/compose"
	composeconfig "github.com/greenmaskio/arcave/internal/provider/compose/config"
	"github.com/greenmaskio/arcave/internal/provider/compose/internal/service/composelock"
	"github.com/greenmaskio/arcave/internal/utils/testutils/daemontest"
)

// lockLabelComposeProject is the label a compose project's lock volumes are found by, spelled out.
const lockLabelComposeProject = "io.arcave.lock.compose-project"

// newComposeProjectLockerOpener opens, per compose project, its locker on the test daemon for
// arcaveProject's default session, as a gc takes one.
func newComposeProjectLockerOpener(
	t *testing.T, arcaveProject string,
) func(composeProject model.DockerComposeProjectName) model.ComposeProjectLocker {
	return func(composeProject model.DockerComposeProjectName) model.ComposeProjectLocker {
		return openComposeProjectLocker(t, arcaveProject, composeProject.String(), composelock.DefaultTiming)
	}
}

// openComposeProjectLocker opens composeProject's locker on the test daemon for arcaveProject's
// default session, with timing; it skips without a daemon.
func openComposeProjectLocker(
	t *testing.T, arcaveProject, composeProject string, timing composelock.Timing,
) compose.ComposeProjectLocker {
	t.Helper()

	daemontest.NewClient(t)
	settings := composeconfig.Config{}
	settings.ApplyDefaults()
	locker, err := compose.OpenComposeProjectLocker(compose.Config{
		Settings:      settings,
		ArcaveProject: model.ArcaveProjectName(arcaveProject),
		ArcaveVersion: "it",
	}, model.DockerComposeProjectName(composeProject), model.DefaultSession)
	require.NoError(t, err)
	locker.SetTiming(timing)
	t.Cleanup(func() { locker.Close(context.Background()) })
	return locker
}

// listLockVolumes lists composeProject's lock volumes on the daemon.
func listLockVolumes(ctx context.Context, t *testing.T, daemon *client.Client, composeProject string) []string {
	t.Helper()

	listed, err := daemon.VolumeList(ctx, client.VolumeListOptions{
		Filters: make(client.Filters).Add("label", lockLabelComposeProject+"="+composeProject),
	})
	require.NoError(t, err)
	var names []string
	for _, v := range listed.Items {
		names = append(names, v.Name)
	}
	return names
}

// removeLockVolumesAtCleanup removes whatever lock volumes of composeProject the test leaves.
func removeLockVolumesAtCleanup(t *testing.T, daemon *client.Client, composeProject string) {
	t.Helper()

	t.Cleanup(func() {
		for _, name := range listLockVolumes(context.Background(), t, daemon, composeProject) {
			_, _ = daemon.VolumeRemove(context.Background(), name, client.VolumeRemoveOptions{Force: true})
		}
	})
}

// Claimants of every arcave project racing for one compose project's lock hold it one at a time,
// each holding it in the end, and leave no volume behind.
func TestComposeProjectLocks_ClaimantsHoldOneAtATime(t *testing.T) {
	t.Parallel()

	// Arrange
	const claimants = 6
	daemon := daemontest.NewClient(t)
	composeProject := model.DockerComposeProjectName("arcave-lock-race-it-" + daemontest.RandomSuffix(t))
	removeLockVolumesAtCleanup(t, daemon, composeProject.String())
	timing := composelock.DefaultTiming
	timing.Poll = 50 * time.Millisecond
	var lockers []compose.ComposeProjectLocker
	for i := range claimants {
		lockers = append(lockers, openComposeProjectLocker(t, "arcave-lock-race-"+string(rune('a'+i)), composeProject.String(), timing))
	}
	var (
		holding  atomic.Int32
		overlaps atomic.Int32
		mu       sync.Mutex
		held     []int
	)

	// Act
	group, ctx := errgroup.WithContext(t.Context())
	for i, locker := range lockers {
		group.Go(func() error {
			lockCtx, granted, err := locker.Lock(ctx, model.ComposeProjectLockOperationRollback)
			if err != nil {
				return err
			}
			if holding.Add(1) != 1 {
				overlaps.Add(1)
			}
			// A read of the daemon as the work done under the lock.
			_, err = daemon.VolumeList(lockCtx, client.VolumeListOptions{})
			holding.Add(-1)
			mu.Lock()
			held = append(held, i)
			mu.Unlock()
			if err != nil {
				return err
			}
			return granted.Unlock(ctx)
		})
	}
	err := group.Wait()

	// Assert
	require.NoError(t, err)
	assert.Zero(t, overlaps.Load(), "two claimants held the lock at once")
	assert.Len(t, held, claimants)
	assert.Empty(t, listLockVolumes(t.Context(), t, daemon, composeProject.String()))
}

// A lock whose holder stopped renewing is taken over once its newest volume is older than the TTL
// by the daemon's clock; until then it is waited for.
func TestComposeProjectLocks_TakesOverAStaleLock(t *testing.T) {
	t.Parallel()

	// Arrange: a holder killed right after claiming, its volume left.
	daemon := daemontest.NewClient(t)
	composeProject := "arcave-lock-stale-it-" + daemontest.RandomSuffix(t)
	removeLockVolumesAtCleanup(t, daemon, composeProject)
	dead := composeProject + "-dead"
	_, err := daemon.VolumeCreate(t.Context(), client.VolumeCreateOptions{
		Name:   "arcave-lock-" + dead,
		Driver: "local",
		Labels: map[string]string{
			lockLabelComposeProject:         composeProject,
			"io.arcave.lock.claim":          "dead-claim",
			"io.arcave.lock.operation":      "rollback",
			"io.arcave.lock.host":           "killed-host",
			"io.arcave.lock.pid":            "1",
			"io.arcave.lock.arcave-project": "arcave-lock-stale-dead",
			"io.arcave.lock.session":        model.DefaultSession.String(),
			"io.arcave.lock.acquired-at":    time.Now().UTC().Format(time.RFC3339Nano),
		},
	})
	require.NoError(t, err)
	locker := openComposeProjectLocker(t, "arcave-lock-stale", composeProject, composelock.Timing{
		TTL:   2 * time.Second,
		Stale: time.Minute,
		Renew: time.Minute,
		Wait:  30 * time.Second,
		Poll:  200 * time.Millisecond,
	})

	// Act
	_, granted, err := locker.Lock(t.Context(), model.ComposeProjectLockOperationGarbageCollect)

	// Assert
	require.NoError(t, err)
	volumes := listLockVolumes(t.Context(), t, daemon, composeProject)
	require.Len(t, volumes, 1)
	assert.NotContains(t, volumes[0], "dead", "the stale holder's volume went")
	require.NoError(t, granted.Unlock(t.Context()))
}

// The lock volume is no part of the compose project: a survey does not name it, and a drop of
// everything the compose project owns leaves it, still held.
func TestComposeProjectLocks_SurveyAndDropLeaveTheLock(t *testing.T) {
	t.Parallel()

	// Arrange
	env := newComposeEnv(t, "lock-isolation", 5*time.Second)
	env.up(t, `
name: %s
services:
  app:
    image: busybox
    command: ["sleep", "3600"]
    stop_signal: SIGKILL
    volumes: ["data:/data"]
volumes:
  data: {}
`)
	composeProject := model.DockerComposeProjectName(env.project)
	removeLockVolumesAtCleanup(t, env.daemon, env.project)
	locker := openComposeProjectLocker(t, "arcave-lock-isolation", composeProject.String(), composelock.DefaultTiming)
	_, granted, err := locker.Lock(env.ctx, model.ComposeProjectLockOperationDown)
	require.NoError(t, err)
	lockVolumes := listLockVolumes(env.ctx, t, env.daemon, env.project)
	require.Len(t, lockVolumes, 1)
	settings := composeconfig.Config{Compose: composeconfig.Compose{WaitTimeout: 90 * time.Second, StopTimeout: 5 * time.Second}}
	settings.ApplyDefaults()
	surveyor, err := compose.OpenSurveyor(env.ctx, compose.Config{
		Settings:        settings,
		ArcaveProject:   "arcave-lock-isolation",
		ComposeProgress: composeconfig.ProgressQuiet,
	}, composeProject)
	require.NoError(t, err)
	t.Cleanup(func() { surveyor.Close(context.Background()) })

	// Act
	surveyed, err := surveyor.Survey(env.ctx)
	require.NoError(t, err)
	_, dropErr := surveyed.Drop(env.ctx)

	// Assert
	require.NoError(t, dropErr)
	for _, lockVolume := range lockVolumes {
		assert.NotContains(t, surveyed.Resources().Volumes, lockVolume, "the survey names the lock volume")
	}
	assert.Equal(t, lockVolumes, listLockVolumes(env.ctx, t, env.daemon, env.project), "the drop leaves the lock volume")
	require.NoError(t, granted.Unlock(env.ctx))
	assert.Empty(t, listLockVolumes(env.ctx, t, env.daemon, env.project))
}

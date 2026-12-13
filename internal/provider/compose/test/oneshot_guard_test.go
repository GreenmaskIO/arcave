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
	"io"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/greenmaskio/arcave/internal/model"
	"github.com/greenmaskio/arcave/internal/provider/compose/internal/client/docker"
	composemodel "github.com/greenmaskio/arcave/internal/provider/compose/internal/model"
	"github.com/greenmaskio/arcave/internal/provider/compose/internal/service/composelock"
	"github.com/greenmaskio/arcave/internal/utils/testutils/daemontest"
)

// The helper process's role and the compose project its one-shot works for.
const (
	oneShotHelperEnv        = "ARCAVE_ONESHOT_HELPER"
	oneShotHelperProjectEnv = "ARCAVE_ONESHOT_HELPER_PROJECT"
	oneShotHelperRun        = "run"
	oneShotHelperHolder     = "holder"
)

// oneShotGoneWithin is how long a one-shot may outlive the process that ran it: the spike
// measured at most 0.8 s, 7 s where the work needs KILL.
const oneShotGoneWithin = 10 * time.Second

// A one-shot whose arcave is killed — its attach broken, nothing removed — goes by itself: the
// guard takes the work down, or cat reads the end of the holder's stdin, and the daemon removes
// the container.
func TestOneShotGuard(t *testing.T) {
	tests := []struct {
		name string
		role string
	}{
		{name: "a run goes with the process that ran it", role: oneShotHelperRun},
		{name: "a volume holder goes with the process that started it", role: oneShotHelperHolder},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			daemon := daemontest.NewClient(t)
			composeProject := "arcave-oneshot-" + daemontest.RandomSuffix(t)
			volume := composeProject + "_data"
			_, err := daemon.VolumeCreate(context.Background(), client.VolumeCreateOptions{Name: volume})
			require.NoError(t, err)
			t.Cleanup(func() {
				_, _ = daemon.VolumeRemove(context.Background(), volume, client.VolumeRemoveOptions{Force: true})
			})
			removeOneShotsAtCleanup(t, daemon, composeProject)

			// Arrange
			helper := startOneShotHelper(t, tt.role, composeProject)
			waitForOneShot(t, daemon, composeProject)

			// Act
			require.NoError(t, helper.Process.Kill())
			_ = helper.Wait()

			// Assert
			assert.EventuallyWithT(t, func(c *assert.CollectT) { assert.Empty(c, listOneShots(c, daemon, composeProject)) },
				oneShotGoneWithin, 100*time.Millisecond, "the one-shot must go with the process that ran it")
		})
	}
}

// TestOneShotHelperProcess is the arcave TestOneShotGuard kills: it runs a one-shot that does not
// end, or opens a volume and holds it, and blocks. It runs only as their child.
func TestOneShotHelperProcess(t *testing.T) {
	role := os.Getenv(oneShotHelperEnv)
	if role == "" {
		t.Skip("the helper process of the one-shot guard tests")
	}
	composeProject := os.Getenv(oneShotHelperProjectEnv)
	daemon, err := client.New(client.FromEnv)
	require.NoError(t, err)
	engine := docker.NewEngine(daemon)
	ctx := context.Background()

	switch role {
	case oneShotHelperRun:
		err = engine.RunOneShot(ctx, composemodel.OneShotSpec{
			Image:          daemontest.BusyboxImage,
			ComposeProject: composeProject,
			Cmd:            []string{"sleep", "600"},
		})
	case oneShotHelperHolder:
		_, err = engine.OpenVolume(ctx, composemodel.MountSource{
			Type:           composemodel.MountSourceVolume,
			Source:         composeProject + "_data",
			ComposeProject: composeProject,
		})
		if err == nil {
			select {}
		}
	}
	require.NoError(t, err)
	t.Fatal("the helper must block until it is killed")
}

// startOneShotHelper starts this test binary as the arcave of role, its one-shot working for
// composeProject; the test kills it.
func startOneShotHelper(t *testing.T, role, composeProject string) *exec.Cmd {
	t.Helper()

	cmd := exec.Command(os.Args[0], "-test.run=^TestOneShotHelperProcess$", "-test.count=1")
	cmd.Env = append(os.Environ(), oneShotHelperEnv+"="+role, oneShotHelperProjectEnv+"="+composeProject)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	return cmd
}

// waitForOneShot waits for composeProject's one-shot to run.
func waitForOneShot(t *testing.T, daemon *client.Client, composeProject string) {
	t.Helper()

	require.Eventually(t, func() bool {
		running, err := daemon.ContainerList(context.Background(), client.ContainerListOptions{
			Filters: make(client.Filters).
				Add("label", "io.arcave.oneshot.compose-project="+composeProject).
				Add("status", "running"),
		})
		return err == nil && len(running.Items) == 1
	}, time.Minute, 100*time.Millisecond, "the helper's one-shot never ran")
}

// listOneShots lists composeProject's one-shot containers, running or not.
func listOneShots(t require.TestingT, daemon *client.Client, composeProject string) []string {
	listed, err := daemon.ContainerList(context.Background(), client.ContainerListOptions{
		All:     true,
		Filters: make(client.Filters).Add("label", "io.arcave.oneshot.compose-project="+composeProject),
	})
	require.NoError(t, err)
	ids := make([]string, 0, len(listed.Items))
	for _, c := range listed.Items {
		ids = append(ids, c.ID)
	}
	return ids
}

// removeOneShotsAtCleanup removes what a failed test left of composeProject's one-shots.
func removeOneShotsAtCleanup(t *testing.T, daemon *client.Client, composeProject string) {
	t.Helper()

	t.Cleanup(func() {
		for _, id := range listOneShots(t, daemon, composeProject) {
			_, _ = daemon.ContainerRemove(context.Background(), id, client.ContainerRemoveOptions{Force: true})
		}
	})
}

// A one-shot a killed run created but never started holds its volume until the next workflow
// takes the compose project's lock, which removes it; another compose project's stays.
func TestComposeProjectLocker_RemovesLeftOneShots(t *testing.T) {
	// Arrange
	ctx := t.Context()
	daemon := daemontest.NewClient(t)
	composeProject := "arcave-oneshot-" + daemontest.RandomSuffix(t)
	otherProject := composeProject + "-other"
	removeOneShotsAtCleanup(t, daemon, composeProject)
	removeOneShotsAtCleanup(t, daemon, otherProject)
	if _, err := daemon.ImageInspect(ctx, daemontest.BusyboxImage); err != nil {
		pulled, err := daemon.ImagePull(ctx, daemontest.BusyboxImage, client.ImagePullOptions{})
		require.NoError(t, err)
		_, err = io.Copy(io.Discard, pulled)
		require.NoError(t, err)
		require.NoError(t, pulled.Close())
	}
	createLeftOneShot := func(project string) {
		_, err := daemon.ContainerCreate(ctx, client.ContainerCreateOptions{
			Config: &container.Config{
				Image: daemontest.BusyboxImage,
				Cmd:   []string{"true"},
				Labels: map[string]string{
					"io.arcave.oneshot":                 "true",
					"io.arcave.oneshot.compose-project": project,
				},
			},
		})
		require.NoError(t, err)
	}
	createLeftOneShot(composeProject)
	createLeftOneShot(otherProject)
	locker := openComposeProjectLocker(t, "arcave-oneshot-it-"+daemontest.RandomSuffix(t), composeProject,
		composelock.DefaultTiming)

	// Act
	_, granted, err := locker.Lock(ctx, model.ComposeProjectLockOperationRollback)

	// Assert
	require.NoError(t, err)
	t.Cleanup(func() { _ = granted.Unlock(context.Background()) })
	assert.Empty(t, listOneShots(t, daemon, composeProject), "the lock removes its compose project's one-shots")
	assert.Len(t, listOneShots(t, daemon, otherProject), 1, "and no other compose project's")
}

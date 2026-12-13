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
	"bufio"
	"context"
	"encoding/json"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	composeconfig "github.com/greenmaskio/arcave/internal/provider/compose/config"
	"github.com/greenmaskio/arcave/internal/utils/testutils/daemontest"
	"github.com/greenmaskio/arcave/pkg/progress"
)

// oneShotComposeProjectLabel names the compose project an arcave one-shot container works for.
const oneShotComposeProjectLabel = "io.arcave.oneshot.compose-project"

// oneShotGoneWithin is how long a one-shot may outlive the arcave that ran it: the guard's
// TERM, then its KILL five seconds later, then the daemon's removal.
const oneShotGoneWithin = 10 * time.Second

// An arcave killed or interrupted while its one-shot containers run leaves none of them on the
// daemon, with no next command to remove them, and a forced down then takes the compose project
// down.
func TestOneShot_InterruptedRunLeavesNone(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		backend string
		// rollback rolls back to a savepoint taken first; otherwise the run takes one.
		rollback bool
		// step is the step whose one-shot the signal lands in.
		step   progress.Kind
		signal os.Signal
	}{
		{
			name:    "savepoint create killed mid-capture, fullcopy",
			backend: string(composeconfig.SnapshotBackendFullCopy),
			step:    "savepoint.capture",
			signal:  syscall.SIGKILL,
		},
		{
			name:    "savepoint create interrupted mid-capture, fullcopy",
			backend: string(composeconfig.SnapshotBackendFullCopy),
			step:    "savepoint.capture",
			signal:  syscall.SIGINT,
		},
		{
			name:    "savepoint create killed mid-capture, cdc",
			backend: string(composeconfig.SnapshotBackendCDC),
			step:    "savepoint.capture",
			signal:  syscall.SIGKILL,
		},
		{
			name:     "rollback killed mid-apply, fullcopy",
			backend:  string(composeconfig.SnapshotBackendFullCopy),
			rollback: true,
			step:     "rollback.apply",
			signal:   syscall.SIGKILL,
		},
		{
			name:     "rollback killed mid-apply, cdc",
			backend:  string(composeconfig.SnapshotBackendCDC),
			rollback: true,
			step:     "rollback.apply",
			signal:   syscall.SIGKILL,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// Arrange: a volume big enough that its one-shot runs a while.
			compose := newComposeProject(t, "oneshot-it")
			t.Cleanup(func() {
				for _, id := range listOneShots(t, compose.daemon, compose.project) {
					_, _ = compose.daemon.ContainerRemove(context.Background(), id, client.ContainerRemoveOptions{Force: true})
				}
			})
			projectRoot := t.TempDir()
			runArcave(t, projectRoot, nil, "init", "--name", "arcave-oneshot-e2e-"+daemontest.RandomSuffix(t))
			writeStorageConfig(t, projectRoot, startDirectoryStorage(t).file, tt.backend)
			compose.up(t, 1)
			compose.exec(t, compose.replicas(t)[0], "dd", "if=/dev/urandom", "of=/data/blob", "bs=1M", "count=64")
			args := []string{"-p", compose.project, "--progress", "json", "savepoint", "create", "interrupted"}
			if tt.rollback {
				runArcave(t, projectRoot, nil, "-p", compose.project, "savepoint", "create", "sp1")
				args = []string{"-p", compose.project, "--progress", "json", "rollback", "sp1"}
			}
			cmd := arcaveCommandIn(t, projectRoot, args...)
			stdout, err := cmd.StdoutPipe()
			require.NoError(t, err)
			require.NoError(t, cmd.Start())
			t.Cleanup(func() {
				_ = cmd.Process.Kill()
				_ = cmd.Wait()
			})
			waitForStep(t, stdout, tt.step)
			waitForRunningOneShot(t, compose.daemon, compose.project)

			// Act
			require.NoError(t, cmd.Process.Signal(tt.signal))
			_ = cmd.Wait()

			// Assert
			assert.EventuallyWithT(t, func(c *assert.CollectT) { assert.Empty(c, listOneShots(c, compose.daemon, compose.project)) },
				oneShotGoneWithin, 100*time.Millisecond, "no one-shot may outlive the arcave that ran it")
			runArcave(t, projectRoot, nil, "-p", compose.project, "down", "--force")
		})
	}
}

// waitForStep reads the --progress=json stream until a step of kind opens; the rest of the
// stream is drained, so the run never blocks on its stdout.
func waitForStep(t *testing.T, stdout interface{ Read([]byte) (int, error) }, kind progress.Kind) {
	t.Helper()

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64<<10), 16<<20)
	for scanner.Scan() {
		var line progressLine
		require.NoError(t, json.Unmarshal(scanner.Bytes(), &line), "line %s", scanner.Bytes())
		if line.Event != nil && line.Event.Open != nil && line.Event.Open.Step.Kind == kind {
			go func() {
				for scanner.Scan() {
				}
			}()
			return
		}
	}
	t.Fatalf("the run ended before a %s step opened: %v", kind, scanner.Err())
}

// waitForRunningOneShot waits for a one-shot container of composeProject to run.
func waitForRunningOneShot(t *testing.T, daemon *client.Client, composeProject string) {
	t.Helper()

	require.Eventually(t, func() bool {
		running, err := daemon.ContainerList(context.Background(), client.ContainerListOptions{
			Filters: make(client.Filters).
				Add("label", oneShotComposeProjectLabel+"="+composeProject).
				Add("status", "running"),
		})
		return err == nil && len(running.Items) > 0
	}, time.Minute, 20*time.Millisecond, "no one-shot of %s ever ran", composeProject)
}

// listOneShots lists composeProject's one-shot containers, running or not.
func listOneShots(t require.TestingT, daemon *client.Client, composeProject string) []string {
	listed, err := daemon.ContainerList(context.Background(), client.ContainerListOptions{
		All:     true,
		Filters: make(client.Filters).Add("label", oneShotComposeProjectLabel+"="+composeProject),
	})
	require.NoError(t, err)
	ids := make([]string, 0, len(listed.Items))
	for _, c := range listed.Items {
		ids = append(ids, c.ID)
	}
	return ids
}

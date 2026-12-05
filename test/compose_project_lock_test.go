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
	"bytes"
	"fmt"
	"testing"

	"github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	"github.com/greenmaskio/arcave/pkg/progress"
)

// kindComposeProjectLock is the step of the wait for the compose project's lock on its daemon.
const kindComposeProjectLock progress.Kind = "compose.lock"

// Two checkouts of one compose project, each its own arcave project and store, roll back at once:
// the compose project's lock on the daemon has one wait for the other, both pass, and no lock
// volume is left.
func TestComposeProjectLock_TwoCheckoutsRollBackInTurn(t *testing.T) {
	t.Parallel()

	// Arrange
	env := newComposeProject(t, "lock-checkouts")
	env.up(t, 1)
	checkouts := []string{initDownProject(t), initDownProject(t)}
	for _, projectRoot := range checkouts {
		runArcave(t, projectRoot, nil, "-p", env.project, "savepoint", "create", "--name", "base")
	}
	outs := make([][]byte, len(checkouts))

	// Act
	var group errgroup.Group
	for i, projectRoot := range checkouts {
		group.Go(func() error {
			cmd := arcaveCommandIn(t, projectRoot, "-p", env.project, "--progress", "json", "rollback", "base")
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			out, err := cmd.Output()
			outs[i] = out
			if err != nil {
				return fmt.Errorf("checkout %d: %w: %s", i, err, stderr.String())
			}
			return nil
		})
	}
	err := group.Wait()

	// Assert
	require.NoError(t, err)
	waited := 0
	for _, out := range outs {
		if readProgressStream(t, out).kinds[kindComposeProjectLock] {
			waited++
		}
	}
	assert.Positive(t, waited, "one rollback waited for the other's lock")
	listed, err := env.daemon.VolumeList(env.ctx, client.VolumeListOptions{
		Filters: make(client.Filters).Add("label", "io.arcave.lock.compose-project="+env.project),
	})
	require.NoError(t, err)
	assert.Empty(t, listed.Items, "no lock volume is left")
	assert.Len(t, env.replicas(t), 1)
}

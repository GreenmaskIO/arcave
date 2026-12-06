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
	"fmt"
	"testing"

	"github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/greenmaskio/arcave/internal/model"
	composeconfig "github.com/greenmaskio/arcave/internal/provider/compose/config"
	"github.com/greenmaskio/arcave/internal/utils/testutils/daemontest"
)

// headSpec is one service on one named volume.
const headSpec = `
name: %s
services:
  app:
    image: ` + daemontest.BusyboxImage + `
    command: ["sleep", "infinity"]
    stop_signal: SIGKILL
    volumes: ["data:/data"]
volumes:
  data: {}
`

// headEnv is a compose project the user's own compose brought up, and an arcave project over it.
type headEnv struct {
	*composeProject
	projectRoot string
}

func newHeadEnv(t *testing.T) *headEnv {
	t.Helper()

	compose := newComposeProject(t, "head-it")
	env := &headEnv{
		composeProject: compose,
		projectRoot:    t.TempDir(),
	}
	runArcave(t, env.projectRoot, nil, "init", "--name", "arcave-head-it-"+daemontest.RandomSuffix(t))
	writeStorageConfig(t, env.projectRoot, startDirectoryStorage(t).file, string(composeconfig.SnapshotBackendFullCopy))
	compose.upDocument(t, fmt.Sprintf(headSpec, compose.project))
	return env
}

func (e *headEnv) run(t *testing.T, args ...string) []byte {
	t.Helper()

	return runArcave(t, e.projectRoot, []string{"ARCAVE_CAPTURE_WRITABLE_LAYERS=false"}, append([]string{"-p", e.project}, args...)...)
}

func (e *headEnv) create(t *testing.T, name string) model.Savepoint {
	t.Helper()

	return decode[model.Savepoint](t, e.run(t, "savepoint", "create", "--name", name))
}

func (e *headEnv) head(t *testing.T) *model.HeadStatus {
	t.Helper()

	return decode[struct {
		Head *model.HeadStatus `json:"head"`
	}](t, e.run(t, "status", "--format", "json")).Head
}

// headVolumes names the head marker volumes the daemon holds of the compose project.
func (e *headEnv) headVolumes(t *testing.T) []string {
	t.Helper()

	listed, err := e.daemon.VolumeList(e.ctx, client.VolumeListOptions{
		Filters: make(client.Filters).Add("label", "io.arcave.head.compose-project="+e.project),
	})
	require.NoError(t, err)
	names := make([]string, 0, len(listed.Items))
	for _, volume := range listed.Items {
		names = append(names, volume.Name)
	}
	return names
}

// newParent is the parent a savepoint taken over savepoint in the default session records.
func newParent(savepoint model.Savepoint) *model.SavepointParent {
	return &model.SavepointParent{
		Session: model.SessionRef{
			ID:   model.DefaultSession,
			Name: model.DefaultSessionName,
		},
		ID:   savepoint.ID,
		Name: savepoint.Name,
	}
}

// Over the user's own compose the head marker alone links savepoints: the first has no parent,
// each next names the one before, a rollback moves the head, and a down leaves no marker.
func TestHeadMarker_LinksSavepoints(t *testing.T) {
	t.Parallel()

	// Arrange
	env := newHeadEnv(t)

	// Act
	sp1 := env.create(t, "sp1")
	afterFirst := env.head(t)
	sp2 := env.create(t, "sp2")
	rolledBack := decode[model.RollbackResult](t, env.run(t, "rollback", "sp1"))
	afterRollback := env.head(t)
	sp3 := env.create(t, "sp3")
	listed := decode[[]model.Savepoint](t, env.run(t, "savepoint", "list", "--include-safety-snapshots"))
	standing := env.headVolumes(t)
	env.run(t, "down")
	afterDown := env.headVolumes(t)

	// Assert
	assert.Nil(t, sp1.Parent, "nothing said where a compose-built environment stood")
	require.NotNil(t, afterFirst)
	assert.Equal(t, model.SavepointRef{ID: sp1.ID, Name: "sp1"}, afterFirst.Savepoint)
	assert.Equal(t, model.HeadOperationCreate, afterFirst.Operation)
	assert.Equal(t, newParent(sp1), sp2.Parent)
	require.NotNil(t, afterRollback)
	assert.Equal(t, model.SavepointRef{ID: sp1.ID, Name: "sp1"}, afterRollback.Savepoint)
	assert.Equal(t, model.HeadOperationRollback, afterRollback.Operation)
	assert.Equal(t, newParent(sp1), sp3.Parent, "the savepoint rolled back to, not the one taken last")
	require.NotEmpty(t, rolledBack.SafetySnapshot)
	parents := map[model.SavepointID]*model.SavepointParent{}
	for _, savepoint := range listed {
		parents[savepoint.ID] = savepoint.Parent
	}
	require.Contains(t, parents, rolledBack.SafetySnapshot)
	require.Contains(t, parents, sp2.ID)
	assert.Equal(t, newParent(sp2), parents[rolledBack.SafetySnapshot], "the safety snapshot is taken of what stood at sp2")
	assert.Equal(t, newParent(sp1), parents[sp2.ID], "a list reads the parent back")
	assert.Empty(t, rolledBack.Restored.Notices)
	assert.Len(t, standing, 1, "one marker stands however many were written")
	assert.Empty(t, afterDown)
}

// With the marker removed by hand the next savepoint has no parent, whatever the containers'
// deployment labels name; a marker outlives the user's own `compose down --volumes`, as a fact of
// where the environment stood.
func TestHeadMarker_RemovedByHand(t *testing.T) {
	t.Parallel()

	// Arrange
	env := newHeadEnv(t)
	sp1 := env.create(t, "sp1")
	env.create(t, "sp2")
	env.run(t, "rollback", "sp1", "--no-safety-snapshot")
	sp3 := env.create(t, "sp3")
	for _, name := range env.headVolumes(t) {
		_, err := env.daemon.VolumeRemove(env.ctx, name, client.VolumeRemoveOptions{})
		require.NoError(t, err)
	}

	// Act
	noHead := env.head(t)
	sp4 := env.create(t, "sp4")
	env.compose(t, "down", "--volumes")
	env.upDocument(t, fmt.Sprintf(headSpec, env.project))
	sp5 := env.create(t, "sp5")

	// Assert
	assert.Equal(t, newParent(sp1), sp3.Parent, "a rollback without a safety snapshot moves the head too")
	assert.Nil(t, noHead)
	assert.Nil(t, sp4.Parent, "sp3's marker being gone, nothing says where the environment stood")
	assert.Equal(t, newParent(sp4), sp5.Parent, "an environment rebuilt outside arcave keeps its history")
}

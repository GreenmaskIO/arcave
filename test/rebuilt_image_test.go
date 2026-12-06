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
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/greenmaskio/arcave/internal/model"
	composeconfig "github.com/greenmaskio/arcave/internal/provider/compose/config"
	"github.com/greenmaskio/arcave/internal/utils/testutils/daemontest"
)

// builtImageSpec is one service built from ./app under %[1]s-app:dev, the build named by an arg;
// %[3]s are its extra labels.
const builtImageSpec = `
name: %[1]s
services:
  app:
    build:
      context: ./app
      args: {BUILD: "%[2]s"}
    image: %[1]s-app:dev
    pull_policy: never
    command: ["sleep", "infinity"]
    stop_signal: SIGKILL
    labels: {%[3]s}
    volumes: ["data:/data"]
volumes:
  data: {}
`

// builtImageDockerfile writes the build into the image itself.
const builtImageDockerfile = `FROM ` + daemontest.BusyboxImage + `
ARG BUILD
RUN echo "$BUILD" > /build.txt
`

// A container whose image a rebuild dropped from the daemon is still captured, and a rollback to
// the savepoint before the rebuild brings the old build back.
func TestRollback_OverAContainerARebuildLeftBehind(t *testing.T) {
	t.Parallel()

	// Arrange
	daemon := daemontest.NewClient(t)
	requireComposeCLI(t, minComposeCLIVersion)
	requireContainerdStore(t, daemon)
	env := newBuiltImageEnv(t, daemon, "")
	env.build(t, "v1", "up", "-d", "--wait")
	runArcave(t, env.projectRoot, nil, "-p", env.project, "savepoint", "create", "before")
	stale := env.containerImage(t)
	env.build(t, "v2", "build")
	_, err := daemon.ImageInspect(t.Context(), stale)
	require.Error(t, err, "the rebuild took the old build off the daemon")

	// Act
	after := decode[model.Savepoint](t, runArcave(t, env.projectRoot, nil, "-p", env.project, "savepoint", "create", "after"))
	runArcave(t, env.projectRoot, nil, "-p", env.project, "rollback", "before")

	// Assert
	assert.Len(t, detailOf(t, after).WritableLayers, 1, "the old build was loaded back and its layer committed")
	assert.Equal(t, "v1", env.readBuild(t))
}

// arcave.image.restore: savepoint puts back the build the savepoint recorded, on an arcave tag, the
// user's own tag left on the rebuild; the next savepoint names the image by the user's tag.
func TestRollback_PutsTheSavepointsBuildBack(t *testing.T) {
	t.Parallel()

	// Arrange
	daemon := daemontest.NewClient(t)
	requireComposeCLI(t, minComposeCLIVersion)
	env := newBuiltImageEnv(t, daemon, `arcave.writable-layer.capture: "false", arcave.image.restore: savepoint`)
	env.build(t, "v1", "up", "-d", "--wait")
	runArcave(t, env.projectRoot, nil, "-p", env.project, "savepoint", "create", "before")
	env.build(t, "v2", "up", "-d", "--wait")
	require.Equal(t, "v2", env.readBuild(t))

	// Act
	runArcave(t, env.projectRoot, nil, "-p", env.project, "rollback", "before")

	// Assert
	assert.Equal(t, "v1", env.readBuild(t))
	assert.NotEqual(t, env.tagImage(t), env.containerImage(t), "the user's tag stays on the rebuild")
	next := detailOf(t, decode[model.Savepoint](t, runArcave(t, env.projectRoot, nil, "-p", env.project, "savepoint", "create", "next")))
	require.Len(t, next.Images, 1)
	assert.Equal(t, []string{env.project + "-app:dev"}, next.Images[0].Refs)
	assert.True(t, next.Images[0].Stored, "the image is in the store")
	assert.True(t, next.NotCovered == nil || len(next.NotCovered.UnresolvedImages) == 0, "the image is named")
}

// builtImageEnv is a compose project built from a Dockerfile, and the arcave project over it.
type builtImageEnv struct {
	daemon      *client.Client
	project     string
	labels      string
	dir         string
	projectRoot string
}

func newBuiltImageEnv(t *testing.T, daemon *client.Client, labels string) *builtImageEnv {
	t.Helper()

	project := "arcave-rebuilt-it-" + daemontest.RandomSuffix(t)
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, "app"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "app", "Dockerfile"), []byte(builtImageDockerfile), 0o600))
	t.Cleanup(func() {
		daemontest.RemoveComposeProject(t, daemon, project)
		_, _ = daemon.ImageRemove(t.Context(), project+"-app:dev", client.ImageRemoveOptions{Force: true})
	})
	projectRoot := t.TempDir()
	runArcave(t, projectRoot, nil, "init", "--name", project)
	writeStorageConfig(t, projectRoot, startDirectoryStorage(t).file, string(composeconfig.SnapshotBackendFullCopy))
	return &builtImageEnv{
		daemon:      daemon,
		project:     project,
		labels:      labels,
		dir:         dir,
		projectRoot: projectRoot,
	}
}

// build writes the compose file for build and runs the user's docker compose with args on it.
func (e *builtImageEnv) build(t *testing.T, build string, args ...string) {
	t.Helper()

	writeComposeFile(t, e.dir, fmt.Sprintf(builtImageSpec, e.project, build, e.labels))
	if args[0] == "up" {
		args = append(args, "--build")
	}
	runComposeCLI(t, e.dir, e.project, args...)
}

func (e *builtImageEnv) readBuild(t *testing.T) string {
	t.Helper()

	return strings.TrimSpace(daemontest.Exec(t, e.daemon, e.project+"-app-1", "cat", "/build.txt"))
}

// containerImage is the id of the image the service's container runs on.
func (e *builtImageEnv) containerImage(t *testing.T) string {
	t.Helper()

	inspect, err := e.daemon.ContainerInspect(t.Context(), e.project+"-app-1", client.ContainerInspectOptions{})
	require.NoError(t, err)
	return inspect.Container.Image
}

// tagImage is the id of the image the user's tag names.
func (e *builtImageEnv) tagImage(t *testing.T) string {
	t.Helper()

	inspect, err := e.daemon.ImageInspect(t.Context(), e.project+"-app:dev")
	require.NoError(t, err)
	return inspect.ID
}

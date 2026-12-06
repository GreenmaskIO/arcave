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

	"github.com/docker/compose/v5/pkg/api"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	composeconfig "github.com/greenmaskio/arcave/internal/provider/compose/config"
	"github.com/greenmaskio/arcave/internal/utils/testutils/daemontest"
)

// networkSpec is one service with a volume on the network compose creates, declared nowhere.
const networkSpec = `
name: %s
services:
  db:
    image: ` + daemontest.BusyboxImage + `
    command: ["sleep", "infinity"]
    stop_signal: SIGKILL
    volumes: ["data:/data"]
volumes:
  data: {}
`

// sharedNetworkEnvSpec declares the network another compose project joins, labelled with a
// variant: a different one is a network changed since the savepoint.
const sharedNetworkEnvSpec = `
name: %[1]s
services:
  db:
    image: ` + daemontest.BusyboxImage + `
    command: ["sleep", "infinity"]
    stop_signal: SIGKILL
    volumes: ["data:/data"]
volumes:
  data: {}
networks:
  default:
    name: %[2]s
    labels: {test.variant: "%[3]s"}
`

// sharedNetworkAppSpec joins the network sharedNetworkEnvSpec declares, external.
const sharedNetworkAppSpec = `
name: %[1]s
services:
  web:
    image: ` + daemontest.BusyboxImage + `
    command: ["sleep", "infinity"]
    stop_signal: SIGKILL
networks:
  default:
    name: %[2]s
    external: true
`

// originSavepointName and originArcaveProject are two of the labels a build puts on a network or
// named volume it creates.
const (
	originSavepointName = "io.arcave.origin.savepoint-name"
	originArcaveProject = "io.arcave.origin.arcave-project"
)

// A network arcave builds hashes as the user's file does, so the user's own `docker compose up`
// keeps it: after a rollback, and after a down and an up. Its origin labels and those of the
// volume an up creates stay out of the hash: compose keeps both, labels and all.
func TestRollback_KeepsTheUserNetwork(t *testing.T) {
	t.Parallel()

	// Arrange
	daemon := daemontest.NewClient(t)
	requireComposeCLI(t, minComposeCLIVersion)
	project := "arcave-network-it-" + daemontest.RandomSuffix(t)
	network, volume := project+"_default", project+"_data"
	dir := t.TempDir()
	t.Cleanup(func() { daemontest.RemoveComposeProject(t, daemon, project) })
	writeComposeFile(t, dir, fmt.Sprintf(networkSpec, project))
	runComposeCLI(t, dir, project, "up", "-d", "--wait")
	userHash := readNetworkLabel(t, daemon, network, api.ConfigHashLabel)
	userVolumeHash := readVolumeLabel(t, daemon, volume, api.ConfigHashLabel)
	projectRoot := t.TempDir()
	runArcave(t, projectRoot, nil, "init", "--name", project)
	writeStorageConfig(t, projectRoot, startDirectoryStorage(t).file, string(composeconfig.SnapshotBackendFullCopy))
	noLayers := []string{"ARCAVE_CAPTURE_WRITABLE_LAYERS=false"}
	runArcave(t, projectRoot, noLayers, "-p", project, "savepoint", "create", "sp1")

	// Act
	runArcave(t, projectRoot, noLayers, "-p", project, "rollback", "sp1")
	rolledBack := readNetworkID(t, daemon, network)
	rolledBackOrigin := readNetworkLabel(t, daemon, network, originSavepointName)
	deployedSavepoint := readContainerLabel(t, daemon, project+"-db-1", "io.arcave.deployment.savepoint-name")
	runComposeCLI(t, dir, project, "up", "-d", "--wait")
	afterRollback := readNetworkID(t, daemon, network)
	runArcave(t, projectRoot, noLayers, "-p", project, "down", "--force")
	runArcave(t, projectRoot, noLayers, "-p", project, "up", "sp1")
	upped := readNetworkID(t, daemon, network)
	runComposeCLI(t, dir, project, "up", "-d", "--wait")
	afterUp := readNetworkID(t, daemon, network)

	// Assert
	assert.Equal(t, "sp1", deployedSavepoint, "the deployment reaches the container out of the config-hash")
	assert.Equal(t, "sp1", rolledBackOrigin, "the network names the build that created it")
	assert.Equal(t, rolledBack, afterRollback, "compose keeps the network a rollback built")
	assert.Equal(t, upped, afterUp, "compose keeps the network an up built")
	assert.Equal(t, userHash, readNetworkLabel(t, daemon, network, api.ConfigHashLabel))
	assert.Equal(t, project, readNetworkLabel(t, daemon, network, originArcaveProject))
	assert.Equal(t, "sp1", readVolumeLabel(t, daemon, volume, originSavepointName),
		"the volume an up created keeps its origin past the user's own up")
	assert.Equal(t, userVolumeHash, readVolumeLabel(t, daemon, volume, api.ConfigHashLabel))
}

// A rollback of a compose project whose network another one is on goes through: the other's
// containers stay on it, whether the network is as the savepoint holds it or changed since.
func TestRollback_SharedNetwork(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// variant is the network's label when the savepoint is taken, then when the rollback runs.
		savepointVariant, liveVariant string
	}{
		{name: "the network as the savepoint holds it", savepointVariant: "a", liveVariant: "a"},
		{name: "the network changed since the savepoint", savepointVariant: "a", liveVariant: "b"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			daemon := daemontest.NewClient(t)
			requireComposeCLI(t, minComposeCLIVersion)
			suffix := daemontest.RandomSuffix(t)
			envProject, appProject := "arcave-shared-env-it-"+suffix, "arcave-shared-app-it-"+suffix
			network := "arcave-shared-net-it-" + suffix
			envDir, appDir := t.TempDir(), t.TempDir()
			t.Cleanup(func() { daemontest.RemoveComposeProject(t, daemon, envProject) })
			t.Cleanup(func() { daemontest.RemoveComposeProject(t, daemon, appProject) })
			writeComposeFile(t, envDir, fmt.Sprintf(sharedNetworkEnvSpec, envProject, network, tt.savepointVariant))
			runComposeCLI(t, envDir, envProject, "up", "-d", "--wait")
			projectRoot := t.TempDir()
			runArcave(t, projectRoot, nil, "init", "--name", envProject)
			writeStorageConfig(t, projectRoot, startDirectoryStorage(t).file, string(composeconfig.SnapshotBackendFullCopy))
			noLayers := []string{"ARCAVE_CAPTURE_WRITABLE_LAYERS=false"}
			runArcave(t, projectRoot, noLayers, "-p", envProject, "savepoint", "create", "sp1")
			if tt.liveVariant != tt.savepointVariant {
				runComposeCLI(t, envDir, envProject, "down")
				writeComposeFile(t, envDir, fmt.Sprintf(sharedNetworkEnvSpec, envProject, network, tt.liveVariant))
				runComposeCLI(t, envDir, envProject, "up", "-d", "--wait")
			}
			writeComposeFile(t, appDir, fmt.Sprintf(sharedNetworkAppSpec, appProject, network))
			runComposeCLI(t, appDir, appProject, "up", "-d", "--wait")
			web := appProject + "-web-1"
			before := readNetworkID(t, daemon, network)

			// Act
			runArcave(t, projectRoot, noLayers, "-p", envProject, "rollback", "sp1")

			// Assert
			assert.Equal(t, before, readNetworkID(t, daemon, network), "the network is the one the other project is on")
			assert.Contains(t, readContainerNetworks(t, daemon, web), network)
			// busybox's nslookup fails on a search domain's miss even when the name resolves.
			lookup := daemontest.Exec(t, daemon, web, "sh", "-c", "nslookup db || true")
			assert.Regexp(t, `Name:\s+db`, lookup, "the other project still resolves the rolled back one")
		})
	}
}

func readNetworkID(t *testing.T, daemon *client.Client, name string) string {
	t.Helper()

	inspect, err := daemon.NetworkInspect(t.Context(), name, client.NetworkInspectOptions{})
	require.NoError(t, err)
	return inspect.Network.ID
}

func readNetworkLabel(t *testing.T, daemon *client.Client, name, label string) string {
	t.Helper()

	inspect, err := daemon.NetworkInspect(t.Context(), name, client.NetworkInspectOptions{})
	require.NoError(t, err)
	return inspect.Network.Labels[label]
}

// readContainerNetworks are the docker names of the networks a container is on.
func readContainerNetworks(t *testing.T, daemon *client.Client, name string) []string {
	t.Helper()

	inspect, err := daemon.ContainerInspect(t.Context(), name, client.ContainerInspectOptions{})
	require.NoError(t, err)
	networks := make([]string, 0, len(inspect.Container.NetworkSettings.Networks))
	for network := range inspect.Container.NetworkSettings.Networks {
		networks = append(networks, network)
	}
	return networks
}

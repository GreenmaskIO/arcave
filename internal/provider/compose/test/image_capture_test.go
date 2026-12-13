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
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/docker/cli/cli/command"
	"github.com/docker/cli/cli/flags"
	"github.com/greenmaskio/storages"
	"github.com/moby/moby/client"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/greenmaskio/arcave/internal/config"
	"github.com/greenmaskio/arcave/internal/model"
	"github.com/greenmaskio/arcave/internal/provider/compose"
	composeclient "github.com/greenmaskio/arcave/internal/provider/compose/internal/client/compose"
	"github.com/greenmaskio/arcave/internal/provider/compose/internal/service/composelock"
	"github.com/greenmaskio/arcave/internal/provider/compose/internal/service/composespec"
	"github.com/greenmaskio/arcave/internal/service/core"
	"github.com/greenmaskio/arcave/internal/service/lock"
	"github.com/greenmaskio/arcave/internal/storefactory"
	"github.com/greenmaskio/arcave/internal/utils/testutils/daemontest"
)

// imageCaptureSpec is one service writing to its writable layer and one volume,
// so a savepoint has both halves to take.
const imageCaptureSpec = `
name: %[1]s
services:
  app:
    image: busybox
    command: ["sh", "-c", "printf captured > %[2]s; sleep 3600"]
    stop_signal: SIGKILL
    volumes:
      - data:/data
volumes:
  data: {}
`

func TestSavepoint_CommitsTheWritableLayer(t *testing.T) {
	t.Parallel()

	// Arrange
	env := newImageCaptureEnv(t)
	env.up(t)

	// Act
	savepoint, err := env.svc.CreateSavepoint(env.ctx, model.CreateSavepointRequest{Name: "with-layer"})

	// Assert
	require.NoError(t, err)
	require.Len(t, detailOf(t, savepoint).WritableLayers, 1, "one container, one capture")
	capture := detailOf(t, savepoint).WritableLayers[0]
	assert.Equal(t, "app", capture.Service)
	assert.Equal(t, 1, capture.Replica)
	assert.NotEmpty(t, capture.CommittedImageID)
	assertSameImageRef(t, "busybox", capture.UpstreamImageRef)
	assert.NotEmpty(t, capture.UpstreamImageID)
	assert.Positive(t, capture.SizeBytes)

	// The capture's own manifest, and the metadata the archive carried.
	// Written out rather than taken from imagebackend: the key is the compatibility
	// contract, and a test sharing the constant would not notice it change.
	captureDir := filepath.Join(savepoint.ID.String(), "images", "app", "replicas", "1")
	keys := storeKeys(t, env.store)
	metadata := []string{"image.json", "index.json", "oci-layout"}
	if !isPodman(t, env.daemon) {
		// Docker's save carries its own manifest beside the OCI index; libpod's does not.
		metadata = append(metadata, "manifest.json")
	}
	for _, name := range metadata {
		assert.Contains(t, keys, filepath.Join(captureDir, name))
	}
	assert.Less(t, capture.StoredBytes, capture.SizeBytes,
		"the image is kept first, so the writable layer stores only what it adds over it")

	var shared int
	for _, key := range keys {
		if strings.HasPrefix(key, filepath.Join("shared", "oci", "blobs")+string(filepath.Separator)) {
			shared++
		}
	}
	assert.Positive(t, shared, "the archive's blobs went to the shared store")

	// The upstream is kept once, by content, beside the blobs it shares with the layer.
	require.Len(t, detailOf(t, savepoint).Images, 1)
	upstream := detailOf(t, savepoint).Images[0]
	assert.Equal(t, capture.UpstreamImageID, upstream.ID)
	assertNamesImage(t, upstream.Refs, "busybox")
	assert.True(t, upstream.Stored)
	upstreamDir := filepath.Join("shared", "oci", "images", "sha256",
		strings.TrimPrefix(upstream.ID.String(), "sha256:"))
	assert.Contains(t, keys, filepath.Join(upstreamDir, "image.json"))

	// The committed image is gone from the daemon: the store is the only copy.
	_, err = env.daemon.ImageInspect(env.ctx, capture.CommittedImageID.String())
	assert.True(t, cerrdefs.IsNotFound(err), "the committed image outlived the capture: %v", err)
}

// imageCaptureEnv is the compose project this test drives, its workload opened through
// compose.Open, as the CLI opens it.
type imageCaptureEnv struct {
	ctx     context.Context
	svc     *core.Service
	compose *composeclient.Client
	daemon  *client.Client
	store   storages.Storager
	project string
}

func newImageCaptureEnv(t *testing.T) *imageCaptureEnv {
	t.Helper()

	daemonAPI := daemontest.NewClient(t)
	project := "arcave-image-it-" + daemontest.RandomSuffix(t)

	cli, err := command.NewDockerCli(
		command.WithInputStream(nil),
		command.WithOutputStream(io.Discard),
		command.WithErrorStream(io.Discard),
	)
	require.NoError(t, err)
	require.NoError(t, cli.Initialize(flags.NewClientOptions()))
	composeService, prompter := newComposeService(t, cli)
	runner := composeclient.NewClient(composeService, composeclient.Options{
		WaitTimeout: 90 * time.Second, StopTimeout: 5 * time.Second, Prompter: prompter,
	})

	// Unique per test: the inflight marker is the arcave project's on the shared daemon.
	arcaveProject := "arcave-image-tenant-" + daemontest.RandomSuffix(t)
	projectRoot := t.TempDir()
	storage := config.Storage{
		Type:      config.StorageTypeDirectory,
		Directory: &config.DirectoryStorage{Path: filepath.Join(".arcave", "storage")},
	}
	store, err := storefactory.New(t.Context(), storage, projectRoot, slog.New(slog.DiscardHandler), model.ArcaveProjectName(arcaveProject), defaultSessionID, model.DockerComposeProjectName(project))
	require.NoError(t, err)

	svc := core.New(core.Deps{
		Session:              defaultSessionID,
		Sessions:             openDefaultSessions(t, storage, projectRoot, arcaveProject),
		Savepoints:           compose.NewStoreSavepoints(store),
		Store:                store,
		ArcaveProject:        model.ArcaveProjectName(arcaveProject),
		ComposeProject:       model.DockerComposeProjectName(project),
		SessionLocker:        newStoreLocker(store, defaultSessionID),
		WriteAdmission:       newPlainAdmission(store),
		ProjectLocker:        lock.New(projectRoot),
		Inflight:             openInflightMarkers(t, arcaveProject, project),
		Head:                 openHeadMarkers(t, project),
		ComposeProjectLocker: openComposeProjectLocker(t, arcaveProject, project, composelock.DefaultTiming),
		Workload:             openComposeWorkload(t, store, arcaveProject, project),
	})

	env := &imageCaptureEnv{
		ctx:     zerolog.New(io.Discard).WithContext(context.Background()),
		svc:     svc,
		compose: runner,
		daemon:  daemonAPI,
		store:   store,
		project: project,
	}
	t.Cleanup(func() { daemontest.RemoveComposeProject(t, env.daemon, env.project) })
	return env
}

func (e *imageCaptureEnv) up(t *testing.T) {
	t.Helper()

	document := fmt.Sprintf(imageCaptureSpec, e.project, daemontest.LayerMarker)
	project, err := composespec.NewCodec().Parse(e.ctx, []byte(document))
	require.NoError(t, err)
	require.NoError(t, e.compose.Create(e.ctx, project, nil))
	require.NoError(t, e.compose.Start(e.ctx, project, 90*time.Second))
}

// storeKeys lists the store's whole tree.
func storeKeys(t *testing.T, store storages.Storager) []string {
	t.Helper()

	objects, err := store.List(context.Background(), "")
	require.NoError(t, err)
	keys := make([]string, 0, len(objects))
	for _, object := range objects {
		keys = append(keys, object.Name)
	}
	return keys
}

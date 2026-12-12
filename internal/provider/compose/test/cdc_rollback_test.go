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
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	composemodel "github.com/greenmaskio/arcave/internal/provider/compose/internal/model"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/greenmaskio/storages"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/greenmaskio/arcave/internal/config"
	"github.com/greenmaskio/arcave/internal/model"
	"github.com/greenmaskio/arcave/internal/provider/compose"
	composeconfig "github.com/greenmaskio/arcave/internal/provider/compose/config"
	dockerclient "github.com/greenmaskio/arcave/internal/provider/compose/internal/client/docker"
	sprepo "github.com/greenmaskio/arcave/internal/provider/compose/internal/repository/savepoint"
	"github.com/greenmaskio/arcave/internal/provider/compose/internal/service/capturepolicy"
	"github.com/greenmaskio/arcave/internal/provider/compose/internal/service/composelock"
	"github.com/greenmaskio/arcave/internal/provider/compose/internal/service/volumebackend"
	"github.com/greenmaskio/arcave/internal/provider/compose/internal/service/volumebackend/cdc"
	"github.com/greenmaskio/arcave/internal/provider/compose/internal/service/volumebackend/cdc/rest"
	"github.com/greenmaskio/arcave/internal/provider/compose/internal/service/volumebackend/cdc/rest/repo"
	"github.com/greenmaskio/arcave/internal/provider/compose/internal/utils/composetest"
	"github.com/greenmaskio/arcave/internal/provider/compose/internal/workload"
	sessionrepo "github.com/greenmaskio/arcave/internal/repository/session"
	"github.com/greenmaskio/arcave/internal/service/core"
	"github.com/greenmaskio/arcave/internal/service/core/session"
	"github.com/greenmaskio/arcave/internal/service/lock"
	"github.com/greenmaskio/arcave/internal/storefactory"
	"github.com/greenmaskio/arcave/internal/utils/testutils/daemontest"
)

// This is the cdc backend's proof, its workload assembled through workload.New as compose.Open
// assembles it: real stores, the real repository registry behind the real loopback endpoint, the
// real docker engine, and stock restic containers on the far side. Only the two compose
// halves are doubled — starting and stopping a compose project proves nothing this test is
// about, and its containers stay created either way, which is the state arcave
// captures in.
//
// It is guarded twice: -short skips it, and so does an unreachable daemon.

const (
	// cdcProject prefixes the compose project name the container labels carry; arcave
	// finds a volume's mount through them, and it is the compose project segment of the
	// store root. Each env suffixes it, as the compose project's lock is the daemon's.
	cdcProject = "arcave-cdc-it"
	// cdcArcaveProject opens cfg.Project.Name, spelled apart from cdcProject; each env suffixes it,
	// as its inflight marker is the arcave project's on the shared daemon.
	cdcArcaveProject = "arcave-it-tenant"
	// blobKiB is the payload per volume — small enough to run in seconds, large
	// enough that an increment is visibly smaller than a full capture. Random
	// bytes, because zeros would deduplicate into a repository proving nothing.
	// It must stay well above restic's 8 MiB chunk ceiling: the mutation reships
	// whole chunks, and the chunker's per-repository polynomial makes their size
	// a die roll, so a smaller blob puts the /4 bound inside that spread.
	blobKiB = 16384
	// mutateKiB is what changes between the two captures: a few percent.
	mutateKiB = 256
)

func TestCDCBackend_CreateAndRollback(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		cdc  composeconfig.CDCBackend
	}{
		{
			name: "wipe clears the mount and restores it whole",
			cdc: composeconfig.CDCBackend{
				RestoreMode: composeconfig.RestoreModeWipe,
				Overwrite:   composeconfig.OverwriteIfChanged,
				Image:       composeconfig.DefaultResticImage,
			},
		},
		{
			name: "incremental restores over the live data",
			cdc: composeconfig.CDCBackend{
				RestoreMode: composeconfig.RestoreModeIncremental,
				Overwrite:   composeconfig.OverwriteAlways,
				Image:       composeconfig.DefaultResticImage,
			},
		},
		{
			name: "incremental over tcp",
			cdc: composeconfig.CDCBackend{
				RestoreMode: composeconfig.RestoreModeIncremental,
				Overwrite:   composeconfig.OverwriteAlways,
				Image:       composeconfig.DefaultResticImage,
				Transport:   composeconfig.CDCTransportTCP,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange: two named volumes, each mounted by its own labelled container.
			env := newCDCEnv(t, tt.cdc)
			before := env.hashAll(t)

			// Act & Assert, one gate at a time.

			// The first capture initialises each volume's repository and ships it whole.
			first, err := env.svc.CreateSavepoint(env.ctx, model.CreateSavepointRequest{Name: "before-migration"})
			require.NoError(t, err)
			require.Len(t, detailOf(t, first).Stats, len(env.volumes))
			for _, stat := range detailOf(t, first).Stats {
				payload := resticPayload(t, stat)
				assert.NotEmpty(t, payload.SnapshotObjectID, "%s", stat.Volume.ObjectID)
				assert.Positive(t, stat.SizeBytes, "%s", stat.Volume.ObjectID)
				// One repository per volume, beside the savepoint directories under
				// the compose project root — a real restic repository a user can open with a
				// plain restic CLI.
				exists, err := env.composeProjectStore.Exists(env.ctx, "restic/"+stat.Volume.ObjectID+"/config")
				require.NoError(t, err)
				assert.True(t, exists, "%s has no repository under the compose project root", stat.Volume.ObjectID)
			}
			// The savepoint's own directory holds the record, the spec and the capture's
			// heartbeat only: a cdc capture's bytes live in the repository, never under the savepoint.
			assert.Equal(t, []string{"heartbeat.json", "project.yaml", "savepoint.json"},
				objectNames(t, env.composeProjectStore, first.ID.String()))

			// A capture after a small change must ship an increment rather than the
			// payload again, which is the whole reason this backend exists.
			env.mutate(t, env.volumes[0])
			second, err := env.svc.CreateSavepoint(env.ctx, model.CreateSavepointRequest{Name: "after-migration"})
			require.NoError(t, err)
			firstAdded, secondAdded := totalDataAdded(t, first), totalDataAdded(t, second)
			t.Logf("data added: first %d bytes, second %d bytes", firstAdded, secondAdded)
			assert.Less(t, secondAdded, firstAdded/4,
				"a capture after a ~%d KiB change must not reship the payload", mutateKiB)

			// Rolling back to the first savepoint returns every volume byte for byte.
			require.NotEqual(t, before, env.hashAll(t), "the mutation must actually change a volume")
			res, err := env.svc.Rollback(env.ctx, model.RollbackRequest{ID: &first.ID})
			require.NoError(t, err)
			assert.Len(t, restoreDetailOf(t, res.Detail).Volumes, len(env.volumes))
			assert.Equal(t, before, env.hashAll(t),
				"the rolled-back volumes must hash as they did at capture time")
		})
	}
}

// A rollback that fails after the restore replays the safety snapshot — which
// lives in the very same repository as the savepoints, as an increment over
// them, and commits its own record in the one savepoint store.
func TestCDCBackend_RevertsFromTheSharedRepository(t *testing.T) {
	t.Parallel()

	// Arrange
	env := newCDCEnv(t, composeconfig.CDCBackend{
		RestoreMode: composeconfig.RestoreModeWipe,
		Overwrite:   composeconfig.OverwriteIfChanged,
		Image:       composeconfig.DefaultResticImage,
	})
	savepoint, err := env.svc.CreateSavepoint(env.ctx, model.CreateSavepointRequest{Name: "sp"})
	require.NoError(t, err)

	// The state the safety snapshot will have to bring back.
	env.mutate(t, env.volumes[0])
	preRollback := env.hashAll(t)

	// The compose project never comes up healthy after the restore, which is a failed
	// rollback however clean the restore was.
	env.compose.failNextUp = errors.New("unhealthy")

	// Act
	_, err = env.svc.Rollback(env.ctx, model.RollbackRequest{ID: &savepoint.ID})

	// Assert
	require.Error(t, err)
	assert.Contains(t, err.Error(), "rollback failed")
	assert.Equal(t, preRollback, env.hashAll(t),
		"the revert must put back exactly what the safety snapshot captured")
	assert.Contains(t, err.Error(), "reverted to the pre-rollback state")

	// A successful revert leaves the backup committed, listed under the flag; a listing without
	// it shows the savepoint alone, untouched.
	committed, err := env.svc.ListSavepoints(env.ctx, model.ListRequest{IncludeSafetySnapshots: true})
	require.NoError(t, err)
	require.Len(t, committed, 2)
	assert.Equal(t, savepoint.ID, committed[1].ID)
	assert.True(t, committed[0].IsSafetySnapshot(), "newest first")
	assert.Equal(t, []string{"heartbeat.json", "project.yaml", "savepoint.json"},
		objectNames(t, env.composeProjectStore, savepoint.ID.String()))
	assert.ElementsMatch(t, []string{savepoint.ID.String(), committed[0].ID.String(), cdc.NamespaceRepos},
		dirNames(t, env.composeProjectStore), "beside the two savepoint directories, only the repositories")
}

// A cloned session carries every cdc repository with it and restores through its own restic
// server; the source's repository is left as it was.
func TestCDCBackend_RollbackInAClonedSession(t *testing.T) {
	t.Parallel()

	// Arrange
	env := newCDCEnv(t, composeconfig.CDCBackend{
		RestoreMode: composeconfig.RestoreModeWipe,
		Overwrite:   composeconfig.OverwriteIfChanged,
		Image:       composeconfig.DefaultResticImage,
	})
	before := env.hashAll(t)
	savepoint, err := env.svc.CreateSavepoint(env.ctx, model.CreateSavepointRequest{Name: "sp"})
	require.NoError(t, err)
	sourceRepo := objectNames(t, env.composeProjectStore, cdc.NamespaceRepos)
	arcaveProjectStore := env.arcaveProjectStore(t)
	sessions := session.New(session.Deps{
		Sessions:         sessionrepo.New(arcaveProjectStore),
		Locker:           lock.New(env.projectRoot),
		Store:            arcaveProjectStore,
		NewSession:       newProviderSession(arcaveProjectStore),
		NewSessionLocker: newSessionLockerFactory(arcaveProjectStore),
		WriteAdmission:   newPlainAdmission(arcaveProjectStore),
	})
	clone, err := sessions.CreateSession(env.ctx, model.CreateSessionRequest{Name: "feat", From: "default"})
	require.NoError(t, err)
	cloneSvc, cloneStore := env.serviceIn(t, clone.ID)
	env.mutate(t, env.volumes[0])

	// Act
	_, err = cloneSvc.Rollback(env.ctx, model.RollbackRequest{ID: &savepoint.ID})

	// Assert
	require.NoError(t, err)
	assert.Equal(t, before, env.hashAll(t), "the clone restores the savepoint's data")
	for _, stat := range detailOf(t, savepoint).Stats {
		snapshot := cdc.NamespaceRepos + "/" + stat.Volume.ObjectID + "/snapshots/" + resticPayload(t, stat).SnapshotObjectID
		exists, err := cloneStore.Exists(env.ctx, snapshot)
		require.NoError(t, err)
		assert.True(t, exists, "the clone holds %s", snapshot)
	}
	assert.Equal(t, sourceRepo, objectNames(t, env.composeProjectStore, cdc.NamespaceRepos),
		"the rollback wrote into the clone's repository, never the source's")
}

// cdcEnv is one wired arcave over a live daemon, plus the volumes it captures.
type cdcEnv struct {
	ctx                 context.Context
	svc                 *core.Service
	compose             *stubComposeRunner
	logs                *syncBuffer
	engine              *dockerclient.Engine
	composeProjectStore storages.Storager
	volumes             []cdcVolume

	// What serviceIn wires another session's service from.
	arcaveProject  string
	composeProject string
	inflight       compose.InflightMarkers
	projectRoot    string
	storageCfg     config.Storage
	cdcCfg         composeconfig.CDCBackend
	hostNetwork    bool
	containerHost  string
}

// cdcVolume is one docker volume and the labelled container that mounts it.
type cdcVolume struct {
	name    string
	service string
	target  string
}

// newCDCEnv builds the project, the daemon objects and the wiring, and returns
// the service every test in this file drives.
func newCDCEnv(t *testing.T, cdcCfg composeconfig.CDCBackend) *cdcEnv {
	t.Helper()

	cli := daemontest.NewClient(t)
	suffix := daemontest.RandomSuffix(t)
	composeProject := cdcProject + "-" + suffix
	volumes := []cdcVolume{
		{name: cdcProject + "-pgdata-" + suffix, service: "db", target: "/var/lib/postgresql/data"},
		{name: cdcProject + "-assets-" + suffix, service: "app", target: "/srv/assets"},
	}

	engine := dockerclient.NewEngine(cli)
	hostNetwork, containerHost := cdcTransport(t, engine)
	for _, v := range volumes {
		createVolume(t, cli, v.name)
		// fill first: its RunOneShot pulls busybox, which the raw create below
		// requires to be present already.
		fill(t, engine, v.name)
		createLabelledContainer(t, cli, composeProject, v.service, v)
	}

	logs := &syncBuffer{}
	arcaveProject := cdcArcaveProject + "-" + suffix
	env := &cdcEnv{
		ctx:     zerolog.New(logs).Level(zerolog.InfoLevel).WithContext(context.Background()),
		compose: &stubComposeRunner{},
		logs:    logs,
		engine:  engine,
		volumes: volumes,

		arcaveProject:  arcaveProject,
		composeProject: composeProject,
		inflight:       openInflightMarkers(t, arcaveProject, composeProject),
		projectRoot:    t.TempDir(),
		storageCfg: config.Storage{
			Type:      config.StorageTypeDirectory,
			Directory: &config.DirectoryStorage{Path: filepath.Join(".arcave", "storage")},
		},
		cdcCfg:        cdcCfg,
		hostNetwork:   hostNetwork,
		containerHost: containerHost,
	}
	seedDefault(t, env.arcaveProjectStore(t))
	env.svc, env.composeProjectStore = env.serviceIn(t, defaultSessionID)
	return env
}

// openTransport serves resticRoot over the env's backends.cdc.transport — stdio
// unless it names tcp, which starts a restic server for the test.
func (e *cdcEnv) openTransport(t *testing.T, resticRoot storages.Storager) cdc.Transport {
	t.Helper()

	opened, err := openTestTransport(e.ctx, e.cdcCfg.Transport, resticRoot, e.hostNetwork, e.containerHost)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, opened.stop()) })
	return opened.transport
}

// testTransport is a transport opened over a repository tree, with its stop.
type testTransport struct {
	transport cdc.Transport
	// stop shuts the tcp server down; a no-op under stdio.
	stop func() error
}

// openTestTransport serves resticRoot over transport: a copy of the compose provider's
// openCDCTransport, private to its root.
func openTestTransport(
	ctx context.Context, transport string, resticRoot storages.Storager, hostNetwork bool, containerHost string,
) (testTransport, error) {
	if transport != composeconfig.CDCTransportTCP {
		return testTransport{
			transport: cdc.StdioTransport{Server: rest.NewConnServer(ctx, repo.NewResolver(resticRoot))},
			stop:      func() error { return nil },
		}, nil
	}
	server := rest.NewEcho(ctx, repo.NewResolver(resticRoot))
	port, err := rest.Serve(server, "")
	if err != nil {
		return testTransport{}, err
	}
	return testTransport{
		transport: cdc.TCPTransport{
			RepoURLBase: rest.RepositoryURLBase("", containerHost, port),
			HostNetwork: hostNetwork,
		},
		stop: server.Close,
	}, nil
}

// serviceIn wires the service for session the way the DI root does, over its own transport.
func (e *cdcEnv) serviceIn(t *testing.T, session model.SessionID) (*core.Service, storages.Storager) {
	t.Helper()

	// The store, exactly as the DI root builds it: one tree per compose project inside the
	// session — savepoints, a rollback's undo and the cdc repositories alike. The
	// arcave project is named apart from the compose project, so an assertion on the tree shows
	// both levels rather than one name standing in for two.
	composeProjectStore, err := storefactory.New(t.Context(), e.storageCfg, e.projectRoot, slog.New(slog.DiscardHandler), model.ArcaveProjectName(e.arcaveProject), session, model.DockerComposeProjectName(e.composeProject))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, composeProjectStore.Close()) })

	resticRoot, err := composeProjectStore.SubStorage(cdc.NamespaceRepos, true)
	require.NoError(t, err)
	transport := e.openTransport(t, resticRoot)

	registry, err := volumebackend.NewRegistry(cdc.NewFactory(cdc.Dependencies{
		Runner:         e.engine,
		Transport:      transport,
		RepositoryRoot: resticRoot,
		Options: cdc.Options{
			Image:       e.cdcCfg.Image,
			Incremental: e.cdcCfg.RestoreMode == composeconfig.RestoreModeIncremental,
			Overwrite:   e.cdcCfg.Overwrite,
		},
	}))
	require.NoError(t, err)

	spec := stubAssembler{project: &types.Project{Name: e.composeProject}}
	repo := sprepo.New(composeProjectStore)
	svc := core.New(core.Deps{
		Savepoints:           compose.NewStoreSavepoints(composeProjectStore),
		Store:                composeProjectStore,
		ArcaveProject:        model.ArcaveProjectName(e.arcaveProject),
		SessionLocker:        newSessionLocker(t, e.arcaveProjectStore(t), session),
		WriteAdmission:       newPlainAdmission(e.arcaveProjectStore(t)),
		ProjectLocker:        lock.New(e.projectRoot),
		Inflight:             e.inflight,
		Head:                 openHeadMarkers(t, e.composeProject),
		ComposeProjectLocker: openComposeProjectLocker(t, e.arcaveProject, e.composeProject, composelock.DefaultTiming),
		Session:              session,
		ComposeProject:       model.DockerComposeProjectName(e.composeProject),
		Sessions:             sessionrepo.New(e.arcaveProjectStore(t)),
		Workload: workload.New(workload.Deps{
			SavepointRepo:    repo,
			ComposeRunner:    e.compose,
			Store:            composeProjectStore,
			ProjectAssembler: spec,
			SpecCodec:        spec,
			BackendRegistry:  registry,
			CaptureDefaults:  newCaptureDefaults(composeconfig.SnapshotBackendCDC),
			ComposeReader:    stubInspector{result: introspectionOf(e.composeProject, e.volumes)},
			Daemon:           stubDaemon{MockDaemon: &composetest.MockDaemon{}},
		}),
	})
	return svc, composeProjectStore
}

// newCaptureDefaults are the capture defaults the provider's root builds from a config that names
// only the volume backend: every kind captured, layers deduplicated.
func newCaptureDefaults(volumeBackend composeconfig.SnapshotBackendKind) capturepolicy.CaptureDefaults {
	return capturepolicy.CaptureDefaults{
		VolumeBackend:        volumeBackend,
		WritableLayerBackend: composeconfig.ImageBackendDedupCopy,
		HookTimeout:          composeconfig.DefaultHookTimeout,
		HookOnError:          composeconfig.HookOnErrorFail,
		Mode:                 composeconfig.CaptureModeStop,
		SavepointCapture: capturepolicy.SavepointCaptureSettings{
			WritableLayers:   true,
			Images:           true,
			NamedVolumes:     true,
			BindVolumes:      true,
			AnonymousVolumes: true,
		},
	}
}

// arcaveProjectStore is the store the session records live in.
func (e *cdcEnv) arcaveProjectStore(t *testing.T) storages.Storager {
	t.Helper()

	root, err := storefactory.Root(t.Context(), e.storageCfg, e.projectRoot, slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, root.Close()) })
	store, err := storefactory.ArcaveProject(root, model.ArcaveProjectName(e.arcaveProject))
	require.NoError(t, err)
	return store
}

// syncBuffer collects the run's log. The restic server serves its requests
// concurrently, so a bare bytes.Buffer would be written from several goroutines at
// once — zerolog synchronises nothing on the writer's behalf.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// hashAll is a sorted sha256 listing of every file in every volume — the thing
// a rollback has to reproduce exactly.
func (e *cdcEnv) hashAll(t *testing.T) map[string]string {
	t.Helper()

	sums := make(map[string]string, len(e.volumes))
	for _, v := range e.volumes {
		out := composetest.Busybox(t, e.engine, v.name, "find /data -type f -exec sha256sum {} + | sort")
		require.NotEmpty(t, out, "volume %s must hold files to hash", v.name)
		sums[v.name] = out
	}
	return sums
}

// mutate overwrites mutateKiB in the middle of a volume's blob, leaving its size
// alone — the shape of a schema migration, not of a rewrite.
func (e *cdcEnv) mutate(t *testing.T, v cdcVolume) {
	t.Helper()

	composetest.Busybox(t, e.engine, v.name, fmt.Sprintf(
		"dd if=/dev/urandom of=/data/blob bs=1k count=%d seek=%d conv=notrunc", mutateKiB, blobKiB/3))
}

// introspectionOf is what the compose inspector would report for the volumes
// this test created by hand in composeProject.
func introspectionOf(composeProject string, volumes []cdcVolume) composemodel.IntrospectionResult {
	named := make([]composemodel.NamedVolume, 0, len(volumes))
	services := make([]composemodel.Service, 0, len(volumes))
	for _, v := range volumes {
		named = append(named, composemodel.NamedVolume{
			Key:    v.service,
			Name:   v.name,
			UsedBy: []composemodel.ServiceReference{{Service: v.service, Target: v.target}},
		})
		services = append(services, composemodel.Service{Name: v.service, Image: daemontest.BusyboxImage})
	}
	return composemodel.IntrospectionResult{Project: composemodel.Project{
		Name:     composeProject,
		Services: services,
		Volumes:  named,
	}}
}

// resticPayload reads a stat's payload, the map a record decodes it to, as the cdc backend's.
func resticPayload(t *testing.T, stat composemodel.SnapshotStat) cdc.Payload {
	t.Helper()

	encoded, err := json.Marshal(stat.Payload)
	require.NoError(t, err)
	var payload cdc.Payload
	require.NoErrorf(t, json.Unmarshal(encoded, &payload), "stat for %s carries no cdc payload", stat.Volume.ObjectID)
	return payload
}

func totalDataAdded(t *testing.T, record model.Savepoint) int64 {
	t.Helper()

	var total int64
	for _, stat := range detailOf(t, record).Stats {
		total += stat.StoredBytes
	}
	return total
}

// stubComposeRunner stands in for the compose project's lifecycle: this test keeps its
// containers created and stopped throughout, which is the state a real run
// captures in anyway.
type stubComposeRunner struct {
	// failNextUp is consumed by the next restart and cleared, so the revert's own
	// restart still succeeds — otherwise the test would be asserting on a failed
	// revert, which is a different path.
	failNextUp error
}

func (s *stubComposeRunner) Stop(context.Context, *types.Project) ([]string, error) {
	return nil, nil
}

func (s *stubComposeRunner) StopServices(context.Context, *types.Project, []string) ([]string, error) {
	return nil, nil
}

func (s *stubComposeRunner) Down(context.Context, *types.Project) error { return nil }

func (s *stubComposeRunner) DownWithVolumes(context.Context, string) error { return nil }

func (s *stubComposeRunner) Create(context.Context, *types.Project, []string) error { return nil }

func (s *stubComposeRunner) Start(context.Context, *types.Project, time.Duration) error {
	if err := s.failNextUp; err != nil {
		s.failNextUp = nil
		return err
	}
	return nil
}

// stubAssembler is the assembler and the codec both: this test never starts or rebuilds
// the compose project, so the spec only names the project and its artifact is opaque.
type stubAssembler struct{ project *types.Project }

func (s stubAssembler) Assemble(context.Context, composemodel.IntrospectionResult) (*types.Project, error) {
	return s.project, nil
}

func (s stubAssembler) Marshal(*types.Project) ([]byte, error) {
	return []byte("name: " + s.project.Name + "\n"), nil
}

func (s stubAssembler) Parse(context.Context, []byte) (*types.Project, error) {
	return s.project, nil
}

// stubDaemon removes no volume, these fixtures mounting named volumes only; any other call to the
// engine fails as unexpected.
type stubDaemon struct {
	*composetest.MockDaemon
}

func (stubDaemon) RemoveVolume(context.Context, string) error { return nil }

// stubInspector reports the project this test built by hand, keeping compose
// file resolution out of a test about the backend.
type stubInspector struct {
	result composemodel.IntrospectionResult
}

func (s stubInspector) Introspect(context.Context) (composemodel.IntrospectionResult, error) {
	return s.result, nil
}

func (s stubInspector) ReadResources(context.Context) (composemodel.ComposeProjectResources, error) {
	return composemodel.ComposeProjectResources{}, nil
}

// cdcTransport resolves how this daemon's containers reach the test's restic
// server, exactly as the provider's root auto mode does.
// ARCAVE_TEST_NETWORK_MODE (host, bridge) and ARCAVE_TEST_CONTAINER_HOST override
// it, as network_mode and container_host do the binary's.
func cdcTransport(t *testing.T, engine *dockerclient.Engine) (hostNetwork bool, containerHost string) {
	t.Helper()

	containerHost = cmp.Or(os.Getenv("ARCAVE_TEST_CONTAINER_HOST"), "host.docker.internal")
	switch os.Getenv("ARCAVE_TEST_NETWORK_MODE") {
	case "host":
		return true, "127.0.0.1"
	case "bridge":
		return false, containerHost
	}
	shared, err := engine.HostLoopbackShared(context.Background())
	require.NoError(t, err)
	if shared {
		return true, "127.0.0.1"
	}
	return false, containerHost
}

// createVolume makes an empty named volume, removed with the test.
func createVolume(t *testing.T, cli *client.Client, name string) {
	t.Helper()

	_, err := cli.VolumeCreate(context.Background(), client.VolumeCreateOptions{Name: name})
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = cli.VolumeRemove(context.Background(), name, client.VolumeRemoveOptions{Force: true}) })
}

// createLabelledContainer creates — never starts — a container carrying
// compose's own labels for composeProject and mounting v, which is how arcave locates a volume's
// mount. Compose does not add those labels when it is called as a library
// either; arcave stamps them itself.
func createLabelledContainer(t *testing.T, cli *client.Client, composeProject, service string, v cdcVolume) {
	t.Helper()

	created, err := cli.ContainerCreate(context.Background(), client.ContainerCreateOptions{
		Config: &container.Config{
			Image: daemontest.BusyboxImage,
			Cmd:   []string{"sh", "-c", "sleep 3600"},
			Labels: map[string]string{
				"com.docker.compose.project": composeProject,
				"com.docker.compose.service": service,
			},
		},
		HostConfig: &container.HostConfig{Binds: []string{v.name + ":" + v.target}},
		Name:       v.name + "-holder",
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = cli.ContainerRemove(context.Background(), created.ID, client.ContainerRemoveOptions{Force: true})
	})
}

// fill seeds a volume with random bytes in more than one shape, so more than one
// kind of entry crosses the boundary.
func fill(t *testing.T, engine *dockerclient.Engine, vol string) {
	t.Helper()

	composetest.Busybox(t, engine, vol, fmt.Sprintf(
		"dd if=/dev/urandom of=/data/blob bs=1k count=%d "+
			"&& mkdir -p /data/nested && dd if=/dev/urandom of=/data/nested/inner bs=1k count=64 "+
			"&& dd if=/dev/urandom of=/data/small bs=1k count=4", blobKiB))
}

// objectNames lists the tree under prefix, relative to it.
func objectNames(t *testing.T, store storages.Storager, prefix string) []string {
	t.Helper()

	objects, err := store.List(context.Background(), prefix)
	require.NoError(t, err)
	names := make([]string, 0, len(objects))
	for _, obj := range objects {
		names = append(names, obj.Name)
	}
	return names
}

// dirNames lists a store's immediate sub-directories — for the compose project root, the
// savepoint directories plus the reserved neighbour cdc keeps its repositories
// in.
func dirNames(t *testing.T, store storages.Storager) []string {
	t.Helper()

	_, dirs, err := store.ListDir(context.Background())
	require.NoError(t, err)
	names := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		names = append(names, dir.Dirname())
	}
	return names
}

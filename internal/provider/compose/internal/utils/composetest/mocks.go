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

package composetest

import (
	"context"
	"slices"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/greenmaskio/storages"
	"github.com/stretchr/testify/mock"

	"github.com/greenmaskio/arcave/internal/model"
	composeconfig "github.com/greenmaskio/arcave/internal/provider/compose/config"
	composemodel "github.com/greenmaskio/arcave/internal/provider/compose/internal/model"
)

// Every mock forwards all of its seam's arguments to Called, ctx included;
// tests match ctx with mock.Anything unless they assert on it.

const DemoVolumeName = "demo_db"

var (
	DemoSpec      = &types.Project{Name: "demo"}
	DemoSpecBytes = []byte("name: demo\n")
)

// DemoVolume is the unit, in the form the mock tests address it by.
func DemoVolume() composemodel.Volume {
	return composemodel.Volume{
		ObjectID: "volume-named-" + DemoVolumeName,
		Backend:  composeconfig.SnapshotBackendFullCopy,
		Named:    &composemodel.VolumePropertiesNamed{VolumeName: DemoVolumeName},
	}
}

// MockInspector doubles composeIntrospector.
type MockInspector struct{ mock.Mock }

func (m *MockInspector) Introspect(ctx context.Context) (composemodel.IntrospectionResult, error) {
	args := m.Called(ctx)
	introspection, _ := args.Get(0).(composemodel.IntrospectionResult)
	return introspection, args.Error(1)
}

func (m *MockInspector) ReadResources(ctx context.Context) (composemodel.ComposeProjectResources, error) {
	args := m.Called(ctx)
	resources, _ := args.Get(0).(composemodel.ComposeProjectResources)
	return resources, args.Error(1)
}

// ResourcesOfVolumes is what the narrow read reports of introspection's owned volumes, sorted.
func ResourcesOfVolumes(introspection composemodel.IntrospectionResult) composemodel.ComposeProjectResources {
	var names []string
	for _, v := range introspection.Project.Volumes {
		if !v.External {
			names = append(names, v.Name)
		}
	}
	slices.Sort(names)
	return composemodel.ComposeProjectResources{Volumes: names}
}

// MockDaemon doubles the engine a workload reaches past compose: the pause and the exec of a
// hold, the image lookup of a prepare, and what a deploy resumes, rebuilds, reads and removes.
type MockDaemon struct{ mock.Mock }

func (m *MockDaemon) PauseContainers(ctx context.Context, ids []string) error {
	return m.Called(ctx, ids).Error(0)
}

func (m *MockDaemon) UnpauseContainers(ctx context.Context, ids []string) error {
	return m.Called(ctx, ids).Error(0)
}

func (m *MockDaemon) AwaitHealthProbes(ctx context.Context, ids []string) error {
	return m.Called(ctx, ids).Error(0)
}

func (m *MockDaemon) ExecInContainer(
	ctx context.Context, id string, spec composemodel.ExecSpec,
) (composemodel.ExecResult, error) {
	args := m.Called(ctx, id, spec)
	result, _ := args.Get(0).(composemodel.ExecResult)
	return result, args.Error(1)
}

func (m *MockDaemon) RecreateWithImage(
	ctx context.Context, containerID string, as composemodel.ReplicaIdentity, imageRef string,
) (string, error) {
	args := m.Called(ctx, containerID, as, imageRef)
	return args.String(0), args.Error(1)
}

func (m *MockDaemon) ImageRefExists(ctx context.Context, ref string) (bool, error) {
	args := m.Called(ctx, ref)
	return args.Bool(0), args.Error(1)
}

func (m *MockDaemon) ImageRefID(ctx context.Context, ref string) (composemodel.ImageDigestID, bool, error) {
	args := m.Called(ctx, ref)
	return args.Get(0).(composemodel.ImageDigestID), args.Bool(1), args.Error(2)
}

func (m *MockDaemon) TagImage(ctx context.Context, imageID composemodel.ImageDigestID, ref string) error {
	return m.Called(ctx, imageID, ref).Error(0)
}

func (m *MockDaemon) ReadNetworkContainers(ctx context.Context, name string) ([]string, error) {
	args := m.Called(ctx, name)
	return args.Get(0).([]string), args.Error(1)
}

func (m *MockDaemon) RemoveVolume(ctx context.Context, name string) error {
	return m.Called(ctx, name).Error(0)
}

func (m *MockDaemon) RemoveContainer(ctx context.Context, name string) error {
	return m.Called(ctx, name).Error(0)
}

func (m *MockDaemon) RemoveNetwork(ctx context.Context, name string) error {
	return m.Called(ctx, name).Error(0)
}

func (m *MockDaemon) ListLayerImages(ctx context.Context) ([]composemodel.TaggedImage, error) {
	args := m.Called(ctx)
	images, _ := args.Get(0).([]composemodel.TaggedImage)
	return images, args.Error(1)
}

func (m *MockDaemon) RemoveImageRef(ctx context.Context, ref model.ImageRef) error {
	return m.Called(ctx, ref).Error(0)
}

type MockAssembler struct{ mock.Mock }

func (m *MockAssembler) Assemble(ctx context.Context, introspection composemodel.IntrospectionResult) (*types.Project, error) {
	args := m.Called(ctx, introspection)
	project, _ := args.Get(0).(*types.Project)
	return project, args.Error(1)
}

type MockCodec struct{ mock.Mock }

func (m *MockCodec) Marshal(project *types.Project) ([]byte, error) {
	args := m.Called(project)
	spec, _ := args.Get(0).([]byte)
	return spec, args.Error(1)
}

func (m *MockCodec) Parse(ctx context.Context, spec []byte) (*types.Project, error) {
	args := m.Called(ctx, spec)
	project, _ := args.Get(0).(*types.Project)
	return project, args.Error(1)
}

type MockRegistry struct{ mock.Mock }

func (m *MockRegistry) New(spec composemodel.BackendSpec) (composemodel.VolumeSnapshotBackend, error) {
	args := m.Called(spec)
	backend, _ := args.Get(0).(composemodel.VolumeSnapshotBackend)
	return backend, args.Error(1)
}

// MatchSpec matches a backend built for objectID over store.
func MatchSpec(store storages.Storager, objectID string) any {
	return mock.MatchedBy(func(spec composemodel.BackendSpec) bool {
		return spec.Store == store && spec.Volume.ObjectID == objectID
	})
}

// ExpectSpecCommit declares the artifact a capture writes before its record, under an id
// off the clock that passes the gate.
func ExpectSpecCommit(repo *MockSavepointRepo) *mock.Call {
	validID := mock.MatchedBy(func(id model.SavepointID) bool { return id.Validate() == nil })
	return repo.On("SaveSpec", mock.Anything, validID, DemoSpecBytes).Return(nil).Once()
}

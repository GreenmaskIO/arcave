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

package eraser

import (
	"context"

	"github.com/greenmaskio/storages"
	"github.com/stretchr/testify/mock"

	"github.com/greenmaskio/arcave/internal/model"
	composemodel "github.com/greenmaskio/arcave/internal/provider/compose/internal/model"
)

type mockPrunerOpener struct{ mock.Mock }

func (m *mockPrunerOpener) Open(ctx context.Context, store storages.Navigator) (Pruner, error) {
	args := m.Called(ctx, store)
	pruner, _ := args.Get(0).(Pruner)
	return pruner, args.Error(1)
}

type mockPruner struct{ mock.Mock }

func (m *mockPruner) Forget(ctx context.Context, objectID string, ids []string) (*int64, error) {
	args := m.Called(ctx, objectID, ids)
	freed, _ := args.Get(0).(*int64)
	return freed, args.Error(1)
}

func (m *mockPruner) Close(ctx context.Context) {
	m.Called(ctx)
}

type mockTagDaemon struct{ mock.Mock }

func (m *mockTagDaemon) ListLayerImages(ctx context.Context) ([]composemodel.TaggedImage, error) {
	args := m.Called(ctx)
	tagged, _ := args.Get(0).([]composemodel.TaggedImage)
	return tagged, args.Error(1)
}

func (m *mockTagDaemon) ListContainerImages(ctx context.Context) ([]composemodel.ContainerImage, error) {
	args := m.Called(ctx)
	containers, _ := args.Get(0).([]composemodel.ContainerImage)
	return containers, args.Error(1)
}

func (m *mockTagDaemon) RemoveImageRef(ctx context.Context, ref model.ImageRef) error {
	return m.Called(ctx, ref).Error(0)
}

// mockComposeProjectLocker doubles the compose projects' lockers on the daemon; Lock hands out the
// *mockGrantedComposeProjectLock it returns, with the caller's context.
type mockComposeProjectLocker struct{ mock.Mock }

func (m *mockComposeProjectLocker) Lock(
	ctx context.Context, composeProject model.DockerComposeProjectName, operation model.ComposeProjectLockOperation,
) (context.Context, model.GrantedComposeProjectLock, error) {
	args := m.Called(ctx, composeProject, operation)
	if err := args.Error(1); err != nil {
		return nil, nil, err
	}
	return ctx, args.Get(0).(*mockGrantedComposeProjectLock), nil
}

// lockerOf is the model.ComposeProjectLocker of composeProject over m.
func (m *mockComposeProjectLocker) lockerOf(composeProject model.DockerComposeProjectName) model.ComposeProjectLocker {
	return boundComposeProjectLocker{
		locker:         m,
		composeProject: composeProject,
	}
}

// boundComposeProjectLocker locks one compose project through a mockComposeProjectLocker.
type boundComposeProjectLocker struct {
	locker         *mockComposeProjectLocker
	composeProject model.DockerComposeProjectName
}

func (m boundComposeProjectLocker) Lock(
	ctx context.Context, operation model.ComposeProjectLockOperation,
) (context.Context, model.GrantedComposeProjectLock, error) {
	return m.locker.Lock(ctx, m.composeProject, operation)
}

// mockGrantedComposeProjectLock doubles model.GrantedComposeProjectLock.
type mockGrantedComposeProjectLock struct{ mock.Mock }

func (m *mockGrantedComposeProjectLock) Unlock(ctx context.Context) error {
	return m.Called(ctx).Error(0)
}

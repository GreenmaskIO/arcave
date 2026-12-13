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

package compose

import (
	"context"
	"errors"
	"testing"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/greenmaskio/arcave/internal/model"
)

// The lock removes the one-shot containers of its own compose project, found by their label, and
// only then hands the workflow its context; a removal the daemon refuses releases the lock.
func TestSweepingComposeProjectLocker_Lock(t *testing.T) {
	refused := errors.New("daemon refused")
	ownOneShots := client.ContainerListOptions{
		All:     true,
		Filters: make(client.Filters).Add("label", "io.arcave.oneshot.compose-project=demo"),
	}
	// onLockCtx is the lock's context: the sweep runs under the lock it follows.
	onLockCtx := mock.MatchedBy(func(ctx context.Context) bool { return ctx.Value(lockCtxKey{}) == "locked" })
	left := []container.Summary{{ID: "restic-1", Image: "restic/restic:0.19.1"}, {ID: "holder-1", Image: "busybox"}}

	tests := []struct {
		name    string
		arrange func(lock *mock.Call, daemon *mockOneShotDaemon, granted *mockGrantedLock)
		lockErr error
		wantErr error
	}{
		{
			name: "every one-shot of the compose project goes",
			arrange: func(lock *mock.Call, daemon *mockOneShotDaemon, _ *mockGrantedLock) {
				mock.InOrder(
					lock,
					daemon.On("ContainerList", onLockCtx, ownOneShots).Return(left, nil).Once(),
					daemon.On("ContainerRemove", onLockCtx, "restic-1", client.ContainerRemoveOptions{Force: true}).
						Return(nil).Once(),
					daemon.On("ContainerRemove", onLockCtx, "holder-1", client.ContainerRemoveOptions{Force: true}).
						Return(nil).Once(),
				)
			},
		},
		{
			name: "one the daemon removed meanwhile is no failure",
			arrange: func(lock *mock.Call, daemon *mockOneShotDaemon, _ *mockGrantedLock) {
				mock.InOrder(
					lock,
					daemon.On("ContainerList", onLockCtx, ownOneShots).Return(left[:1], nil).Once(),
					daemon.On("ContainerRemove", onLockCtx, "restic-1", client.ContainerRemoveOptions{Force: true}).
						Return(cerrdefs.ErrNotFound).Once(),
				)
			},
		},
		{
			name: "a listing the daemon refuses releases the lock",
			arrange: func(lock *mock.Call, daemon *mockOneShotDaemon, granted *mockGrantedLock) {
				mock.InOrder(
					lock,
					daemon.On("ContainerList", onLockCtx, ownOneShots).Return([]container.Summary(nil), refused).Once(),
					granted.On("Unlock", mock.Anything).Return(nil).Once(),
				)
			},
			wantErr: refused,
		},
		{
			name: "a removal the daemon refuses releases the lock",
			arrange: func(lock *mock.Call, daemon *mockOneShotDaemon, granted *mockGrantedLock) {
				mock.InOrder(
					lock,
					daemon.On("ContainerList", onLockCtx, ownOneShots).Return(left[:1], nil).Once(),
					daemon.On("ContainerRemove", onLockCtx, "restic-1", client.ContainerRemoveOptions{Force: true}).
						Return(refused).Once(),
					granted.On("Unlock", mock.Anything).Return(nil).Once(),
				)
			},
			wantErr: refused,
		},
		{
			name:    "a lock not taken touches no container",
			arrange: func(*mock.Call, *mockOneShotDaemon, *mockGrantedLock) {},
			lockErr: model.ErrComposeProjectLocked,
			wantErr: model.ErrComposeProjectLocked,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			daemon := &mockOneShotDaemon{}
			granted := &mockGrantedLock{}
			locker := &mockLocker{}
			lockCtx := context.WithValue(context.Background(), lockCtxKey{}, "locked")
			lock := locker.On("Lock", mock.Anything, model.ComposeProjectLockOperationRollback).
				Return(lockCtx, granted, nil).Once()
			if tt.lockErr != nil {
				lock.Return(nil, nil, tt.lockErr)
			}
			tt.arrange(lock, daemon, granted)
			s := newSweepingComposeProjectLocker(locker, daemon, "demo")

			// Act
			gotCtx, gotLock, err := s.Lock(context.Background(), model.ComposeProjectLockOperationRollback)

			// Assert
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				assert.Nil(t, gotCtx)
				assert.Nil(t, gotLock)
			} else {
				require.NoError(t, err)
				assert.Equal(t, lockCtx, gotCtx)
				assert.Equal(t, granted, gotLock)
			}
			locker.AssertExpectations(t)
			daemon.AssertExpectations(t)
			granted.AssertExpectations(t)
		})
	}
}

type lockCtxKey struct{}

// mockLocker is a test double for the daemon lock the provider's locker wraps.
type mockLocker struct {
	mock.Mock
}

func (m *mockLocker) Lock(
	ctx context.Context, operation model.ComposeProjectLockOperation,
) (context.Context, model.GrantedComposeProjectLock, error) {
	args := m.Called(ctx, operation)
	lockCtx, _ := args.Get(0).(context.Context)
	granted, _ := args.Get(1).(model.GrantedComposeProjectLock)
	return lockCtx, granted, args.Error(2)
}

// mockGrantedLock is a test double for a lock the daemon granted.
type mockGrantedLock struct {
	mock.Mock
}

func (m *mockGrantedLock) Unlock(ctx context.Context) error {
	return m.Called(ctx).Error(0)
}

// mockOneShotDaemon is a test double for the daemon the one-shot containers are removed from.
type mockOneShotDaemon struct {
	mock.Mock
}

func (m *mockOneShotDaemon) ContainerList(ctx context.Context, options client.ContainerListOptions) (client.ContainerListResult, error) {
	args := m.Called(ctx, options)
	return client.ContainerListResult{Items: args.Get(0).([]container.Summary)}, args.Error(1)
}

func (m *mockOneShotDaemon) ContainerRemove(ctx context.Context, containerID string, options client.ContainerRemoveOptions) (client.ContainerRemoveResult, error) {
	return client.ContainerRemoveResult{}, m.Called(ctx, containerID, options).Error(0)
}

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

package core

import (
	"context"
	"errors"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/greenmaskio/arcave/internal/model"
)

// expectComposeProjectLock declares the compose project's lock on the daemon taken for operation;
// its unlock is the caller's to expect.
func expectComposeProjectLock(
	operation model.ComposeProjectLockOperation,
) (*mockComposeProjectLocker, *mockGrantedComposeProjectLock, *mock.Call) {
	locker := &mockComposeProjectLocker{}
	composeProjectLock := &mockGrantedComposeProjectLock{}
	lock := locker.On("Lock", mock.Anything, operation).
		Return(composeProjectLock, nil).Once()
	return locker, composeProjectLock, lock
}

// A down takes the compose project's lock on the daemon after the flock, reads the marker under it
// and unlocks it before the flock is released.
func TestDownService_Down_UnderTheComposeProjectLock(t *testing.T) {
	// Arrange
	errMarker := errors.New("marker unreadable")
	locker := &mockLocker{}
	composeProjectLocker, composeProjectLock, lock := expectComposeProjectLock(model.ComposeProjectLockOperationDown)
	stages := newMockStages(false)
	inflight := &mockInflight{}
	mock.InOrder(
		locker.On("Acquire", mock.Anything).Return(nil).Once(),
		lock,
		inflight.On("Get", mock.Anything).Return(nil, false, errMarker).Once(),
		composeProjectLock.On("Unlock", mock.Anything).Return(nil).Once(),
		locker.On("Release").Return(nil).Once(),
	)
	svc := NewDownService(DownDeps{
		Session:              defaultSessionID,
		Sessions:             defaultSessions{},
		ProjectLocker:        locker,
		ComposeProjectLocker: composeProjectLocker,
		Inflight:             inflight, Head: &fakeHead{},
		ArcaveProject:  demoArcaveProject,
		ComposeProject: demoProject,
		Workload:       &stages.workload,
	})

	// Act
	_, err := svc.Down(zerolog.Nop().WithContext(context.Background()), model.DownRequest{Force: true})

	// Assert
	require.ErrorIs(t, err, errMarker)
	locker.AssertExpectations(t)
	composeProjectLocker.AssertExpectations(t)
	composeProjectLock.AssertExpectations(t)
	inflight.AssertExpectations(t)
	stages.AssertExpectations(t)
}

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
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/greenmaskio/arcave/internal/model"
	"github.com/greenmaskio/arcave/internal/provider"
)

var errHead = errors.New("daemon unreachable")

// newStandingHead is the head marker arcaveProject wrote over savepoint.
func newStandingHead(arcaveProject model.ArcaveProjectName, savepoint model.Savepoint) model.HeadMarker {
	return model.HeadMarker{
		ArcaveProject:  arcaveProject,
		ComposeProject: demoProject,
		Session:        defaultSessionRef,
		Savepoint: model.SavepointRef{
			ID:   savepoint.ID,
			Name: savepoint.Name,
		},
		Operation: model.HeadOperationCreate,
		At:        time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC),
	}
}

// newParentOf is the parent a savepoint taken over savepoint in the default session records.
func newParentOf(savepoint model.Savepoint) *model.SavepointParent {
	return &model.SavepointParent{
		Session: defaultSessionRef,
		ID:      savepoint.ID,
		Name:    savepoint.Name,
	}
}

// isHeadMarker matches the marker this arcave project writes over savepoint by operation, naming
// safety.
func isHeadMarker(operation model.HeadOperation, savepoint model.Savepoint, safety model.SavepointID) any {
	return mock.MatchedBy(func(marker model.HeadMarker) bool {
		return marker.ArcaveProject == demoArcaveProject && marker.ComposeProject == demoProject &&
			marker.Session == defaultSessionRef && marker.Operation == operation && marker.Safety == safety &&
			marker.Savepoint == model.SavepointRef{ID: savepoint.ID, Name: savepoint.Name} && !marker.At.IsZero()
	})
}

// The head marker names the parent; with none standing, the one build every replica names does.
// Another arcave project's names none, and a marker that does not read is the error.
func TestService_readParent(t *testing.T) {
	record := demoRecord()
	other := demoRecord()
	other.ID, other.Name = "019e843e-1650-7000-8000-0000000000bb", "other"
	ownDeployment := newDeploymentOf(other)
	foreignDeployment := newDeploymentOf(other)
	foreignDeployment.ArcaveProject = "another-arcave"
	tests := []struct {
		name       string
		marker     *model.HeadMarker
		markerErr  error
		deployment *model.SavepointDeployment
		want       *model.SavepointParent
		wantErr    error
	}{
		{name: "nothing says"},
		{name: "the marker", marker: new(newStandingHead(demoArcaveProject, record)), want: newParentOf(record)},
		{
			name:       "the marker over the deployment labels, which name an earlier build",
			marker:     new(newStandingHead(demoArcaveProject, record)),
			deployment: &ownDeployment,
			want:       newParentOf(record),
		},
		{name: "no marker: the build every replica names", deployment: &ownDeployment, want: newParentOf(other)},
		{name: "no marker, and a build of another arcave project", deployment: &foreignDeployment},
		{
			name:       "another arcave project's marker names none, whatever the labels say",
			marker:     new(newStandingHead("another-arcave", record)),
			deployment: &ownDeployment,
		},
		{name: "a marker that does not read", markerErr: errHead, deployment: &ownDeployment, wantErr: errHead},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			head := &mockHead{}
			if tt.marker != nil {
				head.On("Get", mock.Anything).Return(*tt.marker, true, nil).Once()
			} else {
				head.On("Get", mock.Anything).Return(nil, false, tt.markerErr).Once()
			}
			svc := New(Deps{Head: head, ArcaveProject: demoArcaveProject})
			live := &mockLiveWorkload{deployment: tt.deployment}

			// Act
			parent, err := svc.readParent(context.Background(), live)

			// Assert
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				assert.EqualError(t, err, "reading the head marker: daemon unreachable")
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tt.want, parent)
			head.AssertExpectations(t)
		})
	}
}

// A savepoint reads its parent before the stop, carries it into the capture, and becomes the head
// once its record is committed, before the services resume.
func TestService_CreateSavepoint_RecordsItsParentAndBecomesTheHead(t *testing.T) {
	// Arrange
	locker := &mockLocker{}
	expectLock(locker)
	savepoints := emptySavepoints()
	standing := demoRecord()
	committed := model.Savepoint{ID: "019e8488-3ac8-7000-8000-000000000000", Name: "next"}
	stages := newMockStages(false)
	head := &mockHead{}
	stages.head = head
	mock.InOrder(
		stages.expectInspect(nil),
		stages.expectPlanCapture(provider.CaptureOptions{}, nil),
		head.On("Get", mock.Anything).Return(newStandingHead(demoArcaveProject, standing), true, nil).Once(),
		stages.expectHold(nil),
		stages.expectCaptureOf(provider.CaptureRequest{Name: "next", Parent: newParentOf(standing), InResult: true}, nil),
		stages.expectCommit(committed, nil),
		head.On("Put", mock.Anything, isHeadMarker(model.HeadOperationCreate, committed, "")).Return(nil).Once(),
		stages.expectRelease(0, nil),
	)
	svc := newStagedService(t, stages, savepoints, locker, &fakeInflight{})

	// Act
	savepoint, err := svc.CreateSavepoint(zerolog.Nop().WithContext(context.Background()), model.CreateSavepointRequest{Name: "next"})

	// Assert
	require.NoError(t, err)
	assert.Equal(t, committed, savepoint)
	head.AssertExpectations(t)
	stages.AssertExpectations(t)
}

// A head marker that does not read refuses the savepoint with the services running; one that is
// not written past the commit is the command's error, naming the savepoint that stands.
func TestService_CreateSavepoint_HeadMarkerFailures(t *testing.T) {
	committed := model.Savepoint{ID: "019e8488-3ac8-7000-8000-000000000000", Name: "next"}
	errRelease := errors.New("start boom")
	tests := []struct {
		name       string
		getErr     error
		putErr     error
		releaseErr error
		wantErr    string
	}{
		{name: "the marker does not read", getErr: errHead, wantErr: "reading the head marker: daemon unreachable"},
		{
			name:    "the marker is not written",
			putErr:  errHead,
			wantErr: "savepoint 019e8488-3ac8-7000-8000-000000000000 committed; recording the head marker: daemon unreachable",
		},
		{
			name:       "neither is the marker written nor the services resumed",
			putErr:     errHead,
			releaseErr: errRelease,
			wantErr:    "savepoint 019e8488-3ac8-7000-8000-000000000000 committed; bringing the project back: start boom; recording the head marker: daemon unreachable",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			locker := &mockLocker{}
			expectLock(locker)
			stages := newMockStages(false)
			head := &mockHead{}
			stages.head = head
			calls := []*mock.Call{
				stages.expectInspect(nil),
				stages.expectPlanCapture(provider.CaptureOptions{}, nil),
				head.On("Get", mock.Anything).Return(nil, false, tt.getErr).Once(),
			}
			if tt.getErr == nil {
				calls = append(calls,
					stages.expectHold(nil),
					stages.expectCaptureOf(provider.CaptureRequest{Name: "next", InResult: true}, nil),
					stages.expectCommit(committed, nil),
					head.On("Put", mock.Anything, isHeadMarker(model.HeadOperationCreate, committed, "")).Return(tt.putErr).Once(),
					stages.expectRelease(0, tt.releaseErr),
				)
			}
			mock.InOrder(calls...)
			svc := newStagedService(t, stages, emptySavepoints(), locker, &fakeInflight{})

			// Act
			savepoint, err := svc.CreateSavepoint(zerolog.Nop().WithContext(context.Background()), model.CreateSavepointRequest{Name: "next"})

			// Assert
			require.ErrorIs(t, err, errHead)
			assert.EqualError(t, err, tt.wantErr)
			assert.Zero(t, savepoint)
			head.AssertExpectations(t)
			stages.AssertExpectations(t)
		})
	}
}

// A live rollback clears the head before its first inflight marker and writes it over the target
// once that marker is cleared; a head it cannot write is a notice of a rollback that succeeded.
func TestService_Rollback_MovesTheHead(t *testing.T) {
	tests := []struct {
		name        string
		putErr      error
		wantNotices []model.Notice
	}{
		{name: "the head is written"},
		{
			name:   "the head is not written",
			putErr: errHead,
			wantNotices: []model.Notice{{
				Code:    model.NoticeCodeHeadMarkerNotWritten,
				Message: "the head marker was not written, so the next savepoint records no parent: daemon unreachable",
			}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			record := demoRecord()
			standing := demoRecord()
			standing.ID, standing.Name = "019e843e-1650-7000-8000-0000000000bb", "standing"
			safetySnapshot := demoSafetySnapshot()
			savepoints, locker := demoResolution(record)
			stages := newMockStages(false)
			head := &mockHead{}
			stages.head = head
			inflight := &mockInflight{}
			safetyRequest := newSafetySnapshotRequest(record)
			safetyRequest.Parent = newParentOf(standing)
			mock.InOrder(
				inflight.On("Get", mock.Anything).Return(model.InflightMarker{}, false, nil).Once(),
				stages.expectInspect(nil),
				stages.expectPlanCapture(provider.CaptureOptions{Restoring: record.ID}, nil),
				stages.expectPrepare(record.ID, demoPrepareOptions(record, false), nil),
				head.On("Get", mock.Anything).Return(newStandingHead(demoArcaveProject, standing), true, nil).Once(),
				stages.expectHold(nil),
				stages.expectCaptureOf(safetyRequest, nil),
				stages.expectCommit(safetySnapshot, nil),
				head.On("Get", mock.Anything).Return(newStandingHead(demoArcaveProject, standing), true, nil).Once(),
				head.On("Clear", mock.Anything).Return(nil).Once(),
				inflight.On("Put", mock.Anything, isInflightMarkerOf(record.ID, model.InflightRecreating, safetySnapshot.ID)).Return(nil).Once(),
				stages.expectHeldTeardown(&stages.target, nil),
				stages.target.expectBuild(nil),
				inflight.On("Put", mock.Anything, isInflightMarkerOf(record.ID, model.InflightRestoring, safetySnapshot.ID)).Return(nil).Once(),
				stages.target.expectRestoreData(nil),
				inflight.On("Put", mock.Anything, isInflightMarkerOf(record.ID, model.InflightRestoreDone, safetySnapshot.ID)).Return(nil).Once(),
				stages.target.expectStart(time.Minute, nil),
				stages.target.expectReap(),
				inflight.On("Clear", mock.Anything).Return(nil).Once(),
				head.On("Put", mock.Anything, isHeadMarker(model.HeadOperationRollback, record, safetySnapshot.ID)).Return(tt.putErr).Once(),
			)
			svc := newStagedService(t, stages, savepoints, locker, inflight)

			// Act
			res, err := svc.Rollback(zerolog.Nop().WithContext(context.Background()),
				model.RollbackRequest{ID: ptrID(record.ID), WaitTimeout: time.Minute})

			// Assert
			require.NoError(t, err)
			assert.Equal(t, safetySnapshot.ID, res.SafetySnapshot)
			assert.Equal(t, tt.wantNotices, res.Restored.Notices)
			head.AssertExpectations(t)
			inflight.AssertExpectations(t)
			stages.AssertExpectations(t)
		})
	}
}

// A head marker that will not clear refuses the rollback before anything is replaced: no inflight
// marker is written, nothing is torn down, and the services the safety snapshot held are resumed.
func TestService_Rollback_AHeadMarkerNotClearedReplacesNothing(t *testing.T) {
	// Arrange
	record := demoRecord()
	savepoints, locker := demoResolution(record)
	stages := newMockStages(false)
	head := &mockHead{}
	stages.head = head
	inflight := &mockInflight{}
	mock.InOrder(
		inflight.On("Get", mock.Anything).Return(model.InflightMarker{}, false, nil).Once(),
		stages.expectInspect(nil),
		stages.expectPlanCapture(provider.CaptureOptions{Restoring: record.ID}, nil),
		stages.expectPrepare(record.ID, demoPrepareOptions(record, false), nil),
		head.On("Get", mock.Anything).Return(nil, false, nil).Once(),
		stages.expectHold(nil),
		stages.expectCaptureOf(newSafetySnapshotRequest(record), nil),
		stages.expectCommit(demoSafetySnapshot(), nil),
		head.On("Get", mock.Anything).Return(nil, false, nil).Once(),
		head.On("Clear", mock.Anything).Return(errHead).Once(),
		stages.expectRelease(time.Minute, nil),
	)
	svc := newStagedService(t, stages, savepoints, locker, inflight)

	// Act
	res, err := svc.Rollback(zerolog.Nop().WithContext(context.Background()),
		model.RollbackRequest{ID: ptrID(record.ID), WaitTimeout: time.Minute})

	// Assert
	require.ErrorIs(t, err, errHead)
	assert.Zero(t, res)
	assert.EqualError(t, err, "clearing the head marker: daemon unreachable")
	head.AssertExpectations(t)
	inflight.AssertExpectations(t)
	stages.AssertExpectations(t)
}

// A rollback that reverts leaves the head at the safety snapshot it put back; one whose revert
// fails leaves none, the environment being inconsistent.
func TestService_Rollback_RevertMovesTheHeadToTheSafetySnapshot(t *testing.T) {
	errBoom := errors.New("boom")
	tests := []struct {
		name      string
		revertErr error
		putErr    error
		wantErr   string
	}{
		{name: "reverted", wantErr: "rollback failed: boom; reverted to the pre-rollback state"},
		{
			name:    "reverted, the head not written",
			putErr:  errHead,
			wantErr: "rollback failed: boom; reverted to the pre-rollback state; recording the head marker: daemon unreachable",
		},
		{name: "the revert fails", revertErr: errBoom, wantErr: "rollback failed: boom; the revert failed: boom"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			record := demoRecord()
			safetySnapshot := demoSafetySnapshot()
			savepoints, locker := demoResolution(record)
			stages := newMockStages(false)
			head := &mockHead{}
			stages.head = head
			calls := []*mock.Call{
				stages.expectInspect(nil),
				stages.expectPlanCapture(provider.CaptureOptions{Restoring: record.ID}, nil),
				stages.expectPrepare(record.ID, demoPrepareOptions(record, false), nil),
				head.On("Get", mock.Anything).Return(nil, false, nil).Once(),
				stages.expectHold(nil),
				stages.expectCaptureOf(newSafetySnapshotRequest(record), nil),
				stages.expectCommit(safetySnapshot, nil),
				head.On("Get", mock.Anything).Return(nil, false, nil).Once(),
				head.On("Clear", mock.Anything).Return(nil).Once(),
				stages.expectHeldTeardown(&stages.target, errBoom),
				stages.expectHeldPrepare(safetySnapshot.ID, provider.PrepareOptions{Deployment: newDeploymentOf(safetySnapshot)}, nil),
				stages.expectHeldTeardown(&stages.revert, tt.revertErr),
			}
			if tt.revertErr == nil {
				calls = append(calls,
					stages.revert.expectBuild(nil),
					stages.revert.expectRestoreData(nil),
					stages.revert.expectStart(time.Minute, nil),
					stages.revert.expectReap(),
					head.On("Put", mock.Anything, isHeadMarker(model.HeadOperationRevert, safetySnapshot, "")).Return(tt.putErr).Once(),
				)
			}
			mock.InOrder(calls...)
			svc := newStagedService(t, stages, savepoints, locker, &fakeInflight{})

			// Act
			res, err := svc.Rollback(zerolog.Nop().WithContext(context.Background()),
				model.RollbackRequest{ID: ptrID(record.ID), WaitTimeout: time.Minute})

			// Assert
			require.EqualError(t, err, tt.wantErr)
			assert.Zero(t, res)
			head.AssertExpectations(t)
			stages.AssertExpectations(t)
		})
	}
}

// A first inflight marker that is not written puts the head marker back as it stood: nothing was
// replaced, and the next savepoint must not take its parent from older labels.
func TestService_beginReplacement_PutsTheHeadBack(t *testing.T) {
	errInflight := errors.New("no space left on device")
	standing := newStandingHead(demoArcaveProject, demoRecord())
	tests := []struct {
		name     string
		standing *model.HeadMarker
		backErr  error
		wantErr  string
	}{
		{name: "the marker that stood is put back", standing: &standing, wantErr: "recording the inflight marker: no space left on device"},
		{name: "none stood, none is put", wantErr: "recording the inflight marker: no space left on device"},
		{
			name:     "the marker cannot be put back",
			standing: &standing,
			backErr:  errHead,
			wantErr:  "recording the inflight marker: no space left on device; putting the head marker back: daemon unreachable",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			head := &mockHead{}
			inflight := &mockInflight{}
			var calls []*mock.Call
			if tt.standing != nil {
				calls = append(calls, head.On("Get", mock.Anything).Return(*tt.standing, true, nil).Once())
			} else {
				calls = append(calls, head.On("Get", mock.Anything).Return(nil, false, nil).Once())
			}
			calls = append(calls,
				head.On("Clear", mock.Anything).Return(nil).Once(),
				inflight.On("Put", mock.Anything, isInflightMarker(demoRecord().ID, model.InflightRecreating)).Return(errInflight).Once(),
			)
			if tt.standing != nil {
				calls = append(calls, head.On("Put", mock.Anything, *tt.standing).Return(tt.backErr).Once())
			}
			mock.InOrder(calls...)
			svc := New(Deps{Head: head, Inflight: inflight, ComposeProject: demoProject})

			// Act
			err := svc.beginReplacement(context.Background(), model.InflightRecreating, demoRecord().ID, "")

			// Assert
			require.ErrorIs(t, err, errInflight)
			assert.EqualError(t, err, tt.wantErr)
			head.AssertExpectations(t)
			inflight.AssertExpectations(t)
		})
	}
}

// The head marker is read, cleared and written past an interrupt: a command cancelled at that
// instant must not leave a marker over a state it no longer names, nor lose the one it earned.
func TestService_headMarker_OutlivesAnInterrupt(t *testing.T) {
	// Arrange
	record := demoRecord()
	isLive := mock.MatchedBy(func(ctx context.Context) bool { return ctx.Err() == nil })
	head := &mockHead{}
	inflight := &mockInflight{}
	mock.InOrder(
		head.On("Get", isLive).Return(nil, false, nil).Once(),
		head.On("Clear", isLive).Return(nil).Once(),
		inflight.On("Put", isLive, isInflightMarker(record.ID, model.InflightRecreating)).Return(nil).Once(),
		head.On("Put", isLive, isHeadMarker(model.HeadOperationRollback, record, "")).Return(nil).Once(),
	)
	svc := New(Deps{Head: head, Inflight: inflight, ArcaveProject: demoArcaveProject, ComposeProject: demoProject})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	// Act
	beginErr := svc.beginReplacement(ctx, model.InflightRecreating, record.ID, "")
	putErr := svc.putHeadMarker(ctx, model.HeadOperationRollback, defaultSessionRef, record, "")

	// Assert
	require.NoError(t, beginErr)
	require.NoError(t, putErr)
	head.AssertExpectations(t)
	inflight.AssertExpectations(t)
}

// An up clears the head before its first inflight marker and writes it over what it built, naming
// no safety snapshot.
func TestService_Up_MovesTheHead(t *testing.T) {
	// Arrange
	record := demoRecord()
	savepoints, locker := latestResolution(record)
	stages := newMockStages(true)
	stages.target.prepared.summary = demoSummary()
	head := &mockHead{}
	stages.head = head
	inflight := &mockInflight{}
	mock.InOrder(
		inflight.On("Get", mock.Anything).Return(model.InflightMarker{}, false, nil).Once(),
		stages.expectSurvey(nothingThere(), false, nil),
		stages.expectSurveyedPrepare(record.ID, demoPrepareOptions(record, false), nil),
		head.On("Get", mock.Anything).Return(nil, false, nil).Once(),
		head.On("Clear", mock.Anything).Return(nil).Once(),
		inflight.On("Put", mock.Anything, isInflightMarker(record.ID, model.InflightRecreating)).Return(nil).Once(),
		stages.expectDrop(nil),
		stages.expectVacant(),
		stages.target.expectBuild(nil),
		inflight.On("Put", mock.Anything, isInflightMarker(record.ID, model.InflightRestoring)).Return(nil).Once(),
		stages.target.expectRestoreData(nil),
		inflight.On("Put", mock.Anything, isInflightMarker(record.ID, model.InflightRestoreDone)).Return(nil).Once(),
		stages.target.expectStart(time.Minute, nil),
		stages.target.expectReap(),
		inflight.On("Clear", mock.Anything).Return(nil).Once(),
		head.On("Put", mock.Anything, isHeadMarker(model.HeadOperationUp, record, "")).Return(nil).Once(),
	)
	svc := newStagedService(t, stages, savepoints, locker, inflight)

	// Act
	res, err := svc.Up(zerolog.Nop().WithContext(context.Background()), model.UpRequest{WaitTimeout: time.Minute})

	// Assert
	require.NoError(t, err)
	assert.Equal(t, demoSummary().Restored, res.Restored)
	head.AssertExpectations(t)
	inflight.AssertExpectations(t)
	stages.AssertExpectations(t)
}

// A down clears the head once the environment is gone; a head that will not clear is its error.
func TestDownService_Down_ClearsTheHead(t *testing.T) {
	tests := []struct {
		name     string
		clearErr error
		wantErr  string
	}{
		{name: "cleared"},
		{name: "not cleared", clearErr: errHead, wantErr: "the environment is down; clearing the head marker: daemon unreachable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			deployment := demoOwnDeployment()
			stages := newMockStages(false)
			head := &mockHead{}
			stages.head = head
			calls := []*mock.Call{
				stages.expectSurvey(demoPresent(), true, nil),
				stages.expectOwner(&deployment, nil),
				stages.expectDrop(nil),
				head.On("Clear", mock.Anything).Return(tt.clearErr).Once(),
			}
			if tt.clearErr == nil {
				calls = append(calls, stages.expectRemoveRestoredLayers(nil, nil))
			}
			mock.InOrder(calls...)
			svc, _ := newDownService(stages, &fakeInflight{})

			// Act
			res, err := svc.Down(zerolog.Nop().WithContext(context.Background()), model.DownRequest{})

			// Assert
			if tt.wantErr != "" {
				require.EqualError(t, err, tt.wantErr)
				assert.Zero(t, res)
			} else {
				require.NoError(t, err)
			}
			head.AssertExpectations(t)
			stages.AssertExpectations(t)
		})
	}
}

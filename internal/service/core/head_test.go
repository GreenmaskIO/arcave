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
	"github.com/greenmaskio/arcave/pkg/progress"
)

var errHead = errors.New("daemon unreachable")

// newStandingHead is the head marker arcaveProject wrote over savepoint.
func newStandingHead(arcaveProject model.ArcaveProjectName, savepoint model.Savepoint) model.HeadMarker {
	return model.HeadMarker{
		ArcaveProject: arcaveProject,
		Session:       defaultSessionRef,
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

const (
	wantHeadUnreadable = "the head marker could not be read, so the savepoint records no parent: daemon unreachable"
	wantHeadNotWritten = "the head marker was not written, so the next savepoint may not name this one as its parent: daemon unreachable"
)

// newWarnContext is a context whose warnings recorder keeps.
func newWarnContext(recorder *warnRecorder) context.Context {
	return progress.WithTracker(zerolog.Nop().WithContext(context.Background()), progress.New(recorder, fixedNow))
}

// newStepContext is newWarnContext with a step open, for a helper called outside its workflow.
func newStepContext(recorder *warnRecorder) context.Context {
	ctx, _ := progress.Begin(newWarnContext(recorder), progress.Step{Kind: kindRollbackApply})
	return ctx
}

// isHeadMarker matches the marker this arcave project writes over savepoint by operation.
func isHeadMarker(operation model.HeadOperation, savepoint model.Savepoint) any {
	return mock.MatchedBy(func(marker model.HeadMarker) bool {
		return marker.ArcaveProject == demoArcaveProject &&
			marker.Session == defaultSessionRef && marker.Operation == operation &&
			marker.Savepoint == model.SavepointRef{ID: savepoint.ID, Name: savepoint.Name} && !marker.At.IsZero()
	})
}

// The head marker names the parent. None standing, another arcave project's, one that does not read,
// or one naming a session this store does not hold names none, and the last two are warned of.
func TestService_readParent(t *testing.T) {
	record := demoRecord()
	errLoad := errors.New("store unreachable")
	ownHead := newStandingHead(demoArcaveProject, record)
	tests := []struct {
		name       string
		marker     *model.HeadMarker
		markerErr  error
		loaded     bool
		loadErr    error
		want       *model.SavepointParent
		wantWarned []string
	}{
		{name: "no marker"},
		{name: "the marker", marker: &ownHead, loaded: true, want: newParentOf(record)},
		{name: "another arcave project's marker", marker: new(newStandingHead("another-arcave", record))},
		{name: "a marker that does not read", markerErr: errHead, wantWarned: []string{wantHeadUnreadable}},
		{name: "a marker of a session this store does not hold", marker: &ownHead,
			wantWarned: []string{"the head marker names savepoint " + record.Name + " of session default, " +
				"which this arcave project's store does not hold: the savepoint records no parent"}},
		{name: "sessions that do not read", marker: &ownHead, loadErr: errLoad,
			wantWarned: []string{"the head marker's session could not be read, so the savepoint records no parent: " +
				"store unreachable"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			head := &mockHead{}
			sessions := &mockSessionLookup{}
			if tt.marker != nil {
				head.On("Get", mock.Anything).Return(*tt.marker, true, nil).Once()
			} else {
				head.On("Get", mock.Anything).Return(nil, false, tt.markerErr).Once()
			}
			if tt.marker != nil && tt.marker.ArcaveProject == demoArcaveProject {
				sessions.On("LoadSession", mock.Anything, defaultSessionID).
					Return(model.Session{ID: defaultSessionID, Name: model.DefaultSessionName}, tt.loaded, tt.loadErr).Once()
			}
			svc := New(Deps{Session: defaultSessionID, Sessions: sessions, Head: head, ArcaveProject: demoArcaveProject})
			recorder := &warnRecorder{}

			// Act
			parent := svc.readParent(newStepContext(recorder))

			// Assert
			assert.Equal(t, tt.want, parent)
			assert.Equal(t, tt.wantWarned, recorder.warned)
			head.AssertExpectations(t)
			sessions.AssertExpectations(t)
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
		head.On("Put", mock.Anything, isHeadMarker(model.HeadOperationCreate, committed)).Return(nil).Once(),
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

// A head marker never fails a savepoint: one that does not read leaves it without a parent, one
// that is not written past the commit leaves the head behind, and each is warned of.
func TestService_CreateSavepoint_HeadMarkerFailuresAreWarnings(t *testing.T) {
	committed := model.Savepoint{ID: "019e8488-3ac8-7000-8000-000000000000", Name: "next"}
	tests := []struct {
		name       string
		getErr     error
		putErr     error
		wantWarned []string
	}{
		{name: "the marker does not read", getErr: errHead, wantWarned: []string{wantHeadUnreadable}},
		{name: "the marker is not written", putErr: errHead, wantWarned: []string{wantHeadNotWritten}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			locker := &mockLocker{}
			expectLock(locker)
			stages := newMockStages(false)
			head := &mockHead{}
			stages.head = head
			mock.InOrder(
				stages.expectInspect(nil),
				stages.expectPlanCapture(provider.CaptureOptions{}, nil),
				head.On("Get", mock.Anything).Return(nil, false, tt.getErr).Once(),
				stages.expectHold(nil),
				stages.expectCaptureOf(provider.CaptureRequest{Name: "next", InResult: true}, nil),
				stages.expectCommit(committed, nil),
				head.On("Put", mock.Anything, isHeadMarker(model.HeadOperationCreate, committed)).Return(tt.putErr).Once(),
				stages.expectRelease(0, nil),
			)
			svc := newStagedService(t, stages, emptySavepoints(), locker, &fakeInflight{})
			recorder := &warnRecorder{}

			// Act
			savepoint, err := svc.CreateSavepoint(newWarnContext(recorder), model.CreateSavepointRequest{Name: "next"})

			// Assert
			require.NoError(t, err)
			assert.Equal(t, committed, savepoint)
			assert.Equal(t, tt.wantWarned, recorder.warned)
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
				Message: wantHeadNotWritten,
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
				head.On("Put", mock.Anything, isHeadMarker(model.HeadOperationRollback, record)).Return(tt.putErr).Once(),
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

// A head marker that will not clear is warned of and stops nothing: the first inflight marker is
// still written.
func TestService_beginReplacement_AHeadMarkerNotClearedIsAWarning(t *testing.T) {
	// Arrange
	head := &mockHead{}
	inflight := &mockInflight{}
	mock.InOrder(
		head.On("Clear", mock.Anything).Return(errHead).Once(),
		inflight.On("Put", mock.Anything, isInflightMarker(demoRecord().ID, model.InflightRecreating)).Return(nil).Once(),
	)
	svc := New(Deps{Session: defaultSessionID, Sessions: defaultSessions{}, Head: head, Inflight: inflight, ComposeProject: demoProject})
	recorder := &warnRecorder{}

	// Act
	err := svc.beginReplacement(newStepContext(recorder), model.InflightRecreating, demoRecord().ID, "")

	// Assert
	require.NoError(t, err)
	assert.Equal(t, []string{"the head marker was not cleared: daemon unreachable"}, recorder.warned)
	head.AssertExpectations(t)
	inflight.AssertExpectations(t)
}

// A rollback that reverts leaves the head at the safety snapshot it put back, a failed write of
// it warned of; one whose revert fails leaves none, the environment being inconsistent.
func TestService_Rollback_RevertMovesTheHeadToTheSafetySnapshot(t *testing.T) {
	errBoom := errors.New("boom")
	tests := []struct {
		name       string
		revertErr  error
		putErr     error
		wantErr    string
		wantWarned []string
	}{
		{name: "reverted", wantErr: "rollback failed: boom; reverted to the pre-rollback state"},
		{
			name:       "reverted, the head not written",
			putErr:     errHead,
			wantErr:    "rollback failed: boom; reverted to the pre-rollback state",
			wantWarned: []string{wantHeadNotWritten},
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
					head.On("Put", mock.Anything, isHeadMarker(model.HeadOperationRevert, safetySnapshot)).Return(tt.putErr).Once(),
				)
			}
			mock.InOrder(calls...)
			svc := newStagedService(t, stages, savepoints, locker, &fakeInflight{})
			recorder := &warnRecorder{}

			// Act
			res, err := svc.Rollback(newWarnContext(recorder), model.RollbackRequest{ID: ptrID(record.ID), WaitTimeout: time.Minute})

			// Assert
			require.EqualError(t, err, tt.wantErr)
			assert.Zero(t, res)
			assert.Equal(t, tt.wantWarned, recorder.warned)
			head.AssertExpectations(t)
			stages.AssertExpectations(t)
		})
	}
}

// A first inflight marker that is not written is the error, the head marker already cleared:
// nothing was replaced, and the next savepoint records no parent.
func TestService_beginReplacement_AnInflightMarkerNotWritten(t *testing.T) {
	// Arrange
	errInflight := errors.New("no space left on device")
	head := &mockHead{}
	inflight := &mockInflight{}
	mock.InOrder(
		head.On("Clear", mock.Anything).Return(nil).Once(),
		inflight.On("Put", mock.Anything, isInflightMarker(demoRecord().ID, model.InflightRecreating)).Return(errInflight).Once(),
	)
	svc := New(Deps{Session: defaultSessionID, Sessions: defaultSessions{}, Head: head, Inflight: inflight, ComposeProject: demoProject})

	// Act
	err := svc.beginReplacement(context.Background(), model.InflightRecreating, demoRecord().ID, "")

	// Assert
	require.ErrorIs(t, err, errInflight)
	assert.EqualError(t, err, "recording the inflight marker: no space left on device")
	head.AssertExpectations(t)
	inflight.AssertExpectations(t)
}

// The head marker is cleared and written past an interrupt: a command cancelled at that
// instant must not leave a marker over a state it no longer names, nor lose the one it earned.
func TestService_headMarker_OutlivesAnInterrupt(t *testing.T) {
	// Arrange
	record := demoRecord()
	isLive := mock.MatchedBy(func(ctx context.Context) bool { return ctx.Err() == nil })
	head := &mockHead{}
	inflight := &mockInflight{}
	mock.InOrder(
		head.On("Clear", isLive).Return(nil).Once(),
		inflight.On("Put", isLive, isInflightMarker(record.ID, model.InflightRecreating)).Return(nil).Once(),
		head.On("Put", isLive, isHeadMarker(model.HeadOperationRollback, record)).Return(nil).Once(),
	)
	svc := New(Deps{Session: defaultSessionID, Sessions: defaultSessions{}, Head: head, Inflight: inflight, ArcaveProject: demoArcaveProject, ComposeProject: demoProject})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	// Act
	beginErr := svc.beginReplacement(ctx, model.InflightRecreating, record.ID, "")
	putErr := svc.putHeadMarker(ctx, model.HeadOperationRollback, defaultSessionRef, record)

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
		head.On("Put", mock.Anything, isHeadMarker(model.HeadOperationUp, record)).Return(nil).Once(),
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

// A down clears the head once the environment is gone; a head that will not clear is a notice of
// a down that succeeded.
func TestDownService_Down_ClearsTheHead(t *testing.T) {
	const wantNotCleared = "the head marker was not cleared, so a savepoint of a compose project of this name " +
		"may record a stale parent: daemon unreachable"
	tests := []struct {
		name        string
		clearErr    error
		wantNotices []model.Notice
		wantWarned  []string
	}{
		{name: "cleared"},
		{
			name:     "not cleared",
			clearErr: errHead,
			wantNotices: []model.Notice{{
				Code:    model.NoticeCodeHeadMarkerNotCleared,
				Message: wantNotCleared,
			}},
			wantWarned: []string{wantNotCleared},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			deployment := demoOwnDeployment()
			stages := newMockStages(false)
			head := &mockHead{}
			stages.head = head
			mock.InOrder(
				stages.expectSurvey(demoPresent(), true, nil),
				stages.expectOwner(&deployment, nil),
				stages.expectDrop(nil),
				head.On("Clear", mock.Anything).Return(tt.clearErr).Once(),
				stages.expectRemoveRestoredLayers(nil, nil),
			)
			svc, _ := newDownService(stages, &fakeInflight{})
			recorder := &warnRecorder{}

			// Act
			res, err := svc.Down(newWarnContext(recorder), model.DownRequest{})

			// Assert
			require.NoError(t, err)
			assert.Equal(t, tt.wantNotices, res.Notices)
			assert.Equal(t, tt.wantWarned, recorder.inResult)
			head.AssertExpectations(t)
			stages.AssertExpectations(t)
		})
	}
}

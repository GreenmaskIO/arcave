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

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/greenmaskio/arcave/internal/model"
	"github.com/greenmaskio/arcave/internal/utils"
)

func TestMCPHandler_createSavepointMCP(t *testing.T) {
	// Arrange
	savepoint := model.Savepoint{
		ID:       "019e843e-1650-7000-8000-000000000000",
		Name:     "before-migration",
		Provider: "compose",
		Summary: model.SavepointSummary{
			Units:   []model.UnitTotal{{Kind: model.UnitKindVolumes, Count: 1, SizeBytes: 10}},
			Notices: []model.Notice{{Message: "web has no volumes: only its writable layer is held"}},
		},
		Detail: json.RawMessage(`{"stats":[{"volume":{"object_id":"volume-named-demo_db"}}]}`),
	}
	svc := &mockService{}
	svc.On("CreateSavepoint", mock.Anything, model.CreateSavepointRequest{Name: "before-migration"}).
		Return(savepoint, nil).Once()
	released := false
	h := NewMCPHandler(MCPFactories{SavepointCreate: func(context.Context, string, string) (MCPSavepointService, func(), error) {
		return svc, func() { released = true }, nil
	}}, model.SessionID{}, "", RollbackConfig{})

	// Act
	res, out, err := h.createSavepointMCP(context.Background(), nil, createInput{ComposeProject: "demo", Name: "before-migration"})

	// Assert
	require.NoError(t, err)
	assert.Nil(t, res)
	assert.Equal(t, savepoint, out)
	assert.True(t, released, "what the call opened must not outlive it")
	svc.AssertExpectations(t)
}

// A provider's body is an object every schema carrying one takes as it comes: inferred,
// json.RawMessage would be an array of bytes.
func TestNewOutputSchema(t *testing.T) {
	detail := json.RawMessage(`{"stats":[{"volume":{"object_id":"volume-named-demo_db"}}]}`)
	savepoint := model.Savepoint{
		ID:       "019e843e-1650-7000-8000-000000000000",
		Provider: "compose",
		Summary:  model.SavepointSummary{Units: []model.UnitTotal{{Kind: model.UnitKindVolumes, Count: 1}}},
		Detail:   detail,
	}
	restored := model.RestoreSummary{Units: []model.UnitTotal{{Kind: model.UnitKindVolumes, Count: 1}}}
	tests := []struct {
		name   string
		schema *jsonschema.Schema
		result any
	}{
		{name: "a savepoint", schema: newOutputSchema[model.Savepoint](), result: savepoint},
		{name: "a listing", schema: newOutputSchema[listOutput](), result: listOutput{Savepoints: []model.Savepoint{savepoint}}},
		{
			name:   "a rollback",
			schema: newOutputSchema[model.RollbackResult](),
			result: model.RollbackResult{RolledBackTo: savepoint, Restored: restored, Detail: detail},
		},
		{
			name:   "an up",
			schema: newOutputSchema[model.UpResult](),
			result: model.UpResult{RolledBackTo: savepoint, Restored: restored, Detail: detail},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			resolved, err := tt.schema.Resolve(nil)
			require.NoError(t, err)
			data, err := json.Marshal(tt.result)
			require.NoError(t, err)
			var instance map[string]any
			require.NoError(t, json.Unmarshal(data, &instance))

			// Act
			err = resolved.Validate(instance)

			// Assert
			require.NoError(t, err)
		})
	}
}

func TestMCPHandler_listSavepointsMCP(t *testing.T) {
	savepoints := []model.Savepoint{{ID: "019e843e-1650-7000-8000-000000000000", Name: "before-migration"}}

	tests := []struct {
		name string
		in   listSavepointInput
		sort model.SortOrder
		svc  []model.Savepoint
		want listOutput
	}{
		{name: "hidden by default", in: listSavepointInput{ComposeProject: "demo"}, sort: model.SortDesc, svc: savepoints,
			want: listOutput{Savepoints: savepoints}},
		{
			name: "include_safety_snapshots reaches the service",
			in:   listSavepointInput{ComposeProject: "demo", IncludeSafetySnapshots: true},
			sort: model.SortDesc,
			svc:  savepoints,
			want: listOutput{Savepoints: savepoints},
		},
		{
			name: "sort reaches the service",
			in:   listSavepointInput{ComposeProject: "demo", Sort: "asc"},
			sort: model.SortAsc,
			svc:  savepoints,
			want: listOutput{Savepoints: savepoints},
		},
		{
			name: "no savepoints answers an empty array",
			in:   listSavepointInput{ComposeProject: "demo"},
			sort: model.SortDesc,
			want: listOutput{Savepoints: []model.Savepoint{}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			svc := &mockService{}
			svc.On("ListSavepoints", mock.Anything,
				model.ListRequest{IncludeSafetySnapshots: tt.in.IncludeSafetySnapshots, Sort: tt.sort}).
				Return(tt.svc, nil).Once()
			var gotProject string
			released := false
			factory := func(_ context.Context, project, _ string) (MCPSavepointStoreService, func(), error) {
				gotProject = project
				return svc, func() { released = true }, nil
			}
			h := NewMCPHandler(MCPFactories{SavepointStore: factory}, model.SessionID{}, "", RollbackConfig{})

			// Act
			res, out, err := h.listSavepointsMCP(context.Background(), nil, tt.in)

			// Assert
			require.NoError(t, err)
			assert.Equal(t, tt.want, out)
			assert.Nil(t, res)
			assert.Equal(t, tt.in.ComposeProject, gotProject)
			assert.True(t, released, "what the call opened must not outlive it")
			svc.AssertExpectations(t)
		})
	}
}

func TestMCPHandler_listSavepointsMCP_ABadSortIsRefused(t *testing.T) {
	// Arrange: a factory that fails the test, so a refusal must come before anything is opened.
	h := NewMCPHandler(MCPFactories{SavepointStore: func(context.Context, string, string) (MCPSavepointStoreService, func(), error) {
		t.Fatal("a bad sort must not open the store")
		return nil, nil, nil
	}}, model.SessionID{}, "", RollbackConfig{})

	// Act
	_, _, err := h.listSavepointsMCP(context.Background(), nil, listSavepointInput{ComposeProject: "demo", Sort: "newest"})

	// Assert
	require.ErrorIs(t, err, model.ErrInvalidSortOrder)
}

func TestMCPHandler_listSavepointsMCP_AFactoryFailureSurfaces(t *testing.T) {
	// Arrange
	wireErr := errors.New("no such project")
	svc := &mockService{}
	h := NewMCPHandler(MCPFactories{SavepointStore: func(context.Context, string, string) (MCPSavepointStoreService, func(), error) {
		return nil, nil, wireErr
	}}, model.SessionID{}, "", RollbackConfig{})

	// Act
	_, out, err := h.listSavepointsMCP(context.Background(), nil, listSavepointInput{ComposeProject: "nope"})

	// Assert
	require.ErrorIs(t, err, wireErr)
	assert.Equal(t, listOutput{}, out)
	svc.AssertExpectations(t)
}

func TestMCPHandler_openService(t *testing.T) {
	tests := []struct {
		name    string
		pin     model.SessionID
		session string
		want    string
	}{
		{name: "neither follows the current session", want: ""},
		{name: "the pin, by id", pin: handlerSession, want: handlerSession.String()},
		{name: "the call outranks the pin", pin: handlerSession, session: "baseline", want: "baseline"},
		{name: "the call alone", session: "exp", want: "exp"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			var gotService, gotSavepointStore string
			h := NewMCPHandler(MCPFactories{
				Savepoint: func(_ context.Context, _, session string) (MCPSavepointService, func(), error) {
					gotService = session
					return &mockService{}, func() {}, nil
				},
				SavepointStore: func(_ context.Context, _, session string) (MCPSavepointStoreService, func(), error) {
					gotSavepointStore = session
					return &mockService{}, func() {}, nil
				},
			}, tt.pin, model.SessionRefSourceFlag, RollbackConfig{})

			// Act
			_, _, savepointErr := h.openSavepointService(context.Background(), h.factories.Savepoint, "demo", tt.session)
			_, _, savepointStoreErr := h.openSavepointStoreService(context.Background(), "demo", tt.session)

			// Assert
			require.NoError(t, savepointErr)
			require.NoError(t, savepointStoreErr)
			assert.Equal(t, tt.want, gotService)
			assert.Equal(t, tt.want, gotSavepointStore)
		})
	}
}

// The tool's safety_snapshot argument wins over the project's default, in either direction, and
// its absence leaves the default.
func TestMCPHandler_rollbackMCP_SafetySnapshot(t *testing.T) {
	tests := []struct {
		name        string
		configSkips bool
		argument    *bool
		wantSkip    bool
	}{
		{name: "omitted takes the default: on"},
		{name: "omitted takes the default: off", configSkips: true, wantSkip: true},
		{name: "false wins over the default", argument: ptr(false), wantSkip: true},
		{name: "true wins over the default", configSkips: true, argument: ptr(true)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			svc := &mockService{}
			svc.On("Rollback", mock.Anything, mock.MatchedBy(func(req model.RollbackRequest) bool {
				return req.SkipSafetySnapshot == tt.wantSkip
			})).Return(model.RollbackResult{SafetySnapshot: "019e843e-1650-7000-8000-0000000000bb"}, nil).Once()
			h := NewMCPHandler(MCPFactories{Savepoint: func(context.Context, string, string) (MCPSavepointService, func(), error) {
				return svc, func() {}, nil
			}}, model.SessionID{}, "", RollbackConfig{SkipSafetySnapshot: tt.configSkips})

			// Act
			_, out, err := h.rollbackMCP(context.Background(), nil, rollbackInput{
				ComposeProject: "demo", Ref: "latest", SafetySnapshot: tt.argument,
			})

			// Assert
			require.NoError(t, err)
			assert.Equal(t, model.SavepointID("019e843e-1650-7000-8000-0000000000bb"), out.SafetySnapshot)
			svc.AssertExpectations(t)
		})
	}
}

// up reads its ref as rollback does, none being the newest, and refuses a bad wait_timeout before
// it opens anything.
func TestMCPHandler_upMCP(t *testing.T) {
	id := model.SavepointID("019e843e-1650-7000-8000-000000000000")
	tests := []struct {
		name    string
		in      upInput
		wantReq model.UpRequest
	}{
		{name: "no ref is the newest", in: upInput{ComposeProject: "demo"}, wantReq: model.UpRequest{Latest: ptr(true)}},
		{name: "a name", in: upInput{ComposeProject: "demo", Ref: "base"}, wantReq: model.UpRequest{Name: ptr("base")}},
		{
			name:    "an id, forced, with a bound",
			in:      upInput{ComposeProject: "demo", Ref: id.String(), Force: true, WaitTimeout: "90s"},
			wantReq: model.UpRequest{ID: ptr(id), Force: true, WaitTimeout: 90 * time.Second},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			svc := &mockService{}
			svc.On("Up", mock.Anything, tt.wantReq).Return(model.UpResult{RolledBackTo: model.Savepoint{ID: id}}, nil).Once()
			h := NewMCPHandler(MCPFactories{Savepoint: func(context.Context, string, string) (MCPSavepointService, func(), error) {
				return svc, func() {}, nil
			}}, model.SessionID{}, "", RollbackConfig{})

			// Act
			_, out, err := h.upMCP(context.Background(), nil, tt.in)

			// Assert
			require.NoError(t, err)
			assert.Equal(t, id, out.RolledBackTo.ID)
			svc.AssertExpectations(t)
		})
	}

	t.Run("a bad wait_timeout opens nothing", func(t *testing.T) {
		// Arrange: no factory, so opening one would panic.
		h := NewMCPHandler(MCPFactories{}, model.SessionID{}, "", RollbackConfig{})

		// Act
		_, _, err := h.upMCP(context.Background(), nil, upInput{ComposeProject: "demo", WaitTimeout: "soon"})

		// Assert
		require.ErrorContains(t, err, "wait_timeout")
	})
}

// A refused up or down keeps its sentinel and gains the fix as a tool call spells it, never as
// the CLI does.
func TestMCPHandler_DeploymentErrorsInMCPSpelling(t *testing.T) {
	elsewhere := &model.DeployedElsewhereError{
		ArcaveProject: "shop", Deployment: model.SavepointDeployment{ArcaveProject: "shop", Session: model.SessionRef{Name: "feat"}},
	}
	tests := []struct {
		name     string
		up       bool
		err      error
		wantHint string
	}{
		{name: "up over a present compose project", up: true, err: &model.ComposeProjectPresentError{Volumes: []string{"demo_db"}},
			wantHint: "the rollback tool replaces"},
		{name: "down of another session's", err: elsewhere, wantHint: "call it with session feat"},
		{name: "down of compose's own", err: fmt.Errorf("%w: no deployment labels on db-1", model.ErrNotDeployedByArcave), wantHint: "pass force"},
		{name: "a drop held back", err: fmt.Errorf("%w: volumes demo_db", model.ErrComposeProjectLeft), wantHint: "then call it again"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			svc := &mockService{}
			var err error
			h := NewMCPHandler(MCPFactories{
				Savepoint: func(context.Context, string, string) (MCPSavepointService, func(), error) { return svc, func() {}, nil },
				Down:      func(context.Context, string, string) (MCPDownService, func(), error) { return svc, func() {}, nil },
			}, model.SessionID{}, "", RollbackConfig{})

			// Act
			if tt.up {
				svc.On("Up", mock.Anything, mock.Anything).Return(model.UpResult{}, tt.err).Once()
				_, _, err = h.upMCP(context.Background(), nil, upInput{ComposeProject: "demo"})
			} else {
				svc.On("Down", mock.Anything, model.DownRequest{}).Return(model.DownResult{}, tt.err).Once()
				_, _, err = h.downMCP(context.Background(), nil, downInput{ComposeProject: "demo"})
			}

			// Assert
			require.ErrorIs(t, err, tt.err)
			assert.Contains(t, err.Error(), tt.wantHint)
			assert.NotContains(t, err.Error(), "--force", "a flag the tool does not have")
			svc.AssertExpectations(t)
		})
	}
}

// A server pinned to a session takes a down there unless the call names another.
func TestMCPHandler_downMCP_FollowsThePin(t *testing.T) {
	tests := []struct {
		name        string
		session     string
		wantSession string
	}{
		{name: "the pin", wantSession: handlerSession.String()},
		{name: "the call's own", session: "feat", wantSession: "feat"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			svc := &mockService{}
			svc.On("Down", mock.Anything, model.DownRequest{}).Return(model.DownResult{ComposeProject: "demo"}, nil).Once()
			var gotSession string
			released := false
			h := NewMCPHandler(MCPFactories{Down: func(_ context.Context, _, session string) (MCPDownService, func(), error) {
				gotSession = session
				return svc, func() { released = true }, nil
			}}, handlerSession, model.SessionRefSourceFlag, RollbackConfig{})

			// Act
			_, _, err := h.downMCP(context.Background(), nil, downInput{ComposeProject: "demo", Session: tt.session})

			// Assert
			require.NoError(t, err)
			assert.Equal(t, tt.wantSession, gotSession)
			assert.True(t, released)
			svc.AssertExpectations(t)
		})
	}
}

func TestMCPHandler_ALockedProjectIsNamed(t *testing.T) {
	// Arrange
	svc := &mockService{}
	svc.On("Rollback", mock.Anything, mock.Anything).Return(model.RollbackResult{}, model.ErrProjectLocked).Once()
	h := NewMCPHandler(MCPFactories{Savepoint: func(context.Context, string, string) (MCPSavepointService, func(), error) {
		return svc, func() {}, nil
	}}, model.SessionID{}, "", RollbackConfig{})

	// Act
	_, _, err := h.rollbackMCP(context.Background(), nil, rollbackInput{ComposeProject: "demo", Ref: "latest"})

	// Assert
	require.ErrorIs(t, err, model.ErrProjectLocked)
	assert.Contains(t, err.Error(), "session fork")
	svc.AssertExpectations(t)
}

// sessionFactoryOf hands svc to every call and records whether the call released it.
func sessionFactoryOf(svc MCPSessionService, released *bool) MCPSessionServiceFactory {
	return func(context.Context) (MCPSessionService, func(), error) {
		return svc, func() { *released = true }, nil
	}
}

func TestMCPHandler_listSessionsMCP(t *testing.T) {
	sessions := []model.SessionSummary{{Session: baselineSessionRecord, CurrentSource: &model.CurrentSessionSource{Source: model.SessionRefSourcePointer}}}
	tests := []struct {
		name string
		svc  []model.SessionSummary
		want sessionListOutput
	}{
		{name: "every session", svc: sessions, want: sessionListOutput{Sessions: sessions}},
		{name: "none answers an empty array", want: sessionListOutput{Sessions: []model.SessionSummary{}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			svc := &mockService{}
			svc.On("ListSessions", mock.Anything, model.ListSessionsRequest{All: true, Sort: model.SortDesc}).Return(tt.svc, nil).Once()
			released := false
			h := NewMCPHandler(MCPFactories{Session: sessionFactoryOf(svc, &released)}, model.SessionID{}, "", RollbackConfig{})

			// Act
			_, out, err := h.listSessionsMCP(context.Background(), nil, sessionListInput{All: true})

			// Assert
			require.NoError(t, err)
			assert.Equal(t, tt.want, out)
			assert.True(t, released, "what the call opened must not outlive it")
			svc.AssertExpectations(t)
		})
	}
}

func TestMCPHandler_createSessionMCP(t *testing.T) {
	// Arrange
	record := model.Session{ID: handlerSession, Name: "exp", From: &model.SessionOrigin{Session: baselineSession}}
	svc := &mockService{}
	svc.On("CreateSession", mock.Anything, model.CreateSessionRequest{Name: "exp", From: "baseline"}).Return(record, nil).Once()
	released := false
	h := NewMCPHandler(MCPFactories{Session: sessionFactoryOf(svc, &released)}, model.SessionID{}, "", RollbackConfig{})

	// Act
	_, out, err := h.createSessionMCP(context.Background(), nil, sessionCreateInput{Name: "exp", From: "baseline"})

	// Assert
	require.NoError(t, err)
	assert.Equal(t, record, out)
	assert.True(t, released)
	svc.AssertExpectations(t)
}

func TestMCPHandler_removeSessionMCP(t *testing.T) {
	// Arrange
	res := model.RemoveSessionResponse{Session: handlerSession, Removed: true, FreedBytes: 42}
	svc := &mockService{}
	svc.On("RemoveSession", mock.Anything, model.RemoveSessionRequest{Session: "exp", Force: true}).Return(res, nil).Once()
	released := false
	h := NewMCPHandler(MCPFactories{Session: sessionFactoryOf(svc, &released)}, model.SessionID{}, "", RollbackConfig{})

	// Act
	_, out, err := h.removeSessionMCP(context.Background(), nil, sessionRemoveInput{Session: "exp", Force: true})

	// Assert
	require.NoError(t, err)
	assert.Equal(t, res, out)
	assert.True(t, released)
	svc.AssertExpectations(t)
}

func TestMCPHandler_setSessionMCP(t *testing.T) {
	// Arrange
	record := model.Session{ID: handlerSession, Name: "exp"}
	svc := &mockService{}
	svc.On("SetSession", mock.Anything, "exp").Return(record, nil).Once()
	released := false
	h := NewMCPHandler(MCPFactories{Session: sessionFactoryOf(svc, &released)}, model.SessionID{}, "", RollbackConfig{})

	// Act
	_, out, err := h.setSessionMCP(context.Background(), nil, sessionSetInput{Session: "exp"})

	// Assert
	require.NoError(t, err)
	assert.Equal(t, record, out)
	assert.True(t, released)
	svc.AssertExpectations(t)
}

func TestMCPHandler_setSessionMCP_RefusedWhenPinned(t *testing.T) {
	// Arrange: strict mock, so a pinned server that writes the pointer fails the test.
	svc := &mockService{}
	released := false
	h := NewMCPHandler(MCPFactories{Session: sessionFactoryOf(svc, &released)}, handlerSession, model.SessionRefSourceFlag, RollbackConfig{})

	// Act
	_, _, err := h.setSessionMCP(context.Background(), nil, sessionSetInput{Session: "exp"})

	// Assert
	require.Error(t, err)
	assert.Contains(t, err.Error(), `pinned to session "`+handlerSession.String()+`"`)
	assert.False(t, released, "nothing is opened")
	svc.AssertExpectations(t)
}

func TestNewOutputSchema_ValidatesWhatASessionToolReturns(t *testing.T) {
	// Arrange: every SessionID position — a record's id, its origin, a listing row, a delete response.
	record := model.Session{ID: handlerSession, Name: "exp", From: &model.SessionOrigin{Session: baselineSession}}
	tests := []struct {
		name   string
		schema *jsonschema.Schema
		value  any
	}{
		{name: "a record", schema: newOutputSchema[model.Session](), value: record},
		{name: "a listing", schema: newOutputSchema[sessionListOutput](),
			value: sessionListOutput{Sessions: []model.SessionSummary{{Session: record, CurrentSource: &model.CurrentSessionSource{Source: model.SessionRefSourcePointer}}}}},
		{name: "a delete", schema: newOutputSchema[model.RemoveSessionResponse](),
			value: model.RemoveSessionResponse{Session: handlerSession, Removed: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resolved, err := tt.schema.Resolve(nil)
			require.NoError(t, err)
			data, err := json.Marshal(tt.value)
			require.NoError(t, err)
			var instance any
			require.NoError(t, json.Unmarshal(data, &instance))

			// Act
			err = resolved.Validate(instance)

			// Assert
			require.NoError(t, err)
		})
	}
}

func TestMCPHandler_unsetSessionMCP(t *testing.T) {
	// Arrange
	svc := &mockService{}
	svc.On("UnsetSession", mock.Anything).Return(baselineSessionRecord, nil).Once()
	released := false
	h := NewMCPHandler(MCPFactories{Session: sessionFactoryOf(svc, &released)}, model.SessionID{}, "", RollbackConfig{})

	// Act
	_, out, err := h.unsetSessionMCP(context.Background(), nil, struct{}{})

	// Assert
	require.NoError(t, err)
	assert.Equal(t, baselineSessionRecord, out)
	assert.True(t, released)
	svc.AssertExpectations(t)
}

func TestMCPHandler_unsetSessionMCP_RefusedWhenPinned(t *testing.T) {
	// Arrange: strict mock, so a pinned server that clears the pointer fails the test.
	svc := &mockService{}
	released := false
	h := NewMCPHandler(MCPFactories{Session: sessionFactoryOf(svc, &released)}, handlerSession, model.SessionRefSourceFlag, RollbackConfig{})

	// Act
	_, _, err := h.unsetSessionMCP(context.Background(), nil, struct{}{})

	// Assert
	require.Error(t, err)
	assert.Contains(t, err.Error(), `pinned to session "`+handlerSession.String()+`"`)
	assert.False(t, released, "nothing is opened")
	svc.AssertExpectations(t)
}

func TestMCPHandler_currentSessionMCP(t *testing.T) {
	tests := []struct {
		name   string
		pin    model.SessionID
		source model.SessionRefSource
		ref    model.CurrentSessionRef
	}{
		{name: "unpinned follows the pointer"},
		{
			name:   "pinned answers the pin, by id, with what named it",
			pin:    handlerSession,
			source: model.SessionRefSourceEnv,
			ref: model.CurrentSessionRef{
				Ref:    handlerSession.String(),
				Source: model.SessionRefSourceEnv,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			current := model.CurrentSession{
				Session:       model.Session{ID: handlerSession, Name: "feat"},
				CurrentSource: model.CurrentSessionSource{Source: tt.ref.Source},
			}
			svc := &mockService{}
			svc.On("CurrentSession", mock.Anything, tt.ref).Return(current, nil).Once()
			released := false
			h := NewMCPHandler(MCPFactories{Session: sessionFactoryOf(svc, &released)}, tt.pin, tt.source, RollbackConfig{})

			// Act
			_, out, err := h.currentSessionMCP(context.Background(), nil, struct{}{})

			// Assert
			require.NoError(t, err)
			assert.Equal(t, current, out)
			assert.True(t, released)
			svc.AssertExpectations(t)
		})
	}
}

func TestMCPHandler_PinnedSessionTools(t *testing.T) {
	// Arrange
	svc := &mockService{}
	pin := model.CurrentSessionRef{
		Ref:    handlerSession.String(),
		Source: model.SessionRefSourceFlag,
	}
	svc.On("ListSessions", mock.Anything, model.ListSessionsRequest{Current: pin, Sort: model.SortDesc}).
		Return([]model.SessionSummary(nil), nil).Once()
	svc.On("RemoveSession", mock.Anything, model.RemoveSessionRequest{Session: "feat", Pinned: handlerSession}).
		Return(model.RemoveSessionResponse{}, model.ErrCurrentSessionDelete).Once()
	svc.On("ShowSession", mock.Anything, model.ShowSessionRequest{Current: pin}).
		Return(model.SessionDetail{}, nil).Once()
	svc.On("ShowSession", mock.Anything, model.ShowSessionRequest{Session: "feat", Current: pin}).
		Return(model.SessionDetail{}, nil).Once()
	released := false
	h := NewMCPHandler(MCPFactories{Session: sessionFactoryOf(svc, &released)}, handlerSession, model.SessionRefSourceFlag, RollbackConfig{})

	// Act
	_, _, listErr := h.listSessionsMCP(context.Background(), nil, sessionListInput{})
	_, _, deleteErr := h.removeSessionMCP(context.Background(), nil, sessionRemoveInput{Session: "feat"})
	_, _, showPinErr := h.showSessionMCP(context.Background(), nil, sessionShowInput{})
	_, _, showOtherErr := h.showSessionMCP(context.Background(), nil, sessionShowInput{Session: "feat"})

	// Assert: the listing and a show mark the pin, a show with no session shows it, and the pin is
	// protected like the current session.
	require.NoError(t, listErr)
	require.NoError(t, showPinErr)
	require.NoError(t, showOtherErr)
	require.ErrorIs(t, deleteErr, model.ErrCurrentSessionDelete)
	svc.AssertExpectations(t)
}

func TestMCPHandler_ShowSessionMCP_ServiceError(t *testing.T) {
	// Arrange
	svc := &mockService{}
	svc.On("ShowSession", mock.Anything, model.ShowSessionRequest{Session: "nowhere"}).
		Return(model.SessionDetail{}, model.ErrSessionNotFound).Once()
	released := false
	h := NewMCPHandler(MCPFactories{Session: sessionFactoryOf(svc, &released)}, model.SessionID{}, "", RollbackConfig{})

	// Act
	_, out, err := h.showSessionMCP(context.Background(), nil, sessionShowInput{Session: "nowhere"})

	// Assert
	require.ErrorIs(t, err, model.ErrSessionNotFound)
	assert.Equal(t, model.SessionDetail{}, out)
	assert.True(t, released)
	svc.AssertExpectations(t)
}

func TestMCPHandler_Server_EveryTool(t *testing.T) {
	savepoint := model.Savepoint{ID: "019e843e-1650-7000-8000-000000000000", Name: "v1"}
	record := model.Session{ID: handlerSession, Name: "feat", From: &model.SessionOrigin{Session: baselineSession}}
	// A partial gc is still a report; its session marshals as the string the schema says.
	gcResult := model.GarbageCollectResult{DryRun: true, Session: handlerSession, Reports: []model.GarbageReport{{
		DataKind: dataKindImageLayers, ComposeProject: "demo",
		Summary: model.GarbageSummary{Aborted: "1 manifests of committed savepoints cannot be read"},
	}}, Total: model.GarbageTotal{Aborted: 1}}
	// A partial status is still a report; its session ids marshal as the strings the schema says, and
	// the provider's detail as it encodes it, which the schema takes unchecked.
	deployedAt := time.Date(2026, 11, 7, 14, 2, 0, 0, time.UTC)
	status := model.ComposeProjectStatus{
		ComposeProject: "demo", CheckedAt: deployedAt.Add(time.Hour), State: "running",
		Session: &model.SessionRef{ID: handlerSession, Name: "feat"},
		Deployment: &model.DeploymentStatus{
			DeployedAt: deployedAt,
			Session:    model.SessionRef{ID: baselineSession, Name: model.DefaultSessionName},
			Savepoint: &model.DeployedSavepointStatus{DeployedSavepoint: model.DeployedSavepoint{
				ID:        savepoint.ID,
				Name:      savepoint.Name,
				CreatedAt: deployedAt.Add(-time.Hour),
			}},
			Record: model.DeploymentRecordUnreadable,
		},
		Unreadable: []model.StatusUnreadable{{Source: model.StatusUnreadableStore, Error: "unreachable"}},
		Detail:     rawDetail(`{"services":[{"name":"db","state":"running","replicas_up":1}]}`),
	}
	restored := model.RestoreSummary{Units: []model.UnitTotal{{Kind: model.UnitKindVolumes}, {Kind: model.UnitKindLayers, Count: 1}}}
	restoredDetail := json.RawMessage(`{"writable_layers":[{"replica":1,"service":"db","tag":"arcave/demo-db-1-postgres-16:sp-v1"}]}`)
	current := model.CurrentSession{
		Session:       record,
		CurrentSource: model.CurrentSessionSource{Source: model.SessionRefSourcePointer},
	}
	detail := model.SessionDetail{
		Session: record,
		ComposeProjects: []model.ComposeProjectSavepoints{{
			ComposeProject: "demo",
			Savepoints:     []model.Savepoint{savepoint},
		}},
		CheckedAt: savepoint.CreatedAt,
	}
	// A down's result carries session ids in three places, which the output schema must take as strings.
	downResult := model.DownResult{
		ComposeProject: "demo",
		Session:        model.SessionRef{ID: handlerSession, Name: "feat"},
		Deployment: &model.SavepointDeployment{
			DeployedAt: deployedAt, ArcaveProject: "shop", Session: model.SessionRef{ID: handlerSession, Name: "feat"},
			Savepoint: model.DeployedSavepoint{ID: savepoint.ID, Name: savepoint.Name, CreatedAt: deployedAt},
		},
		Forced:          true,
		ClearedInflight: &model.InflightMarker{Phase: model.InflightRestoring, Session: handlerSession, ComposeProject: "demo", Target: savepoint.ID, At: deployedAt},
		Discarded:       model.DiscardedResources{Containers: []string{"demo-db-1"}, Volumes: []string{"demo_db"}, Networks: []string{"demo_default"}},
		RemovedTags:     []model.ImageRef{"arcave/demo-db-1-postgres-16:sp-v1"},
	}
	upResult := model.UpResult{RolledBackTo: savepoint, Restored: restored,
		Discarded: &model.DiscardedResources{Containers: []string{"demo-db-1"}, Volumes: []string{}, Networks: []string{}}}
	tests := []struct {
		tool               string
		name               string // the subtest's name when a tool has several cases; empty means the tool's
		args               map[string]any
		setup              func(svc *mockService)
		want               any    // the structured content, decoded into its type
		wantComposeProject string // what the tool's factory was handed
	}{
		{tool: "savepoint_create", args: map[string]any{"compose_project": "demo", "name": "v1"},
			setup: func(svc *mockService) {
				svc.On("CreateSavepoint", mock.Anything, model.CreateSavepointRequest{Name: "v1"}).Return(savepoint, nil).Once()
			}, want: savepoint, wantComposeProject: "demo"},
		{tool: "savepoint_list", args: map[string]any{"compose_project": "demo", "session": "feat"},
			setup: func(svc *mockService) {
				svc.On("ListSavepoints", mock.Anything, model.ListRequest{Sort: model.SortDesc}).Return([]model.Savepoint{savepoint}, nil).Once()
			}, want: listOutput{Savepoints: []model.Savepoint{savepoint}}, wantComposeProject: "demo"},
		{tool: "savepoint_remove", args: map[string]any{"compose_project": "demo", "refs": []string{savepoint.ID.String()}},
			setup: func(svc *mockService) {
				svc.On("RemoveSavepoints", mock.Anything, model.RemoveRequest{Refs: []string{savepoint.ID.String()}}).
					Return(model.RemoveResult{}, nil).Once()
			}, want: model.RemoveResult{}, wantComposeProject: "demo"},
		// A null retain_recent is no recency rule, as omitting it is; 0 is a rule that keeps none.
		{tool: "savepoint_remove", name: "savepoint_remove null retain_recent",
			args: map[string]any{"compose_project": "demo", "retain_recent": nil, "before_date": "2026-06-01T00:00:00Z"},
			setup: func(svc *mockService) {
				svc.On("RemoveSavepoints", mock.Anything, model.RemoveRequest{BeforeDate: "2026-06-01T00:00:00Z"}).
					Return(model.RemoveResult{}, nil).Once()
			}, want: model.RemoveResult{}, wantComposeProject: "demo"},
		{tool: "savepoint_remove", name: "savepoint_remove retain_recent 0",
			args: map[string]any{"compose_project": "demo", "retain_recent": 0, "dry_run": true},
			setup: func(svc *mockService) {
				svc.On("RemoveSavepoints", mock.Anything, model.RemoveRequest{RetainRecent: utils.New(0), DryRun: true}).
					Return(model.RemoveResult{DryRun: true}, nil).Once()
			}, want: model.RemoveResult{DryRun: true}, wantComposeProject: "demo"},
		{tool: "rollback", args: map[string]any{"compose_project": "demo", "ref": "latest"},
			setup: func(svc *mockService) {
				svc.On("Rollback", mock.Anything, mock.Anything).
					Return(model.RollbackResult{RolledBackTo: savepoint, Restored: restored, Detail: restoredDetail}, nil).Once()
			}, want: model.RollbackResult{RolledBackTo: savepoint, Restored: restored, Detail: restoredDetail}, wantComposeProject: "demo"},
		{tool: "up", args: map[string]any{"compose_project": "demo", "force": true},
			setup: func(svc *mockService) {
				svc.On("Up", mock.Anything, model.UpRequest{Latest: ptr(true), Force: true}).Return(upResult, nil).Once()
			}, want: upResult, wantComposeProject: "demo"},
		{tool: "down", args: map[string]any{"compose_project": "demo", "force": true},
			setup: func(svc *mockService) {
				svc.On("Down", mock.Anything, model.DownRequest{Force: true}).Return(downResult, nil).Once()
			}, want: downResult, wantComposeProject: "demo"},
		{tool: "session_list", args: map[string]any{"all": true},
			setup: func(svc *mockService) {
				svc.On("ListSessions", mock.Anything, model.ListSessionsRequest{All: true, Sort: model.SortDesc}).
					Return([]model.SessionSummary{{Session: record, Status: model.SessionStatusReady, CurrentSource: &model.CurrentSessionSource{Source: model.SessionRefSourcePointer}}}, nil).Once()
			}, want: sessionListOutput{Sessions: []model.SessionSummary{{Session: record, Status: model.SessionStatusReady, CurrentSource: &model.CurrentSessionSource{Source: model.SessionRefSourcePointer}}}}},
		{tool: "session_show", args: map[string]any{"session": "feat"},
			setup: func(svc *mockService) {
				svc.On("ShowSession", mock.Anything, model.ShowSessionRequest{Session: "feat"}).
					Return(detail, nil).Once()
			}, want: detail},
		{tool: "session_create", args: map[string]any{"name": "feat", "from": "baseline"},
			setup: func(svc *mockService) {
				svc.On("CreateSession", mock.Anything, model.CreateSessionRequest{Name: "feat", From: "baseline"}).Return(record, nil).Once()
			}, want: record},
		{tool: "session_remove", args: map[string]any{"session": "feat", "force": true},
			setup: func(svc *mockService) {
				svc.On("RemoveSession", mock.Anything, model.RemoveSessionRequest{Session: "feat", Force: true}).
					Return(model.RemoveSessionResponse{Session: handlerSession, Removed: true, FreedBytes: 42}, nil).Once()
			}, want: model.RemoveSessionResponse{Session: handlerSession, Removed: true, FreedBytes: 42}},
		{tool: "session_current", args: map[string]any{},
			setup: func(svc *mockService) {
				svc.On("CurrentSession", mock.Anything, model.CurrentSessionRef{}).Return(current, nil).Once()
			}, want: current},
		{tool: "session_set", args: map[string]any{"session": "feat"},
			setup: func(svc *mockService) {
				svc.On("SetSession", mock.Anything, "feat").Return(record, nil).Once()
			}, want: record},
		{tool: "session_unset", args: map[string]any{},
			setup: func(svc *mockService) {
				svc.On("UnsetSession", mock.Anything).Return(baselineSessionRecord, nil).Once()
			}, want: baselineSessionRecord},
		{tool: "gc", args: map[string]any{"kinds": []string{"upstream-images"}},
			setup: func(svc *mockService) {
				svc.On("GarbageCollect", mock.Anything, model.GarbageCollectRequest{
					DryRun: true, DataKinds: []model.GarbageDataKind{dataKindUpstreamImages},
				}).
					Return(gcResult, model.ErrGarbageCollectPartial).Once()
			}, want: gcResult},
		{tool: "status", args: map[string]any{"compose_project": "demo", "session": "feat"},
			setup: func(svc *mockService) {
				svc.On("Status", mock.Anything, model.StatusRequest{Session: "feat"}).Return(status, model.ErrStatusPartial).Once()
			}, want: toJSONObject(t, status)},
	}

	// Arrange: one server for every case, over the SDK's own transport, so its schema checks run.
	svc := &mockService{}
	for _, tt := range tests {
		tt.setup(svc)
	}
	var gotComposeProject string
	h := NewMCPHandler(MCPFactories{
		Savepoint: func(_ context.Context, composeProject, _ string) (MCPSavepointService, func(), error) {
			gotComposeProject = composeProject
			return svc, func() {}, nil
		},
		SavepointCreate: func(_ context.Context, composeProject, _ string) (MCPSavepointService, func(), error) {
			gotComposeProject = composeProject
			return svc, func() {}, nil
		},
		Down: func(_ context.Context, composeProject, _ string) (MCPDownService, func(), error) {
			gotComposeProject = composeProject
			return svc, func() {}, nil
		},
		SavepointStore: func(_ context.Context, composeProject, _ string) (MCPSavepointStoreService, func(), error) {
			gotComposeProject = composeProject
			return svc, func() {}, nil
		},
		Session: func(context.Context) (MCPSessionService, func(), error) {
			return svc, func() {}, nil
		},
		GC: func(context.Context, string) (MCPGCService, func(), error) {
			return svc, func() {}, nil
		},
		Status: func(context.Context, string) (MCPStatusService, func(), error) {
			return svc, func() {}, nil
		},
	}, model.SessionID{}, "", RollbackConfig{})
	ctx := context.Background()
	serverTransport, clientTransport := mcpsdk.NewInMemoryTransports()
	serverSession, err := h.Server().Connect(ctx, serverTransport, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = serverSession.Close() })
	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := client.Connect(ctx, clientTransport, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = cs.Close() })

	listed, err := cs.ListTools(ctx, nil)
	require.NoError(t, err)
	var names []string
	for _, tool := range listed.Tools {
		names = append(names, tool.Name)
	}
	var want []string
	for _, tt := range tests {
		if tt.name == "" {
			want = append(want, tt.tool)
		}
	}
	assert.ElementsMatch(t, want, names, "every tool is registered and every registered tool is covered")

	for _, tt := range tests {
		name := tt.name
		if name == "" {
			name = tt.tool
		}
		t.Run(name, func(t *testing.T) {
			// Arrange
			gotComposeProject = ""

			// Act
			res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: tt.tool, Arguments: tt.args})

			// Assert
			require.NoError(t, err)
			require.False(t, res.IsError, "tool error: %v", res.Content)
			data, err := json.Marshal(res.StructuredContent)
			require.NoError(t, err)
			got := reflect.New(reflect.TypeOf(tt.want))
			require.NoError(t, json.Unmarshal(data, got.Interface()))
			assert.Equal(t, tt.want, got.Elem().Interface())
			assert.Equal(t, tt.wantComposeProject, gotComposeProject)
		})
	}
	svc.AssertExpectations(t)
}

// dry_run left out reports only; false reaches the request and deletes. A gc that fails past a
// deletion still hands back what it deleted, as a tool error.
func TestMCPHandler_garbageCollectMCP(t *testing.T) {
	deleted := model.GarbageCollectResult{Session: handlerSession, Reports: []model.GarbageReport{{
		DataKind: dataKindSavepointData,
		Deletion: &model.GarbageDeletion{NotRun: 1},
	}}}

	tests := []struct {
		name        string
		in          gcInput
		res         model.GarbageCollectResult
		svcErr      error
		wantDryRun  bool
		wantErr     error
		wantIsError bool
		want        model.GarbageCollectResult
	}{
		{name: "dry_run left out is a dry run", wantDryRun: true},
		{name: "dry_run true is a dry run", in: gcInput{DryRun: utils.New(true)}, wantDryRun: true},
		{name: "dry_run false deletes", in: gcInput{DryRun: utils.New(false)}, res: deleted, want: deleted},
		{
			name: "a lock lost midway through deleting is a tool error carrying the result",
			in:   gcInput{DryRun: utils.New(false)}, res: deleted, svcErr: &model.GarbageCollectInterruptedError{Cause: model.ErrSessionLockLost},
			wantIsError: true, want: deleted,
		},
		{
			name: "a failure before any report is the call's error",
			in:   gcInput{DryRun: utils.New(false)}, svcErr: model.ErrSessionLocked, wantErr: model.ErrSessionLocked,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			svc := &mockService{}
			svc.On("GarbageCollect", mock.Anything, model.GarbageCollectRequest{DryRun: tt.wantDryRun}).
				Return(tt.res, tt.svcErr).Once()
			h := NewMCPHandler(MCPFactories{GC: func(context.Context, string) (MCPGCService, func(), error) {
				return svc, func() {}, nil
			}}, model.SessionID{}, "", RollbackConfig{})

			// Act
			res, got, err := h.garbageCollectMCP(context.Background(), nil, tt.in)

			// Assert
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tt.wantIsError, res != nil && res.IsError)
			assert.Equal(t, tt.want, got)
			svc.AssertExpectations(t)
		})
	}
}

func TestMCPHandler_statusMCP(t *testing.T) {
	pinned := model.NewSessionID()
	status := model.ComposeProjectStatus{ComposeProject: "demo", State: "running"}
	daemonErr := errors.New("daemon unreachable")
	tests := []struct {
		name        string
		in          statusInput
		pinned      model.SessionID
		wantSession string
		svcErr      error
		wantErr     error
		want        model.ComposeProjectStatus
	}{
		{name: "the status", in: statusInput{ComposeProject: "demo"}, want: status},
		{name: "the session named on the call", in: statusInput{ComposeProject: "demo", Session: "feat"}, wantSession: "feat", want: status},
		{name: "else the pin", in: statusInput{ComposeProject: "demo"}, pinned: pinned, wantSession: pinned.String(), want: status},
		{
			name: "a partial status is a result, not a tool error", in: statusInput{ComposeProject: "demo"},
			svcErr: model.ErrStatusPartial, want: status,
		},
		{name: "a daemon that cannot be read is the call's error", in: statusInput{ComposeProject: "demo"}, svcErr: daemonErr, wantErr: daemonErr},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			svc := &mockService{}
			svc.On("Status", mock.Anything, model.StatusRequest{Session: tt.wantSession}).Return(status, tt.svcErr).Once()
			h := NewMCPHandler(MCPFactories{Status: func(_ context.Context, composeProject string) (MCPStatusService, func(), error) {
				require.Equal(t, "demo", composeProject)
				return svc, func() {}, nil
			}}, tt.pinned, model.SessionRefSourceFlag, RollbackConfig{})

			// Act
			res, got, err := h.statusMCP(context.Background(), nil, tt.in)

			// Assert
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
			} else {
				require.NoError(t, err)
			}
			assert.Nil(t, res)
			assert.Equal(t, tt.want, got)
			svc.AssertExpectations(t)
		})
	}
}

// How a rollback tool call ends decides whether its context is cancelled — and so whether
// core reverts — but never lets the server exit while the call is still unwinding.
func TestMCPHandler_Server_RollbackInterrupted(t *testing.T) {
	tests := []struct {
		name string
		// end ends the call, the server's stdin or the server while the rollback runs.
		end           func(cancelCall, closeStdin, stopServer func())
		wantCancelled bool
		wantServing   bool
	}{
		{
			name:          "the client cancels the call",
			end:           func(cancelCall, _, _ func()) { cancelCall() },
			wantCancelled: true,
			wantServing:   true,
		},
		{
			name:          "the client closes stdin",
			end:           func(_, closeStdin, _ func()) { closeStdin() },
			wantCancelled: true,
		},
		{
			name: "the server is interrupted",
			end:  func(_, _, stopServer func()) { stopServer() },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			started, cancelled, unwound := make(chan struct{}), make(chan bool, 1), make(chan struct{})
			svc := &mockService{}
			svc.On("Rollback", mock.Anything, mock.Anything).Run(func(args mock.Arguments) {
				ctx := args.Get(0).(context.Context)
				close(started)
				select {
				case <-ctx.Done():
					cancelled <- true
				case <-unwound:
					cancelled <- false
				}
				<-unwound // the revert core runs on its own context
			}).Return(model.RollbackResult{}, context.Canceled).Once()
			if tt.wantServing {
				svc.On("ListSavepoints", mock.Anything, model.ListRequest{Sort: model.SortDesc}).Return([]model.Savepoint{}, nil).Once()
			}
			h := NewMCPHandler(MCPFactories{
				Savepoint: func(context.Context, string, string) (MCPSavepointService, func(), error) {
					return svc, func() {}, nil
				},
				SavepointStore: func(context.Context, string, string) (MCPSavepointStoreService, func(), error) {
					return svc, func() {}, nil
				},
			}, model.SessionID{}, "", RollbackConfig{})

			// Pipes rather than the in-memory pair: an agent host that dies closes the server's
			// stdin under a call in flight, which the SDK client's own Close never does.
			stdinR, stdinW := io.Pipe()
			stdoutR, stdoutW := io.Pipe()
			serverTransport := &mcpsdk.IOTransport{Reader: stdinR, Writer: stdoutW}
			clientTransport := &mcpsdk.IOTransport{Reader: stdoutR, Writer: stdinW}
			closeStdin := func() { _ = stdinW.Close() }
			serverCtx, stopServer := context.WithCancel(context.Background())
			defer stopServer()
			served := make(chan error, 1)
			go func() { served <- h.Server().Run(serverCtx, serverTransport) }()

			client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test", Version: "0"}, nil)
			cs, err := client.Connect(context.Background(), clientTransport, nil)
			require.NoError(t, err)
			defer func() { _ = cs.Close() }()
			callCtx, cancelCall := context.WithCancel(context.Background())
			defer cancelCall()
			go func() {
				_, _ = cs.CallTool(callCtx, &mcpsdk.CallToolParams{
					Name: "rollback", Arguments: map[string]any{"compose_project": "demo", "ref": "latest"},
				})
			}()
			<-started

			// Act
			tt.end(cancelCall, closeStdin, stopServer)

			// Assert
			if tt.wantCancelled {
				assert.True(t, <-cancelled, "the call's context must be cancelled, so core reverts")
			}
			select {
			case err := <-served:
				t.Fatalf("the server exited while the call was unwinding: %v", err)
			default:
			}
			close(unwound)
			if !tt.wantCancelled {
				assert.False(t, <-cancelled, "an interrupted server lets the call in flight finish")
			}

			if tt.wantServing {
				_, err := cs.CallTool(context.Background(), &mcpsdk.CallToolParams{
					Name: "savepoint_list", Arguments: map[string]any{"compose_project": "demo"},
				})
				require.NoError(t, err, "a cancelled call leaves the server serving")
				_ = cs.Close()
			}
			select {
			case <-served:
			case <-time.After(10 * time.Second):
				t.Fatal("the server did not exit once the call had unwound")
			}
			svc.AssertExpectations(t)
		})
	}
}

// rawDetail is a provider's body of a status, encoded as it is.
type rawDetail string

func (d rawDetail) MarshalJSON() ([]byte, error) { return []byte(d), nil }

func (d rawDetail) Table() model.Table { return model.Table{} }

// toJSONObject is v as a client decodes it with no type of its own: a status's detail is the
// provider's, which no arcave type decodes.
func toJSONObject(t *testing.T, v any) map[string]any {
	t.Helper()
	encoded, err := json.Marshal(v)
	require.NoError(t, err)
	var object map[string]any
	require.NoError(t, json.Unmarshal(encoded, &object))
	return object
}

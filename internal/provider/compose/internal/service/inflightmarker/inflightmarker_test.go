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

package inflightmarker

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/greenmaskio/arcave/internal/model"
	"github.com/greenmaskio/arcave/internal/provider/compose/internal/service/servicevolume"
)

const (
	testArcaveProject  = model.ArcaveProjectName("demo-arcave")
	testComposeProject = model.DockerComposeProjectName("demo")
)

var (
	errDaemon = errors.New("daemon unreachable")
	testAt    = time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC)
)

// newTestMarker is the marker of a rollback of compose project demo at phase, written at at.
func newTestMarker(phase model.InflightPhase, at time.Time) model.InflightMarker {
	return model.InflightMarker{
		Phase:          phase,
		Session:        defaultSessionID,
		ComposeProject: testComposeProject,
		Target:         "019e843e-1650-7000-8000-000000000001",
		Safety:         "019e843e-1650-7000-8000-000000000002",
		At:             at,
	}
}

// newMarkerLabels is the labels of a marker volume holding marker.
func newMarkerLabels(marker model.InflightMarker) map[string]string {
	return inflightMarkerVolume{
		ArcaveProject: testArcaveProject,
		Marker:        marker,
	}.Labels()
}

// newMarkerVolume is a marker volume named name holding marker.
func newMarkerVolume(name string, marker model.InflightMarker) servicevolume.Volume {
	return servicevolume.Volume{
		Name:   name,
		Labels: newMarkerLabels(marker),
	}
}

type mockMarkerReader struct{ mock.Mock }

func (m *mockMarkerReader) List(ctx context.Context) ([]servicevolume.Volume, error) {
	args := m.Called(ctx)
	volumes, _ := args.Get(0).([]servicevolume.Volume)
	return volumes, args.Error(1)
}

type mockMarkerWriter struct{ mock.Mock }

func (m *mockMarkerWriter) Replace(ctx context.Context, labels map[string]string) (string, error) {
	args := m.Called(ctx, labels)
	return args.String(0), args.Error(1)
}

func (m *mockMarkerWriter) Clear(ctx context.Context) error {
	return m.Called(ctx).Error(0)
}

func TestStore_Get(t *testing.T) {
	older := newTestMarker(model.InflightRecreating, testAt)
	newer := newTestMarker(model.InflightRestoring, testAt.Add(time.Second))
	sameTime := newTestMarker(model.InflightRestoreDone, testAt)
	broken := newMarkerVolume("arcave-inflight-demo-broken", older)
	delete(broken.Labels, labelPhase.String())

	tests := []struct {
		name       string
		volumes    []servicevolume.Volume
		listErr    error
		wantMarker model.InflightMarker
		wantFound  bool
		wantErr    string
	}{
		{name: "none stands"},
		{
			name:       "one stands",
			volumes:    []servicevolume.Volume{newMarkerVolume("arcave-inflight-demo-a", older)},
			wantMarker: older,
			wantFound:  true,
		},
		{
			name: "the newest by time, listed first",
			volumes: []servicevolume.Volume{
				newMarkerVolume("arcave-inflight-demo-b", newer),
				newMarkerVolume("arcave-inflight-demo-c", older),
			},
			wantMarker: newer,
			wantFound:  true,
		},
		{
			name: "the newest by time, listed last",
			volumes: []servicevolume.Volume{
				newMarkerVolume("arcave-inflight-demo-c", older),
				newMarkerVolume("arcave-inflight-demo-b", newer),
			},
			wantMarker: newer,
			wantFound:  true,
		},
		{
			name: "the later name at one time, listed first",
			volumes: []servicevolume.Volume{
				newMarkerVolume("arcave-inflight-demo-b", sameTime),
				newMarkerVolume("arcave-inflight-demo-a", older),
			},
			wantMarker: sameTime,
			wantFound:  true,
		},
		{
			name: "the later name at one time, listed last",
			volumes: []servicevolume.Volume{
				newMarkerVolume("arcave-inflight-demo-a", older),
				newMarkerVolume("arcave-inflight-demo-b", sameTime),
			},
			wantMarker: sameTime,
			wantFound:  true,
		},
		{
			name:    "a volume missing a label names it and how to forget it",
			volumes: []servicevolume.Volume{broken},
			wantErr: "docker volume rm arcave-inflight-demo-broken",
		},
		{name: "the listing fails", listErr: errDaemon, wantErr: errDaemon.Error()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange: the strict writer mock expects no call.
			reader := &mockMarkerReader{}
			writer := &mockMarkerWriter{}
			reader.On("List", mock.Anything).Return(tt.volumes, tt.listErr).Once()
			store := newStore(reader, writer, testArcaveProject, testComposeProject)

			// Act
			marker, found, err := store.Get(context.Background())

			// Assert
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tt.wantMarker, marker)
			assert.Equal(t, tt.wantFound, found)
			reader.AssertExpectations(t)
			writer.AssertExpectations(t)
		})
	}
}

// A write replaces the compose project's marker volumes with one holding the marker whole; a
// replacement that fails is the write's error.
func TestStore_Put(t *testing.T) {
	marker := newTestMarker(model.InflightRestoring, testAt)
	tests := []struct {
		name       string
		replaceErr error
	}{
		{name: "replaced"},
		{name: "the replacement fails", replaceErr: errDaemon},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange: the strict reader mock expects no call.
			reader := &mockMarkerReader{}
			writer := &mockMarkerWriter{}
			writer.On("Replace", mock.Anything, newMarkerLabels(marker)).
				Return("arcave-inflight-demo-new", tt.replaceErr).Once()
			store := newStore(reader, writer, testArcaveProject, testComposeProject)

			// Act
			err := store.Put(context.Background(), marker)

			// Assert
			if tt.replaceErr != nil {
				require.ErrorIs(t, err, tt.replaceErr)
			} else {
				require.NoError(t, err)
			}
			reader.AssertExpectations(t)
			writer.AssertExpectations(t)
		})
	}
}

// A marker of a compose project the store does not write is refused before anything is written.
func TestStore_Put_AnotherComposeProject(t *testing.T) {
	// Arrange: the strict mocks expect no call.
	marker := newTestMarker(model.InflightRestoring, testAt)
	marker.ComposeProject = "other"
	reader := &mockMarkerReader{}
	writer := &mockMarkerWriter{}
	store := newStore(reader, writer, testArcaveProject, testComposeProject)

	// Act
	err := store.Put(context.Background(), marker)

	// Assert
	require.ErrorIs(t, err, errAnotherComposeProject)
	reader.AssertExpectations(t)
	writer.AssertExpectations(t)
}

func TestStore_Clear(t *testing.T) {
	tests := []struct {
		name     string
		clearErr error
	}{
		{name: "cleared"},
		{name: "the clearing fails", clearErr: errDaemon},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange: the strict reader mock expects no call.
			reader := &mockMarkerReader{}
			writer := &mockMarkerWriter{}
			writer.On("Clear", mock.Anything).Return(tt.clearErr).Once()
			store := newStore(reader, writer, testArcaveProject, testComposeProject)

			// Act
			err := store.Clear(context.Background())

			// Assert
			if tt.clearErr != nil {
				require.ErrorIs(t, err, tt.clearErr)
			} else {
				require.NoError(t, err)
			}
			reader.AssertExpectations(t)
			writer.AssertExpectations(t)
		})
	}
}

type mockDockerAPI struct{ mock.Mock }

func (m *mockDockerAPI) VolumeList(ctx context.Context, options client.VolumeListOptions) (client.VolumeListResult, error) {
	args := m.Called(ctx, options)
	result, _ := args.Get(0).(client.VolumeListResult)
	return result, args.Error(1)
}

func (m *mockDockerAPI) VolumeCreate(ctx context.Context, options client.VolumeCreateOptions) (client.VolumeCreateResult, error) {
	args := m.Called(ctx, options)
	result, _ := args.Get(0).(client.VolumeCreateResult)
	return result, args.Error(1)
}

func (m *mockDockerAPI) VolumeRemove(ctx context.Context, volumeID string, options client.VolumeRemoveOptions) (client.VolumeRemoveResult, error) {
	args := m.Called(ctx, volumeID, options)
	return client.VolumeRemoveResult{}, args.Error(0)
}

// NewStore reads every marker volume of the arcave project and clears only those the compose
// project wrote.
func TestNewStore(t *testing.T) {
	// Arrange
	other := volume.Volume{Name: "arcave-inflight-other-a"}
	api := &mockDockerAPI{}
	mock.InOrder(
		api.On("VolumeList", mock.Anything, client.VolumeListOptions{
			Filters: make(client.Filters).Add("label", "io.arcave.inflight.arcave-project=demo-arcave"),
		}).Return(client.VolumeListResult{}, nil).Once(),
		api.On("VolumeList", mock.Anything, client.VolumeListOptions{
			Filters: make(client.Filters).Add("label",
				"io.arcave.inflight.arcave-project=demo-arcave",
				"io.arcave.inflight.compose-project=demo"),
		}).Return(client.VolumeListResult{Items: []volume.Volume{other}}, nil).Once(),
		api.On("VolumeRemove", mock.Anything, other.Name, client.VolumeRemoveOptions{}).Return(nil).Once(),
	)
	store := NewStore(api, testArcaveProject, testComposeProject)

	// Act
	_, found, getErr := store.Get(context.Background())
	clearErr := store.Clear(context.Background())

	// Assert
	require.NoError(t, getErr)
	require.NoError(t, clearErr)
	assert.False(t, found)
	api.AssertExpectations(t)
}

// defaultSessionID is the default session, as the first savepoint create records it.
var defaultSessionID = model.SessionID(uuid.MustParse("019b1e00-0000-7000-8000-000000000001"))

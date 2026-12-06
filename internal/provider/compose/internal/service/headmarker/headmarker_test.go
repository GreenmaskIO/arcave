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

package headmarker

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/greenmaskio/arcave/internal/model"
	"github.com/greenmaskio/arcave/internal/provider/compose/internal/service/servicevolume"
)

const testComposeProject = model.DockerComposeProjectName("demo")

var (
	errDaemon = errors.New("daemon unreachable")
	testAt    = time.Date(2026, 12, 6, 10, 0, 0, 123456789, time.UTC)
)

// newTestMarker is the marker arcaveProject wrote at at for compose project demo.
func newTestMarker(arcaveProject model.ArcaveProjectName, at time.Time) model.HeadMarker {
	return model.HeadMarker{
		ArcaveProject:  arcaveProject,
		ComposeProject: testComposeProject,
		Session: model.SessionRef{
			ID:   model.DefaultSession,
			Name: model.DefaultSessionName,
		},
		Savepoint: model.SavepointRef{
			ID:   "019e843e-1650-7000-8000-000000000001",
			Name: "before-migration",
		},
		Operation: model.HeadOperationRollback,
		Safety:    "019e843e-1650-7000-8000-000000000002",
		At:        at,
	}
}

// newMarkerVolume is a head marker volume named name holding marker.
func newMarkerVolume(name string, marker model.HeadMarker) servicevolume.Volume {
	return servicevolume.Volume{
		Name:   name,
		Labels: newLabels(marker),
	}
}

type mockMarkerVolumes struct{ mock.Mock }

func (m *mockMarkerVolumes) List(ctx context.Context) ([]servicevolume.Volume, error) {
	args := m.Called(ctx)
	volumes, _ := args.Get(0).([]servicevolume.Volume)
	return volumes, args.Error(1)
}

func (m *mockMarkerVolumes) Replace(ctx context.Context, labels map[string]string) (string, error) {
	args := m.Called(ctx, labels)
	return args.String(0), args.Error(1)
}

func (m *mockMarkerVolumes) Clear(ctx context.Context) error {
	return m.Called(ctx).Error(0)
}

// The newest volume of the compose project stands, whichever arcave project wrote it; one that
// does not read is an error naming it.
func TestStore_Get(t *testing.T) {
	older := newTestMarker("demo-arcave", testAt)
	newer := newTestMarker("another-arcave", testAt.Add(time.Second))
	sameTime := newTestMarker("demo-arcave", testAt)
	sameTime.Operation = model.HeadOperationCreate
	broken := newMarkerVolume("arcave-head-demo-broken", older)
	delete(broken.Labels, string(labelOperation))

	tests := []struct {
		name       string
		volumes    []servicevolume.Volume
		listErr    error
		wantMarker model.HeadMarker
		wantFound  bool
		wantErr    string
	}{
		{name: "none stands"},
		{
			name:       "one stands",
			volumes:    []servicevolume.Volume{newMarkerVolume("arcave-head-demo-a", older)},
			wantMarker: older,
			wantFound:  true,
		},
		{
			name: "the newest by time, another arcave project's, listed first",
			volumes: []servicevolume.Volume{
				newMarkerVolume("arcave-head-demo-b", newer),
				newMarkerVolume("arcave-head-demo-c", older),
			},
			wantMarker: newer,
			wantFound:  true,
		},
		{
			name: "the newest by time, listed last",
			volumes: []servicevolume.Volume{
				newMarkerVolume("arcave-head-demo-c", older),
				newMarkerVolume("arcave-head-demo-b", newer),
			},
			wantMarker: newer,
			wantFound:  true,
		},
		{
			name: "the later name at one time",
			volumes: []servicevolume.Volume{
				newMarkerVolume("arcave-head-demo-b", sameTime),
				newMarkerVolume("arcave-head-demo-a", older),
			},
			wantMarker: sameTime,
			wantFound:  true,
		},
		{
			name: "the later name at one time, listed last",
			volumes: []servicevolume.Volume{
				newMarkerVolume("arcave-head-demo-a", older),
				newMarkerVolume("arcave-head-demo-b", sameTime),
			},
			wantMarker: sameTime,
			wantFound:  true,
		},
		{
			name:    "a volume that does not read",
			volumes: []servicevolume.Volume{newMarkerVolume("arcave-head-demo-a", older), broken},
			wantErr: "reading the head marker volume arcave-head-demo-broken " +
				"(docker volume rm arcave-head-demo-broken forgets it): io.arcave.head.operation: blank",
		},
		{name: "the daemon does not list", listErr: errDaemon, wantErr: errDaemon.Error()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			volumes := &mockMarkerVolumes{}
			volumes.On("List", mock.Anything).Return(tt.volumes, tt.listErr).Once()
			store := newStore(volumes, testComposeProject)

			// Act
			marker, found, err := store.Get(context.Background())

			// Assert
			if tt.wantErr != "" {
				require.EqualError(t, err, tt.wantErr)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tt.wantMarker, marker)
			assert.Equal(t, tt.wantFound, found)
			volumes.AssertExpectations(t)
		})
	}
}

// A marker is written as its labels over the compose project's earlier volumes; one of another
// compose project is refused before the daemon is asked.
func TestStore_Put(t *testing.T) {
	another := newTestMarker("demo-arcave", testAt)
	another.ComposeProject = "other"
	tests := []struct {
		name       string
		marker     model.HeadMarker
		replaceErr error
		wantErr    error
	}{
		{name: "written", marker: newTestMarker("demo-arcave", testAt)},
		{name: "the daemon refuses", marker: newTestMarker("demo-arcave", testAt), replaceErr: errDaemon, wantErr: errDaemon},
		{name: "another compose project's", marker: another, wantErr: errAnotherComposeProject},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			volumes := &mockMarkerVolumes{}
			if !errors.Is(tt.wantErr, errAnotherComposeProject) {
				volumes.On("Replace", mock.Anything, newLabels(tt.marker)).Return("arcave-head-demo-a", tt.replaceErr).Once()
			}
			store := newStore(volumes, testComposeProject)

			// Act
			err := store.Put(context.Background(), tt.marker)

			// Assert
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
			} else {
				require.NoError(t, err)
			}
			volumes.AssertExpectations(t)
		})
	}
}

// A clear removes every head marker volume of the compose project, and says why it could not.
func TestStore_Clear(t *testing.T) {
	tests := []struct {
		name     string
		clearErr error
	}{
		{name: "cleared"},
		{name: "the daemon refuses", clearErr: errDaemon},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			volumes := &mockMarkerVolumes{}
			volumes.On("Clear", mock.Anything).Return(tt.clearErr).Once()
			store := newStore(volumes, testComposeProject)

			// Act
			err := store.Clear(context.Background())

			// Assert
			if tt.clearErr != nil {
				require.ErrorIs(t, err, tt.clearErr)
			} else {
				require.NoError(t, err)
			}
			volumes.AssertExpectations(t)
		})
	}
}

// A marker survives its labels whole, blank names and a missing safety snapshot included.
func TestNewLabels(t *testing.T) {
	unnamed := newTestMarker("demo-arcave", testAt)
	unnamed.Session.Name = ""
	unnamed.Savepoint.Name = ""
	unnamed.Safety = ""
	tests := []struct {
		name   string
		marker model.HeadMarker
	}{
		{name: "every label", marker: newTestMarker("demo-arcave", testAt)},
		{name: "no names and no safety snapshot", marker: unnamed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			labels := newLabels(tt.marker)
			parsed, err := parseLabels(labels)

			// Assert
			require.NoError(t, err)
			assert.Equal(t, tt.marker, parsed)
			assert.Contains(t, labels[string(labelDescription)], "compose project demo")
		})
	}
}

// A label a marker cannot do without, or one that does not read, is an error naming it.
func TestParseLabels_Refuses(t *testing.T) {
	tests := []struct {
		name    string
		label   string
		value   string
		wantErr string
	}{
		{name: "no arcave project", label: string(labelArcaveProject), wantErr: "io.arcave.head.arcave-project: "},
		{name: "no compose project", label: string(labelComposeProject), wantErr: "io.arcave.head.compose-project: blank"},
		{name: "a session id that is none", label: string(labelSessionID), value: "feat", wantErr: "io.arcave.head.session-id: "},
		{name: "no savepoint", label: string(labelSavepointID), wantErr: "io.arcave.head.savepoint-id: "},
		{name: "no operation", label: string(labelOperation), wantErr: "io.arcave.head.operation: blank"},
		{name: "an operation no workflow writes", label: string(labelOperation), value: "fork", wantErr: `io.arcave.head.operation: unknown operation "fork"`},
		{name: "a safety snapshot that is no id", label: string(labelSafety), value: "../x", wantErr: "io.arcave.head.safety: "},
		{name: "no time", label: string(labelAt), wantErr: "io.arcave.head.at: blank"},
		{name: "a time that does not read", label: string(labelAt), value: "yesterday", wantErr: "io.arcave.head.at: "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			labels := newLabels(newTestMarker("demo-arcave", testAt))
			labels[tt.label] = tt.value

			// Act
			parsed, err := parseLabels(labels)

			// Assert
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
			assert.Equal(t, model.HeadMarker{}, parsed)
		})
	}
}

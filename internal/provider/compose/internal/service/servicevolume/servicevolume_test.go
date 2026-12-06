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

package servicevolume

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/greenmaskio/arcave/internal/model"
)

const (
	testArcaveProject  = model.ArcaveProjectName("demo-arcave")
	testComposeProject = model.DockerComposeProjectName("demo")
	testCreatedAt      = "2026-12-05T10:00:00Z"
)

var (
	errDaemon = errors.New("daemon unreachable")
	testKind  = Kind{
		Name: "head",
		Noun: "head marker",
	}
	testKey = Key{ComposeProject: testComposeProject}
	// testListing is the listing of testKind's volumes under testKey.
	testListing = client.VolumeListOptions{
		Filters: make(client.Filters).Add("label", "io.arcave.head.compose-project=demo"),
	}
)

type mockDockerAPI struct{ mock.Mock }

// VolumeList answers a client.VolumeListResult, or what a func() client.VolumeListResult returns
// when it is called.
func (m *mockDockerAPI) VolumeList(ctx context.Context, options client.VolumeListOptions) (client.VolumeListResult, error) {
	args := m.Called(ctx, options)
	if listed, ok := args.Get(0).(func() client.VolumeListResult); ok {
		return listed(), args.Error(1)
	}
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

// newListed is a volume the daemon lists, called name.
func newListed(name string) volume.Volume {
	return volume.Volume{
		Name:      name,
		CreatedAt: testCreatedAt,
	}
}

// newCreateMatcher matches the creation of a local volume of testKind for testComposeProject
// carrying labels whole, and records its name in created when created is not nil.
func newCreateMatcher(labels map[string]string, created *string) any {
	return mock.MatchedBy(func(options client.VolumeCreateOptions) bool {
		if !strings.HasPrefix(options.Name, "arcave-head-demo-") ||
			options.Driver != "local" ||
			!assert.ObjectsAreEqual(labels, options.Labels) {
			return false
		}
		if created != nil {
			*created = options.Name
		}
		return true
	})
}

func TestStore_Create(t *testing.T) {
	tests := []struct {
		name       string
		key        Key
		labels     map[string]string
		wantLabels map[string]string
		createErr  error
		wantErr    error
	}{
		{
			name:   "the compose project's label added",
			key:    testKey,
			labels: map[string]string{"io.arcave.head.savepoint-id": "a"},
			wantLabels: map[string]string{
				"io.arcave.head.savepoint-id":    "a",
				"io.arcave.head.compose-project": "demo",
			},
		},
		{
			name: "both of the key's labels added, over the caller's",
			key: Key{
				ArcaveProject:  testArcaveProject,
				ComposeProject: testComposeProject,
			},
			labels: map[string]string{"io.arcave.head.compose-project": "other"},
			wantLabels: map[string]string{
				"io.arcave.head.arcave-project":  "demo-arcave",
				"io.arcave.head.compose-project": "demo",
			},
		},
		{
			name:    "a key naming no compose project: refused, nothing created",
			key:     Key{ArcaveProject: testArcaveProject},
			wantErr: errNoComposeProject,
		},
		{
			name:       "the creation fails",
			key:        testKey,
			wantLabels: map[string]string{"io.arcave.head.compose-project": "demo"},
			createErr:  errDaemon,
			wantErr:    errDaemon,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			var created string
			api := &mockDockerAPI{}
			if tt.wantLabels != nil {
				api.On("VolumeCreate", mock.Anything, newCreateMatcher(tt.wantLabels, &created)).
					Return(client.VolumeCreateResult{}, tt.createErr).Once()
			}
			store := New(api, testKind, tt.key)

			// Act
			name, err := store.Create(context.Background(), tt.labels)

			// Assert
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				assert.Empty(t, name)
			} else {
				require.NoError(t, err)
				assert.Equal(t, created, name)
			}
			api.AssertExpectations(t)
		})
	}
}

func TestStore_List(t *testing.T) {
	labels := map[string]string{"io.arcave.head.compose-project": "demo"}
	tests := []struct {
		name       string
		key        Key
		wantLabels []string
		listed     []volume.Volume
		listErr    error
		want       []Volume
		wantErr    string
	}{
		{
			name:       "under a compose project",
			key:        testKey,
			wantLabels: []string{"io.arcave.head.compose-project=demo"},
			listed: []volume.Volume{{
				Name:      "arcave-head-demo-a",
				CreatedAt: testCreatedAt,
				Labels:    labels,
			}},
			want: []Volume{{
				Name:      "arcave-head-demo-a",
				Labels:    labels,
				CreatedAt: testCreatedAt,
			}},
		},
		{
			name:       "under an arcave project, any compose project",
			key:        Key{ArcaveProject: testArcaveProject},
			wantLabels: []string{"io.arcave.head.arcave-project=demo-arcave"},
			want:       []Volume{},
		},
		{
			name: "under both",
			key: Key{
				ArcaveProject:  testArcaveProject,
				ComposeProject: testComposeProject,
			},
			wantLabels: []string{"io.arcave.head.arcave-project=demo-arcave", "io.arcave.head.compose-project=demo"},
			want:       []Volume{},
		},
		{
			name:       "under no key: every volume of the kind",
			wantLabels: []string{"io.arcave.head.compose-project"},
			want:       []Volume{},
		},
		{
			name:       "the listing fails",
			key:        testKey,
			wantLabels: []string{"io.arcave.head.compose-project=demo"},
			listErr:    errDaemon,
			wantErr:    errDaemon.Error(),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			api := &mockDockerAPI{}
			api.On("VolumeList", mock.Anything, client.VolumeListOptions{
				Filters: make(client.Filters).Add("label", tt.wantLabels...),
			}).Return(client.VolumeListResult{Items: tt.listed}, tt.listErr).Once()
			store := New(api, testKind, tt.key)

			// Act
			volumes, err := store.List(context.Background())

			// Assert
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				assert.Nil(t, volumes)
			} else {
				require.NoError(t, err)
				assert.Equal(t, tt.want, volumes)
			}
			api.AssertExpectations(t)
		})
	}
}

func TestStore_Remove(t *testing.T) {
	tests := []struct {
		name      string
		removeErr error
		wantErr   error
	}{
		{name: "removed"},
		{name: "already gone", removeErr: cerrdefs.ErrNotFound},
		{name: "the removal fails", removeErr: errDaemon, wantErr: errDaemon},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			api := &mockDockerAPI{}
			api.On("VolumeRemove", mock.Anything, "arcave-head-demo-a", client.VolumeRemoveOptions{}).
				Return(tt.removeErr).Once()
			store := New(api, testKind, testKey)

			// Act
			err := store.Remove(context.Background(), "arcave-head-demo-a")

			// Assert
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
			} else {
				require.NoError(t, err)
			}
			api.AssertExpectations(t)
		})
	}
}

func TestVolume_ParseCreatedAt(t *testing.T) {
	want := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name      string
		createdAt string
		wantErr   bool
	}{
		{name: "UTC, as Docker writes it", createdAt: testCreatedAt},
		{name: "a zone offset, as Podman writes it", createdAt: "2026-12-05T12:00:00+02:00"},
		{name: "blank", wantErr: true},
		{name: "not a time", createdAt: "yesterday", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			v := Volume{Name: "arcave-head-demo-a", CreatedAt: tt.createdAt}

			// Act
			createdAt, err := v.ParseCreatedAt()

			// Assert
			if tt.wantErr {
				require.Error(t, err)
				assert.True(t, createdAt.IsZero())
				return
			}
			require.NoError(t, err)
			assert.True(t, want.Equal(createdAt))
		})
	}
}

// The newest record stands: by the time its labels read as, then by the later volume name; labels
// that do not read are an error naming their volume.
func TestFindNewest(t *testing.T) {
	kind := Kind{Name: "head", Noun: "head marker"}
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	newVolume := func(name string, at time.Time) Volume {
		return Volume{Name: name, Labels: map[string]string{"at": at.Format(time.RFC3339)}}
	}
	parse := func(labels map[string]string) (string, time.Time, error) {
		parsed, err := time.Parse(time.RFC3339, labels["at"])
		return labels["at"], parsed, err
	}
	tests := []struct {
		name      string
		volumes   []Volume
		want      string
		wantFound bool
		wantErr   string
	}{
		{name: "no volume"},
		{
			name:      "the later time, listed first",
			volumes:   []Volume{newVolume("b", at.Add(time.Second)), newVolume("c", at)},
			want:      at.Add(time.Second).Format(time.RFC3339),
			wantFound: true,
		},
		{
			name:      "the later time, listed last",
			volumes:   []Volume{newVolume("c", at), newVolume("b", at.Add(time.Second))},
			want:      at.Add(time.Second).Format(time.RFC3339),
			wantFound: true,
		},
		{
			name:    "labels that do not read",
			volumes: []Volume{newVolume("a", at), {Name: "broken", Labels: map[string]string{"at": "yesterday"}}},
			wantErr: "reading the head marker volume broken (docker volume rm broken forgets it): ",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			newest, found, err := FindNewest(kind, tt.volumes, parse)

			// Assert
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tt.want, newest)
			assert.Equal(t, tt.wantFound, found)
		})
	}
}

// At one time the later volume name stands, whichever is listed first.
func TestFindNewest_OneTime(t *testing.T) {
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	parse := func(labels map[string]string) (string, time.Time, error) { return labels["name"], at, nil }
	a := Volume{Name: "a", Labels: map[string]string{"name": "a"}}
	b := Volume{Name: "b", Labels: map[string]string{"name": "b"}}
	tests := []struct {
		name    string
		volumes []Volume
	}{
		{name: "listed first", volumes: []Volume{b, a}},
		{name: "listed last", volumes: []Volume{a, b}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			newest, found, err := FindNewest(Kind{}, tt.volumes, parse)

			// Assert
			require.NoError(t, err)
			assert.True(t, found)
			assert.Equal(t, "b", newest)
		})
	}
}

// A replacement creates its volume first, then removes the ones under the key that stood before
// it, never its own; what fails after the creation is its error.
func TestStore_Replace(t *testing.T) {
	labels := map[string]string{"io.arcave.head.compose-project": "demo"}
	tests := []struct {
		name      string
		createErr error
		earlier   []string
		listErr   error
		removeErr error
		wantErr   error
	}{
		{name: "none before it"},
		{name: "the earlier volumes go", earlier: []string{"arcave-head-demo-a", "arcave-head-demo-b"}},
		{name: "an earlier volume is already gone", earlier: []string{"arcave-head-demo-a"}, removeErr: cerrdefs.ErrNotFound},
		{name: "the creation fails", createErr: errDaemon, wantErr: errDaemon},
		{name: "the listing after it fails", listErr: errDaemon, wantErr: errDaemon},
		{
			name:      "removing an earlier volume fails",
			earlier:   []string{"arcave-head-demo-a", "arcave-head-demo-b"},
			removeErr: errDaemon,
			wantErr:   errDaemon,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			var created string
			api := &mockDockerAPI{}
			calls := []*mock.Call{
				api.On("VolumeCreate", mock.Anything, newCreateMatcher(labels, &created)).
					Return(client.VolumeCreateResult{}, tt.createErr).Once(),
			}
			if tt.createErr == nil {
				calls = append(calls, api.On("VolumeList", mock.Anything, testListing).
					Return(func() client.VolumeListResult {
						items := []volume.Volume{newListed(created)}
						for _, name := range tt.earlier {
							items = append(items, newListed(name))
						}
						return client.VolumeListResult{Items: items}
					}, tt.listErr).Once())
			}
			if tt.listErr == nil {
				for _, name := range tt.earlier {
					calls = append(calls, api.On("VolumeRemove", mock.Anything, name, client.VolumeRemoveOptions{}).
						Return(tt.removeErr).Once())
				}
			}
			mock.InOrder(calls...)
			store := New(api, testKind, testKey)

			// Act
			name, err := store.Replace(context.Background(), nil)

			// Assert
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				assert.Empty(t, name)
			} else {
				require.NoError(t, err)
				assert.Equal(t, created, name)
			}
			api.AssertExpectations(t)
		})
	}
}

// Clear removes every volume its listing names, a failed removal not stopping the rest.
func TestStore_Clear(t *testing.T) {
	tests := []struct {
		name      string
		volumes   []string
		listErr   error
		removeErr error
		wantErr   error
	}{
		{name: "none stands"},
		{name: "every volume goes", volumes: []string{"arcave-head-demo-a", "arcave-head-demo-b"}},
		{name: "one already gone", volumes: []string{"arcave-head-demo-a"}, removeErr: cerrdefs.ErrNotFound},
		{
			name:      "a removal fails, the rest still tried",
			volumes:   []string{"arcave-head-demo-a", "arcave-head-demo-b"},
			removeErr: errDaemon,
			wantErr:   errDaemon,
		},
		{name: "the listing fails", listErr: errDaemon, wantErr: errDaemon},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			api := &mockDockerAPI{}
			items := make([]volume.Volume, 0, len(tt.volumes))
			calls := []*mock.Call{nil}
			for _, name := range tt.volumes {
				items = append(items, newListed(name))
				calls = append(calls, api.On("VolumeRemove", mock.Anything, name, client.VolumeRemoveOptions{}).
					Return(tt.removeErr).Once())
			}
			calls[0] = api.On("VolumeList", mock.Anything, testListing).
				Return(client.VolumeListResult{Items: items}, tt.listErr).Once()
			mock.InOrder(calls...)
			store := New(api, testKind, testKey)

			// Act
			err := store.Clear(context.Background())

			// Assert
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
			} else {
				require.NoError(t, err)
			}
			api.AssertExpectations(t)
		})
	}
}

// A call the daemon does not answer within the store's timeout fails by it.
func TestStore_SetTimeout(t *testing.T) {
	// Arrange
	api := &mockDockerAPI{}
	api.On("VolumeRemove", mock.Anything, "arcave-head-demo-a", client.VolumeRemoveOptions{}).
		Run(func(args mock.Arguments) { <-args.Get(0).(context.Context).Done() }).
		Return(context.DeadlineExceeded).Once()
	store := New(api, testKind, testKey).SetTimeout(time.Millisecond)

	// Act
	err := store.Remove(context.Background(), "arcave-head-demo-a")

	// Assert
	require.ErrorIs(t, err, context.DeadlineExceeded)
	api.AssertExpectations(t)
}

// The compose project is cut short in the name, so a long one still makes a name the daemon takes.
func TestNewVolumeName(t *testing.T) {
	tests := []struct {
		name           string
		composeProject model.DockerComposeProjectName
		want           string
	}{
		{name: "a short compose project", composeProject: "demo", want: "arcave-head-demo-s"},
		{
			name:           "a long compose project",
			composeProject: model.DockerComposeProjectName(strings.Repeat("p", 300)),
			want:           "arcave-head-" + strings.Repeat("p", 64) + "-s",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			got := newVolumeName(testKind, tt.composeProject, "s")

			// Assert
			assert.Equal(t, tt.want, got)
		})
	}
}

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

package inspection

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	composemodel "github.com/greenmaskio/arcave/internal/provider/compose/internal/model"
)

const (
	heldImageID = composemodel.ImageDigestID("sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	goneImageID = composemodel.ImageDigestID("sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
)

func TestInspector_Inspect(t *testing.T) {
	errLoad := errors.New("store unreachable")
	tests := []struct {
		name       string
		imageID    composemodel.ImageDigestID
		stored     bool
		loadErr    error
		replicas   int // containers on imageID; 0 for one
		wantReread bool
		wantErr    error
	}{
		{name: "every image held loads nothing", imageID: heldImageID},
		{name: "a dropped image the store keeps is loaded and the project read again", imageID: goneImageID, stored: true, wantReread: true},
		{name: "a dropped image the store lacks is left out", imageID: goneImageID},
		{name: "a load that fails fails the inspection", imageID: goneImageID, loadErr: errLoad, wantErr: errLoad},
		{name: "two containers on one dropped image load it once", imageID: goneImageID, replicas: 2, stored: true, wantReread: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			ctx := zerolog.Nop().WithContext(context.Background())
			first := newIntrospection(tt.imageID, max(tt.replicas, 1))
			reread := newIntrospection(heldImageID, 1)
			reader := &mockComposeIntrospector{}
			loader := &mockStoredImageLoader{}
			calls := []*mock.Call{reader.On("Introspect", mock.Anything).Return(first, nil).Once()}
			if tt.imageID == goneImageID {
				calls = append(calls, loader.On("LoadStoredImage", mock.Anything, goneImageID).Return(tt.stored, tt.loadErr).Once())
			}
			if tt.wantReread {
				calls = append(calls, reader.On("Introspect", mock.Anything).Return(reread, nil).Once())
			}
			mock.InOrder(calls...)
			inspector := New(Deps{ComposeReader: reader, StoredImages: loader, DaemonVersion: "29.8.2", MinDaemonMajor: 25})

			// Act
			got, err := inspector.Inspect(ctx)

			// Assert
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				assert.Equal(t, composemodel.IntrospectionResult{}, got)
			} else {
				require.NoError(t, err)
				want := first
				if tt.wantReread {
					want = reread
				}
				assert.Equal(t, want, got)
			}
			reader.AssertExpectations(t)
			loader.AssertExpectations(t)
		})
	}
}

// newIntrospection is replicas containers on imageID; the daemon holds only heldImageID.
func newIntrospection(imageID composemodel.ImageDigestID, replicas int) composemodel.IntrospectionResult {
	containers := make([]composemodel.Container, 0, replicas)
	for number := 1; number <= replicas; number++ {
		containers = append(containers, composemodel.Container{
			ID:      fmt.Sprintf("c-app-%d", number),
			Number:  number,
			Inspect: container.InspectResponse{Image: imageID.String()},
		})
	}
	return composemodel.IntrospectionResult{
		Project: composemodel.Project{Services: []composemodel.Service{{
			Name:       "app",
			Containers: containers,
		}}},
		Images: map[composemodel.ImageDigestID]image.InspectResponse{heldImageID: {ID: heldImageID.String()}},
	}
}

type mockComposeIntrospector struct{ mock.Mock }

func (m *mockComposeIntrospector) Introspect(ctx context.Context) (composemodel.IntrospectionResult, error) {
	args := m.Called(ctx)
	return args.Get(0).(composemodel.IntrospectionResult), args.Error(1)
}

func (m *mockComposeIntrospector) ReadResources(ctx context.Context) (composemodel.ComposeProjectResources, error) {
	args := m.Called(ctx)
	return args.Get(0).(composemodel.ComposeProjectResources), args.Error(1)
}

type mockStoredImageLoader struct{ mock.Mock }

func (m *mockStoredImageLoader) LoadStoredImage(ctx context.Context, imageID composemodel.ImageDigestID) (bool, error) {
	args := m.Called(ctx, imageID)
	return args.Bool(0), args.Error(1)
}

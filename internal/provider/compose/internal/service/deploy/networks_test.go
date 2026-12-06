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

package deploy

import (
	"context"
	"errors"
	"maps"
	"testing"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/greenmaskio/arcave/internal/provider/compose/internal/utils/composetest"
)

// Past the down, a container left on a network the build would create is another compose
// project's: compose gets the network as external, so it does not recreate it under them.
func TestDeployer_composeCreate(t *testing.T) {
	refused := errors.New("daemon refused")
	own := types.NetworkConfig{Name: "demo_default", Driver: "bridge"}
	back := types.NetworkConfig{Name: "demo_back"}
	shared := types.NetworkConfig{Name: "shared", External: true}

	tests := []struct {
		name     string
		networks types.Networks
		// containers are the reads expected, by network: the containers each answers with.
		containers map[string][]string
		readErr    error
		wantCreate types.Networks
		wantErr    error
	}{
		{
			name:       "a network no container is on",
			networks:   types.Networks{"default": own},
			containers: map[string][]string{"demo_default": {}},
			wantCreate: types.Networks{"default": own},
		},
		{
			name:       "a network the daemon does not hold",
			networks:   types.Networks{"default": own},
			containers: map[string][]string{"demo_default": nil},
			wantCreate: types.Networks{"default": own},
		},
		{
			name:       "a network another compose project is on",
			networks:   types.Networks{"default": own},
			containers: map[string][]string{"demo_default": {"app-web-1"}},
			wantCreate: types.Networks{"default": {Name: "demo_default", External: true}},
		},
		{
			name:       "only the network another compose project is on goes external",
			networks:   types.Networks{"default": own, "back": back},
			containers: map[string][]string{"demo_default": {"app-web-1"}, "demo_back": {}},
			wantCreate: types.Networks{"default": {Name: "demo_default", External: true}, "back": back},
		},
		{
			name:       "an external network is not read",
			networks:   types.Networks{"shared": shared},
			wantCreate: types.Networks{"shared": shared},
		},
		{
			name:       "a read that fails fails the create",
			networks:   types.Networks{"default": own},
			containers: map[string][]string{"demo_default": nil},
			readErr:    refused,
			wantErr:    refused,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			project := &types.Project{
				Name:     composetest.DemoProject,
				Services: types.Services{composetest.DemoService: {Name: composetest.DemoService}},
				Networks: maps.Clone(tt.networks),
			}
			reader := &composetest.MockNetworkReader{}
			for network, containers := range tt.containers {
				reader.On("ReadNetworkContainers", mock.Anything, network).Return(containers, tt.readErr).Once()
			}
			runner := &composetest.MockComposeRunner{}
			if tt.wantErr == nil {
				runner.On("Create", mock.Anything, mock.MatchedBy(func(created *types.Project) bool {
					return assert.ObjectsAreEqual(tt.wantCreate, created.Networks)
				}), []string{composetest.DemoVolumeName}).Return(nil).Once()
			}
			s := New(Deps{ComposeRunner: runner, NetworkReader: reader})

			// Act
			err := s.composeCreate(context.Background(), project, []string{composetest.DemoVolumeName})

			// Assert
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tt.networks, project.Networks, "the project handed in is left as it is")
			reader.AssertExpectations(t)
			runner.AssertExpectations(t)
		})
	}
}

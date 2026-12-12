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

package docker

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	composemodel "github.com/greenmaskio/arcave/internal/provider/compose/internal/model"
)

func TestEngine_RecreateWithImage(t *testing.T) {
	// Arrange
	api := &mockAPI{}
	inspect := api.On("ContainerInspect", mock.Anything, replacedID, client.ContainerInspectOptions{}).Return(builtReplica(), nil).Once()
	imageInspect := api.On("ImageInspect", mock.Anything, renumberedImage).
		Return(image.InspectResponse{ID: renumberedImageID}, nil).Once()
	remove := api.On("ContainerRemove", mock.Anything, replacedID,
		client.ContainerRemoveOptions{RemoveVolumes: true}).Return(nil).Once()
	var gotConfig *container.Config
	var gotHostConfig *container.HostConfig
	var gotNetworking *network.NetworkingConfig
	var gotPlatform *ocispec.Platform
	create := api.On("ContainerCreate", mock.Anything, matchCreateName("demo-app-3")).
		Run(func(args mock.Arguments) {
			options := args.Get(1).(client.ContainerCreateOptions)
			gotConfig = options.Config
			gotHostConfig = options.HostConfig
			gotNetworking = options.NetworkingConfig
			gotPlatform = options.Platform
		}).
		Return(client.ContainerCreateResult{ID: "new"}, nil).Once()

	// The container must be gone before its name is claimed again, and it and its
	// image inspected before it is gone.
	mock.InOrder(inspect, imageInspect, remove, create)
	e := &Engine{api: api}

	// Act
	id, err := e.RecreateWithImage(context.Background(), replacedID, renumbered, renumberedImage)

	// Assert
	require.NoError(t, err)
	assert.Equal(t, "new", id)
	assert.Equal(t, renumberedImage, gotConfig.Image)
	assert.Equal(t, "demo-app-2", gotConfig.Hostname)
	assert.Equal(t, []string{"MODE=original"}, gotConfig.Env, "the environment goes over whole")
	assert.Equal(t, map[string]string{
		"com.docker.compose.container-number": "3",
		"com.docker.compose.image":            renumberedImageID,
		"com.docker.compose.service":          "app",
	}, gotConfig.Labels, "the container number is the recorded one, the image the one it now runs on")
	assert.Equal(t, []string{"back"}, gotHostConfig.Binds)
	assert.Equal(t, []string{"NET_ADMIN"}, []string(gotHostConfig.CapAdd), "the host config goes over whole")
	assert.Equal(t, &ocispec.Platform{OS: "linux", Architecture: "arm64"}, gotPlatform,
		"an emulated replica rebuilds emulated")

	endpoint := gotNetworking.EndpointsConfig["demo_back"]
	require.NotNil(t, endpoint)
	assert.Equal(t, []string{"demo-app-3", "app-alias"}, endpoint.Aliases,
		"the alias compose gave by the old name answers to the new one; the old container's short id goes")
	assert.Equal(t, map[string]string{"opt": "value"}, endpoint.DriverOpts)
	assert.Empty(t, endpoint.NetworkID, "an endpoint the daemon assigned belongs to the container it replaces")
	assert.Empty(t, endpoint.EndpointID)
	assert.Empty(t, endpoint.IPAddress)
	assert.Empty(t, endpoint.Gateway)
	assert.Equal(t, "2", builtReplicaLabels["com.docker.compose.container-number"],
		"the inspected labels are not rewritten in place")
	api.AssertExpectations(t)
}

// A hostname the daemon derived from the container being replaced would follow a
// container that no longer exists; one the service declared must not be lost.
func TestEngine_RecreateWithImage_Hostname(t *testing.T) {
	tests := []struct {
		name     string
		hostname string
		want     string
	}{
		{name: "the daemon's default is the old container's short id", hostname: replacedID[:12]},
		{name: "a declared hostname survives", hostname: "app-host", want: "app-host"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			replica := builtReplica()
			replica.Config.Hostname = tt.hostname
			api := &mockAPI{}
			api.On("ContainerInspect", mock.Anything, replacedID, client.ContainerInspectOptions{}).Return(replica, nil).Once()
			api.On("ImageInspect", mock.Anything, sameImage).Return(image.InspectResponse{ID: sameImageID}, nil).Once()
			api.On("ContainerRemove", mock.Anything, replacedID, client.ContainerRemoveOptions{RemoveVolumes: true}).Return(nil).Once()
			var got string
			api.On("ContainerCreate", mock.Anything, matchCreateName("demo-app-2")).
				Run(func(args mock.Arguments) { got = args.Get(1).(client.ContainerCreateOptions).Config.Hostname }).
				Return(client.ContainerCreateResult{ID: "new"}, nil).Once()
			e := &Engine{api: api}

			// Act
			_, err := e.RecreateWithImage(context.Background(), replacedID, sameReplica, sameImage)

			// Assert
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
			api.AssertExpectations(t)
		})
	}
}

func TestEngine_RecreateWithImage_AFailedCreateLeavesTheContainerRemoved(t *testing.T) {
	// Arrange
	wantErr := errors.New("no such image")
	api := &mockAPI{}
	api.On("ContainerInspect", mock.Anything, replacedID, client.ContainerInspectOptions{}).Return(builtReplica(), nil).Once()
	api.On("ImageInspect", mock.Anything, sameImage).Return(image.InspectResponse{ID: sameImageID}, nil).Once()
	api.On("ContainerRemove", mock.Anything, replacedID, client.ContainerRemoveOptions{RemoveVolumes: true}).
		Return(nil).Once()
	api.On("ContainerCreate", mock.Anything, matchCreateName("demo-app-2")).
		Return(client.ContainerCreateResult{}, wantErr).Once()
	e := &Engine{api: api}

	// Act
	id, err := e.RecreateWithImage(context.Background(), replacedID, sameReplica, sameImage)

	// Assert
	require.ErrorIs(t, err, wantErr)
	assert.Empty(t, id)
	api.AssertExpectations(t)
}

// An image the daemon does not hold is refused while the container is still there.
func TestEngine_RecreateWithImage_AMissingImageRemovesNothing(t *testing.T) {
	// Arrange
	api := &mockAPI{}
	api.On("ContainerInspect", mock.Anything, replacedID, client.ContainerInspectOptions{}).Return(builtReplica(), nil).Once()
	api.On("ImageInspect", mock.Anything, sameImage).Return(image.InspectResponse{}, cerrdefs.ErrNotFound).Once()
	e := &Engine{api: api}

	// Act
	id, err := e.RecreateWithImage(context.Background(), replacedID, sameReplica, sameImage)

	// Assert
	require.ErrorIs(t, err, cerrdefs.ErrNotFound)
	assert.Empty(t, id)
	api.AssertExpectations(t)
}

func TestEngine_RecreateWithImage_RefusesNoReplicaIdentity(t *testing.T) {
	tests := []struct {
		name string
		as   composemodel.ReplicaIdentity
	}{
		{name: "no name", as: composemodel.ReplicaIdentity{Number: 2}},
		{name: "no number", as: composemodel.ReplicaIdentity{Name: "demo-app-2"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			api := &mockAPI{}
			e := &Engine{api: api}

			// Act
			_, err := e.RecreateWithImage(context.Background(), replacedID, tt.as, sameImage)

			// Assert
			require.ErrorContains(t, err, "no replica identity")
			api.AssertExpectations(t)
		})
	}
}

func TestEngine_RecreateWithImage_RefusesAContainerItCannotRebuild(t *testing.T) {
	// Arrange
	api := &mockAPI{}
	api.On("ContainerInspect", mock.Anything, replacedID, client.ContainerInspectOptions{}).
		Return(container.InspectResponse{Name: "/demo-app-2"}, nil).Once()
	e := &Engine{api: api}

	// Act
	_, err := e.RecreateWithImage(context.Background(), replacedID, sameReplica, sameImage)

	// Assert
	require.ErrorContains(t, err, "no configuration")
	api.AssertExpectations(t)
}

// Podman and Docker API 1.44 report a container's short id as its alias; it must not
// follow the container's replacement, while an alias the user declared stays.
func TestRenamedAliases(t *testing.T) {
	tests := []struct {
		name    string
		aliases []string
		want    []string
	}{
		{name: "none", aliases: nil, want: nil},
		{
			name:    "the old container's short id goes",
			aliases: []string{"demo-app-2", replacedID[:12], "app-alias"},
			want:    []string{"demo-app-3", "app-alias"},
		},
		{
			name:    "an alias the id starts with stays",
			aliases: []string{replacedID[:4]},
			want:    []string{replacedID[:4]},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			got := renamedAliases(tt.aliases, replacedID, "demo-app-2", "demo-app-3")

			// Assert
			assert.Equal(t, tt.want, got)
		})
	}
}

// matchCreateName matches a ContainerCreate naming the container name.
func matchCreateName(name string) any {
	return mock.MatchedBy(func(options client.ContainerCreateOptions) bool { return options.Name == name })
}

// replacedID is the container the fixup replaces; long enough for the daemon's
// short-id hostname default to be recognisable.
const replacedID = "cfbafac79192d0ea4de513a1b3a6a9d163d3274f32db5214d08c6e483597812e"

// The images each replica is rebuilt on, and their ids.
const (
	sameImage         = "arcave/demo-app-2:sp-019e843e-1650-7000-8000-000000000000"
	sameImageID       = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
	renumberedImage   = "arcave/demo-app-3:sp-019e843e-1650-7000-8000-000000000000"
	renumberedImageID = "sha256:3333333333333333333333333333333333333333333333333333333333333333"
)

// sameReplica rebuilds builtReplica as the replica it already is; renumbered as
// the recorded replica 3 compose created as 2.
var (
	sameReplica = composemodel.ReplicaIdentity{Name: "demo-app-2", Number: 2}
	renumbered  = composemodel.ReplicaIdentity{Name: "demo-app-3", Number: 3}
)

// builtReplicaLabels is the label map builtReplica reports.
var builtReplicaLabels = map[string]string{
	"com.docker.compose.container-number": "2",
	"com.docker.compose.service":          "app",
}

// builtReplica is one replica as the daemon reports it right after compose created
// it: declared configuration, plus the endpoint fields the daemon filled in.
func builtReplica() container.InspectResponse {
	return container.InspectResponse{
		ID:         replacedID,
		Name:       "/demo-app-2",
		HostConfig: &container.HostConfig{Binds: []string{"back"}, CapAdd: []string{"NET_ADMIN"}},
		ImageManifestDescriptor: &ocispec.Descriptor{
			Platform: &ocispec.Platform{OS: "linux", Architecture: "arm64"},
		},
		Config: &container.Config{
			Image:    "arcave/demo-app-1:sp-019e843e-1650-7000-8000-000000000000",
			Hostname: "demo-app-2",
			Env:      []string{"MODE=original"},
			Labels:   builtReplicaLabels,
		},
		NetworkSettings: &container.NetworkSettings{
			Networks: map[string]*network.EndpointSettings{
				"demo_back": {
					Aliases:    []string{"demo-app-2", replacedID[:12], "app-alias"},
					DriverOpts: map[string]string{"opt": "value"},
					NetworkID:  "netid",
					EndpointID: "epid",
					IPAddress:  netip.MustParseAddr("172.18.0.3"),
					Gateway:    netip.MustParseAddr("172.18.0.1"),
				},
			},
		},
	}
}

// A container a drop removes goes running or not, its anonymous volumes with it.
func TestEngine_RemoveContainer(t *testing.T) {
	// Arrange
	api := &mockAPI{}
	api.On("ContainerRemove", mock.Anything, "demo-app-run", client.ContainerRemoveOptions{Force: true, RemoveVolumes: true}).
		Return(nil).Once()
	e := &Engine{api: api}

	// Act
	err := e.RemoveContainer(context.Background(), "demo-app-run")

	// Assert
	require.NoError(t, err)
	api.AssertExpectations(t)
}

// A network goes unforced: the daemon's refusal of one still in use is the error, as it said it.
func TestEngine_RemoveNetwork(t *testing.T) {
	inUse := errors.New("error while removing network: network demo_default has active endpoints")
	tests := []struct {
		name    string
		apiErr  error
		wantErr error
	}{
		{name: "a free network"},
		{name: "one in use", apiErr: inUse, wantErr: inUse},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			api := &mockAPI{}
			api.On("NetworkRemove", mock.Anything, "demo_default", client.NetworkRemoveOptions{}).Return(tt.apiErr).Once()
			e := &Engine{api: api}

			// Act
			err := e.RemoveNetwork(context.Background(), "demo_default")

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

// The containers on a network are named by the daemon's endpoints; a network it does not hold has none.
func TestEngine_ReadNetworkContainers(t *testing.T) {
	refused := errors.New("daemon refused")
	tests := []struct {
		name       string
		inspected  network.Inspect
		inspectErr error
		want       []string
		wantErr    error
	}{
		{
			name: "a network in use",
			inspected: network.Inspect{Network: network.Network{Name: "shared"}, Containers: map[string]network.EndpointResource{
				"id-web": {Name: "app-web-1"},
				"id-db":  {Name: "env-db-1"},
			}},
			want: []string{"app-web-1", "env-db-1"},
		},
		{
			name:      "a free network",
			inspected: network.Inspect{Network: network.Network{Name: "shared"}},
			want:      []string{},
		},
		{name: "a network the daemon does not hold", inspectErr: cerrdefs.ErrNotFound},
		{name: "a refusal", inspectErr: refused, wantErr: refused},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			api := &mockAPI{}
			api.On("NetworkInspect", mock.Anything, "shared", client.NetworkInspectOptions{}).
				Return(client.NetworkInspectResult{Network: tt.inspected}, tt.inspectErr).Once()
			e := &Engine{api: api}

			// Act
			got, err := e.ReadNetworkContainers(context.Background(), "shared")

			// Assert
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tt.want, got)
			api.AssertExpectations(t)
		})
	}
}

// Copyright 2026 Greenmask Inc.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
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
	"testing"

	"github.com/moby/moby/api/types/system"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	composemodel "github.com/greenmaskio/arcave/internal/provider/compose/internal/model"
)

type fakeVersionReader struct {
	version client.ServerVersionResult
	err     error
	info    system.Info
	infoErr error
}

func (f fakeVersionReader) Info(context.Context, client.InfoOptions) (client.SystemInfoResult, error) {
	return client.SystemInfoResult{Info: f.info}, f.infoErr
}

func (f fakeVersionReader) ServerVersion(context.Context, client.ServerVersionOptions) (client.ServerVersionResult, error) {
	return f.version, f.err
}

func TestReadRuntime(t *testing.T) {
	unreachable := errors.New("connection refused")
	podman := client.ServerVersionResult{
		Version:    "6.1.4",
		Components: []system.ComponentVersion{{Name: "Podman Engine", Version: "6.1.4"}},
	}
	desktop := system.Info{OperatingSystem: "Docker Desktop"}
	tests := []struct {
		name     string
		reader   fakeVersionReader
		want     composemodel.ContainerRuntime
		wantInfo system.Info
		wantErr  error
	}{
		{
			name:   "the daemon's answer, named",
			reader: fakeVersionReader{version: podman},
			want:   composemodel.ContainerRuntime{Kind: composemodel.ContainerRuntimePodman, Version: "6.1.4"},
		},
		{
			name:   "Docker Desktop, by its info",
			reader: fakeVersionReader{version: client.ServerVersionResult{Version: "29.8.2"}, info: desktop},
			want: composemodel.ContainerRuntime{
				Kind:     composemodel.ContainerRuntimeDocker,
				Platform: composemodel.ContainerPlatformDockerDesktop,
				Version:  "29.8.2",
			},
			wantInfo: desktop,
		},
		{name: "a daemon that does not answer", reader: fakeVersionReader{err: unreachable}, wantErr: unreachable},
		{name: "a daemon that gives no info", reader: fakeVersionReader{version: podman, infoErr: unreachable}, wantErr: unreachable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			got, info, err := ReadRuntime(context.Background(), tt.reader)

			// Assert
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.wantInfo, info)
		})
	}
}

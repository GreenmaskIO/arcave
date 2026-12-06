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

package model

import (
	"testing"

	dockerspec "github.com/moby/docker-image-spec/specs-go/v1"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/stretchr/testify/assert"
)

const (
	upstreamID  = ImageDigestID("sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc")
	upstreamRef = "postgres:16"
	layerID     = ImageDigestID("sha256:2222222222222222222222222222222222222222222222222222222222222222")
	layerRef    = "arcave/demo-db-1-postgres-16:sp-019e7044-8fd0-7000-8000-000000000000"
)

func TestResolveUpstream(t *testing.T) {
	tests := []struct {
		name   string
		image  ImageDigestID
		ref    string
		labels map[string]string
		// containerLabels are the container's own, on top of its image's.
		containerLabels map[string]string
		noConf          bool
		wantID          ImageDigestID
		want            string
		wantOK          bool
	}{
		{
			name:  "a container on its upstream",
			image: upstreamID, ref: upstreamRef,
			wantID: upstreamID, want: upstreamRef, wantOK: true,
		},
		{
			name:  "a layer naming its upstream by label",
			image: layerID, ref: layerRef,
			labels: map[string]string{string(SystemLabelBaseImageID): upstreamID.String(), string(SystemLabelBaseImageRef): upstreamRef},
			wantID: upstreamID, want: upstreamRef, wantOK: true,
		},
		{
			name:  "a layer whose label is no digest",
			image: layerID, ref: layerRef,
			labels: map[string]string{string(SystemLabelBaseImageID): "postgres:16"},
		},
		{
			name:  "a container on its upstream as Podman spells it",
			image: upstreamID, ref: "docker.io/library/" + upstreamRef,
			wantID: upstreamID, want: upstreamRef, wantOK: true,
		},
		{
			name:  "a layer as Podman spells its tag",
			image: layerID, ref: "docker.io/" + layerRef,
			labels: map[string]string{string(SystemLabelBaseImageID): upstreamID.String(), string(SystemLabelBaseImageRef): upstreamRef},
			wantID: upstreamID, want: upstreamRef, wantOK: true,
		},
		{
			name:  "a layer carrying no labels",
			image: layerID, ref: layerRef,
		},
		{
			name:  "an image a rollback restored, named by the container",
			image: upstreamID, ref: "arcave/demo-app-app-dev:sp-019e7044-8fd0-7000-8000-000000000000",
			containerLabels: map[string]string{string(SystemLabelBaseImageRef): "app:dev"},
			wantID:          upstreamID, want: "app:dev", wantOK: true,
		},
		{
			name:  "a layer's own labels win over the container's",
			image: layerID, ref: layerRef,
			labels:          map[string]string{string(SystemLabelBaseImageID): upstreamID.String(), string(SystemLabelBaseImageRef): upstreamRef},
			containerLabels: map[string]string{string(SystemLabelBaseImageRef): "app:dev"},
			wantID:          upstreamID, want: upstreamRef, wantOK: true,
		},
		{
			name:  "a layer whose base label is no digest is not taken for a restored image",
			image: layerID, ref: layerRef,
			labels:          map[string]string{string(SystemLabelBaseImageID): "postgres:16"},
			containerLabels: map[string]string{string(SystemLabelBaseImageRef): "app:dev"},
		},
		{
			name:   "a container with no config",
			image:  upstreamID,
			noConf: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			c := Container{ID: "c1", Inspect: container.InspectResponse{
				Image: tt.image.String(),
			}}
			if !tt.noConf {
				c.Inspect.Config = &container.Config{Image: tt.ref, Labels: tt.containerLabels}
			}
			res := IntrospectionResult{Images: map[ImageDigestID]image.InspectResponse{
				tt.image: {
					ID:     tt.image.String(),
					Config: &dockerspec.DockerOCIImageConfig{ImageConfig: ocispec.ImageConfig{Labels: tt.labels}},
				},
			}}

			// Act
			id, ref, ok := ResolveUpstream(res, c)

			// Assert
			assert.Equal(t, tt.wantID, id)
			assert.Equal(t, tt.want, ref)
			assert.Equal(t, tt.wantOK, ok)
		})
	}
}

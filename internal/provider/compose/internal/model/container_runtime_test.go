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

	"github.com/moby/moby/api/types/system"
	"github.com/stretchr/testify/assert"

	"github.com/greenmaskio/arcave/internal/model"
)

func TestNewContainerRuntime(t *testing.T) {
	tests := []struct {
		name       string
		version    string
		components []system.ComponentVersion
		want       ContainerRuntime
	}{
		{
			name:    "Docker",
			version: "29.8.2",
			components: []system.ComponentVersion{
				{Name: "Engine", Version: "29.8.2"}, {Name: "containerd", Version: "2.1.0"},
			},
			want: ContainerRuntime{Kind: ContainerRuntimeDocker, Version: "29.8.2"},
		},
		{
			name:    "Podman, by its component",
			version: "4.9.4",
			components: []system.ComponentVersion{
				{Name: "Podman Engine", Version: "6.1.4"}, {Name: "Conmon", Version: "2.1.13"},
			},
			want: ContainerRuntime{Kind: ContainerRuntimePodman, Version: "4.9.4"},
		},
		{
			name:    "Podman listing a plain Engine first",
			version: "6.1.4",
			components: []system.ComponentVersion{
				{Name: "Engine", Version: "6.1.4"}, {Name: "Podman Engine", Version: "6.1.4"},
			},
			want: ContainerRuntime{Kind: ContainerRuntimePodman, Version: "6.1.4"},
		},
		{
			name:    "no components at all",
			version: "24.0.7",
			want:    ContainerRuntime{Kind: ContainerRuntimeDocker, Version: "24.0.7"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			got := NewContainerRuntime(tt.version, tt.components)

			// Assert
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestIsDockerDesktop(t *testing.T) {
	tests := []struct {
		name string
		info system.Info
		want bool
	}{
		{name: "Docker Desktop", info: system.Info{OperatingSystem: "Docker Desktop"}, want: true},
		{name: "a Linux host's Docker", info: system.Info{OperatingSystem: "Ubuntu 24.04.1 LTS"}},
		{name: "OrbStack", info: system.Info{OperatingSystem: "OrbStack"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			got := IsDockerDesktop(tt.info)

			// Assert
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestNewContainerPlatform(t *testing.T) {
	tests := []struct {
		name string
		info system.Info
		want ContainerPlatform
	}{
		{name: "Docker Desktop", info: system.Info{OperatingSystem: "Docker Desktop"}, want: ContainerPlatformDockerDesktop},
		{name: "a Linux host's Docker", info: system.Info{OperatingSystem: "Ubuntu 24.04.1 LTS"}},
		{name: "a Podman machine", info: system.Info{OperatingSystem: "fedora"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			got := NewContainerPlatform(tt.info)

			// Assert
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestNewRuntimeChangedNotices(t *testing.T) {
	var (
		desktop = CaptureRuntime{Kind: ContainerRuntimeDocker, Platform: ContainerPlatformDockerDesktop}
		engine  = CaptureRuntime{Kind: ContainerRuntimeDocker}
		podman  = CaptureRuntime{Kind: ContainerRuntimePodman}
	)
	tests := []struct {
		name    string
		taken   CaptureRuntime
		current CaptureRuntime
		want    []model.Notice
	}{
		{name: "the same runtime", taken: desktop, current: desktop},
		{
			name:    "another platform",
			taken:   desktop,
			current: engine,
			want: []model.Notice{{
				Code:    NoticeCodeRuntimeChanged,
				Message: "the savepoint was taken on Docker Desktop and is built on Docker Engine",
				Hint:    "bind mount paths and engine defaults may differ between them",
			}},
		},
		{
			name:    "another engine",
			taken:   podman,
			current: engine,
			want: []model.Notice{{
				Code:    NoticeCodeRuntimeChanged,
				Message: "the savepoint was taken on Podman and is built on Docker Engine",
				Hint:    "bind mount paths and engine defaults may differ between them",
			}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			got := NewRuntimeChangedNotices(tt.taken, tt.current)

			// Assert
			assert.Equal(t, tt.want, got)
		})
	}
}

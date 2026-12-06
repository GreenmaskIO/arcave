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
	"fmt"

	"github.com/moby/moby/api/types/system"

	"github.com/greenmaskio/arcave/internal/model"
)

// podmanEngine is the component Podman's `docker version` names itself by.
const podmanEngine = "Podman Engine"

// dockerDesktopOperatingSystem is what `docker info` reports on Docker Desktop, whatever host it runs on.
const dockerDesktopOperatingSystem = "Docker Desktop"

// ContainerRuntimeKind is the engine behind the Docker API arcave talks to.
type ContainerRuntimeKind string

const (
	ContainerRuntimeDocker ContainerRuntimeKind = "docker"
	ContainerRuntimePodman ContainerRuntimeKind = "podman"
)

// ContainerPlatform is what an engine runs inside, when arcave tells it apart; empty is a host of its own.
type ContainerPlatform string

const ContainerPlatformDockerDesktop ContainerPlatform = "docker-desktop"

// NoticeCodeRuntimeChanged is a savepoint built on another engine or platform than it was taken on.
const NoticeCodeRuntimeChanged model.NoticeCode = "runtime-changed"

// ContainerRuntime is the engine a daemon answers as.
type ContainerRuntime struct {
	Kind ContainerRuntimeKind
	// Version is the daemon's version as `docker version` reports it.
	Version string
}

// NewContainerRuntime names the engine a `docker version` answer describes: Podman when
// a component names itself so, Docker otherwise.
func NewContainerRuntime(version string, components []system.ComponentVersion) ContainerRuntime {
	kind := ContainerRuntimeDocker
	for _, component := range components {
		if component.Name == podmanEngine {
			kind = ContainerRuntimePodman
		}
	}
	return ContainerRuntime{
		Kind:    kind,
		Version: version,
	}
}

// IsDockerDesktop reports whether a `docker info` answer is Docker Desktop's: a Docker engine in a
// VM of its own, which is no engine kind of its own.
func IsDockerDesktop(info system.Info) bool {
	return info.OperatingSystem == dockerDesktopOperatingSystem
}

// NewContainerPlatform names the platform a `docker info` answer describes.
func NewContainerPlatform(info system.Info) ContainerPlatform {
	if IsDockerDesktop(info) {
		return ContainerPlatformDockerDesktop
	}
	return ""
}

// CaptureRuntime is the engine and platform a savepoint is taken on. Its json tags are the record's.
type CaptureRuntime struct {
	Kind     ContainerRuntimeKind `json:"kind"`
	Platform ContainerPlatform    `json:"platform,omitempty"`
}

// String names the runtime as a user knows it.
func (m CaptureRuntime) String() string {
	switch {
	case m.Platform == ContainerPlatformDockerDesktop:
		return "Docker Desktop"
	case m.Kind == ContainerRuntimePodman:
		return "Podman"
	default:
		return "Docker Engine"
	}
}

// NewRuntimeChangedNotices say that a savepoint taken on one runtime is built on another; none
// when both are the same.
func NewRuntimeChangedNotices(taken, current CaptureRuntime) []model.Notice {
	if taken == current {
		return nil
	}
	return []model.Notice{{
		Code:    NoticeCodeRuntimeChanged,
		Message: fmt.Sprintf("the savepoint was taken on %s and is built on %s", taken, current),
		Hint:    "bind mount paths and engine defaults may differ between them",
	}}
}

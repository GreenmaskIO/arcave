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
	"fmt"

	"github.com/moby/moby/api/types/system"
	"github.com/moby/moby/client"

	composemodel "github.com/greenmaskio/arcave/internal/provider/compose/internal/model"
)

// runtimeReader is the two calls ReadRuntime makes.
type runtimeReader interface {
	ServerVersion(ctx context.Context, options client.ServerVersionOptions) (client.ServerVersionResult, error)
	Info(ctx context.Context, options client.InfoOptions) (client.SystemInfoResult, error)
}

// ReadRuntime asks the daemon which engine it is and what it runs inside
// (composemodel.NewContainerRuntime), and hands back what `docker info` says of it.
func ReadRuntime(ctx context.Context, api runtimeReader) (composemodel.ContainerRuntime, system.Info, error) {
	version, err := api.ServerVersion(ctx, client.ServerVersionOptions{})
	if err != nil {
		return composemodel.ContainerRuntime{}, system.Info{}, fmt.Errorf("read the daemon version: %w", err)
	}
	info, err := api.Info(ctx, client.InfoOptions{})
	if err != nil {
		return composemodel.ContainerRuntime{}, system.Info{}, fmt.Errorf("read the daemon info: %w", err)
	}
	return composemodel.NewContainerRuntime(version.Version, version.Components, info.Info), info.Info, nil
}

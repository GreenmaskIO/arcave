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
	"fmt"
	"maps"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/rs/zerolog"
)

// keepSharedNetworks returns project with each network still holding another compose project's
// containers made external, so compose does not recreate it; project itself is not modified.
func (s *Deployer) keepSharedNetworks(ctx context.Context, project *types.Project) (*types.Project, error) {
	shared := map[string]types.NetworkConfig{}
	for key, network := range project.Networks {
		if network.External {
			continue
		}
		containers, err := s.networkReader.ReadNetworkContainers(ctx, network.Name)
		if err != nil {
			return nil, fmt.Errorf("read the containers on network %s: %w", network.Name, err)
		}
		if len(containers) == 0 {
			continue
		}
		zerolog.Ctx(ctx).Info().Str("network", network.Name).Strs("containers", containers).
			Msg("network shared with containers outside the compose project; kept as it is")
		shared[key] = types.NetworkConfig{Name: network.Name, External: true}
	}
	if len(shared) == 0 {
		return project, nil
	}
	kept := *project
	kept.Networks = maps.Clone(project.Networks)
	maps.Copy(kept.Networks, shared)
	return &kept, nil
}

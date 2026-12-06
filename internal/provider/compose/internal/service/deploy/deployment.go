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
	"maps"
	"slices"
	"time"

	"github.com/compose-spec/compose-go/v2/types"

	"github.com/greenmaskio/arcave/internal/model"
	composemodel "github.com/greenmaskio/arcave/internal/provider/compose/internal/model"
)

// newDeployment is deployment, as core names it, built now of project with the recorded replicas.
func newDeployment(
	deployment model.SavepointDeployment, project *types.Project, recorded []recordedReplica,
) composemodel.Deployment {
	return composemodel.Deployment{
		SavepointDeployment: model.SavepointDeployment{
			DeployedAt:    time.Now(),
			ArcaveProject: deployment.ArcaveProject,
			Session:       deployment.Session,
			Savepoint:     deployment.Savepoint,
		},
		ServiceReplicas: newDeployedReplicas(project, recorded),
	}
}

// newDeployedReplicas are the replica numbers each service of project is built with: the recorded
// ones, else the service's scale; a service scaled to none is left out.
func newDeployedReplicas(project *types.Project, recorded []recordedReplica) map[string][]int {
	numbers := map[string][]int{}
	for _, replica := range recorded {
		numbers[replica.service] = append(numbers[replica.service], replica.number)
	}
	replicas := make(map[string][]int, len(project.Services))
	for name, service := range project.Services {
		serviceNumbers := slices.Sorted(slices.Values(numbers[name]))
		if len(serviceNumbers) == 0 {
			for number := range service.GetScale() {
				serviceNumbers = append(serviceNumbers, number+1)
			}
		}
		if len(serviceNumbers) > 0 {
			replicas[name] = serviceNumbers
		}
	}
	return replicas
}

// withBuildLabels is a copy of project whose every service carries the deployment's labels and every
// network and named volume it creates the deployment's origin; an external one is left bare, project
// itself as it is.
func withBuildLabels(project *types.Project, deployment composemodel.Deployment) *types.Project {
	var (
		deploymentLabels = composemodel.NewDeploymentLabels(deployment)
		originLabels     = composemodel.NewOriginLabels(deployment)
		labeled          = *project
	)
	labeled.Services = make(types.Services, len(project.Services))
	for name, service := range project.Services {
		service.Labels = withLabels(service.Labels, deploymentLabels)
		labeled.Services[name] = service
	}
	labeled.Networks = maps.Clone(project.Networks)
	for key, network := range project.Networks {
		if !network.External {
			network.Labels = withLabels(network.Labels, originLabels)
		}
		labeled.Networks[key] = network
	}
	labeled.Volumes = maps.Clone(project.Volumes)
	for key, volume := range project.Volumes {
		if !volume.External {
			volume.Labels = withLabels(volume.Labels, originLabels)
		}
		labeled.Volumes[key] = volume
	}
	return &labeled
}

// withLabels is a copy of labels with added over it.
func withLabels(labels types.Labels, added map[string]string) types.Labels {
	merged := make(types.Labels, len(labels)+len(added))
	maps.Copy(merged, labels)
	maps.Copy(merged, added)
	return merged
}

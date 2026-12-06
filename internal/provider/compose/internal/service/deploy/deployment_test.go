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
	"testing"
	"time"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/stretchr/testify/assert"

	"github.com/greenmaskio/arcave/internal/model"
	composemodel "github.com/greenmaskio/arcave/internal/provider/compose/internal/model"
	"github.com/greenmaskio/arcave/internal/provider/compose/internal/utils/composetest"
)

func TestNewDeployedReplicas(t *testing.T) {
	// Arrange
	scaleTwo, scaleZero := 2, 0
	project := &types.Project{Name: composetest.DemoProject, Services: types.Services{
		"db":      {Name: "db"},
		"web":     {Name: "web", Scale: &scaleTwo},
		"app":     {Name: "app"},
		"migrate": {Name: "migrate"},
		"idle":    {Name: "idle", Scale: &scaleZero},
	}}
	recorded := []recordedReplica{
		{service: "db", number: 3},
		{service: "db", number: 1},
		{service: "app", number: 1},
	}

	// Act
	replicas := newDeployedReplicas(project, recorded)

	// Assert
	assert.Equal(t, map[string][]int{
		"db":      {1, 3},
		"web":     {1, 2},
		"app":     {1},
		"migrate": {1},
	}, replicas, "a recorded gap stays, a service recorded with no replica runs at its scale, one scaled to none is left out")
}

// Every service carries the deployment, every network and named volume the build creates its
// origin; an external one, which compose does not create, carries nothing of arcave's.
func TestWithBuildLabels(t *testing.T) {
	// Arrange
	deployment := composemodel.Deployment{
		SavepointDeployment: model.SavepointDeployment{
			DeployedAt:    time.Date(2026, 12, 6, 19, 0, 0, 0, time.UTC),
			ArcaveProject: composetest.DemoArcaveProject,
			Session:       composetest.DefaultSessionRef,
			Savepoint: model.DeployedSavepoint{
				ID:        "019e843e-1650-7000-8000-000000000000",
				Name:      "sp1",
				CreatedAt: time.Date(2026, 12, 6, 18, 0, 0, 0, time.UTC),
			},
		},
		ServiceReplicas: map[string][]int{composetest.DemoService: {1}},
	}
	project := &types.Project{
		Name: composetest.DemoProject,
		Services: types.Services{
			composetest.DemoService: {Name: composetest.DemoService, Labels: types.Labels{"keep": "me"}},
		},
		Volumes: types.Volumes{
			"db":   {Name: composetest.DemoVolumeName, Labels: types.Labels{"keep": "me"}},
			"data": {Name: "data", External: true},
		},
		Networks: types.Networks{
			"default": {Name: "demo_default"},
			"shared":  {Name: "shared", External: true},
		},
	}
	withKept := func(labels map[string]string) types.Labels {
		merged := types.Labels{"keep": "me"}
		maps.Copy(merged, labels)
		return merged
	}

	// Act
	labeled := withBuildLabels(project, deployment)

	// Assert
	assert.Equal(t, withKept(composemodel.NewDeploymentLabels(deployment)), labeled.Services[composetest.DemoService].Labels)
	assert.Equal(t, withKept(composemodel.NewOriginLabels(deployment)), labeled.Volumes["db"].Labels)
	assert.Equal(t, types.Labels(composemodel.NewOriginLabels(deployment)), labeled.Networks["default"].Labels)
	assert.Nil(t, labeled.Volumes["data"].Labels, "an external volume is not arcave's to label")
	assert.Nil(t, labeled.Networks["shared"].Labels, "nor an external network")
	assert.Equal(t, types.Labels{"keep": "me"}, project.Services[composetest.DemoService].Labels, "the project handed in is left as it is")
	assert.Equal(t, types.Labels{"keep": "me"}, project.Volumes["db"].Labels)
	assert.Nil(t, project.Networks["default"].Labels)
}

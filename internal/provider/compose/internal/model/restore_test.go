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

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/stretchr/testify/assert"

	"github.com/greenmaskio/arcave/internal/model"
)

// Volumes are counted always and layers when restored; what preparing warned of is said first, the
// leftover volumes next, the writable layers' hint last.
func TestNewRestoreSummary(t *testing.T) {
	layersHint := model.Notice{
		Message: "the containers run on the savepoint's writable layers",
		Hint:    "`docker compose up` of your compose file recreates them on its images and drops those layers",
	}
	runtimeChanged := model.Notice{Code: NoticeCodeRuntimeChanged, Message: "the savepoint was taken on Podman"}
	tests := []struct {
		name       string
		detail     RestoreDetail
		prepared   []model.Notice
		leftover   []string
		undeclared []string
		want       model.RestoreSummary
	}{
		{name: "nothing restored", want: model.RestoreSummary{Units: []model.UnitTotal{{Kind: model.UnitKindVolumes}}}},
		{
			name:   "the writable layers alone",
			detail: RestoreDetail{Volumes: []Volume{{}}, WritableLayers: []WritableLayerRestoreResult{{}}},
			want: model.RestoreSummary{
				Units:   []model.UnitTotal{{Kind: model.UnitKindVolumes, Count: 1}, {Kind: model.UnitKindLayers, Count: 1}},
				Notices: []model.Notice{layersHint},
			},
		},
		{
			name:     "the leftover volumes, then the writable layers",
			detail:   RestoreDetail{WritableLayers: []WritableLayerRestoreResult{{}}},
			leftover: []string{"shop_pgdata", "shop_cache"},
			want: model.RestoreSummary{
				Units:   []model.UnitTotal{{Kind: model.UnitKindVolumes}, {Kind: model.UnitKindLayers, Count: 1}},
				Notices: append(NewLeftoverVolumeNotices([]string{"shop_pgdata", "shop_cache"}), layersHint),
			},
		},
		{
			name:       "the leftover volumes, the undeclared ones kept, then the writable layers",
			detail:     RestoreDetail{WritableLayers: []WritableLayerRestoreResult{{}}},
			leftover:   []string{"shop_pgdata"},
			undeclared: []string{"shop_cache"},
			want: model.RestoreSummary{
				Units: []model.UnitTotal{{Kind: model.UnitKindVolumes}, {Kind: model.UnitKindLayers, Count: 1}},
				Notices: append(NewLeftoverVolumeNotices([]string{"shop_pgdata"}),
					model.Notice{
						Code:    NoticeCodeVolumeUndeclared,
						Message: "volume shop_cache is not part of the savepoint and was kept with its data: the next savepoint captures it",
						Hint:    "`docker volume rm shop_cache` removes it",
					},
					layersHint),
			},
		},
		{
			name:     "what preparing warned of, then the leftover volumes",
			prepared: []model.Notice{runtimeChanged},
			leftover: []string{"shop_pgdata"},
			want: model.RestoreSummary{
				Units:   []model.UnitTotal{{Kind: model.UnitKindVolumes}},
				Notices: append([]model.Notice{runtimeChanged}, NewLeftoverVolumeNotices([]string{"shop_pgdata"})...),
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			got := NewRestoreSummary(tt.detail, tt.prepared, tt.leftover, tt.undeclared)

			// Assert
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestNewLeftoverVolumeNotices(t *testing.T) {
	// Act
	got := NewLeftoverVolumeNotices([]string{"shop_pgdata"})

	// Assert
	assert.Equal(t, []model.Notice{{
		Message: "volume shop_pgdata outlived the compose project's containers and was overwritten: " +
			"no safety snapshot holds what it held",
		Hint:   "compose.leftover_volumes: refuse refuses such a rollback before anything is written",
		Severe: true,
	}}, got)
}

// A volume the compose project owns is undeclared when the target neither declares it in its spec
// nor restores it.
func TestNewUndeclaredVolumes(t *testing.T) {
	target := Target{
		Project: &types.Project{Volumes: types.Volumes{"db": {Name: "shop_pgdata"}}},
		Savepoint: Savepoint{Detail: SavepointDetail{Stats: []SnapshotStat{
			{Volume: Volume{Named: &VolumePropertiesNamed{VolumeName: "shop_uploads"}}},
			{Volume: Volume{Bind: &VolumePropertiesBind{}}},
		}}},
	}
	tests := []struct {
		name  string
		owned map[string]bool
		want  []string
	}{
		{name: "nothing owned"},
		{name: "declared and restored alone", owned: map[string]bool{"shop_pgdata": true, "shop_uploads": true}},
		{
			name:  "volumes the target knows nothing of, sorted",
			owned: map[string]bool{"shop_pgdata": true, "shop_search": true, "shop_cache": true},
			want:  []string{"shop_cache", "shop_search"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			got := NewUndeclaredVolumes(tt.owned, target)

			// Assert
			assert.Equal(t, tt.want, got)
		})
	}
}

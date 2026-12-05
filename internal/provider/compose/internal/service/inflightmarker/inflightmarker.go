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

// Package inflightmarker keeps the marker of an interrupted rollback on the daemon it guards, as
// the labels of an empty volume per write.
package inflightmarker

import (
	"context"
	"errors"
	"fmt"

	"github.com/greenmaskio/arcave/internal/model"
	"github.com/greenmaskio/arcave/internal/provider/compose/internal/service/servicevolume"
)

// errAnotherComposeProject refuses a marker of a compose project the store does not write.
var errAnotherComposeProject = errors.New("the inflight marker names another compose project")

// markerReader lists every marker volume of the arcave project.
type markerReader interface {
	List(ctx context.Context) ([]servicevolume.Volume, error)
}

// markerWriter replaces and clears the marker volumes the compose project wrote.
type markerWriter interface {
	Replace(ctx context.Context, labels map[string]string) (string, error)
	Clear(ctx context.Context) error
}

// Store is the marker of one arcave project on one daemon, written by one compose project; a
// reader takes the arcave project's newest volume.
type Store struct {
	arcaveProjectVolumes  markerReader
	composeProjectVolumes markerWriter
	arcaveProject         model.ArcaveProjectName
	composeProject        model.DockerComposeProjectName
}

// NewStore is the marker of arcaveProject that composeProject writes and clears; it never removes
// another compose project's.
func NewStore(
	api servicevolume.DockerAPI, arcaveProject model.ArcaveProjectName, composeProject model.DockerComposeProjectName,
) *Store {
	return newStore(
		servicevolume.New(api, kind, servicevolume.Key{
			ArcaveProject: arcaveProject,
		}),
		servicevolume.New(api, kind, servicevolume.Key{
			ArcaveProject:  arcaveProject,
			ComposeProject: composeProject,
		}),
		arcaveProject, composeProject,
	)
}

// newStore is the marker read off arcaveProjectVolumes and written to composeProjectVolumes.
func newStore(
	arcaveProjectVolumes markerReader,
	composeProjectVolumes markerWriter,
	arcaveProject model.ArcaveProjectName,
	composeProject model.DockerComposeProjectName,
) *Store {
	return &Store{
		arcaveProjectVolumes:  arcaveProjectVolumes,
		composeProjectVolumes: composeProjectVolumes,
		arcaveProject:         arcaveProject,
		composeProject:        composeProject,
	}
}

// Get reads the newest marker; found is false when none stands. A marker volume whose labels do
// not read is an error naming it.
func (s *Store) Get(ctx context.Context) (marker model.InflightMarker, found bool, err error) {
	volumes, err := s.arcaveProjectVolumes.List(ctx)
	if err != nil {
		return model.InflightMarker{}, false, err
	}
	var (
		newest     model.InflightMarker
		newestName string
	)
	for _, v := range volumes {
		parsed, err := parseInflightMarkerVolume(v.Labels)
		if err != nil {
			return model.InflightMarker{}, false, kind.NewUnreadableError(v.Name, err)
		}
		if newestName == "" || isNewer(parsed.Marker, v.Name, newest, newestName) {
			newest = parsed.Marker
			newestName = v.Name
		}
	}
	return newest, newestName != "", nil
}

// Put records marker in a new volume, since a volume's labels never change, then removes the
// compose project's older ones; an older one left is an error, the new marker standing.
func (s *Store) Put(ctx context.Context, marker model.InflightMarker) error {
	if marker.ComposeProject != s.composeProject {
		return fmt.Errorf("%w: the marker names %q, the store %q",
			errAnotherComposeProject, marker.ComposeProject, s.composeProject)
	}
	markerVolume := inflightMarkerVolume{
		ArcaveProject: s.arcaveProject,
		Marker:        marker,
	}
	if _, err := s.composeProjectVolumes.Replace(ctx, markerVolume.Labels()); err != nil {
		return err
	}
	return nil
}

// Clear removes the compose project's marker volumes, never another's; none is already cleared.
func (s *Store) Clear(ctx context.Context) error {
	return s.composeProjectVolumes.Clear(ctx)
}

// isNewer reports whether the marker of volume name is newer than other's: by its time, then by
// the volume's name.
func isNewer(marker model.InflightMarker, name string, other model.InflightMarker, otherName string) bool {
	if !marker.At.Equal(other.At) {
		return marker.At.After(other.At)
	}
	return name > otherName
}

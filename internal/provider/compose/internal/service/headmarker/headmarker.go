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

// Package headmarker keeps, on the daemon, the savepoint a compose project's environment stands
// at, as the labels of an empty volume per write.
package headmarker

import (
	"context"
	"errors"
	"fmt"

	"github.com/greenmaskio/arcave/internal/model"
	"github.com/greenmaskio/arcave/internal/provider/compose/internal/service/servicevolume"
)

// errAnotherComposeProject refuses a marker of a compose project the store does not write.
var errAnotherComposeProject = errors.New("the head marker names another compose project")

// markerVolumes are the head marker volumes of one compose project, any arcave project's.
type markerVolumes interface {
	List(ctx context.Context) ([]servicevolume.Volume, error)
	Replace(ctx context.Context, labels map[string]string) (string, error)
	Clear(ctx context.Context) error
}

// Store is the head marker of one compose project on one daemon: the newest volume stands,
// whichever arcave project wrote it.
type Store struct {
	volumes        markerVolumes
	composeProject model.DockerComposeProjectName
}

// NewStore is the head marker of composeProject on the daemon api reaches.
func NewStore(api servicevolume.DockerAPI, composeProject model.DockerComposeProjectName) *Store {
	return newStore(servicevolume.New(api, kind, servicevolume.Key{ComposeProject: composeProject}), composeProject)
}

func newStore(volumes markerVolumes, composeProject model.DockerComposeProjectName) *Store {
	return &Store{
		volumes:        volumes,
		composeProject: composeProject,
	}
}

// Get reads the newest marker; found is false when none stands. A marker volume whose labels do
// not read is an error naming it.
func (s *Store) Get(ctx context.Context) (marker model.HeadMarker, found bool, err error) {
	volumes, err := s.volumes.List(ctx)
	if err != nil {
		return model.HeadMarker{}, false, err
	}
	var (
		newest     model.HeadMarker
		newestName string
	)
	for _, v := range volumes {
		parsed, err := parseLabels(v.Labels)
		if err != nil {
			return model.HeadMarker{}, false, kind.NewUnreadableError(v.Name, err)
		}
		if newestName == "" || isNewer(parsed, v.Name, newest, newestName) {
			newest = parsed
			newestName = v.Name
		}
	}
	return newest, newestName != "", nil
}

// Put records marker in a new volume, since a volume's labels never change, then removes the
// compose project's older ones; an older one left is an error, the new marker standing.
func (s *Store) Put(ctx context.Context, marker model.HeadMarker) error {
	if marker.ComposeProject != s.composeProject {
		return fmt.Errorf("%w: the marker names %q, the store %q",
			errAnotherComposeProject, marker.ComposeProject, s.composeProject)
	}
	if _, err := s.volumes.Replace(ctx, newLabels(marker)); err != nil {
		return err
	}
	return nil
}

// Clear removes the compose project's marker volumes, any arcave project's; none is already
// cleared.
func (s *Store) Clear(ctx context.Context) error {
	return s.volumes.Clear(ctx)
}

// isNewer reports whether the marker of volume name is newer than other's: by its time, then by
// the volume's name.
func isNewer(marker model.HeadMarker, name string, other model.HeadMarker, otherName string) bool {
	if !marker.At.Equal(other.At) {
		return marker.At.After(other.At)
	}
	return name > otherName
}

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

// Package servicevolume keeps arcave's own records on the daemon as empty volumes: what a record
// says is its volume's labels, and a volume is found by them, never by its name.
package servicevolume

import (
	"context"
	"errors"
	"fmt"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/google/uuid"
	"github.com/moby/moby/client"

	"github.com/greenmaskio/arcave/internal/model"
	composemodel "github.com/greenmaskio/arcave/internal/provider/compose/internal/model"
)

const (
	// volumeDriver is the driver of a service volume, which holds no data.
	volumeDriver = "local"
	// maxVolumeNameProject caps the compose project in a service volume's name, which the daemon
	// holds to a file name's length; the label keeps it whole.
	maxVolumeNameProject = 64

	labelArcaveProject  = "arcave-project"
	labelComposeProject = "compose-project"
)

var (
	// errNoComposeProject refuses a write through a Store whose Key names no compose project.
	errNoComposeProject = errors.New("the service volume store names no compose project to write for")
	errCreatedAtBlank   = errors.New("created at: blank")
)

// DockerAPI is the slice of the Docker API a Store calls.
type DockerAPI interface {
	VolumeList(ctx context.Context, options client.VolumeListOptions) (client.VolumeListResult, error)
	VolumeCreate(ctx context.Context, options client.VolumeCreateOptions) (client.VolumeCreateResult, error)
	VolumeRemove(ctx context.Context, volumeID string, options client.VolumeRemoveOptions) (client.VolumeRemoveResult, error)
}

// Kind is one use of a service volume: Name is its segment of a volume's name
// (arcave-<name>-…) and of its labels (io.arcave.<name>.*), Noun what errors call it.
type Kind struct {
	Name string
	Noun string
}

// Label is the kind's label called name.
func (m Kind) Label(name string) composemodel.SystemLabel {
	return composemodel.SystemLabel(composemodel.SystemLabelPrefix + m.Name + "." + name)
}

// NewUnreadableError names a volume of the kind that cannot be read and how to forget it.
func (m Kind) NewUnreadableError(name string, err error) error {
	return fmt.Errorf("reading the %s volume %s (docker volume rm %s forgets it): %w", m.Noun, name, name, err)
}

// Key is whose volumes of a kind a Store works on, by the kind's arcave-project and
// compose-project labels; a zero field is any.
type Key struct {
	ArcaveProject  model.ArcaveProjectName
	ComposeProject model.DockerComposeProjectName
}

// Volume is a service volume as the daemon lists it.
type Volume struct {
	Name   string
	Labels map[string]string
	// CreatedAt is the daemon's CreatedAt as listed, read by ParseCreatedAt.
	CreatedAt string
}

// ParseCreatedAt reads when the daemon created the volume, on its clock and to the second; one
// that does not read is an error.
func (m Volume) ParseCreatedAt() (time.Time, error) {
	if m.CreatedAt == "" {
		return time.Time{}, errCreatedAtBlank
	}
	createdAt, err := time.Parse(time.RFC3339Nano, m.CreatedAt)
	if err != nil {
		return time.Time{}, fmt.Errorf("created at: %w", err)
	}
	return createdAt, nil
}

// FindNewest reads every volume's labels with parse and returns the newest record: by the time
// parse reads, then by the volume's name. found is false for no volume; labels that do not read
// are an error naming their volume.
func FindNewest[T any](
	kind Kind, volumes []Volume, parse func(labels map[string]string) (T, time.Time, error),
) (newest T, found bool, err error) {
	var (
		newestAt   time.Time
		newestName string
	)
	for _, v := range volumes {
		parsed, at, err := parse(v.Labels)
		if err != nil {
			var zero T
			return zero, false, kind.NewUnreadableError(v.Name, err)
		}
		if newestName == "" || at.After(newestAt) || at.Equal(newestAt) && v.Name > newestName {
			newest = parsed
			newestAt = at
			newestName = v.Name
		}
	}
	return newest, newestName != "", nil
}

// Store is the service volumes of one kind under one key on one daemon; it sees and removes no
// other volume.
type Store struct {
	api     DockerAPI
	kind    Kind
	key     Key
	timeout time.Duration
}

// New is the volumes of kind under key on the daemon api reaches.
func New(api DockerAPI, kind Kind, key Key) *Store {
	return &Store{
		api:  api,
		kind: kind,
		key:  key,
	}
}

// SetTimeout bounds each call to the daemon; zero, the default, leaves it to the context.
func (s *Store) SetTimeout(timeout time.Duration) *Store {
	s.timeout = timeout
	return s
}

// Create records labels, and the key's own, in a new volume and returns its name; the key must
// name a compose project.
func (s *Store) Create(ctx context.Context, labels map[string]string) (string, error) {
	if s.key.ComposeProject == "" {
		return "", errNoComposeProject
	}
	suffix, err := uuid.NewV7()
	if err != nil {
		return "", fmt.Errorf("naming the %s volume: %w", s.kind.Noun, err)
	}
	name := newVolumeName(s.kind, s.key.ComposeProject, suffix.String())
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	if _, err := s.api.VolumeCreate(ctx, client.VolumeCreateOptions{
		Name:   name,
		Driver: volumeDriver,
		Labels: s.newLabels(labels),
	}); err != nil {
		return "", fmt.Errorf("creating the %s volume %s: %w", s.kind.Noun, name, err)
	}
	return name, nil
}

// List reads every volume of the kind under the key.
func (s *Store) List(ctx context.Context) ([]Volume, error) {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	listed, err := s.api.VolumeList(ctx, client.VolumeListOptions{Filters: s.newFilters()})
	if err != nil {
		return nil, fmt.Errorf("listing the %s volumes: %w", s.kind.Noun, err)
	}
	volumes := make([]Volume, len(listed.Items))
	for i, item := range listed.Items {
		volumes[i] = Volume{
			Name:      item.Name,
			Labels:    item.Labels,
			CreatedAt: item.CreatedAt,
		}
	}
	return volumes, nil
}

// Remove removes the volume called name; one already gone is removed.
func (s *Store) Remove(ctx context.Context, name string) error {
	ctx, cancel := s.withTimeout(ctx)
	defer cancel()
	if _, err := s.api.VolumeRemove(ctx, name, client.VolumeRemoveOptions{}); err != nil && !cerrdefs.IsNotFound(err) {
		return fmt.Errorf("removing the %s volume %s: %w", s.kind.Noun, name, err)
	}
	return nil
}

// Replace records labels in a new volume, since a volume's labels never change, then removes the
// key's earlier ones; a failure past the creation names the new volume, which stands.
func (s *Store) Replace(ctx context.Context, labels map[string]string) (string, error) {
	name, err := s.Create(ctx, labels)
	if err != nil {
		return "", err
	}
	volumes, err := s.List(ctx)
	if err != nil {
		return "", fmt.Errorf("the %s volume %s is written, the volumes before it are not removed: %w",
			s.kind.Noun, name, err)
	}
	var errs []error
	for _, v := range volumes {
		if v.Name == name {
			continue
		}
		if err := s.Remove(ctx, v.Name); err != nil {
			errs = append(errs, err)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return "", fmt.Errorf("the %s volume %s is written, the volumes before it are not removed: %w",
			s.kind.Noun, name, err)
	}
	return name, nil
}

// Clear removes every volume of the kind under the key; none is already cleared.
func (s *Store) Clear(ctx context.Context) error {
	volumes, err := s.List(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, v := range volumes {
		if err := s.Remove(ctx, v.Name); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// newLabels is labels with the key's own over them.
func (s *Store) newLabels(labels map[string]string) map[string]string {
	merged := make(map[string]string, len(labels)+2)
	for name, value := range labels {
		merged[name] = value
	}
	if s.key.ArcaveProject != "" {
		merged[s.kind.Label(labelArcaveProject).String()] = s.key.ArcaveProject.String()
	}
	merged[s.kind.Label(labelComposeProject).String()] = s.key.ComposeProject.String()
	return merged
}

// newFilters selects the kind's volumes under the key: by the labels the key names, or by the
// kind's compose-project label alone, which every volume of it carries.
func (s *Store) newFilters() client.Filters {
	var selectors []string
	if s.key.ArcaveProject != "" {
		selectors = append(selectors, s.kind.Label(labelArcaveProject).String()+"="+s.key.ArcaveProject.String())
	}
	switch {
	case s.key.ComposeProject != "":
		selectors = append(selectors, s.kind.Label(labelComposeProject).String()+"="+s.key.ComposeProject.String())
	case len(selectors) == 0:
		selectors = append(selectors, s.kind.Label(labelComposeProject).String())
	}
	return make(client.Filters).Add("label", selectors...)
}

// withTimeout bounds ctx by the store's timeout, if it has one.
func (s *Store) withTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if s.timeout <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, s.timeout)
}

// newVolumeName is the name of a volume of kind for composeProject; suffix tells one volume from
// the next.
func newVolumeName(kind Kind, composeProject model.DockerComposeProjectName, suffix string) string {
	project := composeProject.String()
	if len(project) > maxVolumeNameProject {
		project = project[:maxVolumeNameProject]
	}
	return "arcave-" + kind.Name + "-" + project + "-" + suffix
}

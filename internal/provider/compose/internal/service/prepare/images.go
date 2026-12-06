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

package prepare

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/rs/zerolog"

	"github.com/greenmaskio/arcave/internal/model"
	composemodel "github.com/greenmaskio/arcave/internal/provider/compose/internal/model"
)

// errImageNotRecorded refuses arcave.image.restore: savepoint on a service whose image the savepoint
// does not name, or names twice.
var errImageNotRecorded = errors.New("the savepoint does not name one image of the service")

// restoredImage is a service a rollback builds on the image the savepoint recorded: Tag names it
// in the daemon, Ref is what the service's image: said.
type restoredImage struct {
	Service string
	Tag     string
	Ref     string
}

// restoreImages tags arcave/…:sp-<savepoint id> the recorded image of every arcave.image.restore: savepoint
// service no restored layer builds; unavailable says why of each it cannot put back.
func (s *Preparer) restoreImages(
	ctx context.Context, savepoint composemodel.Savepoint, project *types.Project, layers []composemodel.WritableLayerRestoreResult,
) ([]restoredImage, []error, error) {
	var (
		restored    []restoredImage
		unavailable []error
	)
	for _, name := range slices.Sorted(maps.Keys(project.Services)) {
		svc := project.Services[name]
		value, ok := svc.Labels[string(composemodel.CaptureLabelImageRestore)]
		if !ok || slices.ContainsFunc(layers, func(r composemodel.WritableLayerRestoreResult) bool { return r.Service == name }) {
			continue
		}
		restore, ok := composemodel.ParseImageRestore(value)
		if !ok {
			return nil, nil, fmt.Errorf("%w: %s=%q on service %s: want current or savepoint",
				composemodel.ErrInvalidCapturePolicy, composemodel.CaptureLabelImageRestore, value, name)
		}
		if restore != composemodel.ImageRestoreSavepoint {
			continue
		}
		recorded, err := findRecordedImage(savepoint, svc.Image)
		if err != nil {
			unavailable = append(unavailable, fmt.Errorf("service %s: %w", name, err))
			continue
		}
		current, found, err := s.imageEngine.ImageRefID(ctx, svc.Image)
		if err != nil {
			return nil, nil, err
		}
		log := zerolog.Ctx(ctx).Info().Str("service", name).Str("image", svc.Image).Str("image_id", recorded.String())
		if found && current == recorded {
			log.Msg("the image is the savepoint's; nothing to restore")
			continue
		}
		held, err := s.imageRestorer.LoadStoredImage(ctx, recorded)
		if err != nil {
			return nil, nil, fmt.Errorf("service %s: %w", name, err)
		}
		if !held {
			unavailable = append(unavailable, fmt.Errorf("%w: service %s, image %s (%s)", errImageUnavailable, name, svc.Image, recorded))
			continue
		}
		tag := restoredImageTag(project.Name, savepoint.Header.ID, name, svc.Image)
		if err := s.imageEngine.TagImage(ctx, recorded, tag); err != nil {
			return nil, nil, err
		}
		log.Str("tag", tag).Msg("image restored from the savepoint")
		restored = append(restored, restoredImage{
			Service: name,
			Tag:     tag,
			Ref:     svc.Image,
		})
	}
	return restored, unavailable, nil
}

// findRecordedImage is the id of the one image the savepoint recorded under ref.
func findRecordedImage(savepoint composemodel.Savepoint, ref string) (composemodel.ImageDigestID, error) {
	familiar := model.ImageRef(ref).Familiar()
	var ids []composemodel.ImageDigestID
	for _, image := range savepoint.Detail.Images {
		if slices.ContainsFunc(image.Refs, func(r string) bool { return model.ImageRef(r).Familiar() == familiar }) {
			ids = append(ids, image.ID)
		}
	}
	if len(ids) != 1 {
		return "", fmt.Errorf("%w: %d recorded under %s", errImageNotRecorded, len(ids), ref)
	}
	return ids[0], nil
}

// retargetRestoredImages points every service in images, on a copy of the project, at its tag
// with pull_policy never, and names on it the image: it said, which the next capture records.
func retargetRestoredImages(project *types.Project, images []restoredImage) *types.Project {
	if len(images) == 0 {
		return project
	}
	retargeted := *project
	retargeted.Services = maps.Clone(project.Services)
	for _, image := range images {
		service := retargeted.Services[image.Service]
		service.Image = image.Tag
		service.PullPolicy = types.PullPolicyNever
		service.Labels = maps.Clone(service.Labels)
		if service.Labels == nil {
			service.Labels = types.Labels{}
		}
		service.Labels[string(composemodel.SystemLabelBaseImageRef)] = image.Ref
		retargeted.Services[image.Service] = service
	}
	return &retargeted
}

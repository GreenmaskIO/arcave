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

	composemodel "github.com/greenmaskio/arcave/internal/provider/compose/internal/model"
)

// errSpecRecordMismatch refuses a savepoint whose spec says it captured a unit its
// record does not hold.
var errSpecRecordMismatch = errors.New("the savepoint's spec names a capture its record does not hold")

// checkCaptureStamps logs what the rollback puts back, as the savepoint's capture stamps
// say, and refuses a capture a stamp names and the record does not hold.
func checkCaptureStamps(ctx context.Context, savepoint composemodel.Savepoint, project *types.Project) error {
	for _, name := range slices.Sorted(maps.Keys(project.Services)) {
		svc := project.Services[name]
		if err := checkLayerStamp(ctx, savepoint, name, svc); err != nil {
			return err
		}
		for _, mount := range svc.Volumes {
			stamp, ok, err := readStamp(svc, composemodel.NewMountStampLabel(mount.Target))
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
			event := stampEvent(ctx, name, stamp).Str("target", mount.Target)
			if !stamp.Capture {
				event.Msg(notRestoredMessage(mount))
				continue
			}
			if !recordHolds(savepoint, name, mount.Target) {
				return fmt.Errorf("%w: the mount at %s of service %s", errSpecRecordMismatch, mount.Target, name)
			}
			event.Msg("mount restored from the savepoint")
		}
	}
	return nil
}

// checkLayerStamp logs what the rollback puts back of a service's writable layers, and
// refuses a layer its stamp names and the record does not hold.
func checkLayerStamp(ctx context.Context, savepoint composemodel.Savepoint, name string, svc types.ServiceConfig) error {
	stamp, ok, err := readStamp(svc, composemodel.SystemLabelWritableLayerStamp)
	if err != nil || !ok {
		return err
	}
	event := stampEvent(ctx, name, stamp)
	if !stamp.Capture {
		event.Str("image", svc.Image).Msg("writable layer not in the savepoint: created fresh from its image")
		return nil
	}
	if !slices.ContainsFunc(savepoint.Detail.WritableLayers, func(c composemodel.WritableLayer) bool { return c.Service == name }) {
		if !isImageGone(savepoint, name) {
			return fmt.Errorf("%w: the writable layer of service %s", errSpecRecordMismatch, name)
		}
		event.Str("image", svc.Image).Msg("writable layer not in the savepoint, its image was gone: created fresh from its image")
		return nil
	}
	event.Msg("writable layer restored from the savepoint")
	return nil
}

// isImageGone reports whether the savepoint left a writable layer of service out because the daemon
// no longer held the image it ran on.
func isImageGone(savepoint composemodel.Savepoint, service string) bool {
	if savepoint.Detail.NotCovered == nil {
		return false
	}
	return slices.ContainsFunc(savepoint.Detail.NotCovered.WritableLayers, func(layer composemodel.SkippedWritableLayer) bool {
		return layer.Service == service && layer.Reason == composemodel.SkipReasonImageGone
	})
}

// readStamp reads one capture stamp of a service; ok is false when it carries none.
func readStamp(svc types.ServiceConfig, key composemodel.SystemLabel) (composemodel.CaptureStamp, bool, error) {
	value, ok := svc.Labels[string(key)]
	if !ok {
		return composemodel.CaptureStamp{}, false, nil
	}
	stamp, err := composemodel.ParseCaptureStamp(value)
	if err != nil {
		return composemodel.CaptureStamp{}, false, fmt.Errorf("service %s: %w", svc.Name, err)
	}
	return stamp, true, nil
}

// stampEvent is the log line of one stamp, its backend and why named.
func stampEvent(ctx context.Context, service string, stamp composemodel.CaptureStamp) *zerolog.Event {
	event := zerolog.Ctx(ctx).Info().Str("service", service).Str("origin", string(stamp.Origin))
	if stamp.Backend != "" {
		event = event.Str("backend", stamp.Backend)
	}
	if stamp.Source != "" {
		event = event.Str("reason", stamp.Source)
	}
	return event
}

// notRestoredMessage says what a rollback leaves of a mount the savepoint does not hold.
func notRestoredMessage(mount types.ServiceVolumeConfig) string {
	if mount.Type == types.VolumeTypeVolume && mount.Source == "" {
		return "mount not in the savepoint: created empty"
	}
	return "mount not in the savepoint: left as it is"
}

// recordHolds reports whether savepoint captured the volume or bind service mounts at target.
func recordHolds(savepoint composemodel.Savepoint, service, target string) bool {
	return slices.ContainsFunc(composemodel.VolumesOf(savepoint), func(volume composemodel.Volume) bool {
		switch {
		case volume.Bind != nil:
			return volume.Bind.Service == service && volume.Bind.Target == target
		case volume.Anon != nil:
			return volume.Anon.Service == service && volume.Anon.Target == target
		case volume.Named != nil:
			return slices.ContainsFunc(volume.Named.UsedBy, func(ref composemodel.ServiceReference) bool {
				return ref.Service == service && ref.Target == target
			})
		}
		return false
	})
}

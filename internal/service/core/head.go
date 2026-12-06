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

package core

import (
	"context"
	"fmt"
	"time"

	"github.com/greenmaskio/arcave/internal/model"
	"github.com/greenmaskio/arcave/internal/provider"
	"github.com/greenmaskio/arcave/pkg/progress"
)

// headNotWrittenNotice says what a build that could not record its head marker leaves behind.
const headNotWrittenNotice = "the head marker was not written, so the next savepoint records no parent: %s"

// readParent names the savepoint the environment stands at: by the head marker, else by the one
// build every part of live names. Another arcave project's is no parent.
func (s *Service) readParent(ctx context.Context, live provider.LiveWorkload) (*model.SavepointParent, error) {
	marker, found, err := s.headMarker.Get(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the head marker: %w", err)
	}
	if found {
		if marker.ArcaveProject != s.arcaveProject {
			return nil, nil
		}
		return &model.SavepointParent{
			Session: marker.Session,
			ID:      marker.Savepoint.ID,
			Name:    marker.Savepoint.Name,
		}, nil
	}
	deployment := live.Deployment()
	if deployment == nil || deployment.ArcaveProject != s.arcaveProject {
		return nil, nil
	}
	return &model.SavepointParent{
		Session: deployment.Session,
		ID:      deployment.Savepoint.ID,
		Name:    deployment.Savepoint.Name,
	}, nil
}

// beginReplacement clears the head marker, then writes a workflow's first inflight marker: all
// that precedes the first destructive step. A failed write puts the head marker back as it stood.
func (s *Service) beginReplacement(
	ctx context.Context, phase model.InflightPhase, targetID, safety model.SavepointID,
) error {
	// On a revertContext, as the inflight marker's first write.
	headCtx, cancel := revertContext(ctx)
	defer cancel()
	standing, found, err := s.headMarker.Get(headCtx)
	if err != nil {
		return fmt.Errorf("reading the head marker: %w", err)
	}
	if err := s.headMarker.Clear(headCtx); err != nil {
		return fmt.Errorf("clearing the head marker: %w", err)
	}
	if err := s.putFirstInflightMarker(ctx, phase, targetID, safety); err != nil {
		err = fmt.Errorf("recording the inflight marker: %w", err)
		if !found {
			return err
		}
		// Nothing was replaced: the environment still stands where the marker said.
		if headErr := s.headMarker.Put(headCtx, standing); headErr != nil {
			return fmt.Errorf("%w; putting the head marker back: %w", err, headErr)
		}
		return err
	}
	return nil
}

// putHeadMarker records that the environment stands at savepoint of session, brought there by
// operation; safety is the safety snapshot of the rollback that did, empty for none.
func (s *Service) putHeadMarker(
	ctx context.Context,
	operation model.HeadOperation,
	session model.SessionRef,
	savepoint model.Savepoint,
	safety model.SavepointID,
) error {
	// On a revertContext: the environment is consistent, and an interrupt now must not lose its marker.
	ctx, cancel := revertContext(ctx)
	defer cancel()
	return s.headMarker.Put(ctx, model.HeadMarker{
		ArcaveProject:  s.arcaveProject,
		ComposeProject: s.composeProject,
		Session:        session,
		Savepoint: model.SavepointRef{
			ID:   savepoint.ID,
			Name: savepoint.Name,
		},
		Operation: operation,
		Safety:    safety,
		At:        time.Now(),
	})
}

// putBuiltHeadMarker records the head marker of a build that succeeded; a failure is the result's
// notice, never the build's.
func (s *Service) putBuiltHeadMarker(
	ctx context.Context,
	operation model.HeadOperation,
	session model.SessionRef,
	savepoint model.Savepoint,
	safety model.SavepointID,
) []model.Notice {
	err := s.putHeadMarker(ctx, operation, session, savepoint, safety)
	if err == nil {
		return nil
	}
	message := fmt.Sprintf(headNotWrittenNotice, err)
	progress.Current(ctx).WarnInResult(message)
	return []model.Notice{{
		Code:    model.NoticeCodeHeadMarkerNotWritten,
		Message: message,
	}}
}

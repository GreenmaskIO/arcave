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
	"github.com/greenmaskio/arcave/pkg/progress"
)

// readParent names the savepoint the environment stands at, by the head marker; nil for none,
// another arcave project's, one that does not read or one naming a session this arcave project's
// store does not hold, the last two warned of.
func (s *Service) readParent(ctx context.Context) *model.SavepointParent {
	marker, found, err := s.headMarker.Get(ctx)
	if err != nil {
		progress.Current(ctx).Warn(fmt.Sprintf("the head marker could not be read, so the savepoint records no parent: %s", err))
		return nil
	}
	if !found || marker.ArcaveProject != s.arcaveProject {
		return nil
	}
	_, found, err = s.sessions.LoadSession(ctx, marker.Session.ID)
	if err != nil {
		progress.Current(ctx).Warn(fmt.Sprintf("the head marker's session could not be read, so the savepoint records no parent: %s", err))
		return nil
	}
	if !found {
		progress.Current(ctx).Warn(fmt.Sprintf("the head marker names savepoint %s of session %s, which this arcave "+
			"project's store does not hold: the savepoint records no parent", marker.Savepoint, marker.Session))
		return nil
	}
	return &model.SavepointParent{
		Session: marker.Session,
		ID:      marker.Savepoint.ID,
		Name:    marker.Savepoint.Name,
	}
}

// beginReplacement clears the head marker, then writes a workflow's first inflight marker: all
// that precedes the first destructive step. A head marker that does not clear is warned of.
func (s *Service) beginReplacement(
	ctx context.Context, phase model.InflightPhase, targetID, safety model.SavepointID,
) error {
	// On a revertContext, as the inflight marker's first write.
	headCtx, cancel := revertContext(ctx)
	defer cancel()
	if err := s.headMarker.Clear(headCtx); err != nil {
		progress.Current(ctx).Warn(fmt.Sprintf("the head marker was not cleared: %s", err))
	}
	if err := s.putFirstInflightMarker(ctx, phase, targetID, safety); err != nil {
		return fmt.Errorf("recording the inflight marker: %w", err)
	}
	return nil
}

// putHeadMarker records that the environment stands at savepoint of session, brought there by
// operation; its error says what the marker not written costs, for a warning to repeat.
func (s *Service) putHeadMarker(
	ctx context.Context, operation model.HeadOperation, session model.SessionRef, savepoint model.Savepoint,
) error {
	// On a revertContext: the environment is consistent, and an interrupt now must not lose its marker.
	ctx, cancel := revertContext(ctx)
	defer cancel()
	if err := s.headMarker.Put(ctx, model.HeadMarker{
		ArcaveProject: s.arcaveProject,
		Session:       session,
		Savepoint: model.SavepointRef{
			ID:   savepoint.ID,
			Name: savepoint.Name,
		},
		Operation: operation,
		At:        time.Now(),
	}); err != nil {
		return fmt.Errorf("the head marker was not written, so the next savepoint may not name this one as its parent: %w", err)
	}
	return nil
}

// warnHeadMarkerPut is putHeadMarker for a workflow whose result carries no notice: a failure is
// warned of, never the workflow's.
func (s *Service) warnHeadMarkerPut(
	ctx context.Context, operation model.HeadOperation, session model.SessionRef, savepoint model.Savepoint,
) {
	if err := s.putHeadMarker(ctx, operation, session, savepoint); err != nil {
		progress.Current(ctx).Warn(err.Error())
	}
}

// putBuiltHeadMarker records the head marker of a build that succeeded; a failure is the result's
// notice, never the build's.
func (s *Service) putBuiltHeadMarker(
	ctx context.Context, operation model.HeadOperation, session model.SessionRef, savepoint model.Savepoint,
) []model.Notice {
	err := s.putHeadMarker(ctx, operation, session, savepoint)
	if err == nil {
		return nil
	}
	progress.Current(ctx).WarnInResult(err.Error())
	return []model.Notice{{
		Code:    model.NoticeCodeHeadMarkerNotWritten,
		Message: err.Error(),
	}}
}

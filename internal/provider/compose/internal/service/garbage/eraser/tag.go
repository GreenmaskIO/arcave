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

package eraser

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/rs/zerolog"

	"github.com/greenmaskio/arcave/internal/model"
	composemodel "github.com/greenmaskio/arcave/internal/provider/compose/internal/model"
	"github.com/greenmaskio/arcave/internal/provider/compose/internal/service/garbage"
)

// errTagInUse fails a tag a container was created from since the finding.
var errTagInUse = errors.New("a container uses the tag since it was found")

// tagDaemon is the daemon as TagEraser reads its tags and takes one off.
type tagDaemon interface {
	ListLayerImages(ctx context.Context) ([]composemodel.TaggedImage, error)
	ListContainerImages(ctx context.Context) ([]composemodel.ContainerImage, error)
	RemoveImageRef(ctx context.Context, ref model.ImageRef) error
}

// TagEraser takes restored layer tags off the daemon, one per op, each compose project's under its
// lock there.
type TagEraser struct {
	daemon tagDaemon
	// newComposeProjectLocker is the locker of a compose project on the daemon, as a rollback
	// that tags takes it.
	newComposeProjectLocker func(composeProject model.DockerComposeProjectName) model.ComposeProjectLocker
}

func NewTagEraser(
	daemon tagDaemon,
	newComposeProjectLocker func(composeProject model.DockerComposeProjectName) model.ComposeProjectLocker,
) TagEraser {
	return TagEraser{
		daemon:                  daemon,
		newComposeProjectLocker: newComposeProjectLocker,
	}
}

func (s TagEraser) Action() model.GarbageAction { return composemodel.GarbageActionUntag }

// Erase takes every tag ops name off the daemon, by the compose project its image was tagged for:
// under that compose project's lock, the tags and containers read again and only a tag still
// unused taken, since a rollback may have loaded it back since the finding. A compose project
// whose lock is not taken fails its tags; a tag no longer there is deleted, freeing nothing.
func (s TagEraser) Erase(ctx context.Context, ops []model.GarbageOp) model.GarbageDeletion {
	tagged, err := s.daemon.ListLayerImages(ctx)
	if err != nil {
		return failOps(ctx, ops, fmt.Errorf("listing the layer tags: %w", err))
	}
	var deletions []model.GarbageDeletion
	for _, group := range groupByComposeProject(ops, tagged) {
		deletions = append(deletions, s.eraseComposeProject(ctx, group.composeProject, group.ops))
	}
	return joinDeletions(deletions)
}

// eraseComposeProject takes ops, the tags of composeProject, off the daemon under its lock; an
// empty composeProject is the tags no longer there.
func (s TagEraser) eraseComposeProject(
	ctx context.Context, composeProject model.DockerComposeProjectName, ops []model.GarbageOp,
) model.GarbageDeletion {
	if composeProject == "" {
		return garbage.DeleteOps(ctx, ops, func(context.Context, model.GarbageOp) error {
			return composemodel.ErrImageRefNotFound
		})
	}
	lockCtx, composeProjectLock, err := s.newComposeProjectLocker(composeProject).
		Lock(ctx, model.ComposeProjectLockOperationGarbageCollect)
	if err != nil {
		return failOps(ctx, ops, fmt.Errorf("lock compose project %s on the daemon: %w", composeProject, err))
	}
	defer func() {
		if err := composeProjectLock.Unlock(ctx); err != nil {
			zerolog.Ctx(ctx).Error().Err(err).Msg("unlock compose project on the daemon")
		}
	}()
	unused, err := s.readUnusedTags(lockCtx)
	if err != nil {
		return failOps(lockCtx, ops, err)
	}
	return garbage.DeleteOps(lockCtx, ops, func(ctx context.Context, op model.GarbageOp) error {
		ref := model.ImageRef(op.Target)
		isUnused, found := unused[ref]
		switch {
		case !found:
			return composemodel.ErrImageRefNotFound
		case !isUnused:
			return errTagInUse
		}
		return s.daemon.RemoveImageRef(ctx, ref)
	})
}

// readUnusedTags reads every layer tag on the daemon and whether no container uses it, by its
// reference or its image, as the finding judged it.
func (s TagEraser) readUnusedTags(ctx context.Context) (map[model.ImageRef]bool, error) {
	tagged, err := s.daemon.ListLayerImages(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing the layer tags: %w", err)
	}
	containers, err := s.daemon.ListContainerImages(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing the containers' images: %w", err)
	}
	var (
		usedRefs   = map[model.ImageRef]bool{}
		usedImages = map[composemodel.ImageDigestID]bool{}
		unused     = make(map[model.ImageRef]bool, len(tagged))
	)
	for _, container := range containers {
		usedRefs[container.Ref] = true
		usedImages[container.ImageID] = true
	}
	for _, image := range tagged {
		unused[image.Ref] = !usedRefs[image.Ref] && !usedImages[image.ImageID]
	}
	return unused, nil
}

// tagGroup is the ops of one compose project, in the order they came.
type tagGroup struct {
	composeProject model.DockerComposeProjectName
	ops            []model.GarbageOp
}

// groupByComposeProject groups ops by the compose project tagged names each one's image as taken
// under, in the order each first appears; a tag tagged no longer lists is in the group of none.
func groupByComposeProject(ops []model.GarbageOp, tagged []composemodel.TaggedImage) []tagGroup {
	origins := make(map[model.ImageRef]model.DockerComposeProjectName, len(tagged))
	for _, image := range tagged {
		origins[image.Ref] = image.Origin.ComposeProject
	}
	var groups []tagGroup
	for _, op := range ops {
		composeProject := origins[model.ImageRef(op.Target)]
		i := slices.IndexFunc(groups, func(group tagGroup) bool { return group.composeProject == composeProject })
		if i < 0 {
			groups = append(groups, tagGroup{composeProject: composeProject})
			i = len(groups) - 1
		}
		groups[i].ops = append(groups[i].ops, op)
	}
	return groups
}

// failOps fails every op with err.
func failOps(ctx context.Context, ops []model.GarbageOp, err error) model.GarbageDeletion {
	return garbage.DeleteOps(ctx, ops, func(context.Context, model.GarbageOp) error { return err })
}

// joinDeletions is the deletions as one.
func joinDeletions(deletions []model.GarbageDeletion) model.GarbageDeletion {
	var (
		deleted   []model.GarbageDeleted
		failed    []model.GarbageDeleteFailure
		notRun    int
		reclaimed []model.GarbageReclaimed
	)
	for _, deletion := range deletions {
		deleted = append(deleted, deletion.Deleted...)
		failed = append(failed, deletion.Failed...)
		notRun += deletion.NotRun
		reclaimed = append(reclaimed, deletion.Reclaimed...)
	}
	return model.GarbageDeletion{
		Deleted:   deleted,
		Failed:    failed,
		NotRun:    notRun,
		Reclaimed: reclaimed,
	}
}

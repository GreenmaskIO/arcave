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

package docker

import (
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	composemodel "github.com/greenmaskio/arcave/internal/provider/compose/internal/model"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/client"
	"github.com/rs/zerolog"

	"github.com/greenmaskio/arcave/internal/model"
)

// CommitContainer snapshots a stopped container's writable layer as a new,
// untagged image carrying comment and labels, and returns its id. The daemon's
// answer is parsed here, the one place an image id enters arcave: what travels on
// is a digest, never a name.
func (e *Engine) CommitContainer(
	ctx context.Context, containerID, comment string, labels map[string]string,
) (composemodel.ImageDigestID, error) {
	// Unpaused: the caller has already stopped the services, and a stopped container
	// cannot be paused.
	resp, err := e.api.ContainerCommit(ctx, containerID, client.ContainerCommitOptions{
		NoPause: true,
		Comment: comment,
		Changes: newLabelChanges(labels),
	})
	if err != nil {
		return "", fmt.Errorf("commit container %s: %w", containerID, err)
	}
	imageID, err := composemodel.ParseImageDigestID(withDigestAlgorithm(resp.ID))
	if err != nil {
		return "", fmt.Errorf("commit container %s: %w", containerID, err)
	}
	return imageID, nil
}

// withDigestAlgorithm spells a bare 64-hex image id, as Podman answers a commit
// with, the way Docker does; anything else is left for the parse to judge.
func withDigestAlgorithm(id string) string {
	const bareHexLen = 64
	isHex := func(r rune) bool { return '0' <= r && r <= '9' || 'a' <= r && r <= 'f' }
	if len(id) != bareHexLen || strings.ContainsFunc(id, func(r rune) bool { return !isHex(r) }) {
		return id
	}
	return "sha256:" + id
}

// newLabelChanges renders labels as Dockerfile LABEL instructions, in key order.
func newLabelChanges(labels map[string]string) []string {
	keys := slices.Sorted(maps.Keys(labels))
	changes := make([]string, 0, len(keys))
	for _, key := range keys {
		changes = append(changes, "LABEL "+strconv.Quote(key)+"="+strconv.Quote(labels[key]))
	}
	return changes
}

// SaveImage streams one image out of the daemon as a save archive. The caller
// owns the stream and closes it.
func (e *Engine) SaveImage(ctx context.Context, imageID composemodel.ImageDigestID) (io.ReadCloser, error) {
	archive, err := e.api.ImageSave(ctx, []string{imageID.String()})
	if err != nil {
		return nil, fmt.Errorf("save image %s: %w", imageID, err)
	}
	return archive, nil
}

// RemoveImage drops one image from the daemon. Not forced, so an image something
// still references is refused rather than taken.
func (e *Engine) RemoveImage(ctx context.Context, imageID composemodel.ImageDigestID) error {
	if _, err := e.api.ImageRemove(ctx, imageID.String(), client.ImageRemoveOptions{}); err != nil {
		return fmt.Errorf("remove image %s: %w", imageID, err)
	}
	return nil
}

// RemoveImageRef takes one reference off the daemon, the image with it once no other names it, as
// docker rmi does, refusing it while any container, running or not, was created from the image or
// one built on it: the daemon refuses that only for an image's last reference. One already gone is
// composemodel.ErrImageRefNotFound.
func (e *Engine) RemoveImageRef(ctx context.Context, ref model.ImageRef) error {
	inspect, err := e.api.ImageInspect(ctx, string(ref))
	if cerrdefs.IsNotFound(err) {
		return fmt.Errorf("remove image reference %s: %w", ref, composemodel.ErrImageRefNotFound)
	}
	if err != nil {
		return fmt.Errorf("inspect image reference %s: %w", ref, err)
	}
	// A bare hex: Podman matches no container to a "sha256:" ancestor, Docker takes either.
	containers, err := e.api.ContainerList(ctx, client.ContainerListOptions{
		All:     true,
		Filters: make(client.Filters).Add("ancestor", strings.TrimPrefix(inspect.ID, "sha256:")),
	})
	if err != nil {
		return fmt.Errorf("list containers of image %s: %w", inspect.ID, err)
	}
	if len(containers.Items) > 0 {
		return fmt.Errorf("remove image reference %s: image %s is used by container %s", ref, inspect.ID, containers.Items[0].ID)
	}
	_, err = e.api.ImageRemove(ctx, string(ref), client.ImageRemoveOptions{PruneChildren: true})
	if cerrdefs.IsNotFound(err) {
		return fmt.Errorf("remove image reference %s: %w", ref, composemodel.ErrImageRefNotFound)
	}
	if err != nil {
		return fmt.Errorf("remove image reference %s: %w", ref, err)
	}
	return nil
}

// LoadImage loads one save archive back into the daemon; the response body is read
// to the end, since an unread one can leave the load unfinished. It reports no id:
// the archive was saved off a known image, which the caller confirms with ImageExists.
func (e *Engine) LoadImage(ctx context.Context, r io.Reader) error {
	resp, err := e.api.ImageLoad(ctx, r, client.ImageLoadWithQuiet(true))
	if err != nil {
		return fmt.Errorf("load image archive: %w", err)
	}
	defer func() {
		if err := resp.Close(); err != nil {
			zerolog.Ctx(ctx).Error().Err(err).Msg("close image load response")
		}
	}()
	if _, err := io.Copy(io.Discard, resp); err != nil {
		return fmt.Errorf("read image load response: %w", err)
	}
	return nil
}

// TagImage points ref at an image already in the daemon.
func (e *Engine) TagImage(ctx context.Context, imageID composemodel.ImageDigestID, ref string) error {
	if _, err := e.api.ImageTag(ctx, client.ImageTagOptions{Source: imageID.String(), Target: ref}); err != nil {
		return fmt.Errorf("tag image %s as %s: %w", imageID, ref, err)
	}
	return nil
}

// ImageRefExists reports whether the daemon holds an image under ref.
func (e *Engine) ImageRefExists(ctx context.Context, ref string) (bool, error) {
	if _, err := e.api.ImageInspect(ctx, ref); err != nil {
		if cerrdefs.IsNotFound(err) {
			return false, nil
		}
		return false, fmt.Errorf("inspect image %s: %w", ref, err)
	}
	return true, nil
}

// ImageRefID is the id of the image ref names in the daemon; false when it names none.
func (e *Engine) ImageRefID(ctx context.Context, ref string) (composemodel.ImageDigestID, bool, error) {
	inspected, err := e.api.ImageInspect(ctx, ref)
	if cerrdefs.IsNotFound(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("inspect image %s: %w", ref, err)
	}
	id, err := composemodel.ParseImageDigestID(inspected.ID)
	if err != nil {
		return "", false, fmt.Errorf("image %s: %w", ref, err)
	}
	return id, true, nil
}

// ImageExists reports whether the daemon holds the image. A daemon that answers
// "not found" is not an error — that is the answer. The argument is a digest, so
// this is an identity check and not a lookup by name.
func (e *Engine) ImageExists(ctx context.Context, imageID composemodel.ImageDigestID) (bool, error) {
	if _, err := e.api.ImageInspect(ctx, imageID.String()); err != nil {
		if cerrdefs.IsNotFound(err) {
			return false, nil
		}
		return false, fmt.Errorf("inspect image %s: %w", imageID, err)
	}
	return true, nil
}

// ListLayerImages lists every arcave/…:sp-<savepoint> tag the daemon holds, spelled
// as Docker does, with the image it names and the origin that image's labels name.
func (e *Engine) ListLayerImages(ctx context.Context) ([]composemodel.TaggedImage, error) {
	summaries, err := e.api.ImageList(ctx, client.ImageListOptions{
		Filters: make(client.Filters).Add("reference", composemodel.RestoredLayerTagNamespace+"/*"),
	})
	if err != nil {
		return nil, fmt.Errorf("list arcave images: %w", err)
	}
	var tagged []composemodel.TaggedImage
	for _, summary := range summaries.Items {
		origin, _ := composemodel.ParseLayerOrigin(summary.Labels)
		for _, ref := range summary.RepoTags {
			familiar := model.ImageRef(ref).Familiar()
			if !composemodel.IsRestoredLayerTag(familiar) {
				continue
			}
			tagged = append(tagged, composemodel.TaggedImage{
				Ref:     familiar,
				ImageID: composemodel.ImageDigestID(summary.ID),
				Origin:  origin,
			})
		}
	}
	slices.SortFunc(tagged, func(a, b composemodel.TaggedImage) int { return strings.Compare(string(a.Ref), string(b.Ref)) })
	return tagged, nil
}

// ListContainerImages lists what every container, running or not, was created from: the
// reference it names, spelled as Docker does, and the image that resolved to.
func (e *Engine) ListContainerImages(ctx context.Context) ([]composemodel.ContainerImage, error) {
	containers, err := e.api.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}
	images := make([]composemodel.ContainerImage, 0, len(containers.Items))
	for _, summary := range containers.Items {
		images = append(images, composemodel.ContainerImage{
			ContainerID: summary.ID,
			Ref:         model.ImageRef(summary.Image).Familiar(),
			ImageID:     composemodel.ImageDigestID(summary.ImageID),
		})
	}
	return images, nil
}

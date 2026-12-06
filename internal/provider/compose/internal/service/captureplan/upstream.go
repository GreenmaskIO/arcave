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

package captureplan

import (
	"context"
	"slices"

	composemodel "github.com/greenmaskio/arcave/internal/provider/compose/internal/model"

	"github.com/moby/moby/api/types/image"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/rs/zerolog"

	"github.com/greenmaskio/arcave/internal/model"
)

// composeImageLabel is the id of the image compose created a container from.
const composeImageLabel = "com.docker.compose.image"

// dockerManifestList is Docker's own media type for a multi-platform index, the older
// twin of ocispec.MediaTypeImageIndex; registries serve either, so both are checked.
const dockerManifestList = "application/vnd.docker.distribution.manifest.list.v2+json"

// newContainerRefs lists every replica of every service, in service order,
// each with its upstream resolved.
func newContainerRefs(ctx context.Context, introspection composemodel.IntrospectionResult) []composemodel.ContainerRef {
	var refs []composemodel.ContainerRef
	for _, svc := range introspection.Project.Services {
		for _, container := range svc.Containers {
			ref := composemodel.ContainerRef{Service: svc.Name, Replica: container.Number, ID: container.ID, Name: container.Name}
			ref.UpstreamImageID, ref.UpstreamImageRef = resolveUpstream(ctx, introspection, container)
			refs = append(refs, ref)
		}
	}
	return refs
}

// newLayerCaptures returns the replicas whose writable layer capturePolicy takes, each with
// its backend, and the ones it leaves out, by policy or because their image is gone from the daemon.
func newLayerCaptures(
	ctx context.Context,
	introspection composemodel.IntrospectionResult,
	containers []composemodel.ContainerRef,
	capturePolicy composemodel.CapturePolicy,
) ([]composemodel.WritableLayerCaptureRequest, []composemodel.SkippedWritableLayer) {
	var (
		layers  []composemodel.WritableLayerCaptureRequest
		skipped []composemodel.SkippedWritableLayer
		gone    = newImageGoneContainers(introspection)
	)
	for _, ref := range containers {
		decision := capturePolicy.DecideService(ref.Service).WritableLayer
		log := zerolog.Ctx(ctx).With().Str("service", ref.Service).Int("replica", ref.Replica).Logger()
		switch {
		case decision.Capture && gone[ref.ID]:
			log.Info().Msg("writable layer is not captured: the daemon no longer holds the image the container runs on")
			skipped = append(skipped, composemodel.SkippedWritableLayer{
				Service:   ref.Service,
				Replica:   ref.Replica,
				Container: ref.Name,
				Reason:    composemodel.SkipReasonImageGone,
			})
		case decision.Capture:
			layers = append(layers, composemodel.WritableLayerCaptureRequest{
				Container: ref,
				Backend:   decision.Backend,
			})
		default:
			log.Info().Str("reason", decision.Source).
				Msg("writable layer is not captured; a rollback to this savepoint creates the container fresh from its image")
			skipped = append(skipped, composemodel.SkippedWritableLayer{
				Service:   ref.Service,
				Replica:   ref.Replica,
				Container: ref.Name,
				Reason:    composemodel.SkipReasonExcluded,
				Detail:    decision.Source,
			})
		}
	}
	return layers, skipped
}

// newImageGoneContainers are the ids of the containers whose image the introspection could not
// read: a rebuild moved its tag away and the daemon dropped it.
func newImageGoneContainers(introspection composemodel.IntrospectionResult) map[string]bool {
	gone := map[string]bool{}
	for _, svc := range introspection.Project.Services {
		for _, container := range svc.Containers {
			if _, ok := introspection.Images[container.ImageID()]; !ok {
				gone[container.ID] = true
			}
		}
	}
	return gone
}

// imageCaptureContainers returns the containers whose image capturePolicy takes, and one
// skip per service it leaves out.
func imageCaptureContainers(
	ctx context.Context, containers []composemodel.ContainerRef, capturePolicy composemodel.CapturePolicy,
) ([]composemodel.ContainerRef, []composemodel.SkippedImage) {
	var (
		taken   []composemodel.ContainerRef
		skipped []composemodel.SkippedImage
	)
	// kept are the upstreams some service takes: one is not reported skipped for another.
	kept := map[composemodel.ImageDigestID]bool{}
	reported := map[string]bool{}
	for _, ref := range containers {
		if capturePolicy.DecideService(ref.Service).Image.Capture {
			taken = append(taken, ref)
			kept[ref.UpstreamImageID] = true
		}
	}
	for _, ref := range containers {
		decision := capturePolicy.DecideService(ref.Service).Image
		if decision.Capture || reported[ref.Service] || (ref.UpstreamImageID != "" && kept[ref.UpstreamImageID]) {
			continue
		}
		reported[ref.Service] = true
		zerolog.Ctx(ctx).Info().Str("service", ref.Service).Str("image", ref.UpstreamImageRef).
			Str("reason", decision.Source).Msg("image is not captured")
		skipped = append(skipped, composemodel.SkippedImage{
			Service: ref.Service,
			Image:   ref.UpstreamImageRef,
			Reason:  composemodel.SkipReasonExcluded,
			Detail:  decision.Source,
		})
	}
	return taken, skipped
}

// resolveUpstream is composemodel.ResolveUpstream, with what it cannot say logged:
// a container off the image compose created it on, and a layer naming no upstream.
func resolveUpstream(ctx context.Context, introspection composemodel.IntrospectionResult, container composemodel.Container) (composemodel.ImageDigestID, string) {
	if container.Inspect.Config == nil {
		return "", ""
	}
	warnOnComposeImageMismatch(ctx, introspection, container)

	id, ref, ok := composemodel.ResolveUpstream(introspection, container)
	if !ok {
		zerolog.Ctx(ctx).Info().Str("container", container.ID).Str("image", container.Inspect.Config.Image).
			Msg("the writable layer names no image it was taken over; only the writable layer is captured")
	}
	return id, ref
}

// newUnresolvedImages returns the containers whose upstream resolveUpstream could not name.
func newUnresolvedImages(introspection composemodel.IntrospectionResult, containers []composemodel.ContainerRef) []composemodel.UnresolvedImage {
	images := map[string]string{}
	for _, svc := range introspection.Project.Services {
		for _, container := range svc.Containers {
			if container.Inspect.Config != nil {
				images[container.ID] = container.Inspect.Config.Image
			}
		}
	}
	var unresolved []composemodel.UnresolvedImage
	for _, ref := range containers {
		if ref.UpstreamImageID != "" {
			continue
		}
		unresolved = append(unresolved, composemodel.UnresolvedImage{
			Service: ref.Service, Replica: ref.Replica, Container: ref.Name, Image: images[ref.ID],
		})
	}
	return unresolved
}

// warnOnComposeImageMismatch reports a container whose image is not the one compose
// created it from; the image is still what the capture goes by. Under the containerd
// image store a container names a multi-platform index and compose one manifest in it,
// which tells nothing, so an index is not compared.
func warnOnComposeImageMismatch(ctx context.Context, introspection composemodel.IntrospectionResult, container composemodel.Container) {
	imageID := container.ImageID()
	created, ok := container.Labels[composeImageLabel]
	if !ok || imageID == "" || created == imageID.String() || isImageIndex(introspection.Images[imageID]) {
		return
	}
	zerolog.Ctx(ctx).Warn().Str("container", container.ID).Str("image_id", imageID.String()).
		Str("compose_image", created).Msg("the container runs on another image than compose created it from")
}

// isImageIndex reports whether the daemon describes an image by a multi-platform index,
// in either the OCI or the Docker format. Such an image's id and the one compose
// recorded can name different levels of it, so a mismatch between them means nothing.
func isImageIndex(inspect image.InspectResponse) bool {
	if inspect.Descriptor == nil {
		return false
	}
	switch inspect.Descriptor.MediaType {
	case ocispec.MediaTypeImageIndex, dockerManifestList:
		return true
	}
	return false
}

// newImageCaptures lists the distinct images the containers run on, described from
// the introspected daemon; one the daemon no longer holds is named by reference.
func newImageCaptures(introspection composemodel.IntrospectionResult, containers []composemodel.ContainerRef) []composemodel.ImageCaptureRequest {
	var reqs []composemodel.ImageCaptureRequest
	for _, ref := range containers {
		if ref.UpstreamImageID == "" || slices.ContainsFunc(reqs, func(req composemodel.ImageCaptureRequest) bool {
			return req.Image.ID == ref.UpstreamImageID
		}) {
			continue
		}
		inspect, existsInDaemon := introspection.Images[ref.UpstreamImageID]
		reqs = append(reqs, composemodel.ImageCaptureRequest{
			Image: composemodel.Image{
				ID:          ref.UpstreamImageID,
				Refs:        newImageRefs(ref.UpstreamImageRef, inspect.RepoTags),
				RepoDigests: inspect.RepoDigests,
				SizeBytes:   inspect.Size,
			},
			ExistsInDaemon: existsInDaemon,
		})
	}
	return reqs
}

// newImageRefs is the container's own ref, then every tag of its image not already named,
// each spelled as Docker does: Podman prefixes docker.io/. The arcave/…:sp- tag a rollback put on
// it is no name of it.
func newImageRefs(containerRef string, repoTags []string) []string {
	var refs []string
	if containerRef != "" {
		refs = []string{containerRef}
	}
	for _, repoTag := range repoTags {
		tag := model.ImageRef(repoTag).Familiar()
		if !slices.Contains(refs, string(tag)) && !composemodel.IsRestoredLayerTag(tag) {
			refs = append(refs, string(tag))
		}
	}
	return refs
}

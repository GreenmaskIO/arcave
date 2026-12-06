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

package model

import (
	"github.com/greenmaskio/arcave/internal/model"
)

// ResolveUpstream is the image c's compose file named: its own, its layer's labels on an arcave tag,
// or a restored image under c's SystemLabelBaseImageRef; ok is false when none applies.
func ResolveUpstream(res IntrospectionResult, c Container) (id ImageDigestID, ref string, ok bool) {
	if c.Inspect.Config == nil {
		return "", "", false
	}
	// Familiar: Podman reports docker.io/library/postgres:16 for the postgres:16 a file names.
	name := model.ImageRef(c.Inspect.Config.Image).Familiar()
	if !IsRestoredLayerTag(name) {
		return c.ImageID(), string(name), true
	}
	if id, ref, ok := labelledUpstream(res, c.ImageID()); ok {
		return id, ref, true
	}
	return restoredUpstream(res, c)
}

// labelledUpstream is the upstream a committed layer's labels name. Only the id
// label is needed: the image it names may be gone from the daemon.
func labelledUpstream(res IntrospectionResult, layerID ImageDigestID) (ImageDigestID, string, bool) {
	inspect, ok := res.Images[layerID]
	if !ok || inspect.Config == nil {
		return "", "", false
	}
	labels := inspect.Config.Labels
	id, err := ParseImageDigestID(labels[string(SystemLabelBaseImageID)])
	if err != nil {
		return "", "", false
	}
	return id, labels[string(SystemLabelBaseImageRef)], true
}

// restoredUpstream is c's own image when it is no layer — its labels name no base — and c names
// the reference it was restored for.
func restoredUpstream(res IntrospectionResult, c Container) (ImageDigestID, string, bool) {
	inspect, ok := res.Images[c.ImageID()]
	if !ok || (inspect.Config != nil && inspect.Config.Labels[string(SystemLabelBaseImageID)] != "") {
		return "", "", false
	}
	ref := model.ImageRef(c.Inspect.Config.Labels[string(SystemLabelBaseImageRef)]).Familiar()
	if ref == "" {
		return "", "", false
	}
	return c.ImageID(), string(ref), true
}

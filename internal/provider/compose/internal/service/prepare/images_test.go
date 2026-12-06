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
	"testing"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/greenmaskio/arcave/internal/model"
	composemodel "github.com/greenmaskio/arcave/internal/provider/compose/internal/model"
	"github.com/greenmaskio/arcave/internal/provider/compose/internal/utils/composetest"
)

const (
	recordedImageID = composemodel.ImageDigestID("sha256:1111111111111111111111111111111111111111111111111111111111111111")
	rebuiltImageID  = composemodel.ImageDigestID("sha256:2222222222222222222222222222222222222222222222222222222222222222")
	imageSavepoint  = model.SavepointID("019e843e-1650-7000-8000-000000000000")
	appImageTag     = "arcave/demo-app_image-app-dev:sp-019e843e-1650-7000-8000-000000000000"
)

func TestPreparer_restoreImages(t *testing.T) {
	errDaemon := errors.New("daemon closed")
	recorded := []composemodel.Image{{ID: recordedImageID, Refs: []string{"app:dev"}}}
	tests := []struct {
		name            string
		label           string // arcave.image.restore on app; empty for none
		images          []composemodel.Image
		layers          []composemodel.WritableLayerRestoreResult
		current         composemodel.ImageDigestID // what app:dev names now; empty for nothing
		refIDErr        error
		held            *bool // what LoadStoredImage answers; nil when not asked
		loadErr         error
		tagErr          error
		want            []restoredImage
		wantUnavailable []error
		wantErr         error
	}{
		{name: "no label restores nothing", images: recorded},
		{name: "current restores nothing", label: "current", images: recorded},
		{name: "a service on a restored layer restores nothing", label: "savepoint", images: recorded,
			layers: []composemodel.WritableLayerRestoreResult{{Service: "app"}}},
		{name: "the tag naming the savepoint's image restores nothing", label: "savepoint", images: recorded,
			current: recordedImageID},
		{
			name: "a rebuilt tag puts the savepoint's image back", label: "savepoint", images: recorded,
			current: rebuiltImageID, held: boolPtr(true),
			want: []restoredImage{{Service: "app", Tag: appImageTag, Ref: "app:dev"}},
		},
		{
			name: "a tag gone puts the savepoint's image back", label: "savepoint", images: recorded,
			held: boolPtr(true),
			want: []restoredImage{{Service: "app", Tag: appImageTag, Ref: "app:dev"}},
		},
		{
			name: "an image neither held nor stored is unavailable", label: "savepoint", images: recorded,
			current: rebuiltImageID, held: boolPtr(false), wantUnavailable: []error{errImageUnavailable},
		},
		{name: "an image the savepoint does not name is unavailable", label: "savepoint",
			wantUnavailable: []error{errImageNotRecorded}},
		{
			name: "two images under one reference are unavailable", label: "savepoint",
			images:          append(recorded, composemodel.Image{ID: rebuiltImageID, Refs: []string{"docker.io/library/app:dev"}}),
			wantUnavailable: []error{errImageNotRecorded},
		},
		{name: "a value arcave cannot read is refused", label: "latest", images: recorded, wantErr: composemodel.ErrInvalidCapturePolicy},
		{name: "a tag the daemon cannot read fails", label: "savepoint", images: recorded, refIDErr: errDaemon, wantErr: errDaemon},
		{name: "a load that fails fails", label: "savepoint", images: recorded, current: rebuiltImageID,
			held: boolPtr(false), loadErr: errDaemon, wantErr: errDaemon},
		{name: "a tag that will not go on fails", label: "savepoint", images: recorded, current: rebuiltImageID,
			held: boolPtr(true), tagErr: errDaemon, wantErr: errDaemon},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			ctx := zerolog.Nop().WithContext(context.Background())
			labels := types.Labels{}
			if tt.label != "" {
				labels[string(composemodel.CaptureLabelImageRestore)] = tt.label
			}
			project := &types.Project{Name: "demo", Services: types.Services{
				"app": {Name: "app", Image: "app:dev", Labels: labels},
			}}
			savepoint := composemodel.Savepoint{
				Header: model.Savepoint{ID: imageSavepoint},
				Detail: composemodel.SavepointDetail{Images: tt.images},
			}
			engine := &composetest.MockDaemon{}
			restorer := &composetest.MockImageBackend{}
			var calls []*mock.Call
			if tt.label == "savepoint" && len(tt.layers) == 0 && len(tt.images) == 1 {
				calls = append(calls, engine.On("ImageRefID", mock.Anything, "app:dev").
					Return(tt.current, tt.current != "", tt.refIDErr).Once())
			}
			if tt.held != nil {
				calls = append(calls, restorer.On("LoadStoredImage", mock.Anything, recordedImageID).
					Return(*tt.held, tt.loadErr).Once())
			}
			if len(tt.want) > 0 || tt.tagErr != nil {
				calls = append(calls, engine.On("TagImage", mock.Anything, recordedImageID, appImageTag).Return(tt.tagErr).Once())
			}
			mock.InOrder(calls...)
			svc := New(Deps{ImageEngine: engine, ImageRestorer: restorer})

			// Act
			got, unavailable, err := svc.restoreImages(ctx, savepoint, project, tt.layers)

			// Assert
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tt.want, got)
			require.Len(t, unavailable, len(tt.wantUnavailable))
			for i, want := range tt.wantUnavailable {
				assert.ErrorIs(t, unavailable[i], want)
				assert.Contains(t, unavailable[i].Error(), "service app")
			}
			engine.AssertExpectations(t)
			restorer.AssertExpectations(t)
		})
	}
}

func TestRetargetRestoredImages(t *testing.T) {
	// Arrange
	project := &types.Project{Services: types.Services{
		"app": {Name: "app", Image: "app:dev", Labels: types.Labels{"keep": "me"}},
		"db":  {Name: "db", Image: "postgres:16"},
	}}

	// Act
	got := retargetRestoredImages(project, []restoredImage{{Service: "app", Tag: appImageTag, Ref: "app:dev"}})

	// Assert
	assert.Equal(t, types.ServiceConfig{
		Name:       "app",
		Image:      appImageTag,
		PullPolicy: types.PullPolicyNever,
		Labels:     types.Labels{"keep": "me", string(composemodel.SystemLabelBaseImageRef): "app:dev"},
	}, got.Services["app"])
	assert.Equal(t, project.Services["db"], got.Services["db"])
	assert.Equal(t, types.ServiceConfig{Name: "app", Image: "app:dev", Labels: types.Labels{"keep": "me"}},
		project.Services["app"], "the project handed in is untouched")
}

// The image restore runs before requireImages, which then looks up the arcave tag, not the user's
// tag a rebuild may have removed; an image that cannot be put back refuses before anything stops.
func TestPreparer_Prepare_RestoresImagesBeforeRequiringThem(t *testing.T) {
	tests := []struct {
		name    string
		held    bool
		wantErr error
	}{
		{name: "the restored tag is the one required", held: true},
		{name: "an image neither held nor stored is refused", wantErr: errImageUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			ctx := zerolog.Nop().WithContext(context.Background())
			savepoint := composemodel.Savepoint{
				Header: model.Savepoint{ID: imageSavepoint},
				Detail: composemodel.SavepointDetail{
					Spec:   &composemodel.SpecRef{Format: composemodel.SpecFormatComposeYAML},
					Images: []composemodel.Image{{ID: recordedImageID, Refs: []string{"app:dev"}}},
				},
			}
			project := &types.Project{Name: "demo", Services: types.Services{"app": {
				Name: "app", Image: "app:dev", PullPolicy: types.PullPolicyNever,
				Labels: types.Labels{string(composemodel.CaptureLabelImageRestore): "savepoint"},
			}}}
			specs := &composetest.MockSavepointRepo{}
			specs.On("LoadSpec", mock.Anything, imageSavepoint).Return([]byte("spec"), nil).Once()
			codec := &composetest.MockCodec{}
			codec.On("Parse", mock.Anything, []byte("spec")).Return(project, nil).Once()
			engine := &composetest.MockDaemon{}
			restorer := &composetest.MockImageBackend{}
			calls := []*mock.Call{
				engine.On("ImageRefID", mock.Anything, "app:dev").Return(composemodel.ImageDigestID(""), false, nil).Once(),
				restorer.On("LoadStoredImage", mock.Anything, recordedImageID).Return(tt.held, nil).Once(),
			}
			if tt.held {
				calls = append(calls,
					engine.On("TagImage", mock.Anything, recordedImageID, appImageTag).Return(nil).Once(),
					engine.On("ImageRefExists", mock.Anything, appImageTag).Return(true, nil).Once())
			}
			mock.InOrder(calls...)
			svc := New(Deps{SpecReader: specs, SpecParser: codec, ImageEngine: engine, ImageRestorer: restorer})

			// Act
			target, err := svc.Prepare(ctx, savepoint, model.SavepointDeployment{}, nil)

			// Assert
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				assert.Equal(t, composemodel.Target{}, target)
			} else {
				require.NoError(t, err)
				assert.Equal(t, appImageTag, target.Project.Services["app"].Image)
			}
			specs.AssertExpectations(t)
			codec.AssertExpectations(t)
			engine.AssertExpectations(t)
			restorer.AssertExpectations(t)
		})
	}
}

// A revert never refuses: an image of the safety snapshot it cannot put back leaves its service on
// what its image: names, and one it can is put back.
func TestPreparer_PrepareHeld(t *testing.T) {
	labels := types.Labels{string(composemodel.CaptureLabelImageRestore): "savepoint"}
	tests := []struct {
		name      string
		images    []composemodel.Image
		held      *bool
		wantImage string
	}{
		{name: "an image put back retargets its service",
			images: []composemodel.Image{{ID: recordedImageID, Refs: []string{"app:dev"}}}, held: boolPtr(true), wantImage: appImageTag},
		{name: "an image neither held nor stored leaves its service",
			images: []composemodel.Image{{ID: recordedImageID, Refs: []string{"app:dev"}}}, held: boolPtr(false), wantImage: "app:dev"},
		{name: "an image the safety snapshot does not name leaves its service", wantImage: "app:dev"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			ctx := zerolog.Nop().WithContext(context.Background())
			project := &types.Project{Name: "demo", Services: types.Services{"app": {Name: "app", Image: "app:dev", Labels: labels}}}
			savepoint := composemodel.Savepoint{
				Header: model.Savepoint{ID: imageSavepoint},
				Detail: composemodel.SavepointDetail{Images: tt.images},
			}
			engine := &composetest.MockDaemon{}
			restorer := &composetest.MockImageBackend{}
			var calls []*mock.Call
			if tt.held != nil {
				calls = append(calls,
					engine.On("ImageRefID", mock.Anything, "app:dev").Return(rebuiltImageID, true, nil).Once(),
					restorer.On("LoadStoredImage", mock.Anything, recordedImageID).Return(*tt.held, nil).Once())
			}
			if tt.held != nil && *tt.held {
				calls = append(calls, engine.On("TagImage", mock.Anything, recordedImageID, appImageTag).Return(nil).Once())
			}
			mock.InOrder(calls...)
			svc := New(Deps{ImageEngine: engine, ImageRestorer: restorer})

			// Act
			target, err := svc.PrepareHeld(ctx, savepoint, composemodel.Plan{Project: project}, model.SavepointDeployment{})

			// Assert
			require.NoError(t, err)
			assert.Equal(t, tt.wantImage, target.Project.Services["app"].Image)
			engine.AssertExpectations(t)
			restorer.AssertExpectations(t)
		})
	}
}

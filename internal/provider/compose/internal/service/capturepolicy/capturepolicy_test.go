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

package capturepolicy

import (
	"context"
	"maps"
	"testing"

	composemodel "github.com/greenmaskio/arcave/internal/provider/compose/internal/model"

	dockerspec "github.com/moby/docker-image-spec/specs-go/v1"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	composeconfig "github.com/greenmaskio/arcave/internal/provider/compose/config"
)

// defaults capture every kind, by the default backends.
var defaults = CaptureDefaults{
	VolumeBackend:        composeconfig.SnapshotBackendFullCopy,
	WritableLayerBackend: composeconfig.ImageBackendDedupCopy,
	SavepointCapture: SavepointCaptureSettings{
		WritableLayers:   true,
		Images:           true,
		NamedVolumes:     true,
		BindVolumes:      true,
		AnonymousVolumes: true,
	},
}

// demoProject is app with a bind and an anonymous volume, db with a named
// volume, and labels put on each as the case says.
func demoProject(appLabels, dbLabels, anonLabels, pgdataLabels map[string]string) composemodel.IntrospectionResult {
	return composemodel.IntrospectionResult{Project: composemodel.Project{
		Name: "demo",
		Services: []composemodel.Service{
			{Name: "app", Labels: appLabels, Volumes: []composemodel.ServiceVolume{
				{Type: composemodel.VolumeTypeBind, Source: "/src", Target: "/app"},
				{Type: composemodel.VolumeTypeAnon, Target: "/cache", Replica: 1, Volume: &composemodel.VolumeMount{Labels: anonLabels}},
				{Type: composemodel.VolumeTypeTmpfs, Target: "/tmp"},
			}},
			{Name: "db", Labels: dbLabels, Volumes: []composemodel.ServiceVolume{
				{Type: composemodel.VolumeTypeNamed, Source: "pgdata", Target: "/var/lib/postgresql/data", VolumeName: "demo_pgdata"},
			}},
		},
		Volumes: []composemodel.NamedVolume{{
			Key: "pgdata", Name: "demo_pgdata", Labels: pgdataLabels,
			UsedBy: []composemodel.ServiceReference{{Service: "db", Target: "/var/lib/postgresql/data"}},
		}},
	}}
}

var (
	appBind = composemodel.MountRef{Service: "app", Target: "/app"}
	appAnon = composemodel.MountRef{Service: "app", Replica: 1, Target: "/cache"}
)

func nopCtx() context.Context { return zerolog.Nop().WithContext(context.Background()) }

// byConfig is a volume captured by the defaults.
func byConfig(backend composeconfig.SnapshotBackendKind) composemodel.VolumeDecision {
	return composemodel.VolumeDecision{CaptureDecision: composemodel.NewConfigDecision(true, ""), Backend: backend}
}

// byLabel is a decision a label made.
func byLabel(capture bool, source string) composemodel.CaptureDecision {
	return composemodel.CaptureDecision{Capture: capture, Origin: composemodel.OriginLabel, Source: source}
}

// defaultImages is a service's images decided by the defaults.
func defaultImages() composemodel.ServiceDecision {
	return composemodel.CapturePolicy{WritableLayerBackend: composeconfig.ImageBackendDedupCopy}.DecideService("any")
}

func TestResolve(t *testing.T) {
	tests := []struct {
		name                         string
		app, db, pgdata              map[string]string
		wantBind, wantAnon, wantData composemodel.VolumeDecision
		wantApp, wantDB              composemodel.ServiceDecision
	}{
		{
			name:     "no label captures everything by the defaults",
			wantBind: byConfig(composeconfig.SnapshotBackendFullCopy),
			wantAnon: byConfig(composeconfig.SnapshotBackendFullCopy),
			wantData: byConfig(composeconfig.SnapshotBackendFullCopy),
			wantApp:  defaultImages(),
			wantDB:   defaultImages(),
		},
		{
			name:     "an image restore label decides nothing a capture takes",
			app:      map[string]string{string(composemodel.CaptureLabelImageRestore): "savepoint"},
			db:       map[string]string{string(composemodel.CaptureLabelImageRestore): "current"},
			wantBind: byConfig(composeconfig.SnapshotBackendFullCopy),
			wantAnon: byConfig(composeconfig.SnapshotBackendFullCopy),
			wantData: byConfig(composeconfig.SnapshotBackendFullCopy),
			wantApp:  defaultImages(),
			wantDB:   defaultImages(),
		},
		{
			name: "a service left out takes its layer, upstream and own mounts, and a volume only it mounts",
			app:  map[string]string{string(composemodel.CaptureLabelCapture): "false"},
			db:   map[string]string{string(composemodel.CaptureLabelCapture): "false"},
			wantBind: composemodel.VolumeDecision{Backend: composeconfig.SnapshotBackendFullCopy,
				CaptureDecision: byLabel(false, "arcave.capture=false on service app")},
			wantAnon: composemodel.VolumeDecision{Backend: composeconfig.SnapshotBackendFullCopy,
				CaptureDecision: byLabel(false, "arcave.capture=false on service app")},
			wantData: composemodel.VolumeDecision{Backend: composeconfig.SnapshotBackendFullCopy,
				CaptureDecision: byLabel(false, "arcave.capture=false on every service mounting it")},
			wantApp: composemodel.ServiceDecision{
				WritableLayer: composemodel.WritableLayerDecision{Backend: composeconfig.ImageBackendDedupCopy,
					CaptureDecision: byLabel(false, "arcave.capture=false on service app")},
				Image: byLabel(false, "arcave.capture=false on service app"),
			},
			wantDB: composemodel.ServiceDecision{
				WritableLayer: composemodel.WritableLayerDecision{Backend: composeconfig.ImageBackendDedupCopy,
					CaptureDecision: byLabel(false, "arcave.capture=false on service db")},
				Image: byLabel(false, "arcave.capture=false on service db"),
			},
		},
		{
			name: "the most specific label wins over the service's",
			app: map[string]string{
				string(composemodel.CaptureLabelCapture):              "false",
				string(composemodel.CaptureLabelWritableLayerCapture): "true",
				string(composemodel.CaptureLabelWritableLayerBackend): "fullcopy",
				string(composemodel.CaptureLabelVolumeBackend):        "cdc",
				string(composemodel.CaptureLabelMountsInclude):        "/cache",
				string(composemodel.CaptureLabelMountsFullCopy):       "/cache",
			},
			pgdata: map[string]string{string(composemodel.CaptureLabelBackend): "cdc"},
			wantBind: composemodel.VolumeDecision{Backend: composeconfig.SnapshotBackendCDC,
				CaptureDecision: byLabel(false, "arcave.capture=false on service app")},
			wantAnon: composemodel.VolumeDecision{Backend: composeconfig.SnapshotBackendFullCopy,
				CaptureDecision: byLabel(true, "arcave.mounts.include=/cache on service app")},
			wantData: composemodel.VolumeDecision{Backend: composeconfig.SnapshotBackendCDC,
				CaptureDecision: composemodel.NewConfigDecision(true, "")},
			wantApp: composemodel.ServiceDecision{
				WritableLayer: composemodel.WritableLayerDecision{Backend: composeconfig.ImageBackendFullCopy,
					CaptureDecision: byLabel(true, "arcave.writable-layer.capture=true on service app")},
				Image: byLabel(false, "arcave.capture=false on service app"),
			},
			wantDB: defaultImages(),
		},
		{
			name: "an anonymous volume no list names follows its service's capture and backend",
			app: map[string]string{
				string(composemodel.CaptureLabelCapture):       "false",
				string(composemodel.CaptureLabelVolumeBackend): "cdc",
			},
			wantBind: composemodel.VolumeDecision{Backend: composeconfig.SnapshotBackendCDC,
				CaptureDecision: byLabel(false, "arcave.capture=false on service app")},
			wantAnon: composemodel.VolumeDecision{Backend: composeconfig.SnapshotBackendCDC,
				CaptureDecision: byLabel(false, "arcave.capture=false on service app")},
			wantData: byConfig(composeconfig.SnapshotBackendFullCopy),
			wantApp: composemodel.ServiceDecision{
				WritableLayer: composemodel.WritableLayerDecision{Backend: composeconfig.ImageBackendDedupCopy,
					CaptureDecision: byLabel(false, "arcave.capture=false on service app")},
				Image: byLabel(false, "arcave.capture=false on service app"),
			},
			wantDB: defaultImages(),
		},
		{
			name: "target lists exclude a mount and pick another's backend",
			app: map[string]string{
				string(composemodel.CaptureLabelMountsExclude): "/app",
				string(composemodel.CaptureLabelMountsCDC):     " /cache ,",
				string(composemodel.CaptureLabelImageCapture):  "false",
			},
			wantBind: composemodel.VolumeDecision{Backend: composeconfig.SnapshotBackendFullCopy,
				CaptureDecision: byLabel(false, "arcave.mounts.exclude=/app on service app")},
			wantAnon: composemodel.VolumeDecision{Backend: composeconfig.SnapshotBackendCDC,
				CaptureDecision: composemodel.NewConfigDecision(true, "")},
			wantData: byConfig(composeconfig.SnapshotBackendFullCopy),
			wantApp: composemodel.ServiceDecision{
				WritableLayer: defaultImages().WritableLayer,
				Image:         byLabel(false, "arcave.image.capture=false on service app"),
			},
			wantDB: defaultImages(),
		},
		{
			name: "a target is read as a clean path",
			app: map[string]string{
				string(composemodel.CaptureLabelMountsExclude): "/app/",
				string(composemodel.CaptureLabelMountsCDC):     "/cache/.",
			},
			wantBind: composemodel.VolumeDecision{Backend: composeconfig.SnapshotBackendFullCopy,
				CaptureDecision: byLabel(false, "arcave.mounts.exclude=/app/ on service app")},
			wantAnon: composemodel.VolumeDecision{Backend: composeconfig.SnapshotBackendCDC,
				CaptureDecision: composemodel.NewConfigDecision(true, "")},
			wantData: byConfig(composeconfig.SnapshotBackendFullCopy),
			wantApp:  defaultImages(),
			wantDB:   defaultImages(),
		},
		{
			name:     "a named volume's own label leaves it out whatever its services say",
			pgdata:   map[string]string{string(composemodel.CaptureLabelCapture): "false"},
			wantBind: byConfig(composeconfig.SnapshotBackendFullCopy),
			wantAnon: byConfig(composeconfig.SnapshotBackendFullCopy),
			wantData: composemodel.VolumeDecision{Backend: composeconfig.SnapshotBackendFullCopy,
				CaptureDecision: byLabel(false, "arcave.capture=false on volume demo_pgdata")},
			wantApp: defaultImages(),
			wantDB:  defaultImages(),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			introspection := demoProject(tt.app, tt.db, nil, tt.pgdata)

			// Act
			policy, err := Resolve(nopCtx(), introspection, defaults)

			// Assert
			require.NoError(t, err)
			assert.Equal(t, tt.wantBind, policy.DecideMount(appBind), "bind")
			assert.Equal(t, tt.wantAnon, policy.DecideMount(appAnon), "anonymous volume")
			assert.Equal(t, tt.wantData, policy.DecideNamedVolume("demo_pgdata"), "named volume")
			assert.Equal(t, tt.wantApp, policy.DecideService("app"), "app")
			assert.Equal(t, tt.wantDB, policy.DecideService("db"), "db")
		})
	}
}

// A named volume one excluded service and one captured service share is captured.
func TestResolve_SharedNamedVolumeStaysWhileOneServiceIsCaptured(t *testing.T) {
	// Arrange
	introspection := demoProject(map[string]string{string(composemodel.CaptureLabelCapture): "false"}, nil, nil, nil)
	introspection.Project.Volumes[0].UsedBy = append(introspection.Project.Volumes[0].UsedBy,
		composemodel.ServiceReference{Service: "app", Target: "/shared"})

	// Act
	policy, err := Resolve(nopCtx(), introspection, defaults)

	// Assert
	require.NoError(t, err)
	assert.True(t, policy.DecideNamedVolume("demo_pgdata").Capture)
}

func TestResolve_Refuses(t *testing.T) {
	tests := []struct {
		name          string
		app, anon, pg map[string]string
		wantMsg       string
	}{
		{name: "an unknown key", app: map[string]string{"arcave.captur": "false"}, wantMsg: `arcave.captur="false" on service app`},
		{name: "a value not a bool", app: map[string]string{string(composemodel.CaptureLabelCapture): "no"}, wantMsg: "want true or false"},
		{name: "an unknown volume backend", app: map[string]string{string(composemodel.CaptureLabelVolumeBackend): "rsync"}, wantMsg: "want fullcopy or cdc"},
		{name: "an unknown image backend", app: map[string]string{string(composemodel.CaptureLabelWritableLayerBackend): "copy"}, wantMsg: "want dedupcopy or fullcopy"},
		{name: "a service label on a volume", pg: map[string]string{string(composemodel.CaptureLabelWritableLayerCapture): "false"}, wantMsg: "on volume demo_pgdata"},
		{name: "a volume label on a service", app: map[string]string{string(composemodel.CaptureLabelBackend): "cdc"}, wantMsg: "not a label arcave reads here"},
		{name: "a per-mount label", app: map[string]string{"arcave.mount./app.capture": "false"}, wantMsg: "not a label arcave reads here"},
		{name: "a label on an anonymous volume", anon: map[string]string{string(composemodel.CaptureLabelCapture): "false"},
			wantMsg: `arcave.capture="false" on the anonymous volume at /cache of service app: not a label arcave reads here; name the target in the service's arcave.mounts.* lists`},
		{name: "a backend label on an anonymous volume", anon: map[string]string{string(composemodel.CaptureLabelBackend): "cdc"},
			wantMsg: `arcave.backend="cdc" on the anonymous volume at /cache of service app: not a label arcave reads here`},
		{name: "a target mounting nothing", app: map[string]string{string(composemodel.CaptureLabelMountsExclude): "/nope"}, wantMsg: "mounts nothing at /nope"},
		{name: "a target of a tmpfs", app: map[string]string{string(composemodel.CaptureLabelMountsExclude): "/tmp"}, wantMsg: "not a volume or bind of the service's own"},
		{name: "a target in both backend lists", app: map[string]string{
			string(composemodel.CaptureLabelMountsCDC): "/app", string(composemodel.CaptureLabelMountsFullCopy): "/app"}, wantMsg: "listed for both"},
		{name: "an unknown capture mode", app: map[string]string{string(composemodel.CaptureLabelCaptureMode): "freeze"},
			wantMsg: `arcave.capture.mode="freeze" on service app: want stop, pause or live`},
		{name: "an unknown image restore", app: map[string]string{string(composemodel.CaptureLabelImageRestore): "latest"},
			wantMsg: `arcave.image.restore="latest" on service app: want current or savepoint`},
		{name: "a target both included and excluded", app: map[string]string{
			string(composemodel.CaptureLabelMountsInclude): "/app", string(composemodel.CaptureLabelMountsExclude): "/app"}, wantMsg: "also in arcave.mounts.exclude"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			introspection := demoProject(tt.app, nil, tt.anon, tt.pg)

			// Act
			_, err := Resolve(nopCtx(), introspection, defaults)

			// Assert
			require.ErrorIs(t, err, composemodel.ErrInvalidCapturePolicy)
			assert.Contains(t, err.Error(), tt.wantMsg)
		})
	}
}

// A service's labels reach the named volume it mounts, so an existing volume never
// needs a label of its own.
func TestResolve_ServiceLabelsReachANamedVolume(t *testing.T) {
	tests := []struct {
		name     string
		db       map[string]string
		shares   map[string]string
		namedOff bool // the config leaves named volumes out
		want     composemodel.VolumeDecision
		wantErr  string
	}{
		{
			name: "excluded",
			db:   map[string]string{string(composemodel.CaptureLabelMountsExclude): "/var/lib/postgresql/data"},
			want: composemodel.VolumeDecision{Backend: composeconfig.SnapshotBackendFullCopy,
				CaptureDecision: byLabel(false, "arcave.mounts.exclude=/var/lib/postgresql/data on service db")},
		},
		{
			name:   "one service's exclusion wins over another's inclusion",
			db:     map[string]string{string(composemodel.CaptureLabelMountsInclude): "/var/lib/postgresql/data"},
			shares: map[string]string{string(composemodel.CaptureLabelMountsExclude): "/shared"},
			want: composemodel.VolumeDecision{Backend: composeconfig.SnapshotBackendFullCopy,
				CaptureDecision: byLabel(false, "arcave.mounts.exclude=/shared on service app")},
		},
		{
			name: "its backend picked",
			db:   map[string]string{string(composemodel.CaptureLabelMountsCDC): "/var/lib/postgresql/data"},
			want: composemodel.VolumeDecision{Backend: composeconfig.SnapshotBackendCDC,
				CaptureDecision: composemodel.NewConfigDecision(true, "")},
		},
		{
			name:     "a service's arcave.capture=true takes it back from the config",
			db:       map[string]string{string(composemodel.CaptureLabelCapture): "true"},
			namedOff: true,
			want: composemodel.VolumeDecision{Backend: composeconfig.SnapshotBackendFullCopy,
				CaptureDecision: byLabel(true, "arcave.capture=true on service db")},
		},
		{
			name:    "two services naming different backends are refused",
			db:      map[string]string{string(composemodel.CaptureLabelMountsCDC): "/var/lib/postgresql/data"},
			shares:  map[string]string{string(composemodel.CaptureLabelMountsFullCopy): "/shared"},
			wantErr: "services app and db name different backends for volume demo_pgdata",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange: app mounts pgdata too, at /shared.
			introspection := demoProject(tt.shares, tt.db, nil, nil)
			introspection.Project.Services[0].Volumes = append(introspection.Project.Services[0].Volumes, composemodel.ServiceVolume{
				Type: composemodel.VolumeTypeNamed, Source: "pgdata", Target: "/shared", VolumeName: "demo_pgdata"})
			introspection.Project.Volumes[0].UsedBy = []composemodel.ServiceReference{
				{Service: "app", Target: "/shared"}, {Service: "db", Target: "/var/lib/postgresql/data"}}
			config := defaults
			config.SavepointCapture.NamedVolumes = !tt.namedOff

			// Act
			policy, err := Resolve(nopCtx(), introspection, config)

			// Assert
			if tt.wantErr != "" {
				require.ErrorIs(t, err, composemodel.ErrInvalidCapturePolicy)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, policy.DecideNamedVolume("demo_pgdata"))
		})
	}
}

// The config leaves a kind out; a label on the unit or its service takes it back.
func TestResolve_ConfigKinds(t *testing.T) {
	// Arrange
	captureNothing := defaults
	captureNothing.SavepointCapture = SavepointCaptureSettings{}
	introspection := demoProject(
		map[string]string{string(composemodel.CaptureLabelMountsInclude): "/app", string(composemodel.CaptureLabelWritableLayerCapture): "true"},
		nil, nil, nil)

	// Act
	policy, err := Resolve(nopCtx(), introspection, captureNothing)

	// Assert
	require.NoError(t, err)
	assert.Equal(t, byLabel(true, "arcave.mounts.include=/app on service app"),
		policy.DecideMount(appBind).CaptureDecision, "included back by its service")
	assert.Equal(t, composemodel.NewConfigDecision(false, "capture.volumes.anonymous=false in the config"), policy.DecideMount(appAnon).CaptureDecision)
	assert.Equal(t, composemodel.NewConfigDecision(false, "capture.volumes.named=false in the config"), policy.DecideNamedVolume("demo_pgdata").CaptureDecision)
	assert.True(t, policy.DecideService("app").WritableLayer.Capture, "taken back by its label")
	assert.Equal(t, composemodel.NewConfigDecision(false, "capture.writable_layers=false in the config"), policy.DecideService("db").WritableLayer.CaptureDecision)
	assert.Equal(t, composemodel.NewConfigDecision(false, "capture.images=false in the config"), policy.DecideService("app").Image)
}

// Labels outside arcave.* are none of the policy's business, on a service or an
// anonymous volume, and an unknown arcave.* key the image itself carries is the
// image's, not a typo.
func TestResolve_IgnoresOtherLabels(t *testing.T) {
	// Arrange
	labels := map[string]string{
		"com.docker.compose.project":                "demo",
		string(composemodel.SystemLabelBaseImageID): "sha256:x",
		"org.opencontainers.title":                  "app",
		"arcave.version":                            "1",
	}
	anonLabels := map[string]string{"com.example.owner": "team", string(composemodel.SystemLabelBaseImageID): "sha256:x"}
	introspection := demoProject(labels, nil, anonLabels, map[string]string{"com.docker.compose.project": "demo"})
	imageID := composemodel.ImageDigestID("sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	introspection.Project.Services[0].Containers = []composemodel.Container{{Inspect: container.InspectResponse{
		Image: imageID.String(),
	}}}
	introspection.Images = map[composemodel.ImageDigestID]image.InspectResponse{
		imageID: {Config: &dockerspec.DockerOCIImageConfig{ImageConfig: ocispec.ImageConfig{Labels: map[string]string{"arcave.version": "1"}}}},
	}

	// Act
	policy, err := Resolve(nopCtx(), introspection, defaults)

	// Assert
	require.NoError(t, err)
	assert.Equal(t, byConfig(composeconfig.SnapshotBackendFullCopy), policy.DecideMount(appAnon))
}

// A service's capture mode is its label, else the config's, else none: stop.
func TestResolve_CaptureMode(t *testing.T) {
	tests := []struct {
		name       string
		label      string
		configMode composeconfig.CaptureMode
		wantApp    composeconfig.CaptureMode
		wantDB     composeconfig.CaptureMode
	}{
		{name: "the label", label: "pause", configMode: composeconfig.CaptureModeLive, wantApp: composeconfig.CaptureModePause, wantDB: composeconfig.CaptureModeLive},
		{name: "the config", configMode: composeconfig.CaptureModePause, wantApp: composeconfig.CaptureModePause, wantDB: composeconfig.CaptureModePause},
		{name: "a label, no config", label: "live", wantApp: composeconfig.CaptureModeLive},
		{name: "neither: no mode, which holds by stop"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			var appLabels map[string]string
			if tt.label != "" {
				appLabels = map[string]string{string(composemodel.CaptureLabelCaptureMode): tt.label}
			}
			withMode := defaults
			withMode.Mode = tt.configMode

			// Act
			policy, err := Resolve(nopCtx(), demoProject(appLabels, nil, nil, nil), withMode)

			// Assert
			require.NoError(t, err)
			assert.Equal(t, tt.configMode, policy.Mode)
			assert.Equal(t, tt.wantApp, policy.DecideService("app").Mode)
			assert.Equal(t, tt.wantDB, policy.DecideService("db").Mode)
			assert.Equal(t, tt.configMode, policy.DecideService("unknown").Mode)
		})
	}
}

// With every label ignored, the config still decides.
func TestResolveWithoutLabels(t *testing.T) {
	// Arrange
	noBinds := defaults
	noBinds.SavepointCapture.BindVolumes = false
	introspection := demoProject(map[string]string{"arcave.captur": "false"}, nil, map[string]string{string(composemodel.CaptureLabelCapture): "false"}, nil)

	// Act
	policy := ResolveWithoutLabels(introspection, noBinds)

	// Assert
	assert.False(t, policy.DecideMount(appBind).Capture)
	assert.True(t, policy.DecideMount(appAnon).Capture)
}

// Past every label, the policy is the one Resolve gives the project with none, whatever the config.
func TestResolveWithoutLabels_IsResolveOfNoLabel(t *testing.T) {
	tests := []struct {
		name     string
		defaults CaptureDefaults
	}{
		{name: "everything captured", defaults: hookDefaults},
		{
			name: "every kind left out, by cdc and pause",
			defaults: CaptureDefaults{
				VolumeBackend:        composeconfig.SnapshotBackendCDC,
				WritableLayerBackend: composeconfig.ImageBackendFullCopy,
				Mode:                 composeconfig.CaptureModePause,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			labelled := demoProject(
				map[string]string{string(composemodel.CaptureLabelCapture): "false", "arcave.hook.pre-capture": "true"},
				map[string]string{string(composemodel.CaptureLabelCaptureMode): "live"},
				nil,
				map[string]string{string(composemodel.CaptureLabelBackend): "cdc"},
			)
			want, err := Resolve(nopCtx(), demoProject(nil, nil, nil, nil), tt.defaults)
			require.NoError(t, err)

			// Act
			got := ResolveWithoutLabels(labelled, tt.defaults)

			// Assert
			assert.Equal(t, want, got)
		})
	}
}

// Every decision is stamped on the services, with its origin and source; a named
// volume's on each service mounting it.
func TestStamps(t *testing.T) {
	// Arrange
	noBinds := defaults
	noBinds.SavepointCapture.BindVolumes = false
	introspection := demoProject(map[string]string{string(composemodel.CaptureLabelMountsCDC): "/cache"}, nil, nil, nil)
	policy, err := Resolve(nopCtx(), introspection, noBinds)
	require.NoError(t, err)

	// Act
	got := Stamps(introspection, policy)

	// Assert
	assert.Equal(t, map[string]string{
		"io.arcave.capture.writable-layer": "true; backend=dedupcopy; origin=config",
		"io.arcave.capture.image":          "true; origin=config",
		"io.arcave.capture.mount./app":     "false; origin=config; source=capture.volumes.bind=false in the config",
		"io.arcave.capture.mount./cache":   "true; backend=cdc; origin=config",
	}, got["app"])
	assert.Equal(t, "true; backend=fullcopy; origin=config", got["db"][string(composemodel.NewMountStampLabel("/var/lib/postgresql/data"))])
}

// A container a rollback builds carries the stamps beside the user's labels; the
// stamps are never read, so the user's labels alone decide again.
func TestStamps_AreNotReadBack(t *testing.T) {
	// Arrange
	user := map[string]string{string(composemodel.CaptureLabelMountsExclude): "/app", string(composemodel.CaptureLabelWritableLayerBackend): "fullcopy"}
	introspection := demoProject(user, nil, nil, nil)
	policy, err := Resolve(nopCtx(), introspection, defaults)
	require.NoError(t, err)
	rebuilt := maps.Clone(user)
	maps.Copy(rebuilt, Stamps(introspection, policy)["app"])

	// Act
	again, err := Resolve(nopCtx(), demoProject(rebuilt, nil, nil, nil), defaults)

	// Assert
	require.NoError(t, err)
	assert.Equal(t, policy, again)
}

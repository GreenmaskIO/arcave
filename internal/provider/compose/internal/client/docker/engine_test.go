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
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	composemodel "github.com/greenmaskio/arcave/internal/provider/compose/internal/model"
)

func TestMatchMount(t *testing.T) {
	summaries := []container.Summary{
		{
			ID: "other", Mounts: []container.MountPoint{
				{
					Type:        mount.TypeVolume,
					Name:        "demo_other",
					Destination: "/elsewhere",
				},
			}},
		{
			ID: "target", Labels: map[string]string{composeNumberLabel: "1"}, Mounts: []container.MountPoint{
				{
					Type:        mount.TypeVolume,
					Name:        "demo_pgdata",
					Destination: "/var/lib/postgresql/data",
				},
				{
					Type:        mount.TypeBind,
					Source:      "/host/cfg",
					Destination: "/etc/cfg",
				},
				{
					Type:        mount.TypeVolume,
					Name:        "anon-1",
					Destination: "/cache",
				},
			}},
		{
			ID: "replica-2", Labels: map[string]string{composeNumberLabel: "2"}, Mounts: []container.MountPoint{
				{
					Type:        mount.TypeVolume,
					Name:        "anon-2",
					Destination: "/cache",
				},
			}},
	}

	tests := []struct {
		name    string
		replica int
		target  string
		wantOK  bool
		wantMnt mountInfo
	}{
		{
			name:    "matches volume mount",
			target:  "/var/lib/postgresql/data",
			wantOK:  true,
			wantMnt: mountInfo{Type: "volume", Name: "demo_pgdata"},
		},
		{
			name:    "matches bind mount",
			target:  "/etc/cfg",
			wantOK:  true,
			wantMnt: mountInfo{Type: "bind", Source: "/host/cfg"},
		},
		{
			name:    "any replica will do without a number: the first that mounts target",
			target:  "/cache",
			wantOK:  true,
			wantMnt: mountInfo{Type: "volume", Name: "anon-1"},
		},
		{
			name:    "a replica number picks that replica's own mount",
			replica: 2,
			target:  "/cache",
			wantOK:  true,
			wantMnt: mountInfo{Type: "volume", Name: "anon-2"},
		},
		{
			name:    "a replica that does not mount target is no match, though another does",
			replica: 2,
			target:  "/var/lib/postgresql/data",
			wantOK:  false,
		},
		{
			name:    "a replica the containers do not hold is no match",
			replica: 3,
			target:  "/cache",
			wantOK:  false,
		},
		{
			name:   "no container mounts target",
			target: "/nope",
			wantOK: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			mnt, ok := matchMount(summaries, tt.replica, tt.target)

			// Assert
			assert.Equal(t, tt.wantOK, ok)
			if tt.wantOK {
				assert.Equal(t, tt.wantMnt, mnt)
			}
		})
	}
}

// Engine's own methods run against the api seam, so they are exercised with a
// mocked daemon — the coverage that the field being an injected interface buys.
//
// What the compose project already answers is never asked of the daemon: a
// named volume and a bind address themselves, with no container listing at all,
// which is what lets a savepoint cover a volume no container mounts.
func TestEngine_ResolveMountSource(t *testing.T) {
	const target = "/var/lib/postgresql/data"

	tests := []struct {
		name    string
		volume  composemodel.Volume
		arrange func(api *mockAPI)
		want    composemodel.MountSource
		wantErr string
	}{
		{
			name:   "a named volume is its docker name, and no container is looked for",
			volume: namedVolume("demo_pgdata"),
			arrange: func(api *mockAPI) {
				api.On("VolumeInspect", mock.Anything, "demo_pgdata", client.VolumeInspectOptions{}).
					Return(volume.Volume{Name: "demo_pgdata"}, nil).Once()
			},
			want: composemodel.MountSource{Type: composemodel.MountSourceVolume, Source: "demo_pgdata", ComposeProject: "demo"},
		},
		{
			name: "a bind is its host path, and the daemon is not asked at all",
			volume: composemodel.Volume{
				ObjectID: "volume-service-app-etc-cfg", ComposeProject: "demo", Type: composemodel.VolumeTypeBind,
				Bind: &composemodel.VolumePropertiesBind{Service: "app", Target: "/etc/cfg", Source: "/host/cfg"},
			},
			want: composemodel.MountSource{Type: composemodel.MountSourceBind, Source: "/host/cfg", ComposeProject: "demo"},
		},
		{
			name:   "a named volume the daemon does not have is refused before anything creates it",
			volume: namedVolume("demo_pgdata"),
			arrange: func(api *mockAPI) {
				api.On("VolumeInspect", mock.Anything, "demo_pgdata", client.VolumeInspectOptions{}).
					Return(volume.Volume{}, errors.New("no such volume")).Once()
			},
			wantErr: "does not exist",
		},
		{
			name:   "an anonymous volume is looked up through the container holding it",
			volume: anonVolume("db", target),
			arrange: func(api *mockAPI) {
				api.On("ContainerList", mock.Anything, matchComposeLabels("demo", "db")).
					Return([]container.Summary{{ID: "pg-1", Labels: map[string]string{composeNumberLabel: "1"}, Mounts: []container.MountPoint{
						{Type: mount.TypeVolume, Name: "9f2c0a", Destination: target}}}}, nil).Once()
			},
			want: composemodel.MountSource{Type: composemodel.MountSourceVolume, Source: "9f2c0a", ComposeProject: "demo"},
		},
		{
			name: "another replica's anonymous volume is looked up through that replica",
			volume: composemodel.Volume{
				ObjectID: "volume-anon-worker-2-cache", ComposeProject: "demo", Type: composemodel.VolumeTypeAnon,
				Anon: &composemodel.VolumePropertiesAnon{Service: "worker", Replica: 2, Target: "/cache"},
			},
			arrange: func(api *mockAPI) {
				api.On("ContainerList", mock.Anything, matchComposeLabels("demo", "worker")).
					Return([]container.Summary{
						{ID: "worker-1", Labels: map[string]string{composeNumberLabel: "1"}, Mounts: []container.MountPoint{
							{Type: mount.TypeVolume, Name: "a1", Destination: "/cache"}}},
						{ID: "worker-2", Labels: map[string]string{composeNumberLabel: "2"}, Mounts: []container.MountPoint{
							{Type: mount.TypeVolume, Name: "a2", Destination: "/cache"}}},
					}, nil).Once()
			},
			want: composemodel.MountSource{Type: composemodel.MountSourceVolume, Source: "a2", ComposeProject: "demo"},
		},
		{
			name: "a bind whose source never resolved falls back to the same lookup",
			volume: composemodel.Volume{
				ObjectID: "volume-service-app-etc-cfg", ComposeProject: "demo", Type: composemodel.VolumeTypeBind,
				Bind: &composemodel.VolumePropertiesBind{Service: "app", Target: "/etc/cfg", Source: "./cfg"},
			},
			arrange: func(api *mockAPI) {
				api.On("ContainerList", mock.Anything, matchComposeLabels("demo", "app")).
					Return([]container.Summary{{ID: "app-1", Mounts: []container.MountPoint{
						{Type: mount.TypeBind, Source: "/host/cfg", Destination: "/etc/cfg"}}}}, nil).Once()
			},
			want: composemodel.MountSource{Type: composemodel.MountSourceBind, Source: "/host/cfg", ComposeProject: "demo"},
		},
		{
			name:   "an anonymous volume with no container left names the service it needed",
			volume: anonVolume("db", target),
			arrange: func(api *mockAPI) {
				api.On("ContainerList", mock.Anything, matchComposeLabels("demo", "db")).
					Return([]container.Summary{}, nil).Once()
			},
			wantErr: "no container for service",
		},
		{
			name:    "a volume carrying no way to reach its data",
			volume:  composemodel.Volume{ObjectID: "volume-named-broken", ComposeProject: "demo", Type: composemodel.VolumeTypeNamed},
			wantErr: "no way to reach its data",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange: no ContainerCreate expectation is ever declared, so creating
			// anything — the volume a failed inspect just refused, above all — fails
			// the run where it happened.
			api := &mockAPI{}
			if tt.arrange != nil {
				tt.arrange(api)
			}
			e := &Engine{api: api}

			// Act
			got, err := e.ResolveMountSource(context.Background(), tt.volume)

			// Assert
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				assert.Equal(t, composemodel.MountSource{}, got)
				api.AssertExpectations(t)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
			api.AssertExpectations(t)
		})
	}
}

// The volume comes out as the contents of volumeHolderMount in a container of arcave's own,
// removed only once the caller closes the stream.
func TestEngine_OpenVolume(t *testing.T) {
	// Arrange
	const payload = "tar-bytes"
	api := &mockAPI{}
	expectImagePresent(api, VolumeToolsImage)
	holder := expectVolumeHolder(api, "holder-1")
	copyOut := api.On("CopyFromContainer", mock.Anything, "holder-1",
		client.CopyFromContainerOptions{SourcePath: volumeHolderMount + "/."}).
		Return(client.CopyFromContainerResult{Content: io.NopCloser(strings.NewReader(payload))}, nil).Once()
	removed := make(chan struct{})
	holder.remove.Run(func(mock.Arguments) { close(removed) })
	mock.InOrder(holder.start, copyOut, holder.remove)
	e := &Engine{api: api}

	// Act
	rc, err := e.OpenVolume(context.Background(), demoSource)

	// Assert
	require.NoError(t, err)
	got, err := io.ReadAll(rc)
	require.NoError(t, err)
	assert.Equal(t, payload, string(got))
	assertNotYet(t, removed, "the container must outlive the stream copied out of it")

	require.NoError(t, rc.Close())
	assertClosed(t, removed, "closing the stream must remove the container")
	api.AssertExpectations(t)
	assertConnClosed(t, holder.hj, "the holder's attach must go with it")
	assert.Equal(t, &container.Config{
		Image:       VolumeToolsImage,
		Cmd:         volumeHolderCmd,
		Labels:      map[string]string{oneShotLabel: "true", oneShotComposeProjectLabel: "demo"},
		OpenStdin:   true,
		StdinOnce:   true,
		AttachStdin: true,
	}, holder.cfg)
	assert.Equal(t, &container.HostConfig{
		Binds:       []string{"demo_pgdata:" + volumeHolderMount},
		SecurityOpt: VolumeSecurityOpt,
		AutoRemove:  true,
		LogConfig:   container.LogConfig{Type: "none"},
	}, holder.host)
}

// A holder that does not get to hold its volume is removed and its attach closed: one
// cancelled while the daemon creates it returns the cancellation's cause, its removal on a
// context the cancellation cannot refuse.
func TestStartVolumeHolder(t *testing.T) {
	refused := errors.New("refused")
	interrupted := errors.New("interrupted")
	holderAttach := client.ContainerAttachOptions{Stream: true, Stdin: true}
	tests := []struct {
		name string
		// arrange expects the calls past the create, which it is handed with the run's cancel.
		arrange func(api *mockAPI, create *mock.Call, cancel context.CancelCauseFunc) *fakeHijack
		wantErr error
	}{
		{
			name: "cancelled during the create",
			arrange: func(api *mockAPI, create *mock.Call, cancel context.CancelCauseFunc) *fakeHijack {
				create.Run(func(mock.Arguments) { cancel(interrupted) })
				return nil
			},
			wantErr: interrupted,
		},
		{
			name: "an attach the daemon refuses",
			arrange: func(api *mockAPI, create *mock.Call, _ context.CancelCauseFunc) *fakeHijack {
				api.On("ContainerAttach", mock.Anything, "holder-1", holderAttach).
					Return(client.HijackedResponse{}, refused).Once().NotBefore(create)
				return nil
			},
			wantErr: refused,
		},
		{
			name: "a start the daemon refuses",
			arrange: func(api *mockAPI, create *mock.Call, _ context.CancelCauseFunc) *fakeHijack {
				hj := newFakeHijack()
				mock.InOrder(
					create,
					api.On("ContainerAttach", mock.Anything, "holder-1", holderAttach).Return(hj.resp, nil).Once(),
					api.On("ContainerStart", mock.Anything, "holder-1", client.ContainerStartOptions{}).
						Return(refused).Once(),
				)
				return hj
			},
			wantErr: refused,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			ctx, cancel := context.WithCancelCause(context.Background())
			defer cancel(nil)
			var removeCtx context.Context
			api := &mockAPI{}
			expectImagePresent(api, VolumeToolsImage)
			create := api.On("ContainerCreate", mock.Anything, matchCommand(volumeHolderCmd[0])).
				Return(client.ContainerCreateResult{ID: "holder-1"}, nil).Once()
			hj := tt.arrange(api, create, cancel)
			api.On("ContainerRemove", mock.Anything, "holder-1", forceRemove).
				Run(func(args mock.Arguments) { removeCtx = args.Get(0).(context.Context) }).
				Return(nil).Once().NotBefore(create)

			// Act
			_, err := startVolumeHolder(ctx, api, demoSource)

			// Assert
			require.ErrorIs(t, err, tt.wantErr)
			api.AssertExpectations(t)
			require.NotNil(t, removeCtx)
			assert.NoError(t, removeCtx.Err(), "the removal must not travel on a cancelled context")
			if hj != nil {
				assertConnClosed(t, hj, "the holder's attach must be closed")
			}
		})
	}
}

// demoSource is the volume the engine's volume tests reach.
var demoSource = composemodel.MountSource{
	Type:           composemodel.MountSourceVolume,
	Source:         "demo_pgdata",
	ComposeProject: "demo",
}

// A restore clears the volume before extracting into it, and extracts into the
// mount itself, byte for byte as the backend wrote them, never closing the caller's stream.
func TestEngine_WriteVolume(t *testing.T) {
	// Arrange
	archive := newTar(t,
		tarMember{name: "./", dir: true},
		tarMember{name: "./marker", body: "hi"},
		tarMember{name: "sub/f", body: "f"},
		tarMember{name: "sub/link", link: "marker"},
	)
	api := &mockAPI{}
	expectImagePresent(api, VolumeToolsImage)
	expectImagePresent(api, VolumeToolsImage)
	wipe := expectOneShotRun(t, api, "wipe-1", matchCommand("find"), 0, nil)
	holder := expectVolumeHolder(api, "holder-1")
	var body io.Reader
	extract := api.On("CopyToContainer", mock.Anything, "holder-1", mock.MatchedBy(
		func(options client.CopyToContainerOptions) bool { return options.DestinationPath == volumeHolderMount })).
		Run(func(args mock.Arguments) { body = args.Get(2).(client.CopyToContainerOptions).Content }).
		Return(nil).Once()
	// The wipe must be finished before a byte is written back, or the restore
	// deletes itself.
	holder.create.Run(func(args mock.Arguments) {
		options := args.Get(1).(client.ContainerCreateOptions)
		holder.cfg = options.Config
		holder.host = options.HostConfig
		// The wipe's run closes removed right after it hands its report over: a
		// holder created after that waits a moment, one created before waits out.
		select {
		case <-wipe.removed:
		case <-time.After(5 * time.Second):
			t.Error("the holder was created before the wipe was removed")
		}
	})
	mock.InOrder(holder.start, extract, holder.remove)
	e := &Engine{api: api}

	source := &closeCounter{Reader: bytes.NewReader(archive)}

	// Act
	err := e.WriteVolume(context.Background(), demoSource, source)

	// Assert
	require.NoError(t, err)
	// The body net/http gets closes without reaching the caller's stream.
	closer, closable := body.(io.Closer)
	require.True(t, closable)
	require.NoError(t, closer.Close())
	assert.Zero(t, source.closed, "the SDK must not close the caller's stream")
	extracted, err := io.ReadAll(body)
	require.NoError(t, err)
	api.AssertExpectations(t)
	assert.Equal(t, archive, extracted)
	assert.Equal(t, []string{"demo_pgdata:" + wipeMountPath}, wipe.host.Binds, "the wipe binds the volume it clears")
	assert.Equal(t, "demo", wipe.cfg.Labels[oneShotComposeProjectLabel], "the wipe names its compose project")
	assert.Equal(t, []string{"label=disable"}, wipe.host.SecurityOpt, "a :Z bind stays writable")
	assert.Equal(t, []string{"demo_pgdata:" + volumeHolderMount}, holder.host.Binds)
	assert.Equal(t, []string{"label=disable"}, holder.host.SecurityOpt, "a :Z bind stays readable")
}

// A volume the daemon refuses to clear stops the restore before the stream is
// extracted: half-wiped is worse than untouched.
func TestEngine_WriteVolume_AFailedWipeWritesNothing(t *testing.T) {
	// Arrange: no CopyToContainer expectation, so an extract fails the run.
	api := &mockAPI{}
	expectImagePresent(api, VolumeToolsImage)
	expectOneShotRun(t, api, "wipe-1", matchCommand("find"), 1, nil)
	e := &Engine{api: api}

	// Act
	err := e.WriteVolume(context.Background(), demoSource, strings.NewReader("payload"))

	// Assert
	require.ErrorContains(t, err, "clear volume demo_pgdata before restore")
	api.AssertExpectations(t)
}

// WriteVolume's first half on its own, for a backend that writes the data back
// itself: the image, the command and the bind are the wipe policy.
func TestEngine_WipeVolume(t *testing.T) {
	tests := []struct {
		name      string
		src       composemodel.MountSource
		wantBinds []string
		wantErr   string
	}{
		{
			name:      "a volume is cleared by its docker name",
			src:       composemodel.MountSource{Type: composemodel.MountSourceVolume, Source: "demo_pgdata"},
			wantBinds: []string{"demo_pgdata:" + wipeMountPath},
		},
		{
			name:      "a bind is cleared by its host path",
			src:       composemodel.MountSource{Type: composemodel.MountSourceBind, Source: "/host/data"},
			wantBinds: []string{"/host/data:" + wipeMountPath},
		},
		{
			name:    "an address with no source never reaches the daemon",
			src:     composemodel.MountSource{Type: composemodel.MountSourceVolume},
			wantErr: "no source",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			api := &mockAPI{}
			var wipe *oneShotRun
			if tt.wantErr == "" {
				expectImagePresent(api, VolumeToolsImage)
				wipe = expectOneShotRun(t, api, "wipe-1", matchCommand("find"), 0, nil)
			}
			e := &Engine{api: api}

			// Act
			err := e.WipeVolume(context.Background(), tt.src)

			// Assert
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				api.AssertExpectations(t) // the empty mock is the assertion
				return
			}
			require.NoError(t, err)
			api.AssertExpectations(t)
			assert.Equal(t, VolumeToolsImage, wipe.cfg.Image)
			assert.EqualValues(t, []string{"find", wipeMountPath, "-mindepth", "1", "-maxdepth", "1",
				"-exec", "rm", "-rf", "{}", "+"}, wipe.cfg.Cmd)
			assert.Equal(t, tt.wantBinds, wipe.host.Binds)
		})
	}
}

func TestMountAddress(t *testing.T) {
	tests := []struct {
		name    string
		mnt     mountInfo
		want    composemodel.MountSource
		wantErr string
	}{
		{
			name: "a volume by its docker name",
			mnt:  mountInfo{Type: "volume", Name: "demo_pgdata"},
			want: composemodel.MountSource{Type: composemodel.MountSourceVolume, Source: "demo_pgdata", ComposeProject: "demo"},
		},
		{
			name: "a bind by its host path",
			mnt:  mountInfo{Type: "bind", Source: "/host/cfg"},
			want: composemodel.MountSource{Type: composemodel.MountSourceBind, Source: "/host/cfg", ComposeProject: "demo"},
		},
		{name: "a type no container can bind", mnt: mountInfo{Type: "tmpfs"}, wantErr: "unsupported mount type"},
		{name: "a volume with no name", mnt: mountInfo{Type: "volume"}, wantErr: "cannot resolve backing storage"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			got, err := mountSourceOf(tt.mnt, "demo")

			// Assert
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				assert.Equal(t, composemodel.MountSource{}, got)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

// namedVolume and anonVolume are the two arms these tests address a volume by.
func namedVolume(dockerName string) composemodel.Volume {
	return composemodel.Volume{
		ObjectID:       "volume-named-" + dockerName,
		ComposeProject: "demo",
		Type:           composemodel.VolumeTypeNamed,
		Named:          &composemodel.VolumePropertiesNamed{VolumeName: dockerName},
	}
}

func anonVolume(service, target string) composemodel.Volume {
	return composemodel.Volume{
		ObjectID:       "volume-anon-" + service + "-1" + target,
		ComposeProject: "demo",
		Type:           composemodel.VolumeTypeAnon,
		Anon:           &composemodel.VolumePropertiesAnon{Service: service, Replica: 1, Target: target},
	}
}

// holderRun is one volume holder's expectations, plus what the run created it with.
type holderRun struct {
	hj                            *fakeHijack
	create, attach, start, remove *mock.Call
	cfg                           *container.Config
	host                          *container.HostConfig
}

// expectVolumeHolder expects one volume holder under id: created, its stdin attached, started,
// and force-removed once the caller is done with it.
func expectVolumeHolder(api *mockAPI, id string) *holderRun {
	holder := &holderRun{hj: newFakeHijack()}
	holder.create = api.On("ContainerCreate", mock.Anything, matchCommand(volumeHolderCmd[0])).
		Run(func(args mock.Arguments) {
			options := args.Get(1).(client.ContainerCreateOptions)
			holder.cfg = options.Config
			holder.host = options.HostConfig
		}).
		Return(client.ContainerCreateResult{ID: id}, nil).Once()
	holder.attach = api.On("ContainerAttach", mock.Anything, id, client.ContainerAttachOptions{Stream: true, Stdin: true}).
		Return(holder.hj.resp, nil).Once()
	holder.start = api.On("ContainerStart", mock.Anything, id, client.ContainerStartOptions{}).Return(nil).Once()
	holder.remove = api.On("ContainerRemove", mock.Anything, id, forceRemove).Return(nil).Once()
	mock.InOrder(holder.create, holder.attach, holder.start, holder.remove)
	return holder
}

// matchCommand matches a container by the command it runs, which is what tells
// the wipe container and the volume holder of one restore apart.
func matchCommand(verb string) any {
	return mock.MatchedBy(func(options client.ContainerCreateOptions) bool {
		return options.Config != nil && len(options.Config.Cmd) > 0 && options.Config.Cmd[0] == verb
	})
}

// matchComposeLabels matches the container listing by the label filter it
// carries: finding a service's container by compose's own labels is the whole
// contract of that call, so it is asserted rather than widened away.
func matchComposeLabels(project, service string) any {
	return mock.MatchedBy(func(opts client.ContainerListOptions) bool {
		want := client.Filters{"label": {
			composeProjectLabel + "=" + project: true,
			composeServiceLabel + "=" + service: true,
		}}
		return opts.All && maps.EqualFunc(opts.Filters, want, maps.Equal)
	})
}

// assertNotYet and assertClosed read a moment the mock records: whether the
// removal has already happened at the point the test is standing at.
func assertNotYet(t *testing.T, done <-chan struct{}, msg string) {
	t.Helper()

	select {
	case <-done:
		t.Fatal(msg)
	default:
	}
}

func assertClosed(t *testing.T, done <-chan struct{}, msg string) {
	t.Helper()

	select {
	case <-done:
	default:
		t.Fatal(msg)
	}
}

type tarMember struct {
	name string
	body string
	dir  bool
	link string
}

// closeCounter is a reader counting the Closes it got.
type closeCounter struct {
	io.Reader
	closed int
}

func (c *closeCounter) Close() error {
	c.closed++
	return nil
}

func newTar(t *testing.T, members ...tarMember) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, member := range members {
		hdr := &tar.Header{Name: member.name, Mode: 0o644, Size: int64(len(member.body)), Typeflag: tar.TypeReg}
		switch {
		case member.dir:
			hdr.Typeflag, hdr.Mode = tar.TypeDir, 0o755
		case member.link != "":
			hdr.Typeflag, hdr.Linkname = tar.TypeSymlink, member.link
		}
		require.NoError(t, tw.WriteHeader(hdr))
		_, err := tw.Write([]byte(member.body))
		require.NoError(t, err)
	}
	require.NoError(t, tw.Close())
	return buf.Bytes()
}

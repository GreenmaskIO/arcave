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
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	dockerspec "github.com/moby/docker-image-spec/specs-go/v1"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	composemodel "github.com/greenmaskio/arcave/internal/provider/compose/internal/model"
)

// oneShotID is the container ID the mocked daemon hands back for every
// throwaway container in these tests.
const oneShotID = "oneshot-1"

// testImage is the image every one-shot test runs.
const testImage = "busybox"

const execID = "exec-1"

var (
	// testCmd is the command of every spec that needs no particular one.
	testCmd = []string{"true"}
	// guardEntrypoint is what every one-shot runs in front of its work.
	guardEntrypoint = []string{guardPath, "run", "--"}

	waitRemoved       = client.ContainerWaitOptions{Condition: container.WaitConditionRemoved}
	fullAttachOptions = client.ContainerAttachOptions{Stream: true, Stdin: true, Stdout: true, Stderr: true}
	forceRemove       = client.ContainerRemoveOptions{Force: true}

	bridgeCmd         = []string{"bridge"}
	bridgeExecOptions = client.ExecCreateOptions{
		Cmd:          bridgeCmd,
		AttachStdin:  true,
		AttachStdout: true,
		AttachStderr: true,
	}
)

// The container runs its work behind the guard, attached on every stream, removed by
// the daemon, logging nothing, and labelled with the compose project it works for.
func TestNewOneShotConfig(t *testing.T) {
	imageWithEntrypoint := image.InspectResponse{Config: &dockerspec.DockerOCIImageConfig{
		ImageConfig: ocispec.ImageConfig{Entrypoint: []string{"/usr/bin/restic"}},
	}}
	tests := []struct {
		name       string
		spec       composemodel.OneShotSpec
		inspected  image.InspectResponse
		wantEntry  []string
		wantLabels map[string]string
		wantHost   *container.HostConfig
	}{
		{
			name:       "the spec's entrypoint behind the guard",
			spec:       composemodel.OneShotSpec{Image: testImage, Entrypoint: []string{"/run/arcave/stdio.sh", "entrypoint"}, Cmd: testCmd},
			inspected:  imageWithEntrypoint,
			wantEntry:  append(append([]string{}, guardEntrypoint...), "/run/arcave/stdio.sh", "entrypoint"),
			wantLabels: map[string]string{oneShotLabel: "true"},
			wantHost:   &container.HostConfig{AutoRemove: true, LogConfig: container.LogConfig{Type: "none"}},
		},
		{
			name:       "the image's entrypoint when the spec names none",
			spec:       composemodel.OneShotSpec{Image: testImage, Cmd: testCmd},
			inspected:  imageWithEntrypoint,
			wantEntry:  append(append([]string{}, guardEntrypoint...), "/usr/bin/restic"),
			wantLabels: map[string]string{oneShotLabel: "true"},
			wantHost:   &container.HostConfig{AutoRemove: true, LogConfig: container.LogConfig{Type: "none"}},
		},
		{
			name:       "the command alone when neither names one",
			spec:       composemodel.OneShotSpec{Image: testImage, Cmd: testCmd},
			wantEntry:  guardEntrypoint,
			wantLabels: map[string]string{oneShotLabel: "true"},
			wantHost:   &container.HostConfig{AutoRemove: true, LogConfig: container.LogConfig{Type: "none"}},
		},
		{
			name:      "a compose project's run carries its name",
			spec:      composemodel.OneShotSpec{Image: testImage, Cmd: testCmd, ComposeProject: "demo"},
			wantEntry: guardEntrypoint,
			wantLabels: map[string]string{
				oneShotLabel:               "true",
				oneShotComposeProjectLabel: "demo",
			},
			wantHost: &container.HostConfig{AutoRemove: true, LogConfig: container.LogConfig{Type: "none"}},
		},
		{
			name: "binds, security options and the host network reach the host config",
			spec: composemodel.OneShotSpec{
				Image:       testImage,
				Cmd:         testCmd,
				Binds:       []string{"vol:/data"},
				SecurityOpt: []string{"label=disable"},
				HostNetwork: true,
			},
			wantEntry:  guardEntrypoint,
			wantLabels: map[string]string{oneShotLabel: "true"},
			wantHost: &container.HostConfig{
				Binds:       []string{"vol:/data"},
				SecurityOpt: []string{"label=disable"},
				NetworkMode: network.NetworkHost,
				AutoRemove:  true,
				LogConfig:   container.LogConfig{Type: "none"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			cfg, hostCfg := newOneShotConfig(tt.spec, tt.inspected)

			// Assert
			assert.Equal(t, &container.Config{
				Image:        testImage,
				Entrypoint:   tt.wantEntry,
				Cmd:          testCmd,
				Labels:       tt.wantLabels,
				OpenStdin:    true,
				StdinOnce:    true,
				AttachStdin:  true,
				AttachStdout: true,
				AttachStderr: true,
			}, cfg)
			assert.Equal(t, tt.wantHost, hostCfg)
		})
	}
}

// A spec with no command is refused before anything reaches the daemon.
func TestRunOneShotContainer_RequiresCmd(t *testing.T) {
	// Arrange: no expectation, so any call fails the test.
	api := &mockAPI{}

	// Act
	err := runOneShotContainer(context.Background(), api, composemodel.OneShotSpec{Image: testImage})

	// Assert
	require.ErrorIs(t, err, errNoOneShotCmd)
	api.AssertExpectations(t)
}

// The image is pulled only when the daemon does not already have it, the pull
// stream is drained, and the entrypoint behind the guard is read off the pulled image.
func TestRunOneShotContainer_PullsMissingImage(t *testing.T) {
	// Arrange
	api := &mockAPI{}
	pulled := &countingReader{ReadCloser: io.NopCloser(strings.NewReader(`{"status":"done"}`))}
	mock.InOrder(
		api.On("ImageInspect", mock.Anything, testImage).Return(image.InspectResponse{}, cerrdefs.ErrNotFound).Once(),
		api.On("ImagePull", mock.Anything, testImage, client.ImagePullOptions{}).Return(io.ReadCloser(pulled), nil).Once(),
		api.On("ImageInspect", mock.Anything, testImage).Return(image.InspectResponse{
			Config: &dockerspec.DockerOCIImageConfig{ImageConfig: ocispec.ImageConfig{Entrypoint: []string{"/entry"}}},
		}, nil).Once(),
	)
	run := expectOneShotRun(t, api, oneShotID, matchImage(testImage), 0, nil)

	// Act
	err := runWithin(t, context.Background(), api, composemodel.OneShotSpec{Image: testImage, Cmd: testCmd})

	// Assert
	require.NoError(t, err)
	api.AssertExpectations(t)
	assert.True(t, pulled.drained, "the pull stream must be read to completion")
	assert.Equal(t, []string{guardPath, "run", "--", "/entry"}, []string(run.cfg.Entrypoint))
}

// A run goes create → files → attach → wait → start, and its container is the
// daemon's to remove: a run that ends cleanly removes nothing. Stdout and stderr
// reach the caller apart, and stdin, the guard's, stays open until the end.
func TestRunOneShotContainer_Stdio(t *testing.T) {
	// Arrange
	api := &mockAPI{}
	expectImagePresent(api, testImage)
	run := expectOneShotRun(t, api, oneShotID, matchImage(testImage), 0, func(hj *fakeHijack) {
		_, _ = io.WriteString(hj.stdout, "to stdout")
		_, _ = io.WriteString(hj.stderr, "to stderr")
	})
	var stdout, stderr bytes.Buffer

	// Act
	err := runWithin(t, context.Background(), api, composemodel.OneShotSpec{
		Image:  testImage,
		Cmd:    testCmd,
		Stdout: &stdout,
		Stderr: &stderr,
	})

	// Assert
	require.NoError(t, err)
	api.AssertExpectations(t)
	assert.Equal(t, "to stdout", stdout.String())
	assert.Equal(t, "to stderr", stderr.String())
	assert.False(t, run.stdinClosedEarly, "stdin must stay open while the work runs")
	assertConnClosed(t, run.hj, "the attach must be closed once the run is done")
}

// Every container gets the guard first, in its own directory, then the spec's files.
func TestRunOneShotContainer_Files(t *testing.T) {
	// Arrange
	api := &mockAPI{}
	expectImagePresent(api, testImage)
	run := expectOneShotRun(t, api, oneShotID, matchImage(testImage), 0, nil)
	spec := composemodel.OneShotSpec{
		Image: testImage,
		Cmd:   testCmd,
		Files: []composemodel.OneShotFile{{Path: "/run/arcave/stdio.sh", Mode: 0o755, Content: []byte("script")}},
	}

	// Act
	err := runWithin(t, context.Background(), api, spec)

	// Assert
	require.NoError(t, err)
	api.AssertExpectations(t)
	assert.Equal(t, []archivedEntry{
		{name: "run/arcave-guard/", typeflag: tar.TypeDir, mode: 0o755},
		{name: "run/arcave-guard/guard.sh", typeflag: tar.TypeReg, mode: 0o755, content: string(guardScript)},
		{name: "run/arcave/stdio.sh", typeflag: tar.TypeReg, mode: 0o755, content: "script"},
	}, run.archive)
}

// A run that fails ends with its container gone: one the guard never ran, or whose
// removal the daemon did not report, is force-removed; a non-zero exit carries the
// tail of what the caller does not read as data — stderr always, stdout only when
// the caller takes none — off the attach, since the container keeps no log.
func TestRunOneShotContainer(t *testing.T) {
	refused := errors.New("refused")
	tests := []struct {
		name    string
		stdout  io.Writer
		arrange func(t *testing.T, api *mockAPI)
		// wantErr checks the run's error.
		wantErr func(t *testing.T, err error)
	}{
		{
			name: "files the daemon refuses remove what did not start",
			arrange: func(t *testing.T, api *mockAPI) {
				create := expectOneShotCreate(api)
				files := api.On("CopyToContainer", mock.Anything, oneShotID, matchFilesCopy()).
					Return(refused).Once().NotBefore(create)
				api.On("ContainerRemove", mock.Anything, oneShotID, forceRemove).Return(nil).Once().NotBefore(files)
			},
			wantErr: func(t *testing.T, err error) { assert.ErrorIs(t, err, refused) },
		},
		{
			name: "a start the daemon refuses removes what did not start",
			arrange: func(t *testing.T, api *mockAPI) {
				start := expectGuardedRun(api, expectOneShotCreate(api), newFakeHijack(),
					make(chan container.WaitResponse), make(chan error)).Return(refused)
				api.On("ContainerRemove", mock.Anything, oneShotID, forceRemove).Return(nil).Once().NotBefore(start)
			},
			wantErr: func(t *testing.T, err error) { assert.ErrorIs(t, err, refused) },
		},
		{
			name: "a wait the daemon breaks off removes the container",
			arrange: func(t *testing.T, api *mockAPI) {
				hj := newFakeHijack()
				waitErr := make(chan error, 1)
				start := expectGuardedRun(api, expectOneShotCreate(api), hj, make(chan container.WaitResponse), waitErr).
					Run(func(mock.Arguments) {
						hj.closeOutput()
						waitErr <- refused
					})
				api.On("ContainerRemove", mock.Anything, oneShotID, forceRemove).Return(nil).Once().NotBefore(start)
			},
			wantErr: func(t *testing.T, err error) {
				assert.ErrorIs(t, err, refused)
				assert.EqualError(t, err, "wait for busybox container: refused")
			},
		},
		{
			name: "a wait the daemon answers with an error removes the container",
			arrange: func(t *testing.T, api *mockAPI) {
				hj := newFakeHijack()
				status := make(chan container.WaitResponse, 1)
				start := expectGuardedRun(api, expectOneShotCreate(api), hj, status, make(chan error)).
					Run(func(mock.Arguments) {
						hj.closeOutput()
						status <- container.WaitResponse{Error: &container.WaitExitError{Message: "no such container"}}
					})
				api.On("ContainerRemove", mock.Anything, oneShotID, forceRemove).Return(nil).Once().NotBefore(start)
			},
			wantErr: func(t *testing.T, err error) {
				assert.EqualError(t, err, "wait for busybox container: no such container")
			},
		},
		{
			name:   "a non-zero exit keeps the caller's stdout out of the tail",
			stdout: io.Discard,
			arrange: func(t *testing.T, api *mockAPI) {
				expectOneShotRun(t, api, oneShotID, matchImage(testImage), 137, writeRemovalOutput)
			},
			wantErr: wantExit(137, []string{"rm: permission denied"}),
		},
		{
			name: "a non-zero exit puts stdout nobody reads in the tail",
			arrange: func(t *testing.T, api *mockAPI) {
				expectOneShotRun(t, api, oneShotID, matchImage(testImage), 137, writeRemovalOutput)
			},
			wantErr: wantExit(137, []string{"removing", "rm: permission denied"}),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			api := &mockAPI{}
			expectImagePresent(api, testImage)
			tt.arrange(t, api)

			// Act
			err := runWithin(t, context.Background(), api, composemodel.OneShotSpec{
				Image:  testImage,
				Cmd:    testCmd,
				Stdout: tt.stdout,
			})

			// Assert
			require.Error(t, err)
			api.AssertExpectations(t)
			tt.wantErr(t, err)
		})
	}
}

// expectOneShotCreate expects the one-shot container's create.
func expectOneShotCreate(api *mockAPI) *mock.Call {
	return api.On("ContainerCreate", mock.Anything, matchImage(testImage)).
		Return(client.ContainerCreateResult{ID: oneShotID}, nil).Once()
}

// expectGuardedRun expects files → attach → wait → start after create, the wait
// answering on status and waitErr; it returns the start, for the case to answer.
func expectGuardedRun(
	api *mockAPI, create *mock.Call, hj *fakeHijack, status chan container.WaitResponse, waitErr chan error,
) *mock.Call {
	files := api.On("CopyToContainer", mock.Anything, oneShotID, matchFilesCopy()).Return(nil).Once()
	attach := api.On("ContainerAttach", mock.Anything, oneShotID, fullAttachOptions).Return(hj.resp, nil).Once()
	wait := api.On("ContainerWait", mock.Anything, oneShotID, waitRemoved).
		Return((<-chan container.WaitResponse)(status), (<-chan error)(waitErr)).Once()
	start := api.On("ContainerStart", mock.Anything, oneShotID, client.ContainerStartOptions{}).Return(nil).Once()
	mock.InOrder(create, files, attach, wait, start)
	return start
}

// writeRemovalOutput is a container that says what it removes and why it failed.
func writeRemovalOutput(hj *fakeHijack) {
	_, _ = io.WriteString(hj.stdout, "removing\n")
	_, _ = io.WriteString(hj.stderr, "rm: permission denied\n")
}

// wantExit checks a ContainerExitError with statusCode and the tail output.
func wantExit(statusCode int64, output []string) func(t *testing.T, err error) {
	return func(t *testing.T, err error) {
		var exitErr *composemodel.ContainerExitError
		require.ErrorAs(t, err, &exitErr)
		assert.Equal(t, testImage, exitErr.Image)
		assert.Equal(t, statusCode, exitErr.StatusCode)
		assert.Equal(t, output, exitErr.Output)
		assert.Equal(t, "busybox container exited with status 137: rm: permission denied", err.Error())
	}
}

// A run cancelled while the daemon creates its container still learns the
// container's id, removes it and returns the cancellation's cause: the daemon
// finishes a create its client abandoned.
func TestRunOneShotContainer_CancelledDuringCreate(t *testing.T) {
	// Arrange
	interrupted := errors.New("interrupted")
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	var (
		createErr       error
		createDeadlined bool
		removeCtx       context.Context
	)
	api := &mockAPI{}
	expectImagePresent(api, testImage)
	mock.InOrder(
		api.On("ContainerCreate", mock.Anything, matchImage(testImage)).
			Run(func(args mock.Arguments) {
				cancel(interrupted)
				createCtx := args.Get(0).(context.Context)
				createErr = createCtx.Err()
				_, createDeadlined = createCtx.Deadline()
			}).
			Return(client.ContainerCreateResult{ID: oneShotID}, nil).Once(),
		api.On("ContainerRemove", mock.Anything, oneShotID, forceRemove).
			Run(func(args mock.Arguments) { removeCtx = args.Get(0).(context.Context) }).
			Return(nil).Once(),
	)

	// Act
	err := runWithin(t, ctx, api, composemodel.OneShotSpec{Image: testImage, Cmd: testCmd})

	// Assert
	require.ErrorIs(t, err, interrupted)
	api.AssertExpectations(t)
	require.NotNil(t, removeCtx)
	assert.NoError(t, createErr, "the create must not travel on the cancelled context")
	assert.True(t, createDeadlined, "the create must still be bounded")
	assert.NoError(t, removeCtx.Err(), "the removal must not travel on the cancelled context")
}

// The tail is the last maxOutputTailBytes written, never the first.
func TestOutputTail_Write(t *testing.T) {
	tests := []struct {
		name   string
		writes []string
		want   string
	}{
		{name: "less than the limit is kept whole", writes: []string{"ab", "cd"}, want: "abcd"},
		{name: "a write past the limit drops the oldest bytes", writes: []string{"abcd", "ef"}, want: "cdef"},
		{name: "a write longer than the limit keeps its own end", writes: []string{"ab", "cdefgh"}, want: "efgh"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			tail := &outputTail{limit: 4}

			var (
				written []int
				errs    []error
			)

			// Act
			for _, w := range tt.writes {
				n, err := tail.Write([]byte(w))
				written = append(written, n)
				errs = append(errs, err)
			}

			// Assert
			for i, w := range tt.writes {
				assert.NoError(t, errs[i])
				assert.Equal(t, len(w), written[i])
			}
			assert.Equal(t, tt.want, string(tail.buf))
		})
	}
}

// A failed run's tail ends on its last line however much it printed.
func TestRunOneShotContainer_TailIsTheEnd(t *testing.T) {
	// Arrange
	api := &mockAPI{}
	expectImagePresent(api, testImage)
	expectOneShotRun(t, api, oneShotID, matchImage(testImage), 1, func(hj *fakeHijack) {
		_, _ = io.WriteString(hj.stderr, strings.Repeat("noise\n", maxOutputTailBytes))
		_, _ = io.WriteString(hj.stderr, "Fatal: the last word\n")
	})

	// Act
	err := runWithin(t, context.Background(), api, composemodel.OneShotSpec{Image: testImage, Cmd: testCmd})

	// Assert
	var exitErr *composemodel.ContainerExitError
	require.ErrorAs(t, err, &exitErr)
	api.AssertExpectations(t)
	require.NotEmpty(t, exitErr.Output)
	assert.Equal(t, "Fatal: the last word", exitErr.Output[len(exitErr.Output)-1])
	assert.LessOrEqual(t, len(strings.Join(exitErr.Output, "\n")), maxOutputTailBytes)
}

// Output larger than any pipe buffer completes: the run reads it while the
// container runs, and the daemon removes the container only once it is read.
func TestRunOneShotContainer_StdioLargePayload(t *testing.T) {
	// Arrange
	payload := bytes.Repeat([]byte("arcave"), 1<<20) // 6 MiB, far past any pipe buffer
	api := &mockAPI{}
	expectImagePresent(api, testImage)
	expectOneShotRun(t, api, oneShotID, matchImage(testImage), 0, func(hj *fakeHijack) {
		_, _ = hj.stdout.Write(payload)
	})
	var stdout bytes.Buffer

	// Act
	err := runWithin(t, context.Background(), api, composemodel.OneShotSpec{
		Image:  testImage,
		Cmd:    testCmd,
		Stdout: &stdout,
	})

	// Assert
	require.NoError(t, err)
	assert.True(t, bytes.Equal(payload, stdout.Bytes()), "the output must come back byte for byte")
	api.AssertExpectations(t)
}

// A cancelled run ends: closing the attach is what the guard reads as the end,
// and the removal travels on a context the cancellation cannot refuse.
func TestRunOneShotContainer_CancellationEndsTheRun(t *testing.T) {
	// Arrange: a container that prints nothing and runs until its attach goes.
	api := &mockAPI{}
	expectImagePresent(api, testImage)
	ctx, cancel := context.WithCancel(context.Background())
	run := expectOneShotRun(t, api, oneShotID, matchImage(testImage), 143, func(hj *fakeHijack) {
		cancel()
		<-hj.closed
	})
	var removeCtx context.Context
	api.On("ContainerRemove", mock.Anything, oneShotID, forceRemove).
		Run(func(args mock.Arguments) { removeCtx = args.Get(0).(context.Context) }).
		Return(nil).Once().NotBefore(run.start)

	// Act
	err := runWithin(t, ctx, api, composemodel.OneShotSpec{Image: testImage, Cmd: testCmd, Stdout: io.Discard})

	// Assert
	require.ErrorIs(t, err, context.Canceled, "the cause must be the cancellation, not the broken stream")
	api.AssertExpectations(t)
	assertConnClosed(t, run.hj, "the attach must be closed, so the guard takes the work down")
	require.NotNil(t, removeCtx)
	assert.NoError(t, removeCtx.Err(), "the removal must not travel on the cancelled context")
}

// RunOneShot is the exported face of the mechanism: the spec's command and
// environment reach the daemon verbatim.
func TestEngine_RunOneShot(t *testing.T) {
	// Arrange
	const resticImage = "restic/restic:0.19.1"
	api := &mockAPI{}
	expectImagePresent(api, resticImage)
	run := expectOneShotRun(t, api, oneShotID, matchImage(resticImage), 0, nil)
	spec := composemodel.OneShotSpec{
		Image: resticImage,
		Cmd:   []string{"init"},
		Env:   []string{"RESTIC_REPOSITORY=rest:http://arcave:token@host.docker.internal:1/repo1/"},
	}

	// Act
	err := NewEngine(api).RunOneShot(context.Background(), spec)

	// Assert
	require.NoError(t, err)
	api.AssertExpectations(t)
	assert.Equal(t, spec.Cmd, []string(run.cfg.Cmd))
	assert.Equal(t, spec.Env, run.cfg.Env)
}

// An exec starts after the container and before its output is read, and Serve
// gets its stdout and stdin as one stream, its stderr kept apart; the stream is
// closed and Serve has returned by the time the run does.
func TestRunOneShotContainer_Exec(t *testing.T) {
	// Arrange
	exec := newFakeHijack()
	exchanged := make(chan struct{})
	serveDone := make(chan struct{})
	execStdin := make(chan []byte, 1)
	go func() {
		_, _ = io.WriteString(exec.stderr, "bridge warning")
		_, _ = io.WriteString(exec.stdout, "ping")
		got := make([]byte, 4)
		_, _ = io.ReadFull(exec.stdinR, got)
		execStdin <- got
	}()
	api := &mockAPI{}
	expectImagePresent(api, testImage)
	// The main process exits once the exchange is done.
	run := expectOneShotRun(t, api, oneShotID, matchImage(testImage), 0, func(*fakeHijack) { <-exchanged })
	execCreate := api.On("ExecCreate", mock.Anything, oneShotID, bridgeExecOptions).
		Return(client.ExecCreateResult{ID: execID}, nil).Once().NotBefore(run.start)
	api.On("ExecAttach", mock.Anything, execID, client.ExecAttachOptions{}).Return(exec.resp, nil).Once().
		NotBefore(execCreate)
	var execStderr bytes.Buffer
	served := make(chan string, 1)
	spec := composemodel.OneShotSpec{
		Image:      testImage,
		Entrypoint: []string{"sh", "-c", "script"},
		Cmd:        []string{"arg"},
		Stdout:     io.Discard,
		Exec: &composemodel.OneShotExec{
			Cmd:    bridgeCmd,
			Stderr: &execStderr,
			Serve: func(_ context.Context, stream io.ReadWriteCloser) error {
				defer close(serveDone)
				got := make([]byte, 4)
				if _, err := io.ReadFull(stream, got); err != nil {
					return err
				}
				served <- string(got)
				_, err := io.WriteString(stream, "pong")
				close(exchanged)
				return err
			},
		},
	}

	// Act
	err := runWithin(t, context.Background(), api, spec)

	// Assert
	require.NoError(t, err)
	api.AssertExpectations(t)
	assert.Equal(t, "ping", <-served, "Serve must read the exec's stdout")
	assert.Equal(t, "pong", string(<-execStdin), "Serve's writes must reach the exec's stdin")
	assert.Equal(t, "bridge warning", execStderr.String(), "the exec's stderr must stay out of the stream")
	assertClosed(t, serveDone, "Serve must have returned by the time the run does")
	assertConnClosed(t, exec, "the exec's stream must be closed by the time the run does")
	assert.Equal(t, []string{guardPath, "run", "--", "sh", "-c", "script"}, []string(run.cfg.Entrypoint))
}

// An exec that cannot start closes the container's stdin, so the guard takes a
// work waiting on its peer down; the run waits for the exit and returns the
// exec's error, the exit's beside it when non-zero.
func TestRunOneShotContainer_ExecFails(t *testing.T) {
	execErr := errors.New("exec refused")
	tests := []struct {
		name     string
		exitCode int64
		// waitsForPeer is a work that runs until the guard takes it down.
		waitsForPeer bool
		arrange      func(api *mockAPI, start *mock.Call)
		wantExit     bool
	}{
		{
			name:         "a work waiting on its peer is taken down",
			exitCode:     143,
			waitsForPeer: true,
			arrange: func(api *mockAPI, start *mock.Call) {
				api.On("ExecCreate", mock.Anything, oneShotID, bridgeExecOptions).
					Return(client.ExecCreateResult{}, execErr).Once().NotBefore(start)
			},
			wantExit: true,
		},
		{
			name:     "a work that already failed keeps its exit beside",
			exitCode: 1,
			arrange: func(api *mockAPI, start *mock.Call) {
				api.On("ExecCreate", mock.Anything, oneShotID, bridgeExecOptions).
					Return(client.ExecCreateResult{}, execErr).Once().NotBefore(start)
			},
			wantExit: true,
		},
		{
			name: "a clean exit returns the refused create alone",
			arrange: func(api *mockAPI, start *mock.Call) {
				api.On("ExecCreate", mock.Anything, oneShotID, bridgeExecOptions).
					Return(client.ExecCreateResult{}, execErr).Once().NotBefore(start)
			},
		},
		{
			name:         "a refused attach takes the work down too",
			exitCode:     143,
			waitsForPeer: true,
			arrange: func(api *mockAPI, start *mock.Call) {
				create := api.On("ExecCreate", mock.Anything, oneShotID, bridgeExecOptions).
					Return(client.ExecCreateResult{ID: execID}, nil).Once().NotBefore(start)
				api.On("ExecAttach", mock.Anything, execID, client.ExecAttachOptions{}).
					Return(client.HijackedResponse{}, execErr).Once().NotBefore(create)
			},
			wantExit: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			api := &mockAPI{}
			expectImagePresent(api, testImage)
			var output func(hj *fakeHijack)
			if tt.waitsForPeer {
				output = func(hj *fakeHijack) { <-hj.closedWrite }
			}
			run := expectOneShotRun(t, api, oneShotID, matchImage(testImage), tt.exitCode, output)
			tt.arrange(api, run.start)
			served := make(chan struct{}, 1)
			spec := composemodel.OneShotSpec{
				Image: testImage,
				Cmd:   testCmd,
				Exec: &composemodel.OneShotExec{
					Cmd: bridgeCmd,
					Serve: func(context.Context, io.ReadWriteCloser) error {
						served <- struct{}{}
						return nil
					},
				},
			}

			// Act
			err := runWithin(t, context.Background(), api, spec)

			// Assert
			require.ErrorIs(t, err, execErr)
			api.AssertExpectations(t)
			assert.Empty(t, served, "Serve must not run without an exec")
			assertClosedWrite(t, run.hj, "stdin must be closed so the guard takes the work down")
			var exitErr *composemodel.ContainerExitError
			if tt.wantExit {
				require.ErrorAs(t, err, &exitErr)
				assert.Equal(t, tt.exitCode, exitErr.StatusCode)
			} else {
				assert.NotErrorAs(t, err, &exitErr)
			}
		})
	}
}

// An exited container whose exec could not start still has its stderr read: it
// is what says why the container exited.
func TestRunOneShotContainer_ExecFails_ReadsExitedStderr(t *testing.T) {
	// Arrange
	api := &mockAPI{}
	expectImagePresent(api, testImage)
	run := expectOneShotRun(t, api, oneShotID, matchImage(testImage), 1, func(hj *fakeHijack) {
		_, _ = io.WriteString(hj.stderr, "Fatal: no password")
	})
	api.On("ExecCreate", mock.Anything, oneShotID, bridgeExecOptions).
		Return(client.ExecCreateResult{}, errors.New("exec refused")).Once().NotBefore(run.start)
	var stderr bytes.Buffer
	spec := composemodel.OneShotSpec{
		Image:  testImage,
		Cmd:    testCmd,
		Stderr: &stderr,
		Exec: &composemodel.OneShotExec{
			Cmd:   bridgeCmd,
			Serve: func(context.Context, io.ReadWriteCloser) error { return nil },
		},
	}

	// Act
	err := runWithin(t, context.Background(), api, spec)

	// Assert
	var exitErr *composemodel.ContainerExitError
	require.ErrorAs(t, err, &exitErr)
	api.AssertExpectations(t)
	assert.Equal(t, "Fatal: no password", stderr.String())
	assert.Equal(t, []string{"Fatal: no password"}, exitErr.Output)
}

// Serve's failure changes no outcome: the container's exit decides the run.
func TestRunOneShotContainer_ExecServeFails(t *testing.T) {
	// Arrange
	exec := newFakeHijack()
	api := &mockAPI{}
	expectImagePresent(api, testImage)
	run := expectOneShotRun(t, api, oneShotID, matchImage(testImage), 0, nil)
	execCreate := api.On("ExecCreate", mock.Anything, oneShotID, bridgeExecOptions).
		Return(client.ExecCreateResult{ID: execID}, nil).Once().NotBefore(run.start)
	api.On("ExecAttach", mock.Anything, execID, client.ExecAttachOptions{}).Return(exec.resp, nil).Once().
		NotBefore(execCreate)
	spec := composemodel.OneShotSpec{
		Image: testImage,
		Cmd:   testCmd,
		Exec: &composemodel.OneShotExec{
			Cmd:   bridgeCmd,
			Serve: func(context.Context, io.ReadWriteCloser) error { return errors.New("store gone") },
		},
	}

	// Act
	err := runWithin(t, context.Background(), api, spec)

	// Assert
	require.NoError(t, err)
	api.AssertExpectations(t)
}

// A cancelled run closes the exec's stream while the container still runs, so a
// Serve that does not watch its context returns, and the run does after it.
func TestRunOneShotContainer_ExecCancellation(t *testing.T) {
	// Arrange: a container and a bridge that print nothing and never exit on their own.
	exec := newFakeHijack()
	api := &mockAPI{}
	expectImagePresent(api, testImage)
	run := expectOneShotRun(t, api, oneShotID, matchImage(testImage), 143, func(hj *fakeHijack) { <-hj.closed })
	execCreate := api.On("ExecCreate", mock.Anything, oneShotID, bridgeExecOptions).
		Return(client.ExecCreateResult{ID: execID}, nil).Once().NotBefore(run.start)
	api.On("ExecAttach", mock.Anything, execID, client.ExecAttachOptions{}).Return(exec.resp, nil).Once().
		NotBefore(execCreate)
	api.On("ContainerRemove", mock.Anything, oneShotID, forceRemove).Return(nil).Once().NotBefore(run.start)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	serving := make(chan struct{})
	serveDone := make(chan struct{})
	spec := composemodel.OneShotSpec{
		Image: testImage,
		Cmd:   testCmd,
		Exec: &composemodel.OneShotExec{
			Cmd: bridgeCmd,
			Serve: func(_ context.Context, stream io.ReadWriteCloser) error {
				close(serving)
				defer close(serveDone)
				_, err := io.ReadAll(stream)
				return err
			},
		},
	}
	done := make(chan error, 1)
	go func() { done <- runOneShotContainer(ctx, api, spec) }()
	<-serving

	// Act
	cancel()

	// Assert
	select {
	case err := <-done:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(30 * time.Second):
		t.Fatal("a cancelled run must not outlive its context")
	}
	assertClosed(t, serveDone, "the run must not return before Serve has")
	api.AssertExpectations(t)
}

// runWithin runs spec and fails the test if the run does not end in 30s, so a
// misordered run fails rather than hangs.
func runWithin(t *testing.T, ctx context.Context, api *mockAPI, spec composemodel.OneShotSpec) error {
	t.Helper()

	done := make(chan error, 1)
	go func() { done <- runOneShotContainer(ctx, api, spec) }()
	select {
	case err := <-done:
		return err
	case <-time.After(30 * time.Second):
		t.Fatal("the run did not end")
		return nil
	}
}

// oneShotRun is one guarded run's expectations, plus what the run handed them.
type oneShotRun struct {
	hj     *fakeHijack
	status chan container.WaitResponse
	// removed closes once the run has taken the daemon's report of the removal.
	removed                            chan struct{}
	create, files, attach, wait, start *mock.Call
	cfg                                *container.Config
	host                               *container.HostConfig
	archive                            []archivedEntry
	// stdinClosedEarly is whether stdin was half-closed while the work still ran.
	stdinClosedEarly bool
}

// expectOneShotRun expects one guarded run of id, its create matched by create, in
// the order create → files → attach → wait → start. Once started, output writes
// what the container prints, nil for nothing; then its output ends and the daemon
// reports exitCode, the container removed — only after the output has been read.
func expectOneShotRun(
	t *testing.T, api *mockAPI, id string, create any, exitCode int64, output func(hj *fakeHijack),
) *oneShotRun {
	t.Helper()

	run := &oneShotRun{
		hj:      newFakeHijack(),
		status:  make(chan container.WaitResponse),
		removed: make(chan struct{}),
	}
	run.create = api.On("ContainerCreate", mock.Anything, create).
		Run(func(args mock.Arguments) {
			options := args.Get(1).(client.ContainerCreateOptions)
			run.cfg = options.Config
			run.host = options.HostConfig
		}).
		Return(client.ContainerCreateResult{ID: id}, nil).Once()
	run.files = api.On("CopyToContainer", mock.Anything, id, matchFilesCopy()).
		Run(func(args mock.Arguments) {
			run.archive = readArchive(t, args.Get(2).(client.CopyToContainerOptions).Content.(*bytes.Buffer))
		}).
		Return(nil).Once()
	run.attach = api.On("ContainerAttach", mock.Anything, id, fullAttachOptions).Return(run.hj.resp, nil).Once()
	run.wait = api.On("ContainerWait", mock.Anything, id, waitRemoved).
		Return((<-chan container.WaitResponse)(run.status), (<-chan error)(make(chan error))).Once()
	run.start = api.On("ContainerStart", mock.Anything, id, client.ContainerStartOptions{}).
		Run(func(mock.Arguments) {
			go func() {
				if output != nil {
					output(run.hj)
				}
				select {
				case <-run.hj.closedWrite:
					run.stdinClosedEarly = true
				default:
				}
				run.hj.closeOutput()
				run.status <- container.WaitResponse{StatusCode: exitCode}
				close(run.removed)
			}()
		}).
		Return(nil).Once()
	mock.InOrder(run.create, run.files, run.attach, run.wait, run.start)
	return run
}

// matchImage matches the create of a container of img.
func matchImage(img string) any {
	return mock.MatchedBy(func(options client.ContainerCreateOptions) bool {
		return options.Config != nil && options.Config.Image == img
	})
}

// matchFilesCopy matches the one copy of a one-shot's files, as one archive at the root.
func matchFilesCopy() any {
	return mock.MatchedBy(func(options client.CopyToContainerOptions) bool {
		_, isBuffer := options.Content.(*bytes.Buffer)
		return options.DestinationPath == "/" && isBuffer &&
			!options.AllowOverwriteDirWithFile && !options.CopyUIDGID
	})
}

// expectImagePresent makes the daemon report ref as already pulled.
func expectImagePresent(api *mockAPI, ref string) {
	api.On("ImageInspect", mock.Anything, ref).Return(image.InspectResponse{}, nil).Once()
}

// assertClosedWrite waits for the run to half-close the container's stdin.
func assertClosedWrite(t *testing.T, hj *fakeHijack, msg string) {
	t.Helper()

	select {
	case <-hj.closedWrite:
	case <-time.After(5 * time.Second):
		t.Fatal(msg)
	}
}

// assertConnClosed waits for the run to close the connection.
func assertConnClosed(t *testing.T, hj *fakeHijack, msg string) {
	t.Helper()

	select {
	case <-hj.closed:
	case <-time.After(5 * time.Second):
		t.Fatal(msg)
	}
}

// countingReader records whether its stream was read to EOF.
type countingReader struct {
	io.ReadCloser
	drained bool
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.ReadCloser.Read(p)
	if errors.Is(err, io.EOF) {
		c.drained = true
	}
	return n, err
}

// fakeHijack stands in for the daemon side of an attached container, with no
// daemon in sight: whatever the run writes as stdin comes out of stdinR, and
// whatever the test writes to stdout/stderr is framed exactly the way the daemon
// multiplexes the two back over one connection.
type fakeHijack struct {
	resp client.HijackedResponse

	// stdinR is the container's end of stdin — what the "process" reads.
	stdinR *io.PipeReader
	// stdout and stderr frame what the "process" prints.
	stdout io.Writer
	stderr io.Writer

	outW *io.PipeWriter
	// closedWrite is closed once stdin is half-closed, closed once the connection is.
	closedWrite    chan struct{}
	closed         chan struct{}
	closeWriteOnce sync.Once
	closeOnce      sync.Once
}

// frameWriter frames each write as the daemon does a no-TTY stream, one stdcopy frame per write.
type frameWriter struct {
	w      io.Writer
	stream stdcopy.StdType
}

// newFrameWriter frames what is written to w as stream.
func newFrameWriter(w io.Writer, stream stdcopy.StdType) io.Writer {
	return &frameWriter{w: w, stream: stream}
}

func (f *frameWriter) Write(p []byte) (int, error) {
	const headerLen = 8
	frame := make([]byte, headerLen, headerLen+len(p))
	frame[0] = byte(f.stream)
	binary.BigEndian.PutUint32(frame[4:], uint32(len(p)))
	if _, err := f.w.Write(append(frame, p...)); err != nil {
		return 0, err
	}
	return len(p), nil
}

func newFakeHijack() *fakeHijack {
	stdinR, stdinW := io.Pipe()
	outR, outW := io.Pipe()

	f := &fakeHijack{
		stdinR:      stdinR,
		stdout:      newFrameWriter(outW, stdcopy.Stdout),
		stderr:      newFrameWriter(outW, stdcopy.Stderr),
		outW:        outW,
		closedWrite: make(chan struct{}),
		closed:      make(chan struct{}),
	}
	f.resp = client.NewHijackedResponse(&fakeConn{r: outR, w: stdinW, hj: f}, "")
	return f
}

// collectStdin drains the container's stdin in the background and delivers all
// of it once the stream ends.
func (f *fakeHijack) collectStdin() <-chan []byte {
	got := make(chan []byte, 1)
	go func() {
		b, _ := io.ReadAll(f.stdinR)
		got <- b
	}()
	return got
}

// closeOutput ends the container's output stream, which is what lets the run's
// reader return.
func (f *fakeHijack) closeOutput() { _ = f.outW.Close() }

// fakeConn is the net.Conn under a fake attached response: reads deliver the
// container's framed output, writes are its stdin. It is hand-rolled rather than
// taken from net.Pipe because the run half-closes stdin, and only a conn with
// its own CloseWrite can keep the read direction open across that.
type fakeConn struct {
	r  *io.PipeReader
	w  *io.PipeWriter
	hj *fakeHijack
}

func (c *fakeConn) Read(p []byte) (int, error)  { return c.r.Read(p) }
func (c *fakeConn) Write(p []byte) (int, error) { return c.w.Write(p) }

// Close breaks both directions, as closing a real conn does — which is what a
// cancelled run relies on to unblock its reader, and what the guard reads as EOF.
func (c *fakeConn) Close() error {
	c.hj.closeOnce.Do(func() { close(c.hj.closed) })
	_ = c.r.CloseWithError(net.ErrClosed)
	return c.w.Close()
}

func (c *fakeConn) CloseWrite() error {
	c.hj.closeWriteOnce.Do(func() { close(c.hj.closedWrite) })
	return c.w.Close()
}

func (c *fakeConn) LocalAddr() net.Addr              { return fakeAddr{} }
func (c *fakeConn) RemoteAddr() net.Addr             { return fakeAddr{} }
func (c *fakeConn) SetDeadline(time.Time) error      { return nil }
func (c *fakeConn) SetReadDeadline(time.Time) error  { return nil }
func (c *fakeConn) SetWriteDeadline(time.Time) error { return nil }

type fakeAddr struct{}

func (fakeAddr) Network() string { return "fake" }
func (fakeAddr) String() string  { return "fake" }

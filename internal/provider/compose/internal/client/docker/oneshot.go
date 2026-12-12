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
	_ "embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"time"

	composemodel "github.com/greenmaskio/arcave/internal/provider/compose/internal/model"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
	"github.com/rs/zerolog"
)

// oneShotLabel marks every throwaway container arcave creates, and
// oneShotComposeProjectLabel names the compose project one works for, so one a
// killed run left behind can be found: `docker ps -a --filter label=io.arcave.oneshot`.
const (
	oneShotLabel               = "io.arcave.oneshot"
	oneShotComposeProjectLabel = "io.arcave.oneshot.compose-project"
)

// The guard's place in every one-shot container: a directory of its own, apart
// from whatever the spec's Files put in.
const (
	guardDir  = "/run/arcave-guard"
	guardPath = guardDir + "/guard.sh"
)

// createTimeout bounds a one-shot container's create, which runs past a cancelled
// run so the daemon's answer names what to remove.
const createTimeout = 30 * time.Second

// maxOutputTailBytes bounds how much of a failed container's output its error
// carries: enough to diagnose, not enough to flood a JSON result or an agent's context.
const maxOutputTailBytes = 8 << 10 // 8 KiB

// volumeHolderCmd is what the volume holder runs: it holds the volume until its
// stdin, arcave's attach, ends.
var volumeHolderCmd = []string{"cat"}

// guardScript is the main process of every one-shot container; its header says how
// it ends the run when arcave's stream goes.
//
//go:embed guard.sh
var guardScript []byte

var errNoOneShotCmd = errors.New("a one-shot container needs a command")

// oneShotRemover is what RemoveOneShots asks of the daemon.
type oneShotRemover interface {
	ContainerList(ctx context.Context, options client.ContainerListOptions) (client.ContainerListResult, error)
	ContainerRemove(ctx context.Context, containerID string, options client.ContainerRemoveOptions) (client.ContainerRemoveResult, error)
}

// outputTail keeps the last limit bytes written to it, never failing a write.
type outputTail struct {
	limit int
	buf   []byte
}

func (t *outputTail) Write(p []byte) (int, error) {
	if len(p) >= t.limit {
		t.buf = append(t.buf[:0], p[len(p)-t.limit:]...)
		return len(p), nil
	}
	if over := len(t.buf) + len(p) - t.limit; over > 0 {
		t.buf = append(t.buf[:0], t.buf[over:]...)
	}
	t.buf = append(t.buf, p...)
	return len(p), nil
}

// lines is the tail as lines, none for an empty one.
func (t *outputTail) lines() []string {
	trimmed := strings.TrimSpace(string(t.buf))
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "\n")
}

// volumeHolder is a running container holding a volume at volumeHolderMount for
// the archive API to reach, its stdin attached.
type volumeHolder struct {
	id       string
	attached client.HijackedResponse
}

// RemoveOneShots force-removes every one-shot container working for
// composeProject. Only under its lock on the daemon: then none has a live owner.
func RemoveOneShots(ctx context.Context, api oneShotRemover, composeProject string) error {
	listed, err := api.ContainerList(ctx, client.ContainerListOptions{
		All:     true,
		Filters: make(client.Filters).Add("label", oneShotComposeProjectLabel+"="+composeProject),
	})
	if err != nil {
		return fmt.Errorf("list one-shot containers of compose project %s: %w", composeProject, causeOf(ctx, err))
	}
	for _, summary := range listed.Items {
		if err := removeContainer(ctx, api, summary.ID); err != nil {
			return fmt.Errorf("remove one-shot container %s of compose project %s: %w",
				summary.ID, composeProject, causeOf(ctx, err))
		}
		zerolog.Ctx(ctx).Info().Str("container", summary.ID).Str("image", summary.Image).
			Str("compose_project", composeProject).Msg("removed a one-shot container an earlier run left")
	}
	return nil
}

// runOneShotContainer runs one throwaway container to exit, spec.Cmd behind the
// guard, spec.Files copied in before it starts and spec.Exec served while it runs.
// The daemon removes it once it exits; a failed or cancelled run removes it itself.
// A non-zero exit is a composemodel.ContainerExitError carrying the output's tail,
// joined to the error of an exec that could not start.
func runOneShotContainer(ctx context.Context, api dockerAPI, spec composemodel.OneShotSpec) error {
	if len(spec.Cmd) == 0 {
		return fmt.Errorf("run %s container: %w", spec.Image, errNoOneShotCmd)
	}
	inspected, err := ensureImage(ctx, api, spec.Image)
	if err != nil {
		return err
	}
	cfg, hostCfg := newOneShotConfig(spec, inspected)
	containerID, err := createOneShotContainer(ctx, api, cfg, hostCfg)
	if err != nil {
		return err
	}
	removed := false
	defer func() {
		if !removed {
			removeOneShotContainer(ctx, api, containerID, spec.Image, "one-shot")
		}
	}()

	if err := copyOneShotFiles(ctx, api, containerID, append(newGuardFiles(), spec.Files...)); err != nil {
		return err
	}
	// The attach happens before the start: output written before it is lost, and
	// the guard's stdin is what keeps the work alive.
	attached, err := attachOneShotContainer(ctx, api, containerID, spec.Image)
	if err != nil {
		return err
	}
	defer attached.Close()
	// Closing the attach is how a cancelled run ends the work: the guard reads EOF.
	stopOnCancel := context.AfterFunc(ctx, attached.Close)
	defer stopOnCancel()

	// Registered before the start: a wait on a container already gone never returns.
	waitCtx, cancelWait := context.WithCancel(ctx)
	defer cancelWait()
	wait := api.ContainerWait(waitCtx, containerID, client.ContainerWaitOptions{Condition: container.WaitConditionRemoved})

	if _, err := api.ContainerStart(ctx, containerID, client.ContainerStartOptions{}); err != nil {
		return fmt.Errorf("start %s container: %w", spec.Image, err)
	}

	var execErr error
	if spec.Exec != nil {
		stopExec, err := serveExec(ctx, api, containerID, spec)
		if err == nil {
			defer stopExec()
		} else {
			// A process waiting on its exec's peer would never exit: the guard takes it down.
			execErr = fmt.Errorf("serve %s container: %w", spec.Image, err)
			closeStdin(ctx, &attached, spec.Image)
		}
	}

	tail := &outputTail{limit: maxOutputTailBytes}
	if err := readOneShotOutput(ctx, &attached, spec, tail); err != nil {
		return err
	}
	statusCode, err := awaitOneShotRemoval(ctx, wait, spec.Image)
	if err != nil {
		return err
	}
	removed = true
	if statusCode == 0 {
		return execErr
	}
	output := tail.lines()
	zerolog.Ctx(ctx).Debug().Str("container", containerID).Str("image", spec.Image).
		Int64("status_code", statusCode).Strs("container_output", output).
		Msg("one-shot container exited non-zero")
	return errors.Join(execErr, &composemodel.ContainerExitError{
		Image:      spec.Image,
		StatusCode: statusCode,
		Output:     output,
	})
}

// withVolumeHolder runs fn against a volume holder with src mounted at
// volumeHolderMount, and removes it when fn returns.
func withVolumeHolder(
	ctx context.Context, api dockerAPI, src composemodel.MountSource, fn func(id string) error,
) error {
	holder, err := startVolumeHolder(ctx, api, src)
	if err != nil {
		return err
	}
	defer removeVolumeHolder(ctx, api, holder)

	return fn(holder.id)
}

// causeOf is err, or the cause ctx was cancelled with when that is what ended the call.
func causeOf(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return err
}

// ensureImage inspects ref, pulling it first unless the daemon already has it. The
// pull stream is drained rather than reported: the daemon only completes the pull
// once the stream is consumed.
func ensureImage(ctx context.Context, api dockerAPI, ref string) (image.InspectResponse, error) {
	inspected, err := api.ImageInspect(ctx, ref)
	if err == nil {
		return inspected.InspectResponse, nil
	}
	if !cerrdefs.IsNotFound(err) {
		return image.InspectResponse{}, fmt.Errorf("inspect image %s: %w", ref, err)
	}

	if err := pullImage(ctx, api, ref); err != nil {
		return image.InspectResponse{}, err
	}
	inspected, err = api.ImageInspect(ctx, ref)
	if err != nil {
		return image.InspectResponse{}, fmt.Errorf("inspect image %s: %w", ref, err)
	}
	return inspected.InspectResponse, nil
}

// pullImage pulls ref and drains the pull stream.
func pullImage(ctx context.Context, api dockerAPI, ref string) error {
	rc, err := api.ImagePull(ctx, ref, client.ImagePullOptions{})
	if err != nil {
		return fmt.Errorf("pull image %s: %w", ref, err)
	}
	defer func() {
		if err := rc.Close(); err != nil {
			zerolog.Ctx(ctx).Error().Err(err).Str("image", ref).Msg("close image pull stream")
		}
	}()

	if _, err := io.Copy(io.Discard, rc); err != nil {
		return fmt.Errorf("pull image %s: %w", ref, err)
	}
	return nil
}

// newOneShotConfig is the container and host config spec runs under: the guard
// in front of spec's entrypoint, or the image's when spec names none.
func newOneShotConfig(
	spec composemodel.OneShotSpec, inspected image.InspectResponse,
) (*container.Config, *container.HostConfig) {
	work := spec.Entrypoint
	if len(work) == 0 && inspected.Config != nil {
		work = inspected.Config.Entrypoint
	}
	var networkMode container.NetworkMode
	if spec.HostNetwork {
		networkMode = network.NetworkHost
	}
	cfg := &container.Config{
		Image:        spec.Image,
		Entrypoint:   append([]string{guardPath, "run", "--"}, work...),
		Cmd:          spec.Cmd,
		Env:          spec.Env,
		Labels:       newOneShotLabels(spec.ComposeProject),
		OpenStdin:    true,
		StdinOnce:    true,
		AttachStdin:  true,
		AttachStdout: true,
		AttachStderr: true,
		// Tty stays false: the framed stream is what tells stdout and stderr apart.
	}
	hostCfg := &container.HostConfig{
		Binds:       spec.Binds,
		SecurityOpt: spec.SecurityOpt,
		NetworkMode: networkMode,
		AutoRemove:  true,
		// Nothing reads a one-shot's log: its output comes over the attach.
		LogConfig: container.LogConfig{Type: "none"},
	}
	return cfg, hostCfg
}

// newOneShotLabels is the label set of a throwaway container working for
// composeProject, empty for none.
func newOneShotLabels(composeProject string) map[string]string {
	labels := map[string]string{oneShotLabel: "true"}
	if composeProject != "" {
		labels[oneShotComposeProjectLabel] = composeProject
	}
	return labels
}

// newGuardFiles is the guard in its directory, copied into every one-shot container first.
func newGuardFiles() []composemodel.OneShotFile {
	return []composemodel.OneShotFile{
		{Path: guardDir, Mode: fs.ModeDir | 0o755},
		{Path: guardPath, Mode: 0o755, Content: guardScript},
	}
}

// createOneShotContainer creates a one-shot container and returns its id. The
// create outlives a cancelled ctx, bounded by createTimeout: the daemon finishes a
// create its client abandoned, so only its answer names the container to remove.
func createOneShotContainer(
	ctx context.Context, api dockerAPI, cfg *container.Config, hostCfg *container.HostConfig,
) (string, error) {
	createCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), createTimeout)
	defer cancel()
	created, err := api.ContainerCreate(createCtx, client.ContainerCreateOptions{Config: cfg, HostConfig: hostCfg})
	if err != nil {
		return "", fmt.Errorf("create %s container: %w", cfg.Image, err)
	}
	if ctx.Err() != nil {
		removeOneShotContainer(ctx, api, created.ID, cfg.Image, "one-shot")
		return "", fmt.Errorf("create %s container: %w", cfg.Image, context.Cause(ctx))
	}
	return created.ID, nil
}

// removeOneShotContainer force-removes containerID, logging a failure under its
// role. The removal outlives a cancelled run: on the run's own ctx the daemon
// would refuse it, leaving the container behind with nobody to remove it.
func removeOneShotContainer(ctx context.Context, api dockerAPI, containerID, image, role string) {
	if err := removeContainer(context.WithoutCancel(ctx), api, containerID); err != nil {
		zerolog.Ctx(ctx).Error().Err(err).Str("container", containerID).Str("image", image).
			Msgf("remove %s container", role)
	}
}

// removeContainer force-removes containerID; one already gone, or the daemon's
// AutoRemove already under way, is no error.
func removeContainer(ctx context.Context, api oneShotRemover, containerID string) error {
	_, err := api.ContainerRemove(ctx, containerID, client.ContainerRemoveOptions{Force: true})
	if err != nil && !cerrdefs.IsNotFound(err) && !cerrdefs.IsConflict(err) {
		return err
	}
	return nil
}

// attachOneShotContainer attaches to containerID's stdin, stdout and stderr.
func attachOneShotContainer(
	ctx context.Context, api dockerAPI, containerID, image string,
) (client.HijackedResponse, error) {
	attached, err := api.ContainerAttach(ctx, containerID, client.ContainerAttachOptions{
		Stream: true,
		Stdin:  true,
		Stdout: true,
		Stderr: true,
	})
	if err != nil {
		return client.HijackedResponse{}, fmt.Errorf("attach to %s container: %w", image, err)
	}
	return attached.HijackedResponse, nil
}

// closeStdin half-closes the attach, so the guard reads EOF and takes the work down.
func closeStdin(ctx context.Context, attached *client.HijackedResponse, image string) {
	if err := attached.CloseWrite(); err != nil {
		zerolog.Ctx(ctx).Debug().Err(err).Str("image", image).Msg("half-close one-shot container stdin")
	}
}

// serveExec starts spec.Exec and runs Exec.Serve on its stream in the background.
// The returned stop closes the stream and waits for Serve, logging its error.
func serveExec(ctx context.Context, api dockerAPI, containerID string, spec composemodel.OneShotSpec) (func(), error) {
	stream, err := openExecStream(ctx, api, containerID, *spec.Exec)
	if err != nil {
		return nil, err
	}

	served := make(chan error, 1)
	go func() { served <- spec.Exec.Serve(ctx, stream) }()
	// Serve may not watch ctx; closing the stream ends it either way.
	stopOnCancel := context.AfterFunc(ctx, stream.release)

	return func() {
		stopOnCancel()
		stream.release()
		err := <-served
		if err == nil {
			return
		}
		level := zerolog.WarnLevel
		if ctx.Err() != nil {
			level = zerolog.DebugLevel
		}
		zerolog.Ctx(ctx).WithLevel(level).Err(err).Str("container", containerID).Str("image", spec.Image).
			Msg("serve one-shot container exec")
	}, nil
}

// readOneShotOutput demultiplexes the container's output into the caller's
// receivers until the container exits, keeping the tail of what the caller does
// not read as data: stderr always, stdout when the caller takes none.
func readOneShotOutput(
	ctx context.Context, attached *client.HijackedResponse, spec composemodel.OneShotSpec, tail io.Writer,
) error {
	stdout := tail
	if spec.Stdout != nil {
		stdout = spec.Stdout
	}
	stderr := tail
	if spec.Stderr != nil {
		stderr = io.MultiWriter(spec.Stderr, tail)
	}
	if _, err := stdcopy.StdCopy(stdout, stderr, attached.Reader); err != nil {
		// A cancelled run breaks its own connection; report the cause, not the symptom.
		if ctx.Err() != nil {
			return fmt.Errorf("%s container run cancelled: %w", spec.Image, context.Cause(ctx))
		}
		return fmt.Errorf("read %s container output: %w", spec.Image, err)
	}
	if ctx.Err() != nil {
		return fmt.Errorf("%s container run cancelled: %w", spec.Image, context.Cause(ctx))
	}
	return nil
}

// awaitOneShotRemoval waits for the wait registered before the start: the
// container's exit status, once the daemon has removed it.
func awaitOneShotRemoval(ctx context.Context, wait client.ContainerWaitResult, image string) (int64, error) {
	select {
	case err := <-wait.Error:
		if ctx.Err() != nil {
			return 0, fmt.Errorf("%s container run cancelled: %w", image, context.Cause(ctx))
		}
		return 0, fmt.Errorf("wait for %s container: %w", image, err)
	case status := <-wait.Result:
		if status.Error != nil && status.Error.Message != "" {
			return 0, fmt.Errorf("wait for %s container: %s", image, status.Error.Message)
		}
		return status.StatusCode, nil
	}
}

// startVolumeHolder starts a volume holder — `cat` on arcave's attach, which ends
// with arcave — and returns it. The caller removes it with removeVolumeHolder: a
// stream copied out of the container has to outlive the call that opened it.
//
// The start is not ceremony: the daemon populates a volume when the container that
// mounts it starts, so copying before that would read a mount nothing has set up yet.
func startVolumeHolder(
	ctx context.Context, api dockerAPI, src composemodel.MountSource,
) (volumeHolder, error) {
	if src.Source == "" {
		return volumeHolder{}, fmt.Errorf("cannot reach a %q volume with no source", src.Type)
	}
	if _, err := ensureImage(ctx, api, VolumeToolsImage); err != nil {
		return volumeHolder{}, err
	}

	id, err := createOneShotContainer(ctx, api, &container.Config{
		Image:       VolumeToolsImage,
		Cmd:         volumeHolderCmd,
		Labels:      newOneShotLabels(src.ComposeProject),
		OpenStdin:   true,
		StdinOnce:   true,
		AttachStdin: true,
	}, &container.HostConfig{
		Binds:       []string{src.Source + ":" + volumeHolderMount},
		SecurityOpt: VolumeSecurityOpt,
		AutoRemove:  true,
		LogConfig:   container.LogConfig{Type: "none"},
	})
	if err != nil {
		return volumeHolder{}, err
	}
	attached, err := api.ContainerAttach(ctx, id, client.ContainerAttachOptions{Stream: true, Stdin: true})
	if err != nil {
		removeOneShotContainer(ctx, api, id, VolumeToolsImage, "volume holder")
		return volumeHolder{}, fmt.Errorf("attach to %s container: %w", VolumeToolsImage, err)
	}
	holder := volumeHolder{
		id:       id,
		attached: attached.HijackedResponse,
	}
	if _, err := api.ContainerStart(ctx, id, client.ContainerStartOptions{}); err != nil {
		removeVolumeHolder(ctx, api, holder)
		return volumeHolder{}, fmt.Errorf("start %s container: %w", VolumeToolsImage, err)
	}
	return holder, nil
}

// removeVolumeHolder force-removes a volume holder and closes its attach, logging a failure.
func removeVolumeHolder(ctx context.Context, api dockerAPI, holder volumeHolder) {
	removeOneShotContainer(ctx, api, holder.id, VolumeToolsImage, "volume holder")
	holder.attached.Close()
}

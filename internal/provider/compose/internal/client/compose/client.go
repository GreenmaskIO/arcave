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

// Package compose runs the compose project's lifecycle (down, create, start) through the compose library.
package compose

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/compose/v5/pkg/api"
	"github.com/moby/moby/api/types/container"
	"github.com/rs/zerolog"

	composemodel "github.com/greenmaskio/arcave/internal/provider/compose/internal/model"
)

// The bounds Client falls back to when it is handed no Options at all — a direct
// caller (a test, an embedder) rather than arcave's own composition root, which
// resolves both from config.Compose. They are last resorts, not the product's
// defaults: config.DefaultWaitTimeout and config.DefaultStopTimeout are what a
// user sees and overrides, and these exist so a zero Options can never mean
// "wait forever" or "SIGKILL immediately".
const (
	defaultStartWaitTimeout = 120 * time.Second
	defaultStopTimeout      = 10 * time.Second
)

// sigkillExitCode is the exit code of a container SIGKILLed: 128 + 9.
const sigkillExitCode = 137

// waitPollInterval is how often Start re-reads the containers it waits for; compose's own.
const waitPollInterval = 500 * time.Millisecond

// dockerComposeAPI is the slice of the compose library's API that Client calls.
// api.Compose satisfies it.
type dockerComposeAPI interface {
	Stop(ctx context.Context, projectName string, options api.StopOptions) error
	Down(ctx context.Context, projectName string, options api.DownOptions) error
	Create(ctx context.Context, project *types.Project, options api.CreateOptions) error
	Start(ctx context.Context, projectName string, options api.StartOptions) error
	Ps(ctx context.Context, projectName string, options api.PsOptions) ([]api.ContainerSummary, error)
}

// Client runs the project's lifecycle, the compose project to act on passed per call. It
// calls compose/v5 as a library, so the host needs no docker CLI.
type Client struct {
	api          dockerComposeAPI
	opts         Options
	pollInterval time.Duration
}

// Options are the project's compose-lifecycle bounds. They are durations, not a
// count of seconds: the unit is chosen where the user writes it (config.Duration
// parses `2m`), so no layer below that one has to remember which one it is
// holding. A zero field falls back to this package's own default.
type Options struct {
	// WaitTimeout bounds Up's health-check wait when a call names no bound of its
	// own.
	WaitTimeout time.Duration
	// StopTimeout is the least grace period before Stop and Down SIGKILL a container;
	// a service's stop_grace_period raises it.
	StopTimeout time.Duration
	// Events is the processor compose reports its progress to; nil when it renders elsewhere.
	Events *EventLogger
	// Prompter is what compose asks its questions of; nil when compose asks something else.
	Prompter *Prompter
	// SinkFromContext returns the sink a call's events go to instead of the log; nil, or a nil
	// sink, keeps them in the log.
	SinkFromContext func(ctx context.Context) EventSink
}

// NewClient returns a runner over the engine's daemon connection. opts carries the
// project's bounds; a zero Options means this package's defaults.
func NewClient(composeAPI dockerComposeAPI, opts Options) *Client {
	return &Client{api: composeAPI, opts: opts, pollInterval: waitPollInterval}
}

// Stop stops all project services, waits for the containers to exit, and returns
// the ids of those the stop timeout SIGKILLed.
func (c *Client) Stop(ctx context.Context, project *types.Project) ([]string, error) {
	return c.StopServices(ctx, project, nil)
}

// StopServices is Stop of the named services alone; none names every service.
func (c *Client) StopServices(ctx context.Context, project *types.Project, services []string) ([]string, error) {
	defer c.routeEvents(ctx)()
	timeout, raisedBy := c.stopTimeoutFor(project, services)
	if raisedBy != "" {
		zerolog.Ctx(ctx).Info().Str("stop_timeout", timeout.String()).Str("raised_by", raisedBy).Msg("a stop_grace_period raised the stop timeout")
	}
	running := c.runningContainers(ctx, project, services)

	stopOptions := api.StopOptions{
		Project:  project,
		Services: services,
		Timeout:  &timeout,
	}
	if err := c.api.Stop(ctx, project.Name, stopOptions); err != nil {
		return nil, fmt.Errorf("stop compose services: %w", err)
	}
	return c.killedContainers(ctx, project, services, running, timeout), nil
}

// Down removes the project's containers and networks. Volumes are kept: a volume
// arcave does not capture has no copy anywhere else.
func (c *Client) Down(ctx context.Context, project *types.Project) error {
	defer c.routeEvents(ctx)()
	timeout, raisedBy := c.stopTimeoutFor(project, nil)
	if raisedBy != "" {
		zerolog.Ctx(ctx).Info().Str("stop_timeout", timeout.String()).Str("raised_by", raisedBy).Msg("a stop_grace_period raised the stop timeout")
	}

	return c.api.Down(ctx, project.Name, api.DownOptions{
		Project:       project,
		Timeout:       &timeout,
		RemoveOrphans: true,
		Volumes:       false,
	})
}

// DownWithVolumes removes everything the daemon holds of the compose project by its label:
// containers, networks, the volumes it owns and its containers' anonymous ones. It goes by name,
// so it needs no spec. An external volume carries no label of the project and stays, as does a
// bind, the host's. Each container is stopped with its own stop_grace_period: Options.StopTimeout
// does not apply, the data being thrown away.
func (c *Client) DownWithVolumes(ctx context.Context, composeProject string) error {
	defer c.routeEvents(ctx)()
	zerolog.Ctx(ctx).Debug().Msg("removing compose containers, networks and volumes")

	if err := c.api.Down(ctx, composeProject, api.DownOptions{
		Project:       nil,
		Timeout:       nil,
		RemoveOrphans: true,
		Volumes:       true,
	}); err != nil {
		return fmt.Errorf("remove the compose project: %w", err)
	}
	return nil
}

// Create builds the project's containers, networks and volumes without starting them, anonymous
// volumes fresh; a drifted volume is recreated only when restoredVolumes holds its docker name.
func (c *Client) Create(ctx context.Context, project *types.Project, restoredVolumes []string) error {
	defer c.routeEvents(ctx)()
	defer c.routePrompts(ctx, restoredVolumes)()
	timeout := c.stopTimeout()
	zerolog.Ctx(ctx).Debug().Msg("creating compose containers")

	return c.api.Create(ctx, withComposeLabels(project), api.CreateOptions{
		Timeout:              &timeout,
		Recreate:             api.RecreateNever,
		RecreateDependencies: api.RecreateNever,
		Inherit:              false,
		RemoveOrphans:        true,
		QuietPull:            true,
	})
}

// Start starts all project services and waits until they are ready; a waitTimeout <= 0
// falls back to Options. Start rather than Up: what Create built must not be recreated under it.
// It waits itself: compose's --wait refuses a one-shot that exited 0 and a disabled healthcheck.
func (c *Client) Start(ctx context.Context, project *types.Project, waitTimeout time.Duration) error {
	defer c.routeEvents(ctx)()
	waitTimeout = c.waitTimeoutOr(waitTimeout)
	zerolog.Ctx(ctx).Debug().Str("wait_timeout", waitTimeout.String()).
		Msg("waiting for services to become ready")

	// WaitTimeout still bounds the depends_on waits compose runs while it starts.
	if err := c.api.Start(ctx, project.Name, api.StartOptions{Project: project, WaitTimeout: waitTimeout}); err != nil {
		return err
	}
	return c.waitReady(ctx, project, waitTimeout)
}

// routeEvents hands the adapter the sink ctx carries, until the returned func takes it back.
// A Client's calls run one at a time, so the adapter is never another call's meanwhile.
func (c *Client) routeEvents(ctx context.Context) func() {
	if c.opts.Events == nil || c.opts.SinkFromContext == nil {
		return func() {}
	}
	sink := c.opts.SinkFromContext(ctx)
	if sink == nil {
		return func() {}
	}
	c.opts.Events.SetSink(sink)
	return func() { c.opts.Events.SetSink(nil) }
}

// routePrompts answers the prompter's questions by restoredVolumes and the sink ctx carries,
// until the returned func takes them back.
func (c *Client) routePrompts(ctx context.Context, restoredVolumes []string) func() {
	if c.opts.Prompter == nil {
		return func() {}
	}
	var sink EventSink
	if c.opts.SinkFromContext != nil {
		sink = c.opts.SinkFromContext(ctx)
	}
	return c.opts.Prompter.begin(promptCall{
		restored: restoredVolumes,
		sink:     sink,
		logger:   zerolog.Ctx(ctx),
	})
}

// stopTimeoutFor is the configured grace period raised to the longest stop_grace_period
// the services declare — none naming every one of the project —, and the service that raised
// it, if one did. It is rounded up to whole seconds: compose truncates it to them, and 500ms
// would be no grace at all.
func (c *Client) stopTimeoutFor(project *types.Project, services []string) (time.Duration, string) {
	timeout, raisedBy := c.stopTimeout(), ""
	for _, name := range slices.Sorted(maps.Keys(project.Services)) {
		if len(services) > 0 && !slices.Contains(services, name) {
			continue
		}
		grace := project.Services[name].StopGracePeriod
		if grace != nil && time.Duration(*grace) > timeout {
			timeout, raisedBy = time.Duration(*grace), name
		}
	}
	return (timeout + time.Second - 1).Truncate(time.Second), raisedBy
}

// stopTimeout is the configured grace period, or this package's default when the
// Client was built without one.
func (c *Client) stopTimeout() time.Duration {
	if c.opts.StopTimeout <= 0 {
		return defaultStopTimeout
	}
	return c.opts.StopTimeout
}

// runningContainers are the ids of the services' running containers, none naming every one; a
// failed read is logged and yields none, so nothing is warned of.
func (c *Client) runningContainers(ctx context.Context, project *types.Project, services []string) map[string]bool {
	containers, err := c.api.Ps(ctx, project.Name, api.PsOptions{Project: project, Services: services})
	if err != nil {
		zerolog.Ctx(ctx).Warn().Err(err).Msg("cannot list running containers; a killed one will not be reported")
		return nil
	}
	running := make(map[string]bool, len(containers))
	for _, summary := range containers {
		running[summary.ID] = true
	}
	return running
}

// killedContainers warns of and returns every container that was running and exited
// 137: SIGKILLed at the stop deadline, its volumes may hold a crash state.
func (c *Client) killedContainers(
	ctx context.Context, project *types.Project, services []string, running map[string]bool, timeout time.Duration,
) []string {
	if len(running) == 0 {
		return nil
	}
	logger := zerolog.Ctx(ctx)
	containers, err := c.api.Ps(ctx, project.Name, api.PsOptions{
		Project:  project,
		Services: services,
		All:      true,
	})
	if err != nil {
		logger.Warn().Err(err).Msg("cannot list stopped containers; a killed one will not be reported")
		return nil
	}
	var killed []string
	for _, summary := range containers {
		// ExitCode alone: compose reads it from inspect, State from the list, which
		// the daemon may not have caught up yet when the stop returns.
		if !running[summary.ID] || summary.ExitCode != sigkillExitCode {
			continue
		}
		if service, ok := project.Services[summary.Service]; ok && stopsWithSIGKILL(service.StopSignal) {
			continue
		}
		logger.Warn().Str("container", summary.Name).Str("stop_timeout", timeout.String()).
			Msgf("container %s did not exit within %s and was killed; its volumes may hold a crash state — "+
				"raise compose.stop_timeout or the service's stop_grace_period", summary.Name, timeout)
		killed = append(killed, summary.ID)
	}
	return killed
}

// stopsWithSIGKILL reports a stop_signal whose normal exit is 137.
func stopsWithSIGKILL(signal string) bool {
	switch strings.TrimPrefix(strings.ToUpper(signal), "SIG") {
	case "KILL", "9":
		return true
	}
	return false
}

// withComposeLabels stamps onto a copy of the project the labels compose's CLI puts on every container,
// without which nothing finds the compose project again, and moves arcave's io.arcave.* labels out of
// compose's config-hash on every service, network and volume compose creates.
func withComposeLabels(project *types.Project) *types.Project {
	stamped := *project
	stamped.Services = make(types.Services, len(project.Services))
	for name, service := range project.Services {
		composeLabels := types.Labels{
			api.ProjectLabel:     project.Name,
			api.ServiceLabel:     name,
			api.VersionLabel:     api.ComposeVersion,
			api.WorkingDirLabel:  project.WorkingDir,
			api.ConfigFilesLabel: strings.Join(project.ComposeFiles, ","),
			api.OneoffLabel:      "False",
		}
		service.Labels, service.CustomLabels = splitHashedLabels(service.Labels, service.CustomLabels, composeLabels)
		stamped.Services[name] = service
	}
	stamped.Networks = maps.Clone(project.Networks)
	for key, network := range project.Networks {
		if !network.External {
			network.Labels, network.CustomLabels = splitHashedLabels(network.Labels, network.CustomLabels, nil)
		}
		stamped.Networks[key] = network
	}
	stamped.Volumes = maps.Clone(project.Volumes)
	for key, volume := range project.Volumes {
		if !volume.External {
			volume.Labels, volume.CustomLabels = splitHashedLabels(volume.Labels, volume.CustomLabels, nil)
		}
		stamped.Volumes[key] = volume
	}
	return &stamped
}

// splitHashedLabels splits labels into the ones compose's config-hash covers and, with arcave's
// io.arcave.* keys moved there, the custom ones it does not and merges on create; composeLabels win
// over custom, custom over arcave's. Neither map handed in is modified.
func splitHashedLabels(labels, custom, composeLabels types.Labels) (types.Labels, types.Labels) {
	var (
		hashed   = types.Labels{}
		unhashed = types.Labels{}
	)
	for key, value := range labels {
		if strings.HasPrefix(key, composemodel.SystemLabelPrefix) {
			unhashed[key] = value
			continue
		}
		hashed[key] = value
	}
	maps.Copy(unhashed, custom)
	maps.Copy(unhashed, composeLabels)
	return nilIfEmpty(hashed), nilIfEmpty(unhashed)
}

// nilIfEmpty is labels, or nil for none.
func nilIfEmpty(labels types.Labels) types.Labels {
	if len(labels) == 0 {
		return nil
	}
	return labels
}

// waitReady waits until every container is ready: running, and healthy where a health is
// reported, or exited 0 — right after Start, a container that exited 0 has done its work.
func (c *Client) waitReady(ctx context.Context, project *types.Project, waitTimeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, waitTimeout)
	defer cancel()

	ticker := time.NewTicker(c.pollInterval)
	defer ticker.Stop()
	for {
		ready, err := c.containersReady(ctx, project)
		switch {
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			return fmt.Errorf("application not healthy after %s", waitTimeout)
		case err != nil:
			return err
		case ready:
			return nil
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
		}
	}
}

// containersReady reads the project's containers once: ready when each runs, healthy where a
// health is reported, or exited 0; a non-zero exit, a dead or an unhealthy container fails.
func (c *Client) containersReady(ctx context.Context, project *types.Project) (bool, error) {
	containers, err := c.api.Ps(ctx, project.Name, api.PsOptions{Project: project, All: true})
	if err != nil {
		return false, err
	}

	ready := true
	for _, summary := range containers {
		switch summary.State {
		case container.StateExited:
			if summary.ExitCode != 0 {
				return false, fmt.Errorf("container %s exited (%d)", summary.Name, summary.ExitCode)
			}
			continue
		case container.StateDead:
			return false, fmt.Errorf("container %s is dead", summary.Name)
		case container.StateRunning:
		default:
			ready = false
			continue
		}
		switch summary.Health {
		case "", container.Healthy:
		case container.Unhealthy:
			return false, fmt.Errorf("container %s is unhealthy", summary.Name)
		default:
			ready = false
		}
	}
	return ready, nil
}

// waitTimeoutOr resolves the bound a call named against the configured one, falling
// back to this package's default so no wait is ever unbounded.
func (c *Client) waitTimeoutOr(waitTimeout time.Duration) time.Duration {
	if waitTimeout <= 0 {
		waitTimeout = c.opts.WaitTimeout
	}
	if waitTimeout <= 0 {
		waitTimeout = defaultStartWaitTimeout
	}
	return waitTimeout
}

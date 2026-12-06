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

package main

import (
	"context"

	"github.com/greenmaskio/storages"
	"github.com/rs/zerolog/log"

	"github.com/greenmaskio/arcave/internal/config"
	"github.com/greenmaskio/arcave/internal/model"
	"github.com/greenmaskio/arcave/internal/provider"
	"github.com/greenmaskio/arcave/internal/provider/compose"
	composeconfig "github.com/greenmaskio/arcave/internal/provider/compose/config"
	"github.com/greenmaskio/arcave/internal/utils"
)

// openComposeWorkload opens the compose provider's workload of composeProject over its store, the
// daemon connected; what it opens goes on opened.
func openComposeWorkload(
	ctx context.Context, cfg config.Config, store storages.Storager,
	composeProject model.DockerComposeProjectName, opened *utils.Closers,
) (provider.Workload, error) {
	// Where compose's own progress goes, on the logger initRoot resolved.
	composeProgress := composeProgressMode(
		ctx, cfg.ComposeProvider.Compose.Progress, runProgressMode == progressModeTTY,
	)
	workload, err := compose.Open(ctx, newComposeConfig(cfg, composeProgress), store, composeProject)
	if err != nil {
		return nil, err
	}
	opened.AddFunc(workload.Close)
	return workload, nil
}

// openComposeSurveyor opens the compose provider's survey and drop of composeProject, the daemon
// connected; what it opens goes on opened.
func openComposeSurveyor(
	ctx context.Context, cfg config.Config, composeProject model.DockerComposeProjectName, opened *utils.Closers,
) (provider.Surveyor, error) {
	composeProgress := composeProgressMode(
		ctx, cfg.ComposeProvider.Compose.Progress, runProgressMode == progressModeTTY,
	)
	surveyor, err := compose.OpenSurveyor(ctx, newComposeConfig(cfg, composeProgress), composeProject)
	if err != nil {
		return nil, err
	}
	opened.AddFunc(surveyor.Close)
	return surveyor, nil
}

// newComposeSavepoints is the compose provider's savepoint records in a compose project's store.
func newComposeSavepoints(store storages.Storager) provider.Savepoints {
	return compose.NewStoreSavepoints(store)
}

// newComposeSession is the compose provider's side of session id, reached with no daemon.
func newComposeSession(arcaveProjectStore storages.Navigator, id model.SessionID) provider.Session {
	return compose.NewStoreSession(arcaveProjectStore, id)
}

// openComposeGarbageSession is the compose provider's side of session id with its garbage, the
// daemon connected; what it opens goes on opened.
func openComposeGarbageSession(
	cfg config.Config, arcaveProjectStore storages.Storager, id model.SessionID, opened *utils.Closers,
) (provider.Session, error) {
	// Nothing a gc runs reports compose's progress.
	session, err := compose.OpenSession(newComposeConfig(cfg, ""), arcaveProjectStore, id)
	if err != nil {
		return nil, err
	}
	opened.AddFunc(session.Close)
	return session, nil
}

// openComposeObserver observes composeProject on the daemon, as status does; what it opens goes on
// opened.
func openComposeObserver(
	cfg config.Config, composeProject model.DockerComposeProjectName, opened *utils.Closers,
) (provider.Observer, error) {
	observer, err := compose.OpenObserver(newComposeConfig(cfg, ""), composeProject)
	if err != nil {
		return nil, err
	}
	opened.AddFunc(observer.Close)
	return observer, nil
}

// openComposeInflightMarkers opens the inflight marker on the daemon as composeProject writes it, the
// daemon connected; its connection goes on opened.
func openComposeInflightMarkers(
	cfg config.Config, composeProject model.DockerComposeProjectName, opened *utils.Closers,
) (compose.InflightMarkers, error) {
	markers, err := compose.OpenInflightMarkers(newComposeConfig(cfg, ""), composeProject)
	if err != nil {
		return compose.InflightMarkers{}, err
	}
	opened.AddFunc(markers.Close)
	return markers, nil
}

// openComposeHeadMarkers opens composeProject's head marker on the daemon, the daemon connected;
// its connection goes on opened.
func openComposeHeadMarkers(
	cfg config.Config, composeProject model.DockerComposeProjectName, opened *utils.Closers,
) (compose.HeadMarkers, error) {
	markers, err := compose.OpenHeadMarkers(newComposeConfig(cfg, ""), composeProject)
	if err != nil {
		return compose.HeadMarkers{}, err
	}
	opened.AddFunc(markers.Close)
	return markers, nil
}

// openComposeProjectLocker opens composeProject's locker on the daemon for the workflows of
// session, the daemon connected; its connection goes on opened.
func openComposeProjectLocker(
	cfg config.Config, composeProject model.DockerComposeProjectName, session model.SessionID, opened *utils.Closers,
) (compose.ComposeProjectLocker, error) {
	locker, err := compose.OpenComposeProjectLocker(newComposeConfig(cfg, ""), composeProject, session)
	if err != nil {
		return compose.ComposeProjectLocker{}, err
	}
	opened.AddFunc(locker.Close)
	return locker, nil
}

// newComposeConfig is what the compose provider is opened with: its own sections of cfg, the two
// arcave settings it reads, project.name and common.concurrency, and arcave's version and host.
func newComposeConfig(cfg config.Config, composeProgress string) compose.Config {
	return compose.Config{
		Settings:        cfg.ComposeProvider,
		ArcaveProject:   model.ArcaveProjectName(cfg.Project.Name),
		Concurrency:     cfg.Common.Concurrency,
		ComposeProgress: composeProgress,
		ArcaveVersion:   version,
		Host:            newRunnerInfo().Host,
	}
}

// composeProgressMode keeps compose's own renderer off a terminal arcave's tree is drawn on:
// two renderers on one stderr tear each other's frames.
func composeProgressMode(ctx context.Context, mode string, drawing bool) string {
	if !drawing || mode != composeconfig.ProgressTTY {
		return mode
	}
	log.Ctx(ctx).Warn().Msg("compose.progress: tty is ignored while arcave draws its own progress; " +
		"compose's progress goes to the log, pass --progress log to keep compose's renderer")
	return composeconfig.ProgressLog
}

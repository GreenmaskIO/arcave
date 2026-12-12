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

package test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/greenmaskio/arcave/internal/model"
	composeconfig "github.com/greenmaskio/arcave/internal/provider/compose/config"
	"github.com/greenmaskio/arcave/internal/service/lock"
	"github.com/greenmaskio/arcave/internal/utils/testutils/daemontest"
)

// mcpCallTimeout bounds one tool call; a rollback restarts the compose project.
const mcpCallTimeout = 5 * time.Minute

var (
	arcaveBinOnce sync.Once
	arcaveBin     string
	arcaveBinErr  error
)

// buildArcave builds cmd/arcave once per run: the MCP tests drive the binary as an agent host would.
func buildArcave(t *testing.T) string {
	t.Helper()

	arcaveBinOnce.Do(func() {
		dir, err := os.MkdirTemp("", "arcave-mcp-it-")
		if err != nil {
			arcaveBinErr = err
			return
		}
		arcaveBin = filepath.Join(dir, "arcave")
		var out bytes.Buffer
		build := exec.Command("go", "build", "-o", arcaveBin, "./cmd/arcave")
		build.Dir = moduleRoot(t)
		build.Stdout, build.Stderr = &out, &out
		if err := build.Run(); err != nil {
			arcaveBinErr = err
			arcaveBin = out.String()
		}
	})
	require.NoError(t, arcaveBinErr, "build arcave: %s", arcaveBin)
	return arcaveBin
}

// moduleRoot is the directory of arcave's go.mod, where the binary builds from.
func moduleRoot(t *testing.T) string {
	t.Helper()

	gomod, err := exec.Command("go", "env", "GOMOD").Output()
	require.NoError(t, err)
	return filepath.Dir(strings.TrimSpace(string(gomod)))
}

// arcaveCommand runs the binary in the session env's project root, unswayed by the caller's
// ARCAVE_* environment.
func arcaveCommand(t *testing.T, env *sessionEnv, args ...string) *exec.Cmd {
	t.Helper()

	return arcaveCommandIn(t, env.projectRoot, args...)
}

// arcaveCommandIn runs the binary in projectRoot, unswayed by the caller's ARCAVE_* environment.
func arcaveCommandIn(t *testing.T, projectRoot string, args ...string) *exec.Cmd {
	t.Helper()

	cmd := exec.Command(buildArcave(t), args...)
	cmd.Dir = projectRoot
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "ARCAVE_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	return cmd
}

// initArcave writes the config `arcave mcp` reads: the arcave project and the default storage, the
// one the env's helpers read on disk.
func initArcave(t *testing.T, env *sessionEnv) {
	t.Helper()

	out, err := arcaveCommand(t, env, "init", "--name", env.arcaveProject).CombinedOutput()
	require.NoError(t, err, "arcave init: %s", out)
}

// newMCPClient starts `arcave mcp args...` in the env's project root and connects to it over stdio.
func newMCPClient(t *testing.T, env *sessionEnv, args ...string) *mcpsdk.ClientSession {
	t.Helper()

	transport := &mcpsdk.CommandTransport{Command: arcaveCommand(t, env, append([]string{"mcp"}, args...)...)}
	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "arcave-it", Version: "0"}, nil)
	cs, err := client.Connect(env.ctx, transport, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// callTool calls a tool that must succeed and decodes its structured result.
func callTool[T any](t *testing.T, cs *mcpsdk.ClientSession, name string, args map[string]any) T {
	t.Helper()

	res := callToolRaw(t, cs, name, args)
	require.False(t, res.IsError, "%s: %s", name, toolText(res))
	data, err := json.Marshal(res.StructuredContent)
	require.NoError(t, err)
	var out T
	require.NoError(t, json.Unmarshal(data, &out))
	return out
}

// callToolErr calls a tool that must fail and returns what it told the agent.
func callToolErr(t *testing.T, cs *mcpsdk.ClientSession, name string, args map[string]any) string {
	t.Helper()

	res := callToolRaw(t, cs, name, args)
	require.True(t, res.IsError, "%s succeeded: %v", name, res.StructuredContent)
	return toolText(res)
}

func callToolRaw(t *testing.T, cs *mcpsdk.ClientSession, name string, args map[string]any) *mcpsdk.CallToolResult {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), mcpCallTimeout)
	defer cancel()
	res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: name, Arguments: args})
	require.NoError(t, err, "%s", name)
	return res
}

func toolText(res *mcpsdk.CallToolResult) string {
	var parts []string
	for _, c := range res.Content {
		if text, ok := c.(*mcpsdk.TextContent); ok {
			parts = append(parts, text.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// pointerPath is the current-session pointer of the env's project root.
func (e *sessionEnv) pointerPath() string {
	return filepath.Join(e.projectRoot, model.StateDir, "current_session")
}

// readPointer is the id the pointer holds, "" when none is set.
func (e *sessionEnv) readPointer(t *testing.T) string {
	t.Helper()

	data, err := os.ReadFile(e.pointerPath())
	if os.IsNotExist(err) {
		return ""
	}
	require.NoError(t, err)
	return strings.TrimSpace(string(data))
}

// currentNames are the names session_list marks current.
func currentNames(list sessionListResult) []string {
	var names []string
	for _, s := range list.Sessions {
		if s.IsCurrent() {
			names = append(names, s.Name)
		}
	}
	return names
}

type sessionListResult struct {
	Sessions []model.SessionSummary `json:"sessions"`
}

type savepointListResult struct {
	Savepoints []model.Savepoint `json:"savepoints"`
}

func TestMCP_SessionLifecycle(t *testing.T) {
	t.Parallel()

	// Arrange
	env := newSessionEnv(t)
	initArcave(t, env)
	cs := newMCPClient(t, env)

	// Act & Assert: the default not created yet, a session made current, refused and forced deletes,
	// back to the default.
	assert.Equal(t, model.Session{Name: model.DefaultSessionName}, callTool[model.CurrentSession](t, cs, "session_current", nil).Session,
		"the default not created yet is named alone")

	feat := callTool[model.Session](t, cs, "session_create", map[string]any{"name": "feat"})
	got := callTool[model.Session](t, cs, "session_set", map[string]any{"session": "feat"})
	assert.Equal(t, feat.ID, got.ID)
	assert.Equal(t, feat.ID.String(), env.readPointer(t), "the pointer holds the id")
	assert.Equal(t, model.CurrentSession{
		Session:       feat,
		CurrentSource: model.CurrentSessionSource{Source: model.SessionRefSourcePointer},
	}, callTool[model.CurrentSession](t, cs, "session_current", nil), "session_set makes it current by the pointer")
	assert.Equal(t, []string{"feat"}, currentNames(callTool[sessionListResult](t, cs, "session_list", nil)))

	assert.Contains(t, callToolErr(t, cs, "session_remove", map[string]any{"session": "feat"}),
		model.ErrCurrentSessionDelete.Error())
	assert.Contains(t, callToolErr(t, cs, "session_remove", map[string]any{"session": "", "force": true}),
		model.ErrNoSessionRef.Error(), "an empty ref never means the current session")
	assert.Contains(t, callToolErr(t, cs, "session_set", map[string]any{"session": ""}),
		model.ErrNoSessionRef.Error())

	deleted := callTool[model.RemoveSessionResponse](t, cs, "session_remove", map[string]any{"session": "feat", "force": true})
	assert.Equal(t, feat.ID, deleted.Session)
	assert.Empty(t, env.readPointer(t), "deleting the current session clears the pointer")
	assert.Equal(t, model.DefaultSessionName, callTool[model.Session](t, cs, "session_current", nil).Name)
}

func TestMCP_PinnedServer(t *testing.T) {
	t.Parallel()

	// Arrange
	env := newSessionEnv(t)
	initArcave(t, env)
	defaultSession := env.create(t, model.DefaultSessionName)
	feat := env.create(t, "feat")
	cs := newMCPClient(t, env, "--session", "feat")

	// Act & Assert
	assert.Empty(t, env.readPointer(t), "a pin is no pointer")
	assert.Equal(t, model.CurrentSession{
		Session: feat,
		CurrentSource: model.CurrentSessionSource{
			Source:    model.SessionRefSourceFlag,
			Overrides: &model.SessionRef{ID: defaultSession.ID, Name: model.DefaultSessionName},
		},
	}, callTool[model.CurrentSession](t, cs, "session_current", nil), "the pin hides the default")
	assert.Equal(t, []string{"feat"}, currentNames(callTool[sessionListResult](t, cs, "session_list", nil)),
		"the listing marks what the tools use")
	assert.Contains(t, callToolErr(t, cs, "session_set", map[string]any{"session": "default"}), "pinned")
	assert.Contains(t, callToolErr(t, cs, "session_unset", nil), "pinned")
	removeMsg := callToolErr(t, cs, "session_remove", map[string]any{"session": "feat"})
	assert.Contains(t, removeMsg, "pinned")
	assert.Contains(t, removeMsg, "pass force")
	assert.NotContains(t, removeMsg, "arcave")

	// The pin is the session, not its name: a new "feat" is not the pinned one.
	runArcave(t, env.projectRoot, nil, "session", "remove", "feat")
	env.create(t, "feat")
	assert.Contains(t, callToolErr(t, cs, "session_current", nil), feat.ID.String())
}

func TestMCP_PinnedByTheVariableSaysSo(t *testing.T) {
	t.Parallel()

	// Arrange
	env := newSessionEnv(t)
	initArcave(t, env)
	defaultSession := env.create(t, model.DefaultSessionName)
	feat := env.create(t, "feat")
	command := arcaveCommand(t, env, "mcp")
	command.Env = append(command.Env, "ARCAVE_SESSION=feat")
	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "arcave-it", Version: "0"}, nil)
	cs, err := client.Connect(env.ctx, &mcpsdk.CommandTransport{Command: command}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = cs.Close() })

	// Act
	current := callTool[model.CurrentSession](t, cs, "session_current", nil)
	shown := callTool[model.SessionDetail](t, cs, "session_show", nil)

	// Assert: a pin from the client's environment names the variable.
	want := model.CurrentSessionSource{
		Source:    model.SessionRefSourceEnv,
		Overrides: &model.SessionRef{ID: defaultSession.ID, Name: model.DefaultSessionName},
	}
	assert.Equal(t, feat.ID, current.ID)
	assert.Equal(t, want, current.CurrentSource)
	assert.Equal(t, feat.ID, shown.Session.ID)
	assert.Equal(t, &want, shown.CurrentSource)
}

func TestMCP_DanglingPointer(t *testing.T) {
	t.Parallel()

	// Arrange
	env := newSessionEnv(t)
	initArcave(t, env)
	gone := model.NewSessionID()
	require.NoError(t, os.WriteFile(env.pointerPath(), []byte(gone.String()+"\n"), 0o644))
	cs := newMCPClient(t, env)

	// Act & Assert
	msg := callToolErr(t, cs, "session_current", nil)
	assert.Contains(t, msg, gone.String())
	assert.Contains(t, msg, "call session_unset or session_set")
	assert.NotContains(t, msg, "arcave session")
	assert.Empty(t, callTool[sessionListResult](t, cs, "session_list", nil).Sessions,
		"the listing still answers: no session yet")

	unset := callTool[model.Session](t, cs, "session_unset", nil)
	assert.Equal(t, model.Session{Name: model.DefaultSessionName}, unset, "the default not created yet is named alone")
	assert.Equal(t, model.DefaultSessionName, callTool[model.Session](t, cs, "session_current", nil).Name)
}

func TestMCP_PinToMissingSessionFailsStart(t *testing.T) {
	t.Parallel()

	// Arrange
	env := newSessionEnv(t)
	initArcave(t, env)
	cmd := arcaveCommand(t, env, "mcp", "--session", "ghost")
	var stderr bytes.Buffer
	cmd.Stdin, cmd.Stderr = strings.NewReader(""), &stderr

	// Act
	err := cmd.Run()

	// Assert
	require.Error(t, err, "the server never serves")
	assert.Contains(t, stderr.String(), model.ErrSessionNotFound.Error())
}

func TestMCP_LockedCallNamesTheFork(t *testing.T) {
	t.Parallel()

	// Arrange
	env := newSessionEnv(t)
	initArcave(t, env)
	cs := newMCPClient(t, env)
	release, err := lock.New(env.projectRoot).Acquire(env.ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = release() })

	// Act
	msg := callToolErr(t, cs, "session_create", map[string]any{"name": "feat"})

	// Assert
	assert.Contains(t, msg, model.ErrProjectLocked.Error())
	assert.Contains(t, msg, "session fork")
}

func TestMCP_SavepointsFollowTheCurrentSession(t *testing.T) {
	t.Parallel()

	// Arrange
	env := newSessionEnv(t)
	env.withComposeProject(t)
	initArcave(t, env)
	cs := newMCPClient(t, env)
	project := map[string]any{"compose_project": env.project}
	with := func(kv ...any) map[string]any {
		args := map[string]any{"compose_project": env.project}
		for i := 0; i < len(kv); i += 2 {
			args[kv[i].(string)] = kv[i+1]
		}
		return args
	}

	// Act: a savepoint in default, a fork made current, a savepoint there, a rollback there.
	v1 := callTool[model.Savepoint](t, cs, "savepoint_create", with("name", "v1"))
	fork := callTool[model.Session](t, cs, "session_create", map[string]any{"name": "feat", "from": "default"})
	callTool[model.Session](t, cs, "session_set", map[string]any{"session": "feat"})
	v2 := callTool[model.Savepoint](t, cs, "savepoint_create", with("name", "v2"))
	inFork := callTool[savepointListResult](t, cs, "savepoint_list", project)
	inDefault := callTool[savepointListResult](t, cs, "savepoint_list", with("session", "default"))
	rolledBack := callTool[model.RollbackResult](t, cs, "rollback", with("ref", "v1"))

	// Assert: what the tools reported is what each session's store holds.
	savepointIDs := func(sps []model.Savepoint) []model.SavepointID {
		ids := make([]model.SavepointID, len(sps))
		for i, sp := range sps {
			ids[i] = sp.ID
		}
		return ids
	}
	assert.ElementsMatch(t, []model.SavepointID{v1.ID, v2.ID}, savepointIDs(inFork.Savepoints))
	assert.Equal(t, []model.SavepointID{v1.ID}, savepointIDs(inDefault.Savepoints))
	assert.Equal(t, v1.ID, rolledBack.RolledBackTo.ID)

	assert.ElementsMatch(t, []model.SavepointID{v1.ID, v2.ID}, savepointIDs(env.listSavepoints(t, fork.ID.String(), false)))
	assert.Equal(t, []model.SavepointID{v1.ID}, savepointIDs(env.listSavepoints(t, model.DefaultSessionName, false)))
}

// The environment's cycle through `arcave mcp`: up refuses a running compose project and down one
// compose built, each saying what the call can pass; force takes it down, up brings the newest
// savepoint back, and the session's own down needs no force.
func TestMCP_UpAndDown(t *testing.T) {
	t.Parallel()

	// Arrange: the compose project runs as compose built it, no deployment labels on it.
	env := newSessionEnv(t)
	env.withComposeProject(t)
	initArcave(t, env)
	cs := newMCPClient(t, env)
	project := map[string]any{"compose_project": env.project}
	forced := map[string]any{"compose_project": env.project, "force": true}
	v1 := callTool[model.Savepoint](t, cs, "savepoint_create", map[string]any{"compose_project": env.project, "name": "v1"})

	// Act, Assert: neither builds over nor takes down what no rollback built.
	assert.Contains(t, callToolErr(t, cs, "up", project), "pass force")
	assert.Contains(t, callToolErr(t, cs, "down", project), "pass force")

	// Act, Assert: force takes it down.
	taken := callTool[model.DownResult](t, cs, "down", forced)
	assert.True(t, taken.Forced)
	assert.Nil(t, taken.Deployment, "compose's own replicas name no deployment")
	assert.NotEmpty(t, taken.Discarded.Containers)
	daemontest.RequireComposeProjectGone(t, env.composeProject.daemon, env.project)

	// Act, Assert: up brings the newest savepoint back, and the session's own down needs no force.
	up := callTool[model.UpResult](t, cs, "up", project)
	assert.Equal(t, v1.ID, up.RolledBackTo.ID)
	assert.Nil(t, up.Discarded, "nothing was there to drop")
	down := callTool[model.DownResult](t, cs, "down", project)
	require.NotNil(t, down.Deployment)
	assert.Equal(t, readDefaultSession(t, env.projectRoot, nil).ID, down.Deployment.Session.ID)
	assert.Equal(t, v1.ID, down.Deployment.Savepoint.ID)
	assert.False(t, down.Forced)
	daemontest.RequireComposeProjectGone(t, env.composeProject.daemon, env.project)

	// Act, Assert: nothing is left to take down.
	again := callTool[model.DownResult](t, cs, "down", project)
	assert.Empty(t, again.Discarded.Containers)
	assert.Empty(t, again.Discarded.Volumes)
}

// The cdc backend runs under `arcave mcp` as under the CLI: each tool call serves its
// restic runs over their exec streams, and a gc forgets through them too. Any byte
// off the JSON-RPC channel on stdout would fail the client.
func TestMCP_CDCOverStdio(t *testing.T) {
	t.Parallel()

	// Arrange
	env := newSessionEnv(t)
	env.withComposeProject(t)
	initArcave(t, env)
	writeStorageConfig(t, env.projectRoot, env.storage, string(composeconfig.SnapshotBackendCDC))
	cs := newMCPClient(t, env)
	compose := env.composeProject
	compose.write(t, compose.replicas(t)[0], "v1")
	v1 := callTool[model.Savepoint](t, cs, "savepoint_create", map[string]any{"compose_project": env.project, "name": "v1"})
	compose.write(t, compose.replicas(t)[0], "v2")

	// Act: a removed safety snapshot leaves a restic snapshot for the gc.
	rolledBack := callTool[model.RollbackResult](t, cs, "rollback", map[string]any{"compose_project": env.project, "ref": "v1"})
	require.NotEmpty(t, rolledBack.SafetySnapshot)
	callTool[model.RemoveResult](t, cs, "savepoint_remove", map[string]any{
		"compose_project": env.project,
		"refs":            []string{rolledBack.SafetySnapshot.String()},
	})
	collected := callTool[mcpGCReports](t, cs, "gc", map[string]any{
		"dry_run": false,
		"kinds":   []string{"deduplicated-volumes"},
	})

	// Assert
	assert.Equal(t, []string{"cdc"}, statKinds(t, v1))
	assert.Equal(t, v1.ID, rolledBack.RolledBackTo.ID)
	assert.Equal(t, "v1", compose.read(t, compose.replicas(t)[0], daemontest.VolumeMarker), "the volume is back at v1")
	require.Len(t, collected.Reports, 1)
	deletion := collected.Reports[0].Deletion
	require.NotNil(t, deletion, "the gc deleted nothing: %s", collected.Reports[0].Error)
	assert.NotEmpty(t, deletion.Deleted, "the safety snapshot's restic snapshot is forgotten")
	assert.Empty(t, deletion.Failed)
}

// mcpGCReports is the part of a gc result a test reads back: Detail is an interface
// a decoder cannot fill.
type mcpGCReports struct {
	Reports []struct {
		DataKind model.GarbageDataKind  `json:"data_kind"`
		Error    string                 `json:"error"`
		Deletion *model.GarbageDeletion `json:"deletion"`
	} `json:"reports"`
}

// A failed post-capture hook is the tool's error, in the CLI's words: the savepoint it kept is named.
func TestMCP_SavepointCreateHookFailure(t *testing.T) {
	t.Parallel()

	// Arrange
	env := newHooksEnv(t, 1, map[string]string{
		"arcave.hook.post-capture": "sh -c 'echo lock held >&2; exit 1'",
	})
	transport := &mcpsdk.CommandTransport{Command: arcaveCommandIn(t, env.root, "mcp")}
	cs, err := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "arcave-it", Version: "0"}, nil).
		Connect(env.ctx, transport, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = cs.Close() })

	// Act
	msg := callToolErr(t, cs, "savepoint_create", map[string]any{"compose_project": env.project, "name": "sp1"})
	listed := env.savepoints(t)

	// Assert
	require.Len(t, listed, 1)
	assert.Contains(t, msg, fmt.Sprintf(
		"savepoint %s committed; bringing the project back: post-capture hook of app-1 failed: exit 1: lock held",
		listed[0].ID))
}

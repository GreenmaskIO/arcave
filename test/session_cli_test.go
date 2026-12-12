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
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/greenmaskio/arcave/internal/model"
)

func TestSession_CurrentSessionErrors_NameTheCLIFix(t *testing.T) {
	t.Parallel()

	// Arrange
	env := newSessionEnv(t)
	initArcave(t, env)
	feat := env.create(t, "feat")
	gone := model.NewSessionID()

	tests := []struct {
		name    string
		pointer string
		args    []string
		wantFix string
	}{
		{
			name:    "a dangling pointer",
			pointer: gone.String(),
			args:    []string{"savepoint", "list", "-p", "demo"},
			wantFix: "run 'arcave session unset' or 'arcave session set <session>'",
		},
		{
			name:    "an unreadable pointer",
			pointer: "feat",
			args:    []string{"savepoint", "list", "-p", "demo"},
			wantFix: "run 'arcave session unset' or 'arcave session set <session>'",
		},
		{
			name:    "removing the current session",
			pointer: feat.ID.String(),
			args:    []string{"session", "remove", "feat"},
			wantFix: "or pass --force to delete it and clear the pointer",
		},
	}
	for _, tt := range tests {
		// Not parallel: every case rewrites the one pointer.
		t.Run(tt.name, func(t *testing.T) {
			require.NoError(t, os.WriteFile(env.pointerPath(), []byte(tt.pointer+"\n"), 0o644))

			// Act
			out, err := arcaveCommand(t, env, tt.args...).CombinedOutput()

			// Assert
			require.Error(t, err)
			assert.Contains(t, string(out), tt.wantFix)
		})
	}
	assert.DirExists(t, env.sessionDir(feat.ID), "a refused delete removes nothing")
}

// Before the first savepoint create the default session does not exist: the listings are empty, the
// current session is named alone, what needs the session says how to take a savepoint, and its name
// names no session. Nothing reaches a daemon.
func TestSession_BeforeTheFirstSavepoint(t *testing.T) {
	t.Parallel()

	// Arrange
	env := newSessionEnv(t)
	initArcave(t, env)
	run := func(args ...string) []byte {
		t.Helper()
		out, err := arcaveCommand(t, env, args...).Output()
		require.NoError(t, err, "arcave %v", args)
		return out
	}
	refused := func(args ...string) string {
		t.Helper()
		out, err := arcaveCommand(t, env, args...).CombinedOutput()
		require.Error(t, err, "arcave %v succeeded: %s", args, out)
		return string(out)
	}

	// Act
	savepoints := decode[[]model.Savepoint](t, run("savepoint", "list", "-p", "demo"))
	sessions := decode[[]model.SessionSummary](t, run("session", "list"))
	current := string(run("session", "current", "--format", "text"))
	rollback := refused("rollback", "-p", "demo", "latest")
	removedSavepoint := refused("savepoint", "remove", "-p", "demo", "v1")
	down := refused("down", "-p", "demo", "--force")
	removed := refused("session", "remove", model.DefaultSessionName)

	// Assert
	assert.Empty(t, savepoints)
	assert.Empty(t, sessions)
	assert.Equal(t, "Session baseline (not created yet) · current (default session)\n", current)
	assert.Contains(t, rollback, "no savepoint has been taken in the default session yet; take one with 'arcave savepoint create'")
	assert.Contains(t, removedSavepoint, model.ErrDefaultSessionAbsent.Error())
	assert.Contains(t, down, "no savepoint has been taken in the default session yet; take one with 'arcave savepoint create'")
	assert.Contains(t, removed, model.ErrSessionNotFound.Error())
	assert.NoDirExists(t, filepath.Join(env.storeDir(), "projects", env.arcaveProject, "sessions"),
		"nothing was written")
}

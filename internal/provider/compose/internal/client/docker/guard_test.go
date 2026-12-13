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
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The guard hands back its work's code and output while its stdin stays open, and takes
// the work down once stdin ends: by TERM, or by KILL for a work deaf to TERM.
func TestGuardScript(t *testing.T) {
	tests := []struct {
		name string
		work string
		// closeStdin is arcave's stream ending while the work runs.
		closeStdin bool
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{name: "a clean exit", work: "echo out", wantCode: 0, wantStdout: "out\n"},
		{name: "a failed exit keeps its code and output", work: "echo out; echo err >&2; exit 7",
			wantCode: 7, wantStdout: "out\n", wantStderr: "err\n"},
		{name: "the end of stdin takes the work down", work: "echo >&4; sleep 600", closeStdin: true, wantCode: 143},
		{name: "a work deaf to TERM is killed", work: `trap "" TERM; echo >&4; while true; do sleep 1; done`,
			closeStdin: true, wantCode: 137},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// Arrange: plain files, so the exit is the process's alone, with no copy to wait for.
			dir := t.TempDir()
			script := filepath.Join(dir, "guard.sh")
			require.NoError(t, os.WriteFile(script, guardScript, 0o755))
			stdout, err := os.Create(filepath.Join(dir, "stdout"))
			require.NoError(t, err)
			defer stdout.Close()
			stderr, err := os.Create(filepath.Join(dir, "stderr"))
			require.NoError(t, err)
			defer stderr.Close()
			stdinR, stdinW, err := os.Pipe()
			require.NoError(t, err)
			defer stdinW.Close()
			// fd 4 is where a work says it is ready for the signal.
			readyR, readyW, err := os.Pipe()
			require.NoError(t, err)
			defer readyR.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "sh", script, "run", "--", "sh", "-c", tt.work)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = stdinR, stdout, stderr
			cmd.ExtraFiles = []*os.File{nil, readyW}
			require.NoError(t, cmd.Start())
			require.NoError(t, stdinR.Close())
			require.NoError(t, readyW.Close())
			if tt.closeStdin {
				_, err := readyR.Read(make([]byte, 1))
				require.NoError(t, err, "the work must say it is ready")
			}

			// Act
			if tt.closeStdin {
				require.NoError(t, stdinW.Close())
			}
			err = cmd.Wait()

			// Assert
			require.NoError(t, ctx.Err(), "the guard must end without the test's deadline")
			if tt.wantCode == 0 {
				require.NoError(t, err)
			} else {
				var exitErr *exec.ExitError
				require.ErrorAs(t, err, &exitErr)
				assert.Equal(t, tt.wantCode, exitErr.ExitCode())
			}
			gotStdout, err := os.ReadFile(stdout.Name())
			require.NoError(t, err)
			assert.Equal(t, tt.wantStdout, string(gotStdout))
			if !tt.closeStdin {
				// A signalled work has the host's shell report its death there.
				gotStderr, err := os.ReadFile(stderr.Name())
				require.NoError(t, err)
				assert.Equal(t, tt.wantStderr, string(gotStderr))
			}
		})
	}
}

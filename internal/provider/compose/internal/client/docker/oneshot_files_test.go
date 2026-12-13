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
	"errors"
	"io"
	"io/fs"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	composemodel "github.com/greenmaskio/arcave/internal/provider/compose/internal/model"
)

// archivedEntry is what a test reads back of one tar entry.
type archivedEntry struct {
	name     string
	typeflag byte
	mode     int64
	uid, gid int
	content  string
}

// readArchive reads every entry of a tar.
func readArchive(t *testing.T, r io.Reader) []archivedEntry {
	t.Helper()

	var entries []archivedEntry
	tr := tar.NewReader(r)
	for {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return entries
		}
		require.NoError(t, err)
		content, err := io.ReadAll(tr)
		require.NoError(t, err)
		entries = append(entries, archivedEntry{
			name:     header.Name,
			typeflag: header.Typeflag,
			mode:     header.Mode,
			uid:      header.Uid,
			gid:      header.Gid,
			content:  string(content),
		})
	}
}

func TestNewOneShotArchive(t *testing.T) {
	tests := []struct {
		name    string
		files   []composemodel.OneShotFile
		want    []archivedEntry
		wantErr string
	}{
		{
			name: "a directory and a file in it, in order, owned by root",
			files: []composemodel.OneShotFile{
				{Path: "/run/arcave", Mode: fs.ModeDir | fs.ModeSticky | 0o777},
				{Path: "/run/arcave/stdio.sh", Mode: 0o755, Content: []byte("#!/bin/sh\n")},
			},
			want: []archivedEntry{
				{name: "run/arcave/", typeflag: tar.TypeDir, mode: 0o1777},
				{name: "run/arcave/stdio.sh", typeflag: tar.TypeReg, mode: 0o755, content: "#!/bin/sh\n"},
			},
		},
		{
			name: "a plain directory, kept after the file listed first",
			files: []composemodel.OneShotFile{
				{Path: "/etc/arcave.conf", Mode: 0o644, Content: []byte("x")},
				{Path: "/opt/arcave", Mode: fs.ModeDir | 0o755},
			},
			want: []archivedEntry{
				{name: "etc/arcave.conf", typeflag: tar.TypeReg, mode: 0o644, content: "x"},
				{name: "opt/arcave/", typeflag: tar.TypeDir, mode: 0o755},
			},
		},
		{name: "a symlink", files: []composemodel.OneShotFile{{Path: "/run/x", Mode: fs.ModeSymlink | 0o777}}, wantErr: "only a directory"},
		{name: "a setuid file", files: []composemodel.OneShotFile{{Path: "/run/x", Mode: fs.ModeSetuid | 0o755}}, wantErr: "only a directory"},
		{name: "a relative path", files: []composemodel.OneShotFile{{Path: "run/x"}}, wantErr: "not an absolute"},
		{name: "an unclean path", files: []composemodel.OneShotFile{{Path: "/run/../etc/x"}}, wantErr: "not an absolute"},
		{name: "the root itself", files: []composemodel.OneShotFile{{Path: "/", Mode: fs.ModeDir}}, wantErr: "not an absolute"},
		{
			name:    "a directory with content",
			files:   []composemodel.OneShotFile{{Path: "/run/arcave", Mode: fs.ModeDir, Content: []byte("x")}},
			wantErr: "a directory with content",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			archive, err := newOneShotArchive(tt.files)

			// Assert
			if tt.wantErr != "" {
				assert.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, readArchive(t, archive))
		})
	}
}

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

package utils

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewSlogLogger(t *testing.T) {
	tests := []struct {
		name   string
		emit   func(logger *slog.Logger)
		verify func(t *testing.T, records []map[string]any)
	}{
		{
			name: "a warning keeps its level, message, attributes and source",
			emit: func(logger *slog.Logger) {
				logger.Warn("error removing temporary copy", "path", "/store/a.tmp", "error", errors.New("busy"))
			},
			verify: func(t *testing.T, records []map[string]any) {
				require.Len(t, records, 1)
				assert.Equal(t, "warn", records[0]["level"])
				assert.Equal(t, "error removing temporary copy", records[0]["message"])
				assert.Equal(t, "/store/a.tmp", records[0]["path"])
				assert.Equal(t, "busy", records[0]["error"])
				assert.Equal(t, "slog", records[0]["source"])
			},
		},
		{
			name: "a level below the logger's is dropped",
			emit: func(logger *slog.Logger) { logger.Debug("s3 storage bucket") },
			verify: func(t *testing.T, records []map[string]any) {
				assert.Empty(t, records)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			buf := &bytes.Buffer{}
			logger := NewSlogLogger(zerolog.New(buf).Level(zerolog.InfoLevel))

			// Act
			tt.emit(logger)

			// Assert
			var records []map[string]any
			for line := range strings.Lines(buf.String()) {
				var record map[string]any
				require.NoError(t, json.Unmarshal([]byte(line), &record))
				records = append(records, record)
			}
			tt.verify(t, records)
		})
	}
}

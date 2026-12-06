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
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"
)

// lazyValue counts how often slog resolves it, to tell a record dropped before
// formatting from one formatted and then discarded.
type lazyValue struct {
	resolved *int
}

func (v lazyValue) LogValue() slog.Value {
	*v.resolved++
	return slog.StringValue("resolved")
}

func TestNewSlogLogger(t *testing.T) {
	tests := []struct {
		name   string
		level  zerolog.Level
		emit   func(logger *slog.Logger)
		verify func(t *testing.T, records []map[string]any)
	}{
		{
			name:  "a warning keeps its level, message, attributes and source",
			level: zerolog.InfoLevel,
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
			name:  "each slog level maps onto zerolog's",
			level: zerolog.DebugLevel,
			emit: func(logger *slog.Logger) {
				logger.Debug("d")
				logger.Info("i")
				logger.Warn("w")
				logger.Error("e")
			},
			verify: func(t *testing.T, records []map[string]any) {
				require.Len(t, records, 4)
				assert.Equal(t, "debug", records[0]["level"])
				assert.Equal(t, "info", records[1]["level"])
				assert.Equal(t, "warn", records[2]["level"])
				assert.Equal(t, "error", records[3]["level"])
			},
		},
		{
			name:  "groups prefix their keys",
			level: zerolog.InfoLevel,
			emit: func(logger *slog.Logger) {
				logger.With("store", "s3").WithGroup("copy").
					Info("server-side copy refused", "key", "a", slog.Group("upload", "id", "u1"))
			},
			verify: func(t *testing.T, records []map[string]any) {
				require.Len(t, records, 1)
				assert.Equal(t, "s3", records[0]["store"])
				assert.Equal(t, "a", records[0]["copy.key"])
				assert.Equal(t, "u1", records[0]["copy.upload.id"])
			},
		},
		{
			name:  "attributes bound inside a group take its prefix",
			level: zerolog.InfoLevel,
			emit: func(logger *slog.Logger) {
				logger.WithGroup("copy").With("key", "a").Info("copied")
			},
			verify: func(t *testing.T, records []map[string]any) {
				require.Len(t, records, 1)
				assert.Equal(t, "a", records[0]["copy.key"])
			},
		},
		{
			name:  "an empty attribute is dropped and a group without a key is inlined",
			level: zerolog.InfoLevel,
			emit: func(logger *slog.Logger) {
				logger.Info("copied", slog.Attr{}, slog.Group("", "id", "u1"))
			},
			verify: func(t *testing.T, records []map[string]any) {
				require.Len(t, records, 1)
				assert.Equal(t, "u1", records[0]["id"])
				assert.NotContains(t, records[0], "")
			},
		},
		{
			name:  "a level between two named ones takes the lower",
			level: zerolog.InfoLevel,
			emit: func(logger *slog.Logger) {
				logger.Log(context.Background(), slog.LevelWarn+2, "slow copy")
			},
			verify: func(t *testing.T, records []map[string]any) {
				require.Len(t, records, 1)
				assert.Equal(t, "warn", records[0]["level"])
			},
		},
		{
			name:  "a level below the logger's is dropped",
			level: zerolog.InfoLevel,
			emit:  func(logger *slog.Logger) { logger.Debug("s3 storage bucket") },
			verify: func(t *testing.T, records []map[string]any) {
				assert.Empty(t, records)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			buf := &bytes.Buffer{}
			logger := NewSlogLogger(zerolog.New(buf).Level(tt.level))

			// Act
			tt.emit(logger)

			// Assert
			tt.verify(t, decodeRecords(t, buf))
		})
	}
}

func TestNewSlogLogger_DropsBeforeFormatting(t *testing.T) {
	// Arrange
	resolved := 0
	logger := NewSlogLogger(zerolog.New(&bytes.Buffer{}).Level(zerolog.WarnLevel))

	// Act
	logger.Info("bucket", "detail", lazyValue{resolved: &resolved})

	// Assert
	assert.Zero(t, resolved)
}

func TestNewSlogLogger_ConcurrentHandle(t *testing.T) {
	// Arrange
	writer := &lockedWriter{}
	logger := NewSlogLogger(zerolog.New(writer)).With("store", "s3", "prefix", "arcave", "region", "eu")
	const records = 16
	var group errgroup.Group

	// Act
	for i := range records {
		group.Go(func() error {
			logger.Info("copied", "n", i)
			return nil
		})
	}
	require.NoError(t, group.Wait())

	// Assert
	seen := map[float64]bool{}
	for _, record := range decodeRecords(t, &writer.buf) {
		assert.Equal(t, "s3", record["store"])
		seen[record["n"].(float64)] = true
	}
	assert.Len(t, seen, records)
}

func TestNewSlogLogger_ConsoleFormat(t *testing.T) {
	// Arrange
	buf := &bytes.Buffer{}
	logger := NewSlogLogger(zerolog.New(zerolog.ConsoleWriter{Out: buf, NoColor: true}))

	// Act
	logger.Warn("error closing file", "path", "/store/a")

	// Assert
	line := buf.String()
	assert.Contains(t, line, "WRN error closing file")
	assert.Contains(t, line, "path=/store/a")
	assert.Contains(t, line, "source=slog")
}

func decodeRecords(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var records []map[string]any
	for line := range strings.Lines(buf.String()) {
		var record map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &record))
		records = append(records, record)
	}
	return records
}

// lockedWriter serialises writes from concurrent loggers.
type lockedWriter struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (w *lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

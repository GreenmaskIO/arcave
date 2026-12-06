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
	"context"
	"log/slog"
	"slices"

	"github.com/rs/zerolog"
)

// slogSourceField marks a record as one a dependency wrote through slog.
const slogSourceField = "slog"

// NewSlogLogger is a slog logger writing onto logger: its level, its format, a
// group as a dotted key prefix, and source=slog on every record.
func NewSlogLogger(logger zerolog.Logger) *slog.Logger {
	return slog.New(&slogBridge{logger: logger})
}

// slogBridge is the slog.Handler NewSlogLogger builds; fields holds the
// attributes WithAttrs bound, prefix the open groups.
type slogBridge struct {
	logger zerolog.Logger
	fields []any
	prefix string
}

// Enabled drops a record below logger's level before slog formats anything.
func (b *slogBridge) Enabled(_ context.Context, level slog.Level) bool {
	zerologLevel := zerologLevelOfSlog(level)
	return zerologLevel >= b.logger.GetLevel() && zerologLevel >= zerolog.GlobalLevel()
}

func (b *slogBridge) Handle(_ context.Context, record slog.Record) error {
	// Clipped: a concurrent Handle on the same handler must not append into one backing array.
	fields := slices.Clip(b.fields)
	record.Attrs(func(attr slog.Attr) bool {
		fields = appendSlogAttr(fields, b.prefix, attr)
		return true
	})
	b.logger.WithLevel(zerologLevelOfSlog(record.Level)).
		Str("source", slogSourceField).
		Fields(fields).
		Msg(record.Message)
	return nil
}

func (b *slogBridge) WithAttrs(attrs []slog.Attr) slog.Handler {
	fields := append([]any(nil), b.fields...)
	for _, attr := range attrs {
		fields = appendSlogAttr(fields, b.prefix, attr)
	}
	return &slogBridge{
		logger: b.logger,
		fields: fields,
		prefix: b.prefix,
	}
}

func (b *slogBridge) WithGroup(name string) slog.Handler {
	if name == "" {
		return b
	}
	return &slogBridge{
		logger: b.logger,
		fields: b.fields,
		prefix: b.prefix + name + ".",
	}
}

// appendSlogAttr appends attr to fields as key/value pairs, a group flattened
// under its dotted prefix; an empty attribute is dropped, as slog's own handlers do.
func appendSlogAttr(fields []any, prefix string, attr slog.Attr) []any {
	attr.Value = attr.Value.Resolve()
	if attr.Equal(slog.Attr{}) {
		return fields
	}
	if attr.Value.Kind() != slog.KindGroup {
		return append(fields, prefix+attr.Key, attr.Value.Any())
	}
	groupPrefix := prefix
	if attr.Key != "" {
		groupPrefix = prefix + attr.Key + "."
	}
	for _, member := range attr.Value.Group() {
		fields = appendSlogAttr(fields, groupPrefix, member)
	}
	return fields
}

// zerologLevelOfSlog maps a slog level onto zerolog's; a level between two of
// slog's named ones takes the lower.
func zerologLevelOfSlog(level slog.Level) zerolog.Level {
	switch {
	case level >= slog.LevelError:
		return zerolog.ErrorLevel
	case level >= slog.LevelWarn:
		return zerolog.WarnLevel
	case level >= slog.LevelInfo:
		return zerolog.InfoLevel
	default:
		return zerolog.DebugLevel
	}
}

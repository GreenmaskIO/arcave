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
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNewLogger(t *testing.T) {
	tests := []struct {
		name      string
		level     string
		format    string
		color     bool
		wantColor bool
		wantErr   error
	}{
		{name: "text", level: "info", format: LogFormatText},
		{name: "colored text", level: "info", format: LogFormatText, color: true, wantColor: true},
		{name: "json", level: "debug", format: LogFormatJson},
		{name: "unknown level", level: "verbose", format: LogFormatText, wantErr: errUnknownLogLevel},
		{name: "unknown format", level: "info", format: "yaml", wantErr: errUnknownLogFormat},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			t.Setenv("NO_COLOR", "")
			var out bytes.Buffer

			// Act
			logger, err := NewLogger(tt.level, tt.format, tt.color, &out)

			// Assert

			if tt.wantErr != nil {
				assert.ErrorIs(t, err, tt.wantErr)
				return
			}
			assert.NoError(t, err)
			logger.Info().Msg("written where asked")
			assert.Contains(t, out.String(), "written where asked")
			assert.Equal(t, tt.wantColor, strings.Contains(out.String(), "\x1b["), "color")
		})
	}
}

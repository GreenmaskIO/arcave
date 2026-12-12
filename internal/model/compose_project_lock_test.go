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

package model

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
)

func TestComposeProjectLockedError_Error(t *testing.T) {
	session := SessionID(uuid.MustParse("019b1e00-0000-7000-8000-000000000001"))
	tests := []struct {
		name    string
		session SessionID
		want    string
	}{
		{
			name:    "a holder in a session",
			session: session,
			want: "compose project demo is locked on the daemon by down on laptop (pid 42), " +
				"arcave project shop, session 019b1e00-0000-7000-8000-000000000001, since 2026-12-01T10:00:00Z",
		},
		{
			name: "a holder in no session",
			want: "compose project demo is locked on the daemon by down on laptop (pid 42), " +
				"arcave project shop, since 2026-12-01T10:00:00Z",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			err := &ComposeProjectLockedError{
				ComposeProject: "demo",
				Holder: ComposeProjectLockHolder{
					Operation:     ComposeProjectLockOperationDown,
					Host:          "laptop",
					PID:           42,
					ArcaveProject: "shop",
					Session:       tt.session,
					AcquiredAt:    time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
				},
			}

			// Act
			got := err.Error()

			// Assert
			assert.Equal(t, tt.want, got)
		})
	}
}

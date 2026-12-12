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

package storekey

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"filippo.io/age"

	"github.com/greenmaskio/arcave/internal/model"
)

func TestParseKey(t *testing.T) {
	hybrid := newHybridIdentity(t)
	x25519 := newX25519Identity(t)
	keyFile := "# created: 2026-12-12T10:00:00Z\n# public key: " + hybrid.Recipient().String() + "\n" +
		hybrid.String() + "\n"
	tests := []struct {
		name          string
		key           string
		wantRecipient string
		wantErr       error
		wantMsg       string
	}{
		{name: "a post-quantum key", key: hybrid.String(), wantRecipient: hybrid.Recipient().String()},
		{name: "an X25519 key", key: x25519.String(), wantRecipient: x25519.Recipient().String()},
		{name: "an age-keygen file", key: keyFile, wantRecipient: hybrid.Recipient().String()},
		{
			name:    "a malformed key",
			key:     "AGE-SECRET-KEY-1NOTAKEY",
			wantErr: model.ErrInvalidStoreKey,
			wantMsg: "not an age secret key",
		},
		{
			name:    "a public key",
			key:     hybrid.Recipient().String(),
			wantErr: model.ErrInvalidStoreKey,
			wantMsg: "not an age secret key",
		},
		{
			name:    "two keys",
			key:     hybrid.String() + "\n" + x25519.String(),
			wantErr: model.ErrInvalidStoreKey,
			wantMsg: "not an age secret key",
		},
		{name: "no key", key: "", wantErr: model.ErrInvalidStoreKey, wantMsg: "none set"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Act
			storeKey, err := ParseKey(tt.key)

			// Assert
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				assert.ErrorContains(t, err, tt.wantMsg)
				if tt.key != "" {
					assert.NotContains(t, err.Error(), tt.key, "the key stays out of the error")
				}
				assert.Empty(t, storeKey.Recipient())
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantRecipient, storeKey.Recipient())
		})
	}
}

func newTestKey(t *testing.T) string {
	t.Helper()
	return newHybridIdentity(t).String()
}

func newHybridIdentity(t *testing.T) *age.HybridIdentity {
	t.Helper()
	identity, err := age.GenerateHybridIdentity()
	require.NoError(t, err)
	return identity
}

func newX25519Identity(t *testing.T) *age.X25519Identity {
	t.Helper()
	identity, err := age.GenerateX25519Identity() //nolint:staticcheck // the X25519 path older stores are written on
	require.NoError(t, err)
	return identity
}

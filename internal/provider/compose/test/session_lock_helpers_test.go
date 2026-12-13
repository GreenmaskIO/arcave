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
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/greenmaskio/storages"
	"github.com/stretchr/testify/require"

	"github.com/greenmaskio/arcave/internal/config"
	"github.com/greenmaskio/arcave/internal/model"
	"github.com/greenmaskio/arcave/internal/repository/encryptionmarker"
	sessionrepo "github.com/greenmaskio/arcave/internal/repository/session"
	"github.com/greenmaskio/arcave/internal/service/heartbeat"
	"github.com/greenmaskio/arcave/internal/service/sessionlock"
	"github.com/greenmaskio/arcave/internal/service/storekey"
	"github.com/greenmaskio/arcave/internal/storefactory"
)

// testSessionLockTiming is the production timing with a short poll; testSessionLockSettle a
// short settle, so a test pays little for every workflow's lock.
var testSessionLockTiming = sessionlock.Timing{
	TTL:   sessionlock.DefaultTiming.TTL,
	Stale: sessionlock.DefaultTiming.Stale,
	Renew: sessionlock.DefaultTiming.Renew,
	Wait:  sessionlock.DefaultTiming.Wait,
	Poll:  100 * time.Millisecond,
}

const testSessionLockSettle = 50 * time.Millisecond

// defaultSessionID is the default session, as the first savepoint create records it.
var defaultSessionID = model.SessionID(uuid.MustParse("019b1e00-0000-7000-8000-000000000001"))

// seedDefault writes defaultSessionID's record into arcaveProjectStore, as the first savepoint create
// does, and returns the sessions the store holds.
func seedDefault(t *testing.T, arcaveProjectStore storages.Storager) *sessionrepo.Repository {
	t.Helper()
	sessions := sessionrepo.New(arcaveProjectStore)
	require.NoError(t, sessions.SaveSession(t.Context(), model.Session{
		ID:   defaultSessionID,
		Name: model.DefaultSessionName,
	}))
	return sessions
}

// openDefaultSessions opens arcaveProject's store under projectRoot and seeds defaultSessionID in it.
func openDefaultSessions(
	t *testing.T, storage config.Storage, projectRoot, arcaveProject string,
) *sessionrepo.Repository {
	t.Helper()
	root, err := storefactory.Root(t.Context(), storage, projectRoot, slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	t.Cleanup(func() { _ = root.Close() })
	arcaveProjectStore, err := storefactory.ArcaveProject(root, model.ArcaveProjectName(arcaveProject))
	require.NoError(t, err)
	return seedDefault(t, arcaveProjectStore)
}

// newSessionLocker is session's lock in the arcave project store, where the DI root keeps it.
func newSessionLocker(t *testing.T, arcaveProjectStore storages.Navigator, session model.SessionID) *sessionlock.Locker {
	t.Helper()
	locker, err := openSessionLocker(arcaveProjectStore, session)
	require.NoError(t, err)
	return locker
}

// newPlainAdmission admits writes to a plain arcave project store, as the DI root does.
func newPlainAdmission(arcaveProjectStore storages.Storager) *storekey.PlainAdmission {
	return storekey.NewPlainAdmission(encryptionmarker.New(arcaveProjectStore))
}

// newStoreLocker is a session lock kept at the root of store, for a test that holds no arcave
// project store: only the workflows of the test itself contend for it.
func newStoreLocker(store storages.Storager, session model.SessionID) *sessionlock.Locker {
	return newTestLocker(store, session.String()+".lock.json", session)
}

func openSessionLocker(arcaveProjectStore storages.Navigator, session model.SessionID) (*sessionlock.Locker, error) {
	store, key, err := storefactory.SessionLock(arcaveProjectStore, session)
	if err != nil {
		return nil, err
	}
	return newTestLocker(store, key, session), nil
}

// newTestLocker is session's lock at key of store, through the lock store a command builds.
func newTestLocker(store storages.Storager, key string, session model.SessionID) *sessionlock.Locker {
	lockStore := sessionlock.NewFischerSessionLockStore(store, key).SetSettle(testSessionLockSettle)
	return sessionlock.New(lockStore, session, heartbeat.RunnerInfo{Host: "test"}).SetTiming(testSessionLockTiming)
}

// newSessionLockerFactory opens the lock of any session of the arcave project store.
func newSessionLockerFactory(arcaveProjectStore storages.Navigator) func(id model.SessionID) (model.SessionLocker, error) {
	return func(id model.SessionID) (model.SessionLocker, error) {
		return openSessionLocker(arcaveProjectStore, id)
	}
}

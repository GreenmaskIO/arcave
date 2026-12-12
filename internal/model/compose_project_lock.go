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
	"context"
	"fmt"
	"time"
)

// ComposeProjectLockOperation names the workflow holding a compose project's lock on the daemon.
type ComposeProjectLockOperation string

const (
	ComposeProjectLockOperationSavepointCreate ComposeProjectLockOperation = "savepoint-create"
	ComposeProjectLockOperationRollback        ComposeProjectLockOperation = "rollback"
	ComposeProjectLockOperationUp              ComposeProjectLockOperation = "up"
	ComposeProjectLockOperationDown            ComposeProjectLockOperation = "down"
	ComposeProjectLockOperationGarbageCollect  ComposeProjectLockOperation = "gc"
)

// ComposeProjectLockHolder is who holds a compose project's lock on the daemon.
type ComposeProjectLockHolder struct {
	Operation     ComposeProjectLockOperation
	Host          string
	PID           int
	ArcaveVersion string
	ArcaveProject ArcaveProjectName
	// Session is zero for a down run before the default session is created.
	Session    SessionID
	AcquiredAt time.Time
}

// ComposeProjectLocker takes one compose project's lock on its daemon, which every arcave reaching
// that daemon sees. A model type because the provider implements it and core and gc hold it.
type ComposeProjectLocker interface {
	// Lock takes the lock and returns ctx cancelled with ErrComposeProjectLockLost once it is
	// lost, ended by Unlock: run the workflow under it.
	Lock(ctx context.Context, operation ComposeProjectLockOperation) (context.Context, GrantedComposeProjectLock, error)
}

// GrantedComposeProjectLock is a compose project's lock on the daemon granted one workflow, held
// until the workflow unlocks it. A model type because the provider grants it and core holds it.
type GrantedComposeProjectLock interface {
	Unlock(ctx context.Context) error
}

// ComposeProjectLockedError reports a compose project whose lock on the daemon another workflow
// holds past the wait.
type ComposeProjectLockedError struct {
	ComposeProject DockerComposeProjectName
	Holder         ComposeProjectLockHolder
}

func (m *ComposeProjectLockedError) Error() string {
	session := ""
	if !m.Holder.Session.IsNil() {
		session = ", session " + m.Holder.Session.String()
	}
	return fmt.Sprintf("compose project %s is locked on the daemon by %s on %s (pid %d), "+
		"arcave project %s%s, since %s",
		m.ComposeProject, m.Holder.Operation, m.Holder.Host, m.Holder.PID,
		m.Holder.ArcaveProject, session, m.Holder.AcquiredAt.Format(time.RFC3339))
}

// Is lets errors.Is match ErrComposeProjectLocked.
func (m *ComposeProjectLockedError) Is(target error) bool { return target == ErrComposeProjectLocked }

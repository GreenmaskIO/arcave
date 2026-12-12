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
	"errors"
	"fmt"
	"strings"
)

// Sentinel errors that cross a layer seam: a service returns one, an adapter
// matches it with errors.Is to decide how to present it. They live here, with
// the other types both sides share, so that matching on one never forces the
// adapter to import the service package it is meant to be decoupled from.
//
// The message states the domain condition only; how to phrase it in terms of
// the CLI flags the user typed is the adapter's concern, so the service stays
// flag-agnostic.
//
// Only errors of arcave's own seams live here. A sentinel a library owns is
// matched where it is defined — storages.ErrFileNotFound, like io.EOF — because
// the alternative is restating a contract arcave does not control.
var (
	// ErrRemoveSelectorConflict is returned when a remove request combines
	// explicit savepoints with retention rules; the two modes are exclusive.
	ErrRemoveSelectorConflict = errors.New("cannot combine explicit savepoints with retention rules")
	// ErrRemoveNoSelector is returned when a remove request provides neither
	// explicit savepoints nor any retention rule.
	ErrRemoveNoSelector = errors.New("no savepoint selector provided")
	// ErrRetainRecentNegative is returned when the retain-recent count is negative.
	ErrRetainRecentNegative = errors.New("retain-recent count must be zero or positive")
	// ErrRetainForNegative is returned when the retain-for duration is negative.
	ErrRetainForNegative = errors.New("retain-for duration must be zero or positive")
	// ErrInvalidRetainFor reports a retain-for that is not a duration.
	ErrInvalidRetainFor = errors.New("invalid retain-for duration")
	// ErrInvalidBeforeDate reports a before-date that is not an RFC 3339 timestamp.
	ErrInvalidBeforeDate = errors.New("invalid before-date timestamp")
	// ErrProjectInitialized refuses to initialize a project whose config already exists.
	ErrProjectInitialized = errors.New("project already initialized")
	// ErrProjectLocked is returned when another arcave process is already running a
	// mutating workflow in this project.
	ErrProjectLocked = errors.New("another arcave command is already running in this project")

	// ErrInvalidSavepointID reports an id that is not a canonical UUID.
	// SavepointID.Validate wraps it with the offending id.
	ErrInvalidSavepointID = errors.New("invalid savepoint id")
	// ErrInvalidSavepointName reports a name a savepoint may not carry.
	// CreateSavepointRequest.Validate wraps it with the offending name.
	ErrInvalidSavepointName = errors.New("invalid savepoint name")
	// ErrSavepointNameTaken reports a name another savepoint of the compose project
	// already carries.
	ErrSavepointNameTaken = errors.New("savepoint name is already taken")

	// ErrInvalidSessionID reports a string that is not a session id: a canonical UUID
	// other than the nil one. ParseSessionID wraps it with the offending value.
	ErrInvalidSessionID = errors.New("invalid session id")
	// ErrSessionNotFound reports a session id or name no session record carries.
	ErrSessionNotFound = errors.New("session not found")
	// ErrInvalidSessionName reports a name a session may not carry.
	// CreateSessionRequest.Validate wraps it with the offending name.
	ErrInvalidSessionName = errors.New("invalid session name")
	// ErrSessionNameTaken reports a name another session of the arcave project
	// already carries.
	ErrSessionNameTaken = errors.New("session name is already taken")
	// ErrDefaultSessionDelete refuses to delete the default session, unless forced.
	ErrDefaultSessionDelete = errors.New("the default session cannot be deleted")
	// ErrDefaultSessionAbsent reports a default session no savepoint create has created yet.
	ErrDefaultSessionAbsent = errors.New("no savepoint has been taken in the default session yet")
	// ErrSessionTreeOccupied refuses a fork into a tree that already holds anything, or a copy
	// of a session onto itself; nothing was written, so the caller must not clean the tree up.
	ErrSessionTreeOccupied = errors.New("session tree is occupied")
	// ErrHeartbeatNotFound reports a tree that holds no heartbeat.
	ErrHeartbeatNotFound = errors.New("heartbeat not found")
	// ErrSessionCloning refuses to delete a tree whose fork kept its heartbeat fresh, unless forced.
	ErrSessionCloning = errors.New("session is still being cloned")
	// ErrSessionStatusUnknown refuses to delete a tree whose heartbeat cannot be read or reports
	// another operation in progress, unless forced.
	ErrSessionStatusUnknown = errors.New("session tree status is unknown")
	// ErrSessionRefKeyword refuses a keyword where a session must be named by name or id.
	ErrSessionRefKeyword = errors.New("current and latest name a session to show or copy, never the session a command works in")
	// ErrNoSessionRef refuses a command that must name a session but names none.
	ErrNoSessionRef = errors.New("no session named")
	// ErrCurrentSessionNotFound reports a current-session pointer naming a session that no
	// longer exists.
	ErrCurrentSessionNotFound = errors.New("the current session no longer exists")
	// ErrCurrentSessionUnreadable reports a current-session pointer that cannot be read.
	ErrCurrentSessionUnreadable = errors.New("the current-session pointer cannot be read")
	// ErrCurrentSessionDelete refuses to delete the session the current-session pointer names, or
	// the one an MCP server is pinned to, unless forced.
	ErrCurrentSessionDelete = errors.New("session is the current session")
	// ErrHeartbeatLost stops an operation whose heartbeat could not be kept fresh: a gc may
	// already have taken its tree for a dead one.
	ErrHeartbeatLost = errors.New("heartbeat lost")

	// ErrComposeProjectAbsent reports a compose project the daemon holds no container of.
	ErrComposeProjectAbsent = errors.New("no containers found")

	// ErrComposeProjectPresent refuses to bring up a compose project the daemon still holds
	// containers or volumes of; ComposeProjectPresentError names them.
	ErrComposeProjectPresent = errors.New("the daemon holds the compose project already")

	// ErrDeployedElsewhere refuses to take down an environment another session or arcave project
	// deployed; DeployedElsewhereError names the deployment.
	ErrDeployedElsewhere = errors.New("the environment was deployed from elsewhere")

	// ErrNotDeployedByArcave refuses to take down what no rollback built, or what is left of it no
	// replica names; NotDeployedByArcaveError names it.
	ErrNotDeployedByArcave = errors.New("the environment was not deployed by arcave")

	// ErrComposeProjectLeft reports a drop of a compose project that left containers or volumes of it
	// on the daemon; ComposeProjectLeftError names them.
	ErrComposeProjectLeft = errors.New("the daemon still holds the compose project after its drop")

	// ErrNoSavepoints reports a selector by name or latest in a session and compose project with no
	// savepoint to see.
	ErrNoSavepoints = errors.New("no savepoints exist")

	// ErrInvalidStoreKey reports an encryption.key that is not an age secret key.
	ErrInvalidStoreKey = errors.New("invalid store key")
	// ErrWrongStoreKey reports an encryption.key other than the one the arcave project is encrypted to.
	ErrWrongStoreKey = errors.New("the store is encrypted to another key")
	// ErrStoreEncrypted reports an encrypted arcave project, opened without encryption.
	ErrStoreEncrypted = errors.New("the store is encrypted")
	// ErrStoreHoldsPlainData reports an unmarked arcave project holding data, opened with encryption.
	ErrStoreHoldsPlainData = errors.New("the arcave project holds data written without encryption")

	// ErrInvalidSortOrder reports a listing order other than asc or desc.
	ErrInvalidSortOrder = errors.New("invalid sort order")

	// ErrSessionLocked reports a session whose lock another operation holds past the wait;
	// SessionLockedError names the holder.
	ErrSessionLocked = errors.New("session is locked")
	// ErrSessionLockLost cancels an operation that can no longer show it holds its session lock.
	ErrSessionLockLost = errors.New("session lock lost")
	// ErrSessionLockNotHeld refuses to free a session lock the operation does not hold.
	ErrSessionLockNotHeld = errors.New("session lock not held")

	// ErrComposeProjectLocked reports a compose project whose lock on the daemon another workflow
	// holds past the wait; ComposeProjectLockedError names the holder.
	ErrComposeProjectLocked = errors.New("compose project is locked on the daemon")
	// ErrComposeProjectLockLost cancels a workflow that can no longer show it holds its compose
	// project's lock on the daemon.
	ErrComposeProjectLockLost = errors.New("compose project lock on the daemon lost")

	// ErrInvalidGarbageCollectRequest reports a gc request arcave cannot act on: an unknown kind.
	ErrInvalidGarbageCollectRequest = errors.New("invalid garbage collect request")
	// ErrGarbageCollectPartial reports a gc in which a collector failed or left objects unjudged,
	// or a deletion failed or never ran; the result still carries every report.
	ErrGarbageCollectPartial = errors.New("garbage collection was partial")

	// ErrStatusPartial reports a status that could not read the store, the session or the inflight
	// marker; the result still carries what the daemon reports.
	ErrStatusPartial = errors.New("status is partial")

	// ErrSessionRemovePartial reports a session removal that stopped partway through deleting.
	ErrSessionRemovePartial = errors.New("the session is partly removed")
)

// InterruptedError is a failure an interrupt caused: Cause is the interrupt.
type InterruptedError struct {
	Cause error
}

func (m *InterruptedError) Error() string {
	return "interrupted: " + m.Cause.Error()
}

func (m *InterruptedError) Unwrap() error { return m.Cause }

// GarbageCollectInterruptedError reports a gc that stopped deleting partway: it lost its session
// lock, or was interrupted. It is ErrGarbageCollectPartial: the result beside it says what went.
type GarbageCollectInterruptedError struct {
	Cause error
}

func (m *GarbageCollectInterruptedError) Error() string {
	return fmt.Sprintf("garbage collection stopped deleting: %v", m.Cause)
}

func (m *GarbageCollectInterruptedError) Unwrap() []error {
	return []error{ErrGarbageCollectPartial, m.Cause}
}

// AmbiguousSavepointNameError reports a name more than one savepoint carries;
// IDs lists those savepoints.
type AmbiguousSavepointNameError struct {
	Name string
	IDs  []SavepointID
}

func (m *AmbiguousSavepointNameError) Error() string {
	ids := make([]string, len(m.IDs))
	for i, id := range m.IDs {
		ids[i] = id.String()
	}
	return fmt.Sprintf("%d savepoints are named %q; name one by id instead: %s",
		len(m.IDs), m.Name, strings.Join(ids, ", "))
}

// AmbiguousSessionNameError reports a name more than one session carries; IDs
// lists those sessions.
type AmbiguousSessionNameError struct {
	Name string
	IDs  []SessionID
}

func (m *AmbiguousSessionNameError) Error() string {
	ids := make([]string, len(m.IDs))
	for i, id := range m.IDs {
		ids[i] = id.String()
	}
	return fmt.Sprintf("%d sessions are named %q; name the session by id instead: %s",
		len(m.IDs), m.Name, strings.Join(ids, ", "))
}

// ComposeProjectPresentError is what the daemon still holds of a compose project an up would build
// over: its containers and the volumes it owns. It is ErrComposeProjectPresent.
type ComposeProjectPresentError struct {
	Containers []string
	Volumes    []string
}

func (m *ComposeProjectPresentError) Error() string {
	return fmt.Sprintf("%v: %s", ErrComposeProjectPresent, FormatResources(m.Containers, m.Volumes, nil))
}

func (m *ComposeProjectPresentError) Unwrap() error { return ErrComposeProjectPresent }

// DeployedElsewhereError is the deployment of the first replica a down found built by another
// session or arcave project. It is ErrDeployedElsewhere.
type DeployedElsewhereError struct {
	// ArcaveProject is the arcave project the down runs in, which a foreign one is told apart from.
	ArcaveProject ArcaveProjectName
	Deployment    SavepointDeployment
}

func (m *DeployedElsewhereError) Error() string {
	session := fmt.Sprintf("session %s", m.Deployment.Session.ID)
	if m.Deployment.Session.Name != "" {
		session = fmt.Sprintf("session %q (%s)", m.Deployment.Session.Name, m.Deployment.Session.ID)
	}
	if m.Deployment.ArcaveProject != m.ArcaveProject {
		return fmt.Sprintf("%v: %s of arcave project %q", ErrDeployedElsewhere, session, m.Deployment.ArcaveProject)
	}
	return fmt.Sprintf("%v: %s", ErrDeployedElsewhere, session)
}

func (m *DeployedElsewhereError) Unwrap() error { return ErrDeployedElsewhere }

// FormatResources lists the containers, volumes and networks of a compose project, each kind named.
func FormatResources(containers, volumes, networks []string) string {
	var parts []string
	for _, kind := range []struct {
		noun  string
		names []string
	}{{"containers", containers}, {"volumes", volumes}, {"networks", networks}} {
		if len(kind.names) > 0 {
			parts = append(parts, kind.noun+" "+strings.Join(kind.names, ", "))
		}
	}
	return strings.Join(parts, "; ")
}

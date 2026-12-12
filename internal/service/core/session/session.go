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

// Package session runs the session commands of an arcave project: create, fork, list, show, set,
// unset and remove.
package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/greenmaskio/storages"
	"github.com/rs/zerolog"

	"github.com/greenmaskio/arcave/internal/model"
	"github.com/greenmaskio/arcave/internal/provider"
	"github.com/greenmaskio/arcave/internal/service/core/internal/workflow"
	"github.com/greenmaskio/arcave/internal/service/heartbeat"
	"github.com/greenmaskio/arcave/internal/service/sessionref"
	"github.com/greenmaskio/arcave/internal/storefactory"
	"github.com/greenmaskio/arcave/pkg/progress"
)

type projectLocker interface {
	Acquire(ctx context.Context) (release func() error, err error)
}

// writeAdmission admits a command's writes to the arcave project's store, under the project lock
// and before the first.
type writeAdmission interface {
	AdmitWrite(ctx context.Context) error
}

type sessionRepository interface {
	SaveSession(ctx context.Context, session model.Session) error
	CopySession(ctx context.Context, from, to model.SessionID, except ...string) (int64, error)
	IsSessionTreeEmpty(ctx context.Context, id model.SessionID) (bool, error)
	LoadSession(ctx context.Context, id model.SessionID) (model.Session, bool, error)
	ListSessions(ctx context.Context) ([]model.Session, error)
	ListUncommittedSessions(ctx context.Context) ([]model.SessionID, error)
	DeleteSession(ctx context.Context, id model.SessionID) error
	SessionSize(ctx context.Context, id model.SessionID) (int64, error)
}

// currentSessionPointer is .arcave/current_session: the session a command works in when it
// names none.
type currentSessionPointer interface {
	Get(ctx context.Context) (id model.SessionID, found bool, err error)
	Put(ctx context.Context, id model.SessionID) error
	Clear(ctx context.Context) error
}

type heartbeatWriter interface {
	Write(ctx context.Context, beat heartbeat.Heartbeat) error
}

type heartbeatReader interface {
	Read(ctx context.Context) (heartbeat.Heartbeat, error)
}

// Deps are Service's collaborators.
type Deps struct {
	Sessions sessionRepository
	Locker   projectLocker
	// WriteAdmission admits a workflow's writes to the arcave project's store, before the first.
	WriteAdmission writeAdmission
	// Current is the current-session pointer.
	Current currentSessionPointer
	// Store is the arcave project store a fork's heartbeat is written into and read from.
	Store storages.Navigator
	// NewSession is one session as the provider holds it, its savepoints listed through it.
	NewSession func(id model.SessionID) provider.Session
	// NewSessionLocker opens the lock of one session.
	NewSessionLocker func(id model.SessionID) (model.SessionLocker, error)
	// RunnerInfo identifies this process in a fork's heartbeat.
	RunnerInfo heartbeat.RunnerInfo
	// HeartbeatInterval and HeartbeatStaleAfter time a fork's heartbeat; zero keeps
	// heartbeat.DefaultInterval and heartbeat.DefaultStaleAfter.
	HeartbeatInterval   time.Duration
	HeartbeatStaleAfter time.Duration
}

// Service manages an arcave project's sessions. It touches no daemon and names
// no compose project.
type Service struct {
	sessions   sessionRepository
	locker     projectLocker
	admission  writeAdmission
	current    currentSessionPointer
	runnerInfo heartbeat.RunnerInfo
	// newLocker opens one session's lock in the store.
	newLocker func(id model.SessionID) (model.SessionLocker, error)
	// heartbeatInterval and heartbeatStaleAfter time a fork's heartbeat.
	heartbeatInterval   time.Duration
	heartbeatStaleAfter time.Duration
	// heartbeatWriter and heartbeatReader open the heartbeat of one session's tree.
	heartbeatWriter func(id model.SessionID) (heartbeatWriter, error)
	heartbeatReader func(id model.SessionID) (heartbeatReader, error)
	// sessionSavepoints lists one session's committed savepoints by compose project.
	sessionSavepoints func(ctx context.Context, id model.SessionID) ([]model.ComposeProjectSavepoints, error)
}

func New(deps Deps) *Service {
	staleAfter := cmp.Or(deps.HeartbeatStaleAfter, heartbeat.DefaultStaleAfter)
	return &Service{
		sessions:            deps.Sessions,
		locker:              deps.Locker,
		admission:           deps.WriteAdmission,
		current:             deps.Current,
		runnerInfo:          deps.RunnerInfo,
		newLocker:           deps.NewSessionLocker,
		heartbeatInterval:   cmp.Or(deps.HeartbeatInterval, heartbeat.DefaultInterval),
		heartbeatStaleAfter: staleAfter,
		heartbeatWriter: func(id model.SessionID) (heartbeatWriter, error) {
			sessionStore, err := storefactory.Session(deps.Store, id)
			if err != nil {
				return nil, err
			}
			return heartbeat.NewWriter(sessionStore), nil
		},
		heartbeatReader: func(id model.SessionID) (heartbeatReader, error) {
			sessionStore, err := storefactory.Session(deps.Store, id)
			if err != nil {
				return nil, err
			}
			return heartbeat.NewReader(sessionStore).SetStaleAfter(staleAfter), nil
		},
		sessionSavepoints: func(ctx context.Context, id model.SessionID) ([]model.ComposeProjectSavepoints, error) {
			return readSessionSavepoints(ctx, deps.NewSession(id), id)
		},
	}
}

// ResolveSession finds the session ref names, as sessionref.Resolve does.
func (s *Service) ResolveSession(ctx context.Context, ref string) (model.Session, error) {
	return sessionref.Resolve(ctx, s.sessions, s.current, ref)
}

// CurrentSession finds the session a command works in when it names none, as ResolveSession does
// for ref, and where it was named; a default session not created yet is named, with no id.
func (s *Service) CurrentSession(ctx context.Context, ref model.CurrentSessionRef) (model.CurrentSession, error) {
	session, source, err := sessionref.ResolveCurrent(ctx, s.sessions, s.current, ref)
	if errors.Is(err, model.ErrDefaultSessionAbsent) {
		return s.readAbsentDefault(ctx, ref)
	}
	if err != nil {
		return model.CurrentSession{}, err
	}
	return model.CurrentSession{
		Session:       session,
		CurrentSource: source,
	}, nil
}

// readAbsentDefault is the default session not created yet, named by its name alone, and where it
// was named: by ref, with the session it overrides, or by default.
func (s *Service) readAbsentDefault(ctx context.Context, ref model.CurrentSessionRef) (model.CurrentSession, error) {
	session := model.Session{Name: model.DefaultSessionName}
	if ref.Ref == "" {
		return model.CurrentSession{
			Session:       session,
			CurrentSource: model.CurrentSessionSource{Source: model.SessionRefSourceDefault},
		}, nil
	}
	var overrides *model.SessionRef
	if ref.Source.IsOverride() {
		sessions, err := s.sessions.ListSessions(ctx)
		if err != nil {
			return model.CurrentSession{}, fmt.Errorf("listing sessions: %w", err)
		}
		overrides = sessionref.FindOverridden(ctx, sessions, s.current, model.SessionID{})
	}
	return model.CurrentSession{
		Session: session,
		CurrentSource: model.CurrentSessionSource{
			Source:    ref.Source,
			Overrides: overrides,
		},
	}, nil
}

// SetSession makes the session ref names the current one.
func (s *Service) SetSession(ctx context.Context, ref string) (model.Session, error) {
	if ref == "" {
		return model.Session{}, model.ErrNoSessionRef
	}
	return workflow.WithUnlock(ctx, s.locker, func() (model.Session, error) {
		sessions, err := s.sessions.ListSessions(ctx)
		if err != nil {
			return model.Session{}, fmt.Errorf("listing sessions: %w", err)
		}
		session, err := sessionref.Resolve(ctx, sessionref.Listed(sessions), s.current, ref)
		if err != nil {
			return model.Session{}, err
		}
		if err := s.current.Put(ctx, session.ID); err != nil {
			return model.Session{}, err
		}
		zerolog.Ctx(ctx).Info().Str("session", session.ID.String()).Str("name", session.Name).
			Msg("current session set")
		return session, nil
	})
}

// UnsetSession clears the current-session pointer, so commands that name no session work in
// the default one, which it returns; one not created yet is named, with no id.
func (s *Service) UnsetSession(ctx context.Context) (model.Session, error) {
	return workflow.WithUnlock(ctx, s.locker, func() (model.Session, error) {
		if err := s.current.Clear(ctx); err != nil {
			return model.Session{}, err
		}
		zerolog.Ctx(ctx).Info().Msg("current session cleared; commands now work in the default session")
		sessions, err := s.sessions.ListSessions(ctx)
		if err != nil {
			return model.Session{}, fmt.Errorf("listing sessions: %w", err)
		}
		session, err := sessionref.FindDefault(sessions)
		if errors.Is(err, model.ErrDefaultSessionAbsent) {
			return model.Session{Name: model.DefaultSessionName}, nil
		}
		return session, err
	})
}

// ListSessions returns every session in req.Sort's order, the one req.Current
// names marked current; req.All adds the trees without a record, with their heartbeat's status.
func (s *Service) ListSessions(ctx context.Context, req model.ListSessionsRequest) ([]model.SessionSummary, error) {
	sessions, err := s.sessions.ListSessions(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing sessions: %w", err)
	}
	current, source, err := s.findCurrent(ctx, sessions, req.Current)
	if err != nil {
		return nil, err
	}
	summaries := make([]model.SessionSummary, 0, len(sessions))
	for _, session := range sessions {
		mark := sessionMark{status: model.SessionStatusReady}
		if session.ID == current {
			mark.current = source
		}
		summary, err := s.summarize(ctx, session, mark)
		if err != nil {
			return nil, err
		}
		summaries = append(summaries, summary)
	}
	if req.All {
		uncommitted, err := s.listUncommitted(ctx)
		if err != nil {
			return nil, err
		}
		summaries = append(summaries, uncommitted...)
	}
	zerolog.Ctx(ctx).Debug().Int("committed", len(sessions)).Int("listed", len(summaries)).
		Str("current", current.String()).Bool("all", req.All).Msg("sessions listed")
	slices.SortStableFunc(summaries, func(a, b model.SessionSummary) int { return a.CreatedAt.Compare(b.CreatedAt) })
	if req.Sort != model.SortAsc {
		slices.Reverse(summaries)
	}
	return summaries, nil
}

// CreateSession commits a session, empty or a clone of req.From: every compose project and
// savepoint copied, the record written last. The daemon is never touched.
func (s *Service) CreateSession(ctx context.Context, req model.CreateSessionRequest) (model.Session, error) {
	if err := req.Validate(); err != nil {
		return model.Session{}, err
	}
	return workflow.WithWriteUnlock(ctx, s.locker, s.admission, func() (model.Session, error) {
		var sessions []model.Session
		if req.Name != "" || req.From != "" {
			var err error
			if sessions, err = s.sessions.ListSessions(ctx); err != nil {
				return model.Session{}, fmt.Errorf("listing sessions: %w", err)
			}
		}
		if err := requireFreeName(sessions, req.Name); err != nil {
			return model.Session{}, err
		}
		session := model.Session{
			ID:        model.NewSessionID(),
			Name:      req.Name,
			CreatedAt: time.Now().UTC(),
		}
		if req.From == "" {
			if err := s.sessions.SaveSession(ctx, session); err != nil {
				return model.Session{}, fmt.Errorf("committing session %s: %w", session.ID, err)
			}
			zerolog.Ctx(ctx).Info().Str("session", session.ID.String()).Str("name", session.Name).
				Msg("session created")
			return session, nil
		}
		source, err := s.findForkSource(ctx, sessions, req)
		if err != nil {
			return model.Session{}, err
		}
		session.From = &model.SessionOrigin{Session: source.ID}
		zerolog.Ctx(ctx).Debug().Str("session", session.ID.String()).Str("name", session.Name).
			Str("from", source.ID.String()).Str("from_name", source.Name).Msg("forking session")
		if err := s.forkUnderSourceLock(ctx, session); err != nil {
			return model.Session{}, err
		}
		return session, nil
	})
}

// RemoveSession drops a session and everything it holds, and reports the bytes freed. Unless forced
// it refuses the default, current or pinned session and a tree still cloning or unknown; forcing
// the current one clears the pointer. The next savepoint create makes a removed default anew.
func (s *Service) RemoveSession(
	ctx context.Context, req model.RemoveSessionRequest,
) (_ model.RemoveSessionResponse, err error) {
	ctx, step := progress.Begin(ctx, progress.Step{
		Kind: kindSessionRemove,
		Name: req.Session,
	})
	defer func() { step.End(err) }()
	if req.Session == "" {
		return model.RemoveSessionResponse{}, model.ErrNoSessionRef
	}
	return workflow.WithWriteUnlock(ctx, s.locker, s.admission, func() (model.RemoveSessionResponse, error) {
		session, err := s.findRemovable(ctx, req)
		if err != nil {
			return model.RemoveSessionResponse{}, err
		}
		id := session.ID
		zerolog.Ctx(ctx).Debug().Str("ref", req.Session).Str("session", id.String()).Bool("force", req.Force).
			Msg("session to delete found")
		if session.Name == model.DefaultSessionName && !req.Force {
			return model.RemoveSessionResponse{}, model.ErrDefaultSessionDelete
		}
		current, err := s.requireNotInUse(ctx, id, req)
		if err != nil {
			return model.RemoveSessionResponse{}, err
		}
		locker, err := s.newLocker(id)
		if err != nil {
			return model.RemoveSessionResponse{}, fmt.Errorf("open the lock of session %s: %w", id, err)
		}
		size, err := workflow.WithSessionLock(ctx, locker, model.SessionLockOperationSessionRemove,
			func(ctx context.Context, grantedLock model.GrantedSessionLock) (int64, error) {
				return s.deleteSession(ctx, grantedLock, id)
			})
		if err != nil {
			return model.RemoveSessionResponse{}, err
		}
		var notices []model.Notice
		if current {
			notices = s.clearCurrent(ctx, id)
		}
		return model.RemoveSessionResponse{
			Session:    id,
			Removed:    true,
			FreedBytes: size,
			Notices:    notices,
		}, nil
	})
}

// clearCurrent clears the current-session pointer naming the removed session id, and says so if it
// stays.
func (s *Service) clearCurrent(ctx context.Context, id model.SessionID) []model.Notice {
	if err := s.current.Clear(ctx); err != nil {
		return []model.Notice{{
			Message: fmt.Sprintf("the deleted session %s is still the current one: the pointer could not be cleared: %v", id, err),
		}}
	}
	zerolog.Ctx(ctx).Info().Str("session", id.String()).
		Msg("the deleted session was the current one; commands now work in the default session")
	return nil
}

// deleteSession measures and deletes the session id, once its lock is still held.
func (s *Service) deleteSession(ctx context.Context, grantedLock model.GrantedSessionLock, id model.SessionID) (int64, error) {
	size, err := s.sessions.SessionSize(ctx, id)
	if err != nil {
		return 0, err
	}
	if err := grantedLock.Verify(ctx); err != nil {
		return 0, fmt.Errorf("deleting session %s: %w", id, err)
	}
	zerolog.Ctx(ctx).Debug().Str("session", id.String()).Int64("size_bytes", size).Msg("deleting session")
	if err := s.sessions.DeleteSession(ctx, id); err != nil {
		return 0, fmt.Errorf("deleting session %s: %w; %w", id, err, model.ErrSessionRemovePartial)
	}
	zerolog.Ctx(ctx).Info().Str("session", id.String()).Int64("freed_bytes", size).
		Msg("session deleted; any compose project running from it is left as it is")
	return size, nil
}

// findRemovable resolves req.Session to a session, or by id to a tree without a record, which carries
// no name; a tree still cloning or of unknown status is refused unless req.Force.
func (s *Service) findRemovable(ctx context.Context, req model.RemoveSessionRequest) (model.Session, error) {
	session, err := s.ResolveSession(ctx, req.Session)
	if !errors.Is(err, model.ErrSessionNotFound) {
		return session, err
	}
	id, parseErr := model.ParseSessionID(req.Session)
	if parseErr != nil {
		return model.Session{}, err
	}
	zerolog.Ctx(ctx).Debug().Str("session", id.String()).Msg("no session record; looking for a tree without one")
	uncommitted, listErr := s.sessions.ListUncommittedSessions(ctx)
	if listErr != nil {
		return model.Session{}, fmt.Errorf("listing sessions: %w", listErr)
	}
	if !slices.Contains(uncommitted, id) {
		return model.Session{}, err
	}
	status, _, readErr := s.readTreeStatus(ctx, id)
	if !req.Force {
		switch status {
		case model.SessionStatusCloning:
			return model.Session{}, fmt.Errorf("%w: %s's heartbeat is younger than its stale age",
				model.ErrSessionCloning, id)
		case model.SessionStatusUnknown:
			return model.Session{}, fmt.Errorf("%w: %s: %w", model.ErrSessionStatusUnknown, id, readErr)
		}
	}
	zerolog.Ctx(ctx).Info().Str("session", id.String()).Str("status", string(status)).
		Msg("deleting a session tree without a record")
	return model.Session{ID: id}, nil
}

// requireNotInUse refuses id when it is the current or the pinned session, unless req.Force; it
// reports whether id is the current one. An unreadable pointer names no session.
func (s *Service) requireNotInUse(
	ctx context.Context, id model.SessionID, req model.RemoveSessionRequest,
) (bool, error) {
	pointer, found := s.readCurrentOrNone(ctx)
	current := found && pointer == id
	if req.Force {
		if current || req.Pinned == id {
			zerolog.Ctx(ctx).Debug().Str("session", id.String()).Bool("current", current).
				Bool("pinned", req.Pinned == id).Msg("deleting a session in use, forced")
		}
		return current, nil
	}
	if current {
		return false, fmt.Errorf("%w: %s", model.ErrCurrentSessionDelete, id)
	}
	if req.Pinned == id {
		return false, fmt.Errorf("%w: %s is the session this MCP server is pinned to", model.ErrCurrentSessionDelete, id)
	}
	return false, nil
}

// findForkSource is the session req.From names among sessions: RefCurrent the one req.Current
// names, RefLatest the newest.
func (s *Service) findForkSource(
	ctx context.Context, sessions []model.Session, req model.CreateSessionRequest,
) (model.Session, error) {
	switch req.From {
	case model.RefCurrent:
		return sessionref.Resolve(ctx, sessionref.Listed(sessions), s.current, req.Current.Ref)
	default:
		return findNamedSession(sessions, req.From)
	}
}

// readCurrentOrNone reads the pointer for a command it only informs: an unreadable one is
// logged and read as none.
func (s *Service) readCurrentOrNone(ctx context.Context) (model.SessionID, bool) {
	id, found, err := sessionref.ReadCurrent(ctx, s.current)
	if err != nil {
		zerolog.Ctx(ctx).Warn().Err(err).Msg("reading the current session")
		return model.SessionID{}, false
	}
	return id, found
}

// findCurrent is the session ref names among sessions, or the current session for an empty ref, and
// where it was named. A keyword is refused; a default not created yet marks none; a ref naming no
// session, or a pointer that cannot be read or followed, marks none, with a warning.
func (s *Service) findCurrent(
	ctx context.Context, sessions []model.Session, ref model.CurrentSessionRef,
) (model.SessionID, *model.CurrentSessionSource, error) {
	session, source, err := sessionref.ResolveCurrent(ctx, sessionref.Listed(sessions), s.current, ref)
	switch {
	case errors.Is(err, model.ErrSessionRefKeyword):
		return model.SessionID{}, nil, err
	case errors.Is(err, model.ErrDefaultSessionAbsent):
		return model.SessionID{}, nil, nil
	case err != nil:
		zerolog.Ctx(ctx).Warn().Err(err).Msg("marking the current session")
		return model.SessionID{}, nil, nil
	}
	return session.ID, &source, nil
}

// sessionMark is what a listing says of a session beside what it holds.
type sessionMark struct {
	status model.SessionStatus
	// errText is why a tree without a record failed, or could not be read.
	errText string
	// current is where the current session was named; nil for any other.
	current *model.CurrentSessionSource
}

// summarize counts what the session holds, safety snapshots excluded, and measures its tree.
func (s *Service) summarize(
	ctx context.Context, session model.Session, mark sessionMark,
) (model.SessionSummary, error) {
	groups, err := s.sessionSavepoints(ctx, session.ID)
	if err != nil {
		return model.SessionSummary{}, fmt.Errorf("session %s: %w", session.ID, err)
	}
	size, err := s.sessions.SessionSize(ctx, session.ID)
	if err != nil {
		return model.SessionSummary{}, err
	}
	composeProjects := make([]model.DockerComposeProjectName, 0, len(groups))
	for _, group := range groups {
		composeProjects = append(composeProjects, group.ComposeProject)
	}
	savepointCount, safetyCount := countSavepoints(groups)
	zerolog.Ctx(ctx).Debug().Str("session", session.ID.String()).Int("compose_projects", len(groups)).
		Int("savepoints", savepointCount).Int("safety_snapshots", safetyCount).Int64("size_bytes", size).
		Msg("session summarized")
	return model.SessionSummary{
		Session:             session,
		Status:              mark.status,
		CurrentSource:       mark.current,
		Error:               mark.errText,
		ComposeProjects:     composeProjects,
		SavepointCount:      savepointCount,
		SafetySnapshotCount: safetyCount,
		SizeBytes:           size,
	}, nil
}

// countSavepoints counts the savepoints of groups apart from their safety snapshots.
func countSavepoints(groups []model.ComposeProjectSavepoints) (savepoints, safetySnapshots int) {
	for _, group := range groups {
		for _, savepoint := range group.Savepoints {
			if savepoint.IsSafetySnapshot() {
				safetySnapshots++
			} else {
				savepoints++
			}
		}
	}
	return savepoints, safetySnapshots
}

// readSessionSavepoints lists every committed savepoint of session id, grouped by compose
// project and ordered by its name; a compose project holding none is left out.
func readSessionSavepoints(
	ctx context.Context, session provider.Session, id model.SessionID,
) ([]model.ComposeProjectSavepoints, error) {
	workloads, err := session.Workloads(ctx)
	if err != nil {
		return nil, fmt.Errorf("list compose projects of session %s: %w", id, err)
	}
	groups := make([]model.ComposeProjectSavepoints, 0, len(workloads))
	for _, workload := range workloads {
		name := model.DockerComposeProjectName(workload)
		savepoints, err := session.Savepoints(workload)
		if err != nil {
			return nil, fmt.Errorf("open compose project %s: %w", name, err)
		}
		listed, err := savepoints.List(ctx)
		if err != nil {
			return nil, fmt.Errorf("list savepoints of compose project %s: %w", name, err)
		}
		if len(listed) == 0 {
			continue
		}
		groups = append(groups, model.ComposeProjectSavepoints{
			ComposeProject: name,
			Savepoints:     listed,
		})
	}
	return groups, nil
}

// listUncommitted summarizes every tree without a record, with what its heartbeat says of it.
func (s *Service) listUncommitted(ctx context.Context) ([]model.SessionSummary, error) {
	ids, err := s.sessions.ListUncommittedSessions(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing sessions: %w", err)
	}
	zerolog.Ctx(ctx).Debug().Int("trees", len(ids)).Msg("session trees without a record found")
	summaries := make([]model.SessionSummary, 0, len(ids))
	for _, id := range ids {
		status, beat, readErr := s.readTreeStatus(ctx, id)
		session := model.Session{ID: id, CreatedAt: beat.StartedAt, From: newForkOrigin(beat)}
		mark := sessionMark{status: status}
		switch status {
		case model.SessionStatusFailed:
			mark.errText = beat.Error
		case model.SessionStatusUnknown:
			mark.errText = readErr.Error()
		}
		summary, err := s.summarize(ctx, session, mark)
		if err != nil {
			// A tree still being written may hold a half-copied record; keep its row.
			zerolog.Ctx(ctx).Warn().Err(err).Str("session", id.String()).Msg("summarizing a session tree without a record")
			summary = model.SessionSummary{
				Session:         session,
				Status:          mark.status,
				Error:           mark.errText,
				ComposeProjects: []model.DockerComposeProjectName{},
			}
		}
		summaries = append(summaries, summary)
	}
	return summaries, nil
}

// readTreeStatus derives a recordless tree's status from its heartbeat; an unknown status comes
// with the reason.
func (s *Service) readTreeStatus(
	ctx context.Context, id model.SessionID,
) (model.SessionStatus, heartbeat.Heartbeat, error) {
	reader, err := s.heartbeatReader(id)
	if err != nil {
		return model.SessionStatusUnknown, heartbeat.Heartbeat{}, fmt.Errorf("opening the heartbeat: %w", err)
	}
	beat, err := reader.Read(ctx)
	if errors.Is(err, model.ErrHeartbeatNotFound) {
		zerolog.Ctx(ctx).Debug().Str("session", id.String()).Msg("tree has no heartbeat")
		return model.SessionStatusIncomplete, heartbeat.Heartbeat{}, nil
	}
	if err != nil {
		return model.SessionStatusUnknown, heartbeat.Heartbeat{}, err
	}
	zerolog.Ctx(ctx).Debug().Str("session", id.String()).Str("operation", string(beat.Operation)).
		Str("status", string(beat.Status)).Time("updated_at", beat.UpdatedAt).Msg("tree heartbeat read")
	switch {
	case beat.Status == heartbeat.StatusDone:
		return model.SessionStatusIncomplete, beat, nil
	case beat.Status == heartbeat.StatusInProgress && beat.Operation == model.HeartbeatOperationFork:
		return model.SessionStatusCloning, beat, nil
	case beat.Status == heartbeat.StatusInProgress:
		return model.SessionStatusUnknown, beat, fmt.Errorf("a %q operation is in progress", beat.Operation)
	default:
		return model.SessionStatusFailed, beat, nil
	}
}

// newForkOrigin is the session a fork's heartbeat names as its source; nil for any other heartbeat.
func newForkOrigin(beat heartbeat.Heartbeat) *model.SessionOrigin {
	if beat.Operation != model.HeartbeatOperationFork {
		return nil
	}
	forkData, err := heartbeat.DecodeData[model.ForkHeartbeatData](beat)
	if err != nil {
		return nil
	}
	return &model.SessionOrigin{Session: forkData.From}
}

// requireFreeName refuses a name another session carries, or one that is another session's
// id: ResolveSession tries names first, so such a name would hide that session's id.
func requireFreeName(sessions []model.Session, name string) error {
	if name == "" {
		return nil
	}
	if _, found, err := model.FindSessionByName(sessions, name); found || err != nil {
		return fmt.Errorf("%w: %q", model.ErrSessionNameTaken, name)
	}
	if session, found := model.FindSessionByID(sessions, name); found {
		return fmt.Errorf("%w: %q is the id of session %q", model.ErrSessionNameTaken, name, session.Name)
	}
	return nil
}

// forkUnderSourceLock forks session from its source under the source's lock: a gc there must not
// delete what the copy reads. The new session is no one's to touch until its record lands.
func (s *Service) forkUnderSourceLock(ctx context.Context, session model.Session) (err error) {
	// Outside the source's lock, and the heartbeat's cancellation: the root says why either ended it.
	ctx, step := progress.Begin(ctx, progress.Step{
		Kind: kindSessionFork,
		Name: cmp.Or(session.Name, session.ID.String()),
	})
	defer func() { step.End(err) }()
	source := session.From.Session
	locker, err := s.newLocker(source)
	if err != nil {
		return fmt.Errorf("open the lock of session %s: %w", source, err)
	}
	_, err = workflow.WithSessionLock(ctx, locker, model.SessionLockOperationSessionFork,
		func(ctx context.Context, grantedLock model.GrantedSessionLock) (struct{}, error) {
			// The source may have been removed while the fork waited for its lock.
			if _, err := workflow.ReadSessionRef(ctx, s.sessions, source); err != nil {
				return struct{}{}, err
			}
			return struct{}{}, s.forkSession(ctx, grantedLock, session)
		})
	return err
}

// forkSession copies session.From's tree under session.ID and commits session once the source's
// lock is still held, a heartbeat kept beside the tree throughout. A failure leaves the tree to a
// gc, its heartbeat marked failed.
func (s *Service) forkSession(ctx context.Context, grantedLock model.GrantedSessionLock, session model.Session) error {
	source := session.From.Session
	if err := s.requireEmptyForkTree(ctx, session.ID); err != nil {
		return fmt.Errorf("cloning session %s: %w", source, err)
	}
	forkData, err := heartbeat.EncodeData(model.ForkHeartbeatData{From: source})
	if err != nil {
		return err
	}
	writer, err := s.heartbeatWriter(session.ID)
	if err != nil {
		return fmt.Errorf("cloning session %s: open the heartbeat: %w", source, err)
	}
	initialBeat := heartbeat.Heartbeat{
		Operation:  model.HeartbeatOperationFork,
		RunnerInfo: s.runnerInfo,
		Data:       forkData,
	}
	copyCtx, beat, err := heartbeat.StartRun(ctx, writer, s.heartbeatInterval, s.heartbeatStaleAfter, initialBeat)
	if err != nil {
		return newForkAbandonedError(session.ID, fmt.Errorf("cloning session %s: %w", source, err))
	}
	zerolog.Ctx(ctx).Debug().Str("session", session.ID.String()).Str("from", source.String()).
		Msg("heartbeat started; copying the source tree")
	copied, err := s.sessions.CopySession(copyCtx, source, session.ID, heartbeat.FileName)
	beat.Stop()
	if err != nil {
		err = fmt.Errorf("cloning session %s: %w", source, heartbeat.PreferLost(copyCtx, err))
		beat.Fail(ctx, err)
		return newForkAbandonedError(session.ID, err)
	}
	zerolog.Ctx(ctx).Info().Str("session", session.ID.String()).Str("from", source.String()).
		Int64("copied_bytes", copied).Msg("session cloned")

	commit := func(ctx context.Context) error {
		return s.sessions.SaveSession(ctx, session)
	}
	if err := beat.Commit(ctx, grantedLock.Verify, commit); err != nil {
		err = fmt.Errorf("committing session %s: %w", session.ID, err)
		beat.Fail(ctx, err)
		return newForkAbandonedError(session.ID, err)
	}
	zerolog.Ctx(ctx).Debug().Str("session", session.ID.String()).Msg("fork committed")
	return nil
}

// requireEmptyForkTree refuses a fork's tree that holds anything, a heartbeat included.
func (s *Service) requireEmptyForkTree(ctx context.Context, id model.SessionID) error {
	empty, err := s.sessions.IsSessionTreeEmpty(ctx, id)
	if err != nil {
		return fmt.Errorf("checking the tree of session %s: %w", id, err)
	}
	if !empty {
		return fmt.Errorf("%w: sessions/%s", model.ErrSessionTreeOccupied, id)
	}
	return nil
}

// newForkAbandonedError is err of the fork into id that did not commit, naming its tree, the only
// pointer left to it.
func newForkAbandonedError(id model.SessionID, err error) error {
	return fmt.Errorf("fork into sessions/%s: %w; the partial session is not committed; its tree is left in the store", id, err)
}

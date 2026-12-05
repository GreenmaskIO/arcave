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

// Package composelock locks a compose project on the daemon it runs on, as empty volumes
// labelled with the claim: whoever sees only its own claim after creating its volume holds it.
package composelock

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/greenmaskio/arcave/internal/model"
	"github.com/greenmaskio/arcave/internal/provider/compose/internal/service/servicevolume"
	"github.com/greenmaskio/arcave/pkg/progress"
)

// ioTimeout bounds each call to the daemon, so a hung daemon fails a renewal before the lock
// goes stale and never holds up Unlock.
const ioTimeout = 3 * time.Second

// errOwnVolumeNotListed refuses a claim whose volume the listing after its creation does not show:
// the exclusion rests on a listing seeing every volume created before it.
var errOwnVolumeNotListed = errors.New("the daemon does not list the lock volume just created")

// lockVolumes is the lock volumes of one compose project on the daemon.
type lockVolumes interface {
	Create(ctx context.Context, labels map[string]string) (string, error)
	List(ctx context.Context) ([]servicevolume.Volume, error)
	Remove(ctx context.Context, name string) error
}

// Timing is how a Locker waits for and keeps a lock.
type Timing struct {
	// TTL is how much older than a claimant's own volume the holder's newest may be before the
	// claimant takes the lock over; both ages are the daemon's.
	TTL time.Duration
	// Stale is how old its last renewal may be before the holder stops vouching for its lock, on
	// its own clock; it must exceed Renew and stay well under TTL.
	Stale time.Duration
	// Renew is how often the holder renews.
	Renew time.Duration
	// Wait is how long Lock waits for a held lock to go before it refuses.
	Wait time.Duration
	// Poll is how often a waiter claims again, a random part of it added so two claimants that
	// saw each other do not meet again.
	Poll time.Duration
}

// DefaultTiming is the timing every command runs with, the session lock's but for Renew: each
// renewal creates and removes a volume.
var DefaultTiming = Timing{
	TTL:   30 * time.Second,
	Stale: 15 * time.Second,
	Renew: 5 * time.Second,
	Wait:  60 * time.Second,
	Poll:  time.Second,
}

// Runner is who takes a lock: the arcave project and session it works in, and its process.
type Runner struct {
	ArcaveProject model.ArcaveProjectName
	Session       model.SessionID
	Host          string
	PID           int
	ArcaveVersion string
}

// Locker takes and keeps one compose project's lock on its daemon.
type Locker struct {
	volumes        lockVolumes
	composeProject model.DockerComposeProjectName
	runner         Runner
	timing         Timing
}

// New returns the Locker of composeProject on the daemon api reaches, naming runner as the holder.
func New(api servicevolume.DockerAPI, composeProject model.DockerComposeProjectName, runner Runner) *Locker {
	volumes := servicevolume.New(api, kind, servicevolume.Key{ComposeProject: composeProject}).SetTimeout(ioTimeout)
	return newLocker(volumes, composeProject, runner)
}

// newLocker is the Locker of composeProject over its lock volumes.
func newLocker(volumes lockVolumes, composeProject model.DockerComposeProjectName, runner Runner) *Locker {
	return &Locker{
		volumes:        volumes,
		composeProject: composeProject,
		runner:         runner,
		timing:         DefaultTiming,
	}
}

// SetTiming replaces DefaultTiming.
func (s *Locker) SetTiming(timing Timing) *Locker {
	s.timing = timing
	return s
}

// Lock takes the compose project's lock for operation, waiting up to Timing.Wait, and returns ctx
// cancelled with model.ErrComposeProjectLockLost once the lock is lost. The lock is renewed until
// Unlock, past a cancelled ctx too.
func (s *Locker) Lock(
	ctx context.Context, operation model.ComposeProjectLockOperation,
) (context.Context, model.GrantedComposeProjectLock, error) {
	claim := lockVolume{
		ComposeProject: s.composeProject,
		Claim:          uuid.Must(uuid.NewV7()).String(),
		Holder: model.ComposeProjectLockHolder{
			Operation:     operation,
			Host:          s.runner.Host,
			PID:           s.runner.PID,
			ArcaveVersion: s.runner.ArcaveVersion,
			ArcaveProject: s.runner.ArcaveProject,
			Session:       s.runner.Session,
			AcquiredAt:    time.Now().UTC(),
		},
	}
	renewedAt, err := s.acquire(ctx, claim)
	if err != nil {
		return nil, nil, err
	}
	lockCtx, cancel := context.WithCancelCause(ctx)
	grantedLock := &grantedLock{
		locker:    s,
		claim:     claim,
		cancel:    cancel,
		quit:      make(chan struct{}),
		done:      make(chan struct{}),
		renewedAt: renewedAt,
	}
	go grantedLock.keep(context.WithoutCancel(ctx))
	zerolog.Ctx(ctx).Debug().Str("compose_project", s.composeProject.String()).Str("claim", claim.Claim).
		Str("operation", string(operation)).Msg("compose project lock taken")
	return lockCtx, grantedLock, nil
}

// acquire claims the lock until it holds it or Timing.Wait has passed: create a volume, then judge
// the listing; a claim that does not hold is withdrawn before the next. It returns when the
// volume that holds began to be created, the first renewal.
func (s *Locker) acquire(ctx context.Context, claim lockVolume) (renewal, error) {
	var (
		deadline = time.Now().Add(s.timing.Wait)
		warned   = map[string]bool{}
	)
	for {
		claimedAt := newRenewal()
		name, err := s.volumes.Create(ctx, claim.Labels())
		if err != nil {
			// The daemon may have created it all the same.
			withdraw(ctx, s.volumes, claim)
			return renewal{}, err
		}
		holder, held, err := s.findHolder(ctx, claim, name)
		if err != nil {
			withdraw(ctx, s.volumes, claim)
			return renewal{}, err
		}
		if !held {
			return claimedAt, nil
		}
		withdraw(ctx, s.volumes, claim)
		// A new holder is worth a warning; its renewals are not.
		if !warned[holder.Claim] {
			warned[holder.Claim] = true
			progress.Current(ctx).Warn(fmt.Sprintf("waiting: held by %s on %s (pid %d)",
				holder.Holder.Operation, holder.Holder.Host, holder.Holder.PID))
		}
		if !time.Now().Before(deadline) {
			return renewal{}, &model.ComposeProjectLockedError{
				ComposeProject: claim.ComposeProject,
				Holder:         holder.Holder,
			}
		}
		if err := sleepContext(ctx, s.timing.Poll+rand.N(s.timing.Poll+1)); err != nil {
			return renewal{}, err
		}
	}
}

// findHolder lists the compose project's lock volumes after claim's own, own, was created and
// names the newest live claim of another; held is false when none is. A claim older than Timing.TTL
// against own, by the daemon's clock, is taken over: its volumes removed and the listing read again;
// one listed again after that counts as held, so the claimant waits as for any holder.
func (s *Locker) findHolder(ctx context.Context, claim lockVolume, own string) (lockVolume, bool, error) {
	takenOver := map[string]bool{}
	for {
		listed, err := s.volumes.List(ctx)
		if err != nil {
			return lockVolume{}, false, err
		}
		claims, ownCreatedAt, err := newClaims(listed, claim.Claim, own)
		if err != nil {
			return lockVolume{}, false, err
		}
		var (
			holder       lockVolume
			holderNewest time.Time
			held         bool
			stale        []observedClaim
		)
		for _, other := range claims {
			switch {
			case ownCreatedAt.Sub(other.newest) > s.timing.TTL && !takenOver[other.volume.Claim]:
				stale = append(stale, other)
			case !held || other.newest.After(holderNewest):
				holder = other.volume
				holderNewest = other.newest
				held = true
			}
		}
		if held || len(stale) == 0 {
			return holder, held, nil
		}
		for _, other := range stale {
			takenOver[other.volume.Claim] = true
			zerolog.Ctx(ctx).Warn().Str("compose_project", claim.ComposeProject.String()).
				Str("holder", string(other.volume.Holder.Operation)).Str("host", other.volume.Holder.Host).
				Int("pid", other.volume.Holder.PID).
				Msgf("the compose project lock was not renewed for %s; taking it over", s.timing.TTL)
			for _, name := range other.names {
				if err := s.volumes.Remove(ctx, name); err != nil {
					return lockVolume{}, false, fmt.Errorf("taking over the compose project lock: %w", err)
				}
			}
		}
	}
}

// observedClaim is another's claim as one listing shows it: its volumes and the newest's age.
type observedClaim struct {
	volume lockVolume
	names  []string
	newest time.Time
}

// newClaims groups the listed volumes by the claim they belong to, own's claim left out, and reads
// when own was created. A volume whose labels or creation do not read is an error naming it.
func newClaims(volumes []servicevolume.Volume, ownClaim, own string) ([]observedClaim, time.Time, error) {
	var (
		byClaim      = map[string]int{}
		claims       []observedClaim
		ownCreatedAt time.Time
		ownListed    bool
	)
	for _, v := range volumes {
		createdAt, err := v.ParseCreatedAt()
		if err != nil {
			return nil, time.Time{}, kind.NewUnreadableError(v.Name, err)
		}
		if v.Name == own {
			ownCreatedAt = createdAt
			ownListed = true
			continue
		}
		parsed, err := parseLockVolume(v.Labels)
		if err != nil {
			return nil, time.Time{}, kind.NewUnreadableError(v.Name, err)
		}
		if parsed.Claim == ownClaim {
			continue
		}
		i, seen := byClaim[parsed.Claim]
		if !seen {
			byClaim[parsed.Claim] = len(claims)
			claims = append(claims, observedClaim{
				volume: parsed,
				names:  []string{v.Name},
				newest: createdAt,
			})
			continue
		}
		claims[i].names = append(claims[i].names, v.Name)
		if createdAt.After(claims[i].newest) {
			claims[i].newest = createdAt
		}
	}
	if !ownListed {
		return nil, time.Time{}, fmt.Errorf("%w: %s", errOwnVolumeNotListed, own)
	}
	return claims, ownCreatedAt, nil
}

// withdraw removes claim's volumes past a cancelled ctx too; a failure is only logged, and the
// claim then goes stale.
func withdraw(ctx context.Context, volumes lockVolumes, claim lockVolume) {
	if err := removeClaim(context.WithoutCancel(ctx), volumes, claim); err != nil {
		zerolog.Ctx(ctx).Warn().Err(err).Str("compose_project", claim.ComposeProject.String()).
			Msg("withdrawing the compose project lock claim; it goes stale instead")
	}
}

// removeClaim removes every volume of claim, never another's.
func removeClaim(ctx context.Context, volumes lockVolumes, claim lockVolume) error {
	held, err := listClaim(ctx, volumes, claim)
	if err != nil {
		return err
	}
	var errs []error
	for _, v := range held {
		if err := volumes.Remove(ctx, v.Name); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// listClaim lists the volumes of claim alone, among the compose project's.
func listClaim(ctx context.Context, volumes lockVolumes, claim lockVolume) ([]servicevolume.Volume, error) {
	listed, err := volumes.List(ctx)
	if err != nil {
		return nil, err
	}
	var held []servicevolume.Volume
	for _, v := range listed {
		if v.Labels[labelClaim.String()] == claim.Claim {
			held = append(held, v)
		}
	}
	return held, nil
}

// sleepContext pauses for d, or until ctx is done.
func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return context.Cause(ctx)
	case <-timer.C:
		return nil
	}
}

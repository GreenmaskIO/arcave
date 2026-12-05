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

package composelock

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"

	"github.com/greenmaskio/arcave/internal/model"
)

// renewal is when a renewal began, on both clocks: a host that slept counts on the wall clock,
// a clock stepped back on the monotonic one, and the holder ages by whichever ran further.
type renewal struct {
	wall    time.Time
	elapsed time.Time
}

// newRenewal is a renewal beginning now.
func newRenewal() renewal {
	now := time.Now()
	return renewal{
		wall:    now.Round(0),
		elapsed: now,
	}
}

// age is how long ago r began.
func (r renewal) age() time.Duration {
	now := time.Now()
	return max(now.Round(0).Sub(r.wall), now.Sub(r.elapsed))
}

// grantedLock is a compose project's lock Lock granted one workflow, renewed until Unlock.
type grantedLock struct {
	locker *Locker
	claim  lockVolume
	cancel context.CancelCauseFunc
	quit   chan struct{}
	done   chan struct{}

	unlocked atomic.Bool
	// renewedAt is the last renewal, keep's alone to read and write.
	renewedAt renewal
}

// Unlock stops renewing the lock and removes its volumes, past a cancelled ctx too: left in place,
// they hold the compose project a TTL. Another claim's volumes are never touched.
func (m *grantedLock) Unlock(ctx context.Context) error {
	if !m.unlocked.CompareAndSwap(false, true) {
		return fmt.Errorf("%w: compose project %s: unlocked already", model.ErrComposeProjectLockLost,
			m.claim.ComposeProject)
	}
	close(m.quit)
	<-m.done
	m.cancel(nil)
	if err := removeClaim(context.WithoutCancel(ctx), m.locker.volumes, m.claim); err != nil {
		return err
	}
	zerolog.Ctx(ctx).Debug().Str("compose_project", m.claim.ComposeProject.String()).Str("claim", m.claim.Claim).
		Msg("compose project lock unlocked")
	return nil
}

// keep renews the lock every Timing.Renew until Unlock, and cancels the workflow once it cannot.
func (m *grantedLock) keep(ctx context.Context) {
	defer close(m.done)
	ticker := time.NewTicker(m.locker.timing.Renew)
	defer ticker.Stop()
	for {
		select {
		case <-m.quit:
			return
		case <-ticker.C:
			if err := m.renew(ctx); err != nil {
				zerolog.Ctx(ctx).Error().Err(err).Str("compose_project", m.claim.ComposeProject.String()).
					Msg("cancelling the workflow")
				m.cancel(err)
				return
			}
		}
	}
}

// renew creates a new volume of the claim, then removes the older ones, so a volume of the holder
// stands throughout. A failed call is retried on the next tick; a lock renewed too long ago, or
// whose volumes are gone, is model.ErrComposeProjectLockLost.
func (m *grantedLock) renew(ctx context.Context) error {
	if err := m.requireFresh(); err != nil {
		return err
	}
	startedAt := newRenewal()
	held, err := listClaim(ctx, m.locker.volumes, m.claim)
	if err != nil {
		zerolog.Ctx(ctx).Warn().Err(err).Msg("compose project lock renewal failed; retrying on the next tick")
		return nil
	}
	if len(held) == 0 {
		return fmt.Errorf("%w: compose project %s: its lock volume was removed", model.ErrComposeProjectLockLost,
			m.claim.ComposeProject)
	}
	name, err := m.locker.volumes.Create(ctx, m.claim.Labels())
	if err != nil {
		zerolog.Ctx(ctx).Warn().Err(err).Msg("compose project lock renewal failed; retrying on the next tick")
		return nil
	}
	for _, v := range held {
		if err := m.locker.volumes.Remove(ctx, v.Name); err != nil {
			zerolog.Ctx(ctx).Warn().Err(err).Str("volume", v.Name).
				Msg("the compose project lock is renewed; an earlier volume of it is left for the next renewal")
		}
	}
	zerolog.Ctx(ctx).Trace().Str("volume", name).Msg("compose project lock renewed")
	m.renewedAt = startedAt
	return nil
}

// requireFresh refuses a lock whose last renewal began Timing.Stale ago or earlier.
func (m *grantedLock) requireFresh() error {
	if age := m.renewedAt.age(); age >= m.locker.timing.Stale {
		return fmt.Errorf("%w: compose project %s not renewed for %s", model.ErrComposeProjectLockLost,
			m.claim.ComposeProject, age.Round(time.Second))
	}
	return nil
}

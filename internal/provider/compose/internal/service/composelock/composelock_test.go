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
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/greenmaskio/arcave/internal/model"
	"github.com/greenmaskio/arcave/internal/provider/compose/internal/service/servicevolume"
)

const testComposeProject = model.DockerComposeProjectName("demo")

var (
	errDaemon  = errors.New("daemon unreachable")
	testRunner = Runner{
		ArcaveProject: "demo-arcave",
		Session:       baselineSession,
		Host:          "laptop",
		PID:           42,
		ArcaveVersion: "v0.1.0",
	}
	// testTiming refuses a held lock at the first look and renews never within a test.
	testTiming = Timing{
		TTL:   30 * time.Second,
		Stale: 15 * time.Second,
		Renew: time.Hour,
		Poll:  time.Millisecond,
	}
	testAcquiredAt = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
)

// newOtherVolume is a volume of another claim on testComposeProject, created at createdAt.
func newOtherVolume(name, claim, createdAt string) func() servicevolume.Volume {
	return func() servicevolume.Volume {
		return servicevolume.Volume{
			Name: name,
			Labels: lockVolume{
				ComposeProject: testComposeProject,
				Claim:          claim,
				Holder: model.ComposeProjectLockHolder{
					Operation:     model.ComposeProjectLockOperationRollback,
					Host:          "desktop",
					PID:           7,
					ArcaveProject: "other-arcave",
					Session:       baselineSession,
					AcquiredAt:    testAcquiredAt,
				},
			}.Labels(),
			CreatedAt: createdAt,
		}
	}
}

// own is the claimant's i-th volume, listed created at createdAt.
func (c *claimant) own(i int, createdAt string) func() servicevolume.Volume {
	return func() servicevolume.Volume { return c.volume(i, createdAt) }
}

// named matches the claimant's i-th volume by name.
func (c *claimant) named(i int) any {
	return mock.MatchedBy(func(name string) bool { return name == c.name(i) })
}

func TestLocker_Lock(t *testing.T) {
	const (
		at     = "2026-12-02T10:00:00Z"
		later  = "2026-12-02T10:00:31Z"
		within = "2026-12-02T10:00:30Z"
	)
	tests := []struct {
		name string
		// arrange expects the calls of the Lock under test and its Unlock, in order.
		arrange func(api *mockLockVolumes, c *claimant)
		// wait is Timing.Wait: zero refuses a held lock at the first look.
		wait       time.Duration
		wantErr    error
		wantHolder *model.ComposeProjectLockHolder
	}{
		{
			name: "free: the claim's own volume alone",
			arrange: func(api *mockLockVolumes, c *claimant) {
				mock.InOrder(
					c.expectCreate(api, model.ComposeProjectLockOperationRollback, nil),
					api.On("List", mock.Anything).Return(listing(c.own(0, at)), nil).Once(),
					// Unlock
					api.On("List", mock.Anything).Return(listing(c.own(0, at)), nil).Once(),
					api.On("Remove", mock.Anything, c.named(0)).Return(nil).Once(),
				)
			},
		},
		{
			name: "held by a live claim past the wait: withdrawn, refused naming the holder",
			arrange: func(api *mockLockVolumes, c *claimant) {
				other := newOtherVolume("arcave-lock-demo-other", "other-claim", at)
				mock.InOrder(
					c.expectCreate(api, model.ComposeProjectLockOperationRollback, nil),
					api.On("List", mock.Anything).
						Return(listing(other, c.own(0, within)), nil).Once(),
					api.On("List", mock.Anything).Return(listing(c.own(0, within)), nil).Once(),
					api.On("Remove", mock.Anything, c.named(0)).Return(nil).Once(),
				)
			},
			wantErr: model.ErrComposeProjectLocked,
			wantHolder: &model.ComposeProjectLockHolder{
				Operation:     model.ComposeProjectLockOperationRollback,
				Host:          "desktop",
				PID:           7,
				ArcaveProject: "other-arcave",
				Session:       baselineSession,
				AcquiredAt:    testAcquiredAt,
			},
		},
		{
			name: "two claims see each other: this one withdraws, claims again and holds",
			wait: time.Hour,
			arrange: func(api *mockLockVolumes, c *claimant) {
				other := newOtherVolume("arcave-lock-demo-other", "other-claim", at)
				mock.InOrder(
					c.expectCreate(api, model.ComposeProjectLockOperationRollback, nil),
					api.On("List", mock.Anything).
						Return(listing(c.own(0, at), other), nil).Once(),
					api.On("List", mock.Anything).Return(listing(c.own(0, at)), nil).Once(),
					api.On("Remove", mock.Anything, c.named(0)).Return(nil).Once(),
					// The other withdrew too.
					c.expectCreate(api, model.ComposeProjectLockOperationRollback, nil),
					api.On("List", mock.Anything).Return(listing(c.own(1, at)), nil).Once(),
					// Unlock
					api.On("List", mock.Anything).Return(listing(c.own(1, at)), nil).Once(),
					api.On("Remove", mock.Anything, c.named(1)).Return(nil).Once(),
				)
			},
		},
		{
			name: "a claim older than the TTL by the daemon's clock is taken over",
			arrange: func(api *mockLockVolumes, c *claimant) {
				staleOld := newOtherVolume("arcave-lock-demo-old", "dead-claim", "2026-12-02T09:59:00Z")
				staleNewest := newOtherVolume("arcave-lock-demo-newest", "dead-claim", at)
				mock.InOrder(
					c.expectCreate(api, model.ComposeProjectLockOperationRollback, nil),
					api.On("List", mock.Anything).
						Return(listing(staleOld, c.own(0, later), staleNewest), nil).Once(),
					api.On("Remove", mock.Anything, "arcave-lock-demo-old").Return(nil).Once(),
					api.On("Remove", mock.Anything, "arcave-lock-demo-newest").Return(nil).Once(),
					api.On("List", mock.Anything).Return(listing(c.own(0, later)), nil).Once(),
					// Unlock
					api.On("List", mock.Anything).Return(listing(c.own(0, later)), nil).Once(),
					api.On("Remove", mock.Anything, c.named(0)).Return(nil).Once(),
				)
			},
		},
		{
			name: "a stale claim listed again after its takeover is waited for, not taken over again",
			arrange: func(api *mockLockVolumes, c *claimant) {
				stale := newOtherVolume("arcave-lock-demo-old", "dead-claim", at)
				mock.InOrder(
					c.expectCreate(api, model.ComposeProjectLockOperationRollback, nil),
					api.On("List", mock.Anything).
						Return(listing(stale, c.own(0, later)), nil).Once(),
					api.On("Remove", mock.Anything, "arcave-lock-demo-old").Return(nil).Once(),
					api.On("List", mock.Anything).
						Return(listing(stale, c.own(0, later)), nil).Once(),
					api.On("List", mock.Anything).Return(listing(c.own(0, later)), nil).Once(),
					api.On("Remove", mock.Anything, c.named(0)).Return(nil).Once(),
				)
			},
			wantErr: model.ErrComposeProjectLocked,
			wantHolder: &model.ComposeProjectLockHolder{
				Operation:     model.ComposeProjectLockOperationRollback,
				Host:          "desktop",
				PID:           7,
				ArcaveProject: "other-arcave",
				Session:       baselineSession,
				AcquiredAt:    testAcquiredAt,
			},
		},
		{
			name: "a claim exactly the TTL old is still live",
			arrange: func(api *mockLockVolumes, c *claimant) {
				other := newOtherVolume("arcave-lock-demo-other", "other-claim", at)
				mock.InOrder(
					c.expectCreate(api, model.ComposeProjectLockOperationRollback, nil),
					api.On("List", mock.Anything).
						Return(listing(other, c.own(0, within)), nil).Once(),
					api.On("List", mock.Anything).Return(listing(c.own(0, within)), nil).Once(),
					api.On("Remove", mock.Anything, c.named(0)).Return(nil).Once(),
				)
			},
			wantErr: model.ErrComposeProjectLocked,
		},
		{
			name: "a volume whose labels do not read: withdrawn, refused naming it",
			arrange: func(api *mockLockVolumes, c *claimant) {
				broken := func() servicevolume.Volume {
					v := newOtherVolume("arcave-lock-demo-broken", "other-claim", at)()
					delete(v.Labels, string(labelOperation))
					return v
				}
				mock.InOrder(
					c.expectCreate(api, model.ComposeProjectLockOperationRollback, nil),
					api.On("List", mock.Anything).
						Return(listing(c.own(0, at), broken), nil).Once(),
					api.On("List", mock.Anything).Return(listing(c.own(0, at)), nil).Once(),
					api.On("Remove", mock.Anything, c.named(0)).Return(nil).Once(),
				)
			},
			wantErr: errLabelBlank,
		},
		{
			name: "the claim's own volume not listed: withdrawn, refused",
			arrange: func(api *mockLockVolumes, c *claimant) {
				mock.InOrder(
					c.expectCreate(api, model.ComposeProjectLockOperationRollback, nil),
					api.On("List", mock.Anything).Return(listing(), nil).Once(),
					api.On("List", mock.Anything).Return(listing(), nil).Once(),
				)
			},
			wantErr: errOwnVolumeNotListed,
		},
		{
			name: "the volume cannot be created: the claim is withdrawn, in case the daemon made it",
			arrange: func(api *mockLockVolumes, c *claimant) {
				mock.InOrder(
					c.expectCreate(api, model.ComposeProjectLockOperationRollback, errDaemon),
					api.On("List", mock.Anything).Return(listing(c.own(0, at)), nil).Once(),
					api.On("Remove", mock.Anything, c.named(0)).Return(nil).Once(),
				)
			},
			wantErr: errDaemon,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			api := &mockLockVolumes{}
			c := &claimant{}
			tt.arrange(api, c)
			timing := testTiming
			timing.Wait = tt.wait
			locker := newTestLocker(api).SetTiming(timing)

			// Act
			lockCtx, grantedLock, err := locker.Lock(context.Background(), model.ComposeProjectLockOperationRollback)

			// Assert
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				assert.Nil(t, grantedLock)
				if tt.wantHolder != nil {
					lockedErr, ok := errors.AsType[*model.ComposeProjectLockedError](err)
					require.True(t, ok)
					assert.Equal(t, testComposeProject, lockedErr.ComposeProject)
					assert.Equal(t, *tt.wantHolder, lockedErr.Holder)
				}
				api.AssertExpectations(t)
				return
			}
			require.NoError(t, err)
			require.NoError(t, lockCtx.Err())
			require.NoError(t, grantedLock.Unlock(context.Background()))
			assert.ErrorIs(t, context.Cause(lockCtx), context.Canceled)
			api.AssertExpectations(t)
		})
	}
}

// A renewal that finds its volumes gone loses the lock: the workflow's context is cancelled with
// the cause, and Unlock removes nothing of another's.
func TestLocker_Lock_LostWhenItsVolumeIsRemoved(t *testing.T) {
	// Arrange
	const at = "2026-12-02T10:00:00Z"
	api := &mockLockVolumes{}
	c := &claimant{}
	mock.InOrder(
		c.expectCreate(api, model.ComposeProjectLockOperationDown, nil),
		api.On("List", mock.Anything).Return(listing(c.own(0, at)), nil).Once(),
		// The renewal finds none, and so does Unlock.
		api.On("List", mock.Anything).Return(listing(), nil).Twice(),
	)
	timing := testTiming
	timing.Renew = time.Millisecond
	locker := newTestLocker(api).SetTiming(timing)

	// Act
	lockCtx, grantedLock, err := locker.Lock(context.Background(), model.ComposeProjectLockOperationDown)
	require.NoError(t, err)
	<-lockCtx.Done()

	// Assert
	assert.ErrorIs(t, context.Cause(lockCtx), model.ErrComposeProjectLockLost)
	require.NoError(t, grantedLock.Unlock(context.Background()))
	api.AssertExpectations(t)
}

func TestGrantedLock_renew(t *testing.T) {
	const claimID = "019ae000-0000-7000-8000-000000000001"
	held := servicevolume.Volume{
		Name:      "arcave-lock-demo-held",
		Labels:    map[string]string{labelClaim.String(): claimID},
		CreatedAt: "2026-12-02T10:00:00Z",
	}
	tests := []struct {
		name    string
		stale   bool
		arrange func(api *mockLockVolumes, c *claimant)
		wantErr error
	}{
		{
			name: "a new volume first, then the older ones",
			arrange: func(api *mockLockVolumes, c *claimant) {
				mock.InOrder(
					api.On("List", mock.Anything).
						Return([]servicevolume.Volume{held}, nil).Once(),
					c.expectCreate(api, model.ComposeProjectLockOperationUp, nil),
					api.On("Remove", mock.Anything, held.Name).Return(nil).Once(),
				)
			},
		},
		{
			name: "an older volume that cannot be removed is left for the next renewal",
			arrange: func(api *mockLockVolumes, c *claimant) {
				mock.InOrder(
					api.On("List", mock.Anything).
						Return([]servicevolume.Volume{held}, nil).Once(),
					c.expectCreate(api, model.ComposeProjectLockOperationUp, nil),
					api.On("Remove", mock.Anything, held.Name).Return(errDaemon).Once(),
				)
			},
		},
		{
			name: "its volumes gone: lost",
			arrange: func(api *mockLockVolumes, c *claimant) {
				api.On("List", mock.Anything).Return([]servicevolume.Volume(nil), nil).Once()
			},
			wantErr: model.ErrComposeProjectLockLost,
		},
		{
			name: "the listing fails: retried on the next tick",
			arrange: func(api *mockLockVolumes, c *claimant) {
				api.On("List", mock.Anything).Return([]servicevolume.Volume(nil), errDaemon).Once()
			},
		},
		{
			name: "the creation fails: the held volume stays, retried on the next tick",
			arrange: func(api *mockLockVolumes, c *claimant) {
				mock.InOrder(
					api.On("List", mock.Anything).
						Return([]servicevolume.Volume{held}, nil).Once(),
					c.expectCreate(api, model.ComposeProjectLockOperationUp, errDaemon),
				)
			},
		},
		{
			name:    "renewed too long ago: lost, nothing read",
			stale:   true,
			arrange: func(*mockLockVolumes, *claimant) {},
			wantErr: model.ErrComposeProjectLockLost,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			api := &mockLockVolumes{}
			c := &claimant{}
			claim := lockVolume{
				ComposeProject: testComposeProject,
				Claim:          claimID,
				Holder: model.ComposeProjectLockHolder{
					Operation:     model.ComposeProjectLockOperationUp,
					Host:          testRunner.Host,
					PID:           testRunner.PID,
					ArcaveProject: testRunner.ArcaveProject,
					Session:       testRunner.Session,
					AcquiredAt:    testAcquiredAt,
				},
			}
			c.labels = claim.Labels()
			tt.arrange(api, c)
			timing := testTiming
			if tt.stale {
				timing.Stale = 0
			}
			grantedLock := &grantedLock{
				locker:    newTestLocker(api).SetTiming(timing),
				claim:     claim,
				renewedAt: newRenewal(),
			}

			// Act
			err := grantedLock.renew(context.Background())

			// Assert
			if tt.wantErr != nil {
				assert.ErrorIs(t, err, tt.wantErr)
			} else {
				assert.NoError(t, err)
			}
			api.AssertExpectations(t)
		})
	}
}

func TestParseLockVolume(t *testing.T) {
	valid := lockVolume{
		ComposeProject: testComposeProject,
		Claim:          "019ae000-0000-7000-8000-000000000001",
		Holder: model.ComposeProjectLockHolder{
			Operation:     model.ComposeProjectLockOperationGarbageCollect,
			Host:          "laptop",
			PID:           42,
			ArcaveVersion: "v0.1.0",
			ArcaveProject: "demo-arcave",
			Session:       baselineSession,
			AcquiredAt:    testAcquiredAt,
		},
	}
	tests := []struct {
		name    string
		drop    string
		set     map[string]string
		wantErr string
	}{
		{name: "every label reads back"},
		{name: "a blank host reads", drop: string(labelHost)},
		{name: "a blank session reads as none", drop: string(labelSession)},
		{name: "no claim", drop: string(labelClaim), wantErr: string(labelClaim)},
		{name: "no operation", drop: string(labelOperation), wantErr: string(labelOperation)},
		{name: "a pid that is no number", set: map[string]string{string(labelPID): "x"}, wantErr: string(labelPID)},
		{name: "a session that is no id", set: map[string]string{string(labelSession): "x"}, wantErr: string(labelSession)},
		{name: "no acquired-at", drop: string(labelAcquiredAt), wantErr: string(labelAcquiredAt)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			labels := valid.Labels()
			delete(labels, tt.drop)
			for k, v := range tt.set {
				labels[k] = v
			}

			// Act
			parsed, err := parseLockVolume(labels)

			// Assert
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
			want := valid
			switch tt.drop {
			case string(labelHost):
				want.Holder.Host = ""
			case string(labelSession):
				want.Holder.Session = model.SessionID{}
			}
			assert.Equal(t, want, parsed)
		})
	}
}

// baselineSession is the default session, as the first savepoint create records it.
var baselineSession = model.SessionID(uuid.MustParse("019b1e00-0000-7000-8000-000000000001"))

// A down before the default session is created holds the lock with no session: it labels none and
// reads back as none.
func TestLockVolume_Labels_NoSession(t *testing.T) {
	// Arrange
	volume := lockVolume{
		ComposeProject: testComposeProject,
		Claim:          "019ae000-0000-7000-8000-000000000001",
		Holder: model.ComposeProjectLockHolder{
			Operation:     model.ComposeProjectLockOperationGarbageCollect,
			Host:          "laptop",
			PID:           42,
			ArcaveVersion: "v0.1.0",
			ArcaveProject: "demo-arcave",
			AcquiredAt:    testAcquiredAt,
		},
	}

	// Act
	labels := volume.Labels()
	parsed, err := parseLockVolume(labels)

	// Assert
	require.NoError(t, err)
	assert.Empty(t, labels[string(labelSession)])
	assert.Equal(t, volume, parsed)
}

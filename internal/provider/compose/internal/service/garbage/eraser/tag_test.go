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

package eraser

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/greenmaskio/arcave/internal/model"
	composemodel "github.com/greenmaskio/arcave/internal/provider/compose/internal/model"
	"github.com/greenmaskio/arcave/internal/provider/compose/internal/service/garbage/gctest"
	"github.com/greenmaskio/arcave/internal/utils"
)

// Each compose project's tags go under its own lock on the daemon, one compose project at a time,
// the tags and containers read again under it: a tag a rollback loaded back since the finding, or
// one a container took, stays.
func TestTagEraser_Erase(t *testing.T) {
	const (
		demo = model.DockerComposeProjectName("demo")
		api  = model.DockerComposeProjectName("api")
	)
	var (
		refA   = gctest.RestoredLayerRef("arcave/demo-db-1-postgres-16", "019e843e-1650-7000-8000-000000000001")
		refB   = gctest.RestoredLayerRef("arcave/demo-db-1-postgres-16", "019e843e-1650-7000-8000-000000000002")
		refC   = gctest.RestoredLayerRef("arcave/api-web-1-nginx-1", "019e843e-1650-7000-8000-000000000003")
		imageA = composemodel.TaggedImage{Ref: refA, ImageID: gctest.Digest("a"), Origin: composemodel.LayerOrigin{ArcaveProject: "app", ComposeProject: demo}}
		imageB = composemodel.TaggedImage{Ref: refB, ImageID: gctest.Digest("b"), Origin: composemodel.LayerOrigin{ArcaveProject: "app", ComposeProject: demo}}
		imageC = composemodel.TaggedImage{Ref: refC, ImageID: gctest.Digest("c"), Origin: composemodel.LayerOrigin{ArcaveProject: "app", ComposeProject: api}}
		all    = []composemodel.TaggedImage{imageA, imageB, imageC}
		ops    = []model.GarbageOp{
			{Action: composemodel.GarbageActionUntag, Target: string(refA)},
			{Action: composemodel.GarbageActionUntag, Target: string(refB)},
			{Action: composemodel.GarbageActionUntag, Target: string(refC)},
		}
		errDaemon = errors.New("daemon unreachable")
		lockedErr = &model.ComposeProjectLockedError{
			ComposeProject: demo,
			Holder:         model.ComposeProjectLockHolder{Operation: model.ComposeProjectLockOperationRollback, Host: "desktop", PID: 7},
		}
	)

	// fixture is what one case's daemon and locker answer.
	type fixture struct {
		daemon    *mockTagDaemon
		locker    *mockComposeProjectLocker
		demoLock  *mockGrantedComposeProjectLock
		apiLock   *mockGrantedComposeProjectLock
		listing   func(tagged []composemodel.TaggedImage, containers []composemodel.ContainerImage) []*mock.Call
		lock      func(composeProject model.DockerComposeProjectName, granted *mockGrantedComposeProjectLock) *mock.Call
		remove    func(granted *mockGrantedComposeProjectLock, ref model.ImageRef) []*mock.Call
		firstList func(tagged []composemodel.TaggedImage, err error) *mock.Call
	}
	newFixture := func() fixture {
		f := fixture{
			daemon:   &mockTagDaemon{},
			locker:   &mockComposeProjectLocker{},
			demoLock: &mockGrantedComposeProjectLock{},
			apiLock:  &mockGrantedComposeProjectLock{},
		}
		f.firstList = func(tagged []composemodel.TaggedImage, err error) *mock.Call {
			return f.daemon.On("ListLayerImages", mock.Anything).Return(tagged, err).Once()
		}
		f.listing = func(tagged []composemodel.TaggedImage, containers []composemodel.ContainerImage) []*mock.Call {
			return []*mock.Call{
				f.daemon.On("ListLayerImages", mock.Anything).Return(tagged, nil).Once(),
				f.daemon.On("ListContainerImages", mock.Anything).Return(containers, nil).Once(),
			}
		}
		f.lock = func(composeProject model.DockerComposeProjectName, granted *mockGrantedComposeProjectLock) *mock.Call {
			return f.locker.On("Lock", mock.Anything, composeProject, model.ComposeProjectLockOperationGarbageCollect).
				Return(granted, nil).Once()
		}
		f.remove = func(granted *mockGrantedComposeProjectLock, ref model.ImageRef) []*mock.Call {
			return []*mock.Call{
				f.daemon.On("RemoveImageRef", mock.Anything, ref).Return(nil).Once(),
			}
		}
		return f
	}

	tests := []struct {
		name    string
		arrange func(f fixture) []*mock.Call
		want    model.GarbageDeletion
	}{
		{
			name: "each compose project's tags under its own lock, one after the other",
			arrange: func(f fixture) []*mock.Call {
				calls := []*mock.Call{f.firstList(all, nil), f.lock(demo, f.demoLock)}
				calls = append(calls, f.listing(all, nil)...)
				calls = append(calls, f.remove(f.demoLock, refA)...)
				calls = append(calls, f.remove(f.demoLock, refB)...)
				calls = append(calls, f.demoLock.On("Unlock", mock.Anything).Return(nil).Once(), f.lock(api, f.apiLock))
				calls = append(calls, f.listing(all, nil)...)
				calls = append(calls, f.remove(f.apiLock, refC)...)
				return append(calls, f.apiLock.On("Unlock", mock.Anything).Return(nil).Once())
			},
			want: model.GarbageDeletion{Deleted: []model.GarbageDeleted{{Target: string(refA)}, {Target: string(refB)}, {Target: string(refC)}}},
		},
		{
			name: "a tag a container took since the finding stays",
			arrange: func(f fixture) []*mock.Call {
				// A rollback loaded refA's image back and created a container from it.
				containers := []composemodel.ContainerImage{{ContainerID: "c1", Ref: "sha256:x", ImageID: imageA.ImageID}}
				calls := []*mock.Call{f.firstList(all, nil), f.lock(demo, f.demoLock)}
				calls = append(calls, f.listing(all, containers)...)
				calls = append(calls, f.remove(f.demoLock, refB)...)
				calls = append(calls, f.demoLock.On("Unlock", mock.Anything).Return(nil).Once(), f.lock(api, f.apiLock))
				calls = append(calls, f.listing(all, containers)...)
				calls = append(calls, f.remove(f.apiLock, refC)...)
				return append(calls, f.apiLock.On("Unlock", mock.Anything).Return(nil).Once())
			},
			want: model.GarbageDeletion{
				Deleted: []model.GarbageDeleted{{Target: string(refB)}, {Target: string(refC)}},
				Failed:  []model.GarbageDeleteFailure{{Target: string(refA), Error: errTagInUse.Error()}},
			},
		},
		{
			name: "a compose project locked past the wait fails its tags; the next goes on",
			arrange: func(f fixture) []*mock.Call {
				calls := []*mock.Call{
					f.firstList(all, nil),
					f.locker.On("Lock", mock.Anything, demo, model.ComposeProjectLockOperationGarbageCollect).
						Return(nil, lockedErr).Once(),
					f.lock(api, f.apiLock),
				}
				calls = append(calls, f.listing(all, nil)...)
				calls = append(calls, f.remove(f.apiLock, refC)...)
				return append(calls, f.apiLock.On("Unlock", mock.Anything).Return(nil).Once())
			},
			want: model.GarbageDeletion{
				Deleted: []model.GarbageDeleted{{Target: string(refC)}},
				Failed: []model.GarbageDeleteFailure{
					{Target: string(refA), Error: "lock compose project demo on the daemon: " + lockedErr.Error()},
					{Target: string(refB), Error: "lock compose project demo on the daemon: " + lockedErr.Error()},
				},
			},
		},
		{
			name: "a tag gone since the finding frees nothing, under no lock",
			arrange: func(f fixture) []*mock.Call {
				calls := []*mock.Call{f.firstList([]composemodel.TaggedImage{imageB}, nil), f.lock(demo, f.demoLock)}
				calls = append(calls, f.listing([]composemodel.TaggedImage{imageB}, nil)...)
				calls = append(calls, f.remove(f.demoLock, refB)...)
				return append(calls, f.demoLock.On("Unlock", mock.Anything).Return(nil).Once())
			},
			// The tags no longer there come first: the first op is one.
			want: model.GarbageDeletion{Deleted: []model.GarbageDeleted{
				{Target: string(refA), Bytes: utils.New(int64(0))},
				{Target: string(refC), Bytes: utils.New(int64(0))},
				{Target: string(refB)},
			}},
		},
		{
			name: "the tags cannot be listed: every op fails",
			arrange: func(f fixture) []*mock.Call {
				return []*mock.Call{f.firstList(nil, errDaemon)}
			},
			want: model.GarbageDeletion{Failed: []model.GarbageDeleteFailure{
				{Target: string(refA), Error: "listing the layer tags: " + errDaemon.Error()},
				{Target: string(refB), Error: "listing the layer tags: " + errDaemon.Error()},
				{Target: string(refC), Error: "listing the layer tags: " + errDaemon.Error()},
			}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			f := newFixture()
			mock.InOrder(tt.arrange(f)...)

			// Act
			got := NewTagEraser(f.daemon, f.locker.lockerOf).Erase(context.Background(), ops)

			// Assert
			assert.Equal(t, tt.want, got)
			f.daemon.AssertExpectations(t)
			f.locker.AssertExpectations(t)
			f.demoLock.AssertExpectations(t)
			f.apiLock.AssertExpectations(t)
		})
	}
}

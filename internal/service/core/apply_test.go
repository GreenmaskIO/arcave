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

package core

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/greenmaskio/arcave/internal/model"
)

func TestService_putFirstInflightMarker_InterruptedCaller(t *testing.T) {
	// Arrange
	target := model.NewSavepointID()
	safety := model.NewSavepointID()
	inflight := &mockInflight{}
	inflight.On("Put",
		mock.MatchedBy(func(ctx context.Context) bool { return ctx.Err() == nil }),
		isInflightMarkerOf(target, model.InflightRecreating, safety),
	).Return(nil).Once()
	svc := New(Deps{
		Sessions: defaultSessions{},
		Inflight: inflight, Head: &fakeHead{},
		Session:        defaultSessionID,
		ComposeProject: demoProject,
	})
	ctx, cancel := context.WithCancel(newLockTestContext())
	cancel()

	// Act
	err := svc.putFirstInflightMarker(ctx, model.InflightRecreating, target, safety)

	// Assert
	assert.NoError(t, err)
	inflight.AssertExpectations(t)
}

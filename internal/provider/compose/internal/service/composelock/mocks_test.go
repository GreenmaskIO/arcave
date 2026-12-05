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
	"sync"

	"github.com/stretchr/testify/mock"

	"github.com/greenmaskio/arcave/internal/model"
	"github.com/greenmaskio/arcave/internal/provider/compose/internal/service/servicevolume"
)

type mockLockVolumes struct{ mock.Mock }

// Create answers a name, or what a func() string returns when it is called; none on an error.
func (m *mockLockVolumes) Create(ctx context.Context, labels map[string]string) (string, error) {
	args := m.Called(ctx, labels)
	if err := args.Error(1); err != nil {
		return "", err
	}
	if name, ok := args.Get(0).(func() string); ok {
		return name(), nil
	}
	return args.String(0), nil
}

// List answers the volumes, or what a func() []servicevolume.Volume returns when it is called.
func (m *mockLockVolumes) List(ctx context.Context) ([]servicevolume.Volume, error) {
	args := m.Called(ctx)
	if listed, ok := args.Get(0).(func() []servicevolume.Volume); ok {
		return listed(), args.Error(1)
	}
	volumes, _ := args.Get(0).([]servicevolume.Volume)
	return volumes, args.Error(1)
}

func (m *mockLockVolumes) Remove(ctx context.Context, name string) error {
	return m.Called(ctx, name).Error(0)
}

// newTestLocker is the Locker of testComposeProject over volumes, held by testRunner.
func newTestLocker(volumes *mockLockVolumes) *Locker {
	return newLocker(volumes, testComposeProject, testRunner)
}

// claimant records what the Locker under test creates: its claim's labels and each volume's name,
// in order.
type claimant struct {
	mu     sync.Mutex
	labels map[string]string
	names  []string
}

// expectCreate expects one creation of a lock volume of testComposeProject for operation, held by
// testRunner under the claim's one id, answered with err, and records it under a name of its own.
func (c *claimant) expectCreate(api *mockLockVolumes, operation model.ComposeProjectLockOperation, err error) *mock.Call {
	return api.On("Create", mock.Anything, mock.MatchedBy(func(labels map[string]string) bool {
		parsed, err := parseLockVolume(labels)
		if err != nil ||
			parsed.ComposeProject != testComposeProject ||
			parsed.Holder.Operation != operation ||
			parsed.Holder.Host != testRunner.Host ||
			parsed.Holder.PID != testRunner.PID ||
			parsed.Holder.ArcaveProject != testRunner.ArcaveProject ||
			parsed.Holder.Session != testRunner.Session {
			return false
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.labels == nil || c.labels[string(labelClaim)] == parsed.Claim
	})).Return(func() string { return c.name(-1) }, err).Once().Run(func(args mock.Arguments) {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.labels = args.Get(1).(map[string]string)
		c.names = append(c.names, fmt.Sprintf("arcave-lock-demo-%d", len(c.names)))
	})
}

// name is the i-th volume the claimant created, the last for a negative i.
func (c *claimant) name(i int) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if i < 0 {
		i = len(c.names) - 1
	}
	return c.names[i]
}

// volume is the i-th volume the claimant created, as the daemon lists it created at createdAt.
func (c *claimant) volume(i int, createdAt string) servicevolume.Volume {
	c.mu.Lock()
	defer c.mu.Unlock()
	return servicevolume.Volume{
		Name:      c.names[i],
		Labels:    c.labels,
		CreatedAt: createdAt,
	}
}

// listing is the volumes the daemon lists, read when the listing is made.
func listing(volumes ...func() servicevolume.Volume) func() []servicevolume.Volume {
	return func() []servicevolume.Volume {
		var items []servicevolume.Volume
		for _, v := range volumes {
			items = append(items, v())
		}
		return items
	}
}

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

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/greenmaskio/arcave/internal/model"
)

// The provider's garbage vocabulary, as a fake provider spells it.
const (
	dataKindSavepointData  model.GarbageDataKind = "savepoint-data"
	dataKindImageLayers    model.GarbageDataKind = "image-layers"
	dataKindUpstreamImages model.GarbageDataKind = "upstream-images"
	actionDeleteObject     model.GarbageAction   = "delete-object"
	reasonUnreferenced     model.GarbageReason   = "unreferenced"
)

// fakeGarbageStat is a provider's stat with nothing of its own beside the findings.
type fakeGarbageStat struct{ model.GarbageFindings }

func TestGCHandler_GarbageCollect(t *testing.T) {
	req := model.GarbageCollectRequest{DryRun: true, DataKinds: []model.GarbageDataKind{dataKindUpstreamImages}}
	res := model.GarbageCollectResult{DryRun: true, Session: defaultSessionID}
	deleted := model.GarbageCollectResult{Session: defaultSessionID, Reports: []model.GarbageReport{{
		DataKind: dataKindSavepointData,
		Deletion: &model.GarbageDeletion{NotRun: 1},
	}}}
	svcErr := errors.New("store unreachable")

	tests := []struct {
		name        string
		res         *model.GarbageCollectResult
		svcErr      error
		wantErr     error
		wantPrinted []any
	}{
		{name: "prints the report", wantPrinted: []any{res}},
		{
			name: "a partial gc prints the report and still fails", svcErr: model.ErrGarbageCollectPartial,
			wantErr: model.ErrGarbageCollectPartial, wantPrinted: []any{res},
		},
		{name: "any other error prints nothing", svcErr: svcErr, wantErr: svcErr},
		{
			name: "a lock lost midway through deleting prints what was deleted and still fails",
			res:  &deleted, svcErr: &model.GarbageCollectInterruptedError{Cause: model.ErrSessionLockLost}, wantErr: model.ErrSessionLockLost, wantPrinted: []any{deleted},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Arrange
			printer := &capturePrinter{}
			printer.On("Print", mock.Anything).Return(nil).Maybe()
			svc := &mockService{}
			result := res
			if tt.res != nil {
				result = *tt.res
			}
			svc.On("GarbageCollect", mock.Anything, req).Return(result, tt.svcErr).Once()

			// Act
			err := NewGCHandler(svc, printer).GarbageCollect(context.Background(), req)

			// Assert
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tt.wantPrinted, printer.printed())
			svc.AssertExpectations(t)
		})
	}
}

// The gc tool's output schema must accept every kind's detail — it is an interface, and the SDK
// validates each result against the schema inferred for it — and a deletion.
func TestGCOutputSchema_AcceptsADetail(t *testing.T) {
	// Arrange
	resolved, err := newOutputSchema[model.GarbageCollectResult]().Resolve(nil)
	require.NoError(t, err)
	size := int64(3)
	result := model.GarbageCollectResult{Session: defaultSessionID, Reports: []model.GarbageReport{{
		DataKind: dataKindImageLayers, ComposeProject: "demo", Summary: model.GarbageSummary{Found: 1, Bytes: &size},
		Detail: fakeGarbageStat{GarbageFindings: model.GarbageFindings{Ops: []model.GarbageOp{{
			Action: actionDeleteObject, Target: "shared/oci/blobs/sha256/ab", Bytes: &size,
			Reason: reasonUnreferenced, LastModified: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
		}}}},
		Deletion: &model.GarbageDeletion{
			Deleted: []model.GarbageDeleted{{Target: "shared/oci/blobs/sha256/ab", Bytes: &size}},
			Failed:  []model.GarbageDeleteFailure{{Target: "shared/oci/blobs/sha256/cd", Error: "access denied"}},
		},
	}}, Total: model.GarbageTotal{Found: 1, Deleted: 1, DeleteFailed: 1, FreedBytes: &size}}
	data, err := json.Marshal(result)
	require.NoError(t, err)
	var instance map[string]any
	require.NoError(t, json.Unmarshal(data, &instance))

	// Act
	err = resolved.Validate(instance)

	// Assert
	require.NoError(t, err)
}

// defaultSessionID is the default session, as the first savepoint create records it.
var defaultSessionID = model.SessionID(uuid.MustParse("019b1e00-0000-7000-8000-000000000001"))

// defaultSessionRecord is defaultSessionID's record.
var defaultSessionRecord = model.Session{
	ID:   defaultSessionID,
	Name: model.DefaultSessionName,
}

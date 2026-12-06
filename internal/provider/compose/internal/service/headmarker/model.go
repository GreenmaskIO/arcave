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

package headmarker

import (
	"errors"
	"fmt"
	"time"

	"github.com/greenmaskio/arcave/internal/model"
	composemodel "github.com/greenmaskio/arcave/internal/provider/compose/internal/model"
	"github.com/greenmaskio/arcave/internal/provider/compose/internal/service/servicevolume"
)

// kindName is the marker's segment of its volumes' names and labels.
const kindName = "head"

// kind is the service volume a head marker is kept in.
var kind = servicevolume.Kind{
	Name: kindName,
	Noun: "head marker",
}

// labelPrefix opens every label of a head marker's volume.
const labelPrefix = composemodel.SystemLabelPrefix + kindName + "."

// The labels of a head marker's volume: whose it is, and the marker spelled out.
const (
	labelArcaveProject  composemodel.SystemLabel = labelPrefix + "arcave-project"
	labelComposeProject composemodel.SystemLabel = labelPrefix + "compose-project"
	labelSessionID      composemodel.SystemLabel = labelPrefix + "session-id"
	labelSessionName    composemodel.SystemLabel = labelPrefix + "session-name"
	labelSavepointID    composemodel.SystemLabel = labelPrefix + "savepoint-id"
	labelSavepointName  composemodel.SystemLabel = labelPrefix + "savepoint-name"
	labelOperation      composemodel.SystemLabel = labelPrefix + "operation"
	labelSafety         composemodel.SystemLabel = labelPrefix + "safety"
	labelAt             composemodel.SystemLabel = labelPrefix + "at"
	// labelDescription says what the volume is to whoever finds it on the daemon.
	labelDescription composemodel.SystemLabel = labelPrefix + "description"
)

var errLabelBlank = errors.New("blank")

// newLabels spells marker out as its volume's labels.
func newLabels(marker model.HeadMarker) map[string]string {
	return map[string]string{
		string(labelArcaveProject):  marker.ArcaveProject.String(),
		string(labelComposeProject): marker.ComposeProject.String(),
		string(labelSessionID):      marker.Session.ID.String(),
		string(labelSessionName):    marker.Session.Name,
		string(labelSavepointID):    marker.Savepoint.ID.String(),
		string(labelSavepointName):  marker.Savepoint.Name,
		string(labelOperation):      string(marker.Operation),
		string(labelSafety):         marker.Safety.String(),
		string(labelAt):             marker.At.UTC().Format(time.RFC3339Nano),
		string(labelDescription): fmt.Sprintf("arcave service volume, holds no data: it records the "+
			"savepoint compose project %s stands at. Removing it loses no data and breaks no rollback; "+
			"the next savepoint is only recorded without its parent.", marker.ComposeProject),
	}
}

// parseLabels reads the marker a volume's labels spell out; the names, the safety snapshot and the
// description may be blank.
func parseLabels(labels map[string]string) (model.HeadMarker, error) {
	get := func(key composemodel.SystemLabel) string { return labels[string(key)] }
	var (
		arcaveProject  = model.ArcaveProjectName(get(labelArcaveProject))
		composeProject = model.DockerComposeProjectName(get(labelComposeProject))
		savepoint      = model.SavepointID(get(labelSavepointID))
		operation      = model.HeadOperation(get(labelOperation))
		safety         = model.SavepointID(get(labelSafety))
		session        model.SessionID
		at             time.Time
		err            error
	)
	if err = arcaveProject.Validate(); err != nil {
		return model.HeadMarker{}, newLabelError(labelArcaveProject, err)
	}
	if composeProject == "" {
		return model.HeadMarker{}, newLabelError(labelComposeProject, errLabelBlank)
	}
	if session, err = model.ParseSessionID(get(labelSessionID)); err != nil {
		return model.HeadMarker{}, newLabelError(labelSessionID, err)
	}
	if err = savepoint.Validate(); err != nil {
		return model.HeadMarker{}, newLabelError(labelSavepointID, err)
	}
	if err = validateOperation(operation); err != nil {
		return model.HeadMarker{}, newLabelError(labelOperation, err)
	}
	if safety != "" {
		if err = safety.Validate(); err != nil {
			return model.HeadMarker{}, newLabelError(labelSafety, err)
		}
	}
	if at, err = parseLabelTime(get(labelAt)); err != nil {
		return model.HeadMarker{}, newLabelError(labelAt, err)
	}
	return model.HeadMarker{
		ArcaveProject:  arcaveProject,
		ComposeProject: composeProject,
		Session: model.SessionRef{
			ID:   session,
			Name: get(labelSessionName),
		},
		Savepoint: model.SavepointRef{
			ID:   savepoint,
			Name: get(labelSavepointName),
		},
		Operation: operation,
		Safety:    safety,
		At:        at,
	}, nil
}

// validateOperation refuses an operation no workflow writes.
func validateOperation(operation model.HeadOperation) error {
	switch operation {
	case model.HeadOperationCreate, model.HeadOperationRollback, model.HeadOperationUp, model.HeadOperationRevert:
		return nil
	case "":
		return errLabelBlank
	default:
		return fmt.Errorf("unknown operation %q", operation)
	}
}

func parseLabelTime(value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, errLabelBlank
	}
	return time.Parse(time.RFC3339Nano, value)
}

func newLabelError(key composemodel.SystemLabel, err error) error {
	return fmt.Errorf("%s: %w", key, err)
}

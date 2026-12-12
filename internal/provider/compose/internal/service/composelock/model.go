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
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/greenmaskio/arcave/internal/model"
	composemodel "github.com/greenmaskio/arcave/internal/provider/compose/internal/model"
	"github.com/greenmaskio/arcave/internal/provider/compose/internal/service/servicevolume"
)

// kindName is the lock's segment of its volumes' names and labels.
const kindName = "lock"

// kind is the service volume a lock claim is kept in.
var kind = servicevolume.Kind{
	Name: kindName,
	Noun: "compose project lock",
}

// labelPrefix opens every label of a lock volume.
const labelPrefix = composemodel.SystemLabelPrefix + kindName + "."

// The labels of a lock volume: the compose project it is looked up by, the claim it belongs to,
// and its holder spelled out.
const (
	labelComposeProject composemodel.SystemLabel = labelPrefix + "compose-project"
	labelClaim          composemodel.SystemLabel = labelPrefix + "claim"
	labelOperation      composemodel.SystemLabel = labelPrefix + "operation"
	labelHost           composemodel.SystemLabel = labelPrefix + "host"
	labelPID            composemodel.SystemLabel = labelPrefix + "pid"
	labelArcaveVersion  composemodel.SystemLabel = labelPrefix + "arcave-version"
	labelArcaveProject  composemodel.SystemLabel = labelPrefix + "arcave-project"
	labelSession        composemodel.SystemLabel = labelPrefix + "session"
	labelAcquiredAt     composemodel.SystemLabel = labelPrefix + "acquired-at"
	// labelDescription says what the volume is to whoever finds it on the daemon.
	labelDescription composemodel.SystemLabel = labelPrefix + "description"
)

var errLabelBlank = errors.New("blank")

// lockVolume is one claim on a compose project's lock as a volume's labels spell it.
type lockVolume struct {
	ComposeProject model.DockerComposeProjectName
	// Claim is one holding of the lock, kept by every volume its renewals create.
	Claim  string
	Holder model.ComposeProjectLockHolder
}

// Labels spells the claim out as its volume's labels; a holder in no session leaves its label blank.
func (m lockVolume) Labels() map[string]string {
	session := ""
	if !m.Holder.Session.IsNil() {
		session = m.Holder.Session.String()
	}
	return map[string]string{
		string(labelComposeProject): m.ComposeProject.String(),
		string(labelClaim):          m.Claim,
		string(labelOperation):      string(m.Holder.Operation),
		string(labelHost):           m.Holder.Host,
		string(labelPID):            strconv.Itoa(m.Holder.PID),
		string(labelArcaveVersion):  m.Holder.ArcaveVersion,
		string(labelArcaveProject):  m.Holder.ArcaveProject.String(),
		string(labelSession):        session,
		string(labelAcquiredAt):     m.Holder.AcquiredAt.UTC().Format(time.RFC3339Nano),
		string(labelDescription): fmt.Sprintf("arcave service volume, holds no data: it locks compose "+
			"project %s on this daemon while an arcave command works on it. Removing it interrupts that command.",
			m.ComposeProject),
	}
}

// parseLockVolume reads the claim a volume's labels spell out; the host, the arcave version and
// the session (a down's before the default session exists) may be blank, every other is required.
func parseLockVolume(labels map[string]string) (lockVolume, error) {
	get := func(key composemodel.SystemLabel) string { return labels[string(key)] }
	var (
		composeProject = model.DockerComposeProjectName(get(labelComposeProject))
		claim          = get(labelClaim)
		operation      = model.ComposeProjectLockOperation(get(labelOperation))
		arcaveProject  = model.ArcaveProjectName(get(labelArcaveProject))
		pid            int
		session        model.SessionID
		acquiredAt     time.Time
		err            error
	)
	if composeProject == "" {
		return lockVolume{}, newLabelError(labelComposeProject, errLabelBlank)
	}
	if claim == "" {
		return lockVolume{}, newLabelError(labelClaim, errLabelBlank)
	}
	if operation == "" {
		return lockVolume{}, newLabelError(labelOperation, errLabelBlank)
	}
	if pid, err = strconv.Atoi(get(labelPID)); err != nil {
		return lockVolume{}, newLabelError(labelPID, err)
	}
	if err = arcaveProject.Validate(); err != nil {
		return lockVolume{}, newLabelError(labelArcaveProject, err)
	}
	if value := get(labelSession); value != "" {
		if session, err = model.ParseSessionID(value); err != nil {
			return lockVolume{}, newLabelError(labelSession, err)
		}
	}
	if acquiredAt, err = parseTime(get(labelAcquiredAt)); err != nil {
		return lockVolume{}, newLabelError(labelAcquiredAt, err)
	}
	return lockVolume{
		ComposeProject: composeProject,
		Claim:          claim,
		Holder: model.ComposeProjectLockHolder{
			Operation:     operation,
			Host:          get(labelHost),
			PID:           pid,
			ArcaveVersion: get(labelArcaveVersion),
			ArcaveProject: arcaveProject,
			Session:       session,
			AcquiredAt:    acquiredAt,
		},
	}, nil
}

// parseTime reads a label's time.
func parseTime(value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, errLabelBlank
	}
	return time.Parse(time.RFC3339Nano, value)
}

func newLabelError(key composemodel.SystemLabel, err error) error {
	return fmt.Errorf("%s: %w", key, err)
}

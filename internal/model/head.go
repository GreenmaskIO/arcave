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

package model

import "time"

// HeadOperation is what brought a compose project to the savepoint its head marker names.
type HeadOperation string

const (
	HeadOperationCreate   HeadOperation = "create"
	HeadOperationRollback HeadOperation = "rollback"
	HeadOperationUp       HeadOperation = "up"
	HeadOperationRevert   HeadOperation = "revert"
)

// HeadMarker says which savepoint a compose project's environment stands at: the one last taken
// of it or built into it. It is written over a consistent environment only.
type HeadMarker struct {
	// ArcaveProject is the arcave project whose store holds Session.
	ArcaveProject  ArcaveProjectName        `json:"arcave_project"`
	ComposeProject DockerComposeProjectName `json:"compose_project"`
	Session        SessionRef               `json:"session"`
	Savepoint      SavepointRef             `json:"savepoint"`
	Operation      HeadOperation            `json:"operation"`
	// Safety is the safety snapshot of the rollback that wrote the marker; empty for none.
	Safety SavepointID `json:"safety_snapshot,omitempty"`
	At     time.Time   `json:"at"`
}

// SavepointParent names the savepoint an environment stood at when another was taken of it, as
// both were named then: either may since have been removed.
type SavepointParent struct {
	Session SessionRef  `json:"session"`
	ID      SavepointID `json:"id"`
	Name    string      `json:"name"`
}

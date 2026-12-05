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
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/greenmaskio/arcave/internal/model"
)

const referenceDir = "../../docs/reference"

var (
	// mcpForeignContractLink is a link an MCP tool page must not take its contract from.
	mcpForeignContractLink = regexp.MustCompile(`\]\(\.\./(cli/[^)]*|output\.md#[^)]*)\)`)
	// commandSectionLink is a link to a per-command section of output.md, which no page may take.
	commandSectionLink = regexp.MustCompile(`\(\.\./output\.md#(rollback|up|down|status|what-each-command-prints)\)`)
)

// docsSchema is the part of a JSON schema the reference tables mirror.
type docsSchema struct {
	Properties map[string]json.RawMessage `json:"properties"`
	Required   []string                   `json:"required"`
}

func TestMCPHandler_Server_ToolPagesMatchSchemas(t *testing.T) {
	// Arrange
	tools := listDocumentedTools(t)

	for _, tool := range tools {
		t.Run(tool.Name, func(t *testing.T) {
			page, level := readToolSection(t, tool.Name)
			input := toDocsSchema(t, tool.InputSchema)
			output := toDocsSchema(t, tool.OutputSchema)

			// Act
			args := readTableRows(t, findSection(t, page, level, "Arguments"), "| Argument | Type | Required |")
			fields := readTableRows(t, findSection(t, page, level, "Result"), "| Field | Type | Meaning |")

			// Assert
			assert.ElementsMatch(t, sortedKeys(input.Properties), topLevelNames(args), "the Arguments table lists the input schema")
			for _, row := range args {
				wantRequired := "no"
				if slices.Contains(input.Required, row.name) {
					wantRequired = "yes"
				}
				assert.Equal(t, wantRequired, row.cells[2], "Required of %s", row.name)
			}
			assert.ElementsMatch(t, sortedKeys(output.Properties), topLevelNames(fields), "the Result table lists the output schema")
		})
	}
}

func TestMCPHandler_Server_ToolPagesTakeNoContractFromTheCLI(t *testing.T) {
	// Arrange
	pages, err := filepath.Glob(filepath.Join(referenceDir, "mcp", "*.md"))
	require.NoError(t, err)

	for _, path := range pages {
		if filepath.Base(path) == "index.md" {
			continue
		}
		t.Run(filepath.Base(path), func(t *testing.T) {
			content, err := os.ReadFile(path)
			require.NoError(t, err)

			// Act
			var foreign []string
			for line := range strings.SplitSeq(string(content), "\n") {
				if strings.HasPrefix(line, "In the CLI:") {
					continue
				}
				for _, link := range mcpForeignContractLink.FindAllString(line, -1) {
					if !strings.Contains(link, "output.md#the-savepoint-record") {
						foreign = append(foreign, link)
					}
				}
			}

			// Assert
			assert.Empty(t, foreign, "an MCP page links the CLI only from its last line")
		})
	}
}

func TestCLIReference_OutputFieldsMatchTypes(t *testing.T) {
	tests := []struct {
		page   string
		schema *jsonschema.Schema
	}{
		{page: "savepoint_create.md", schema: newOutputSchema[model.Savepoint]()},
		{page: "savepoint_list.md", schema: newOutputSchema[model.Savepoint]()},
		{page: "savepoint_remove.md", schema: newOutputSchema[model.RemoveResult]()},
		{page: "rollback.md", schema: newOutputSchema[model.RollbackResult]()},
		{page: "up.md", schema: newOutputSchema[model.UpResult]()},
		{page: "down.md", schema: newOutputSchema[model.DownResult]()},
		{page: "gc.md", schema: newOutputSchema[model.GarbageCollectResult]()},
		{page: "status.md", schema: newOutputSchema[model.ComposeProjectStatus]()},
		{page: "session_create.md", schema: newOutputSchema[model.Session]()},
		{page: "session_list.md", schema: newOutputSchema[model.SessionSummary]()},
		{page: "session_show.md", schema: newOutputSchema[model.SessionDetail]()},
		{page: "session_remove.md", schema: newOutputSchema[model.RemoveSessionResponse]()},
		{page: "session_set.md", schema: newOutputSchema[model.Session]()},
		{page: "session_unset.md", schema: newOutputSchema[model.Session]()},
		{page: "session_current.md", schema: newOutputSchema[model.CurrentSession]()},
	}
	for _, tt := range tests {
		t.Run(tt.page, func(t *testing.T) {
			// Arrange
			content, err := os.ReadFile(filepath.Join(referenceDir, "cli", tt.page))
			require.NoError(t, err)
			page := string(content)
			output := toDocsSchema(t, tt.schema)

			// Act
			fields := readTableRows(t, findSection(t, page, 2, "Output"), "| Field |")

			// Assert
			assert.ElementsMatch(t, sortedKeys(output.Properties), topLevelNames(fields), "the Output table lists what the command prints")
			assert.Empty(t, commandSectionLink.FindAllString(string(content), -1), "the page links no per-command section of output.md")
		})
	}
}

// tableRow is one row of a reference table: its first cell's name and every cell.
type tableRow struct {
	name  string
	cells []string
}

// listDocumentedTools lists the tools the server registers, over the SDK's own transport.
func listDocumentedTools(t *testing.T) []*mcpsdk.Tool {
	t.Helper()
	ctx := context.Background()
	h := NewMCPHandler(MCPFactories{}, model.SessionID{}, "", RollbackConfig{})
	serverTransport, clientTransport := mcpsdk.NewInMemoryTransports()
	serverSession, err := h.Server().Connect(ctx, serverTransport, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = serverSession.Close() })
	cs, err := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "docs", Version: "0"}, nil).Connect(ctx, clientTransport, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = cs.Close() })
	listed, err := cs.ListTools(ctx, nil)
	require.NoError(t, err)
	return listed.Tools
}

// readToolSection reads the part of the reference documenting tool, and the level its
// Arguments, Result and Errors headings sit at.
func readToolSection(t *testing.T, tool string) (string, int) {
	t.Helper()
	if strings.HasPrefix(tool, "session_") {
		content, err := os.ReadFile(filepath.Join(referenceDir, "mcp", "session.md"))
		require.NoError(t, err)
		return findSection(t, string(content), 2, "`"+tool+"`"), 3
	}
	content, err := os.ReadFile(filepath.Join(referenceDir, "mcp", tool+".md"))
	require.NoError(t, err)
	return string(content), 2
}

// findSection is the body under the heading of level titled title, up to the next heading of
// that level or above.
func findSection(t *testing.T, doc string, level int, title string) string {
	t.Helper()
	marker := strings.Repeat("#", level) + " "
	var (
		body []string
		in   bool
	)
	for line := range strings.SplitSeq(doc, "\n") {
		if isHeadingAtOrAbove(line, level) {
			if in {
				break
			}
			in = line == marker+title
			continue
		}
		if in {
			body = append(body, line)
		}
	}
	require.True(t, in, "no %q heading %q", marker, title)
	return strings.Join(body, "\n")
}

// isHeadingAtOrAbove reports whether line is a heading of level or a higher one.
func isHeadingAtOrAbove(line string, level int) bool {
	hashes := len(line) - len(strings.TrimLeft(line, "#"))
	return hashes > 0 && hashes <= level && strings.HasPrefix(line[hashes:], " ")
}

// readTableRows reads the rows of the table whose header starts with header; a section that
// says "None." instead has none.
func readTableRows(t *testing.T, section, header string) []tableRow {
	t.Helper()
	lines := strings.Split(section, "\n")
	start := slices.IndexFunc(lines, func(line string) bool { return strings.HasPrefix(line, header) })
	if start < 0 {
		require.Contains(t, section, "None.", "no table headed %q", header)
		return nil
	}
	var rows []tableRow
	for _, line := range lines[start+2:] {
		if !strings.HasPrefix(line, "|") {
			break
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		rows = append(rows, tableRow{
			name:  strings.Trim(cells[0], "`"),
			cells: cells,
		})
	}
	return rows
}

// topLevelNames are the names of rows that name a top-level field; a dotted name is a nested one.
func topLevelNames(rows []tableRow) []string {
	var names []string
	for _, row := range rows {
		if !strings.Contains(row.name, ".") {
			names = append(names, row.name)
		}
	}
	return names
}

// toDocsSchema reads the properties and required list of a schema, as the SDK lists it or as
// newOutputSchema infers it.
func toDocsSchema(t *testing.T, schema any) docsSchema {
	t.Helper()
	raw, err := json.Marshal(schema)
	require.NoError(t, err)
	var parsed docsSchema
	require.NoError(t, json.Unmarshal(raw, &parsed))
	return parsed
}

// sortedKeys are the property names of a schema, sorted.
func sortedKeys(properties map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(properties))
	for key := range properties {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

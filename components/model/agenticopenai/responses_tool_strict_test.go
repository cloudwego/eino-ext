/*
 * Copyright 2026 CloudWeGo Authors
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package agenticopenai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/eino-contrib/jsonschema"
	"github.com/openai/openai-go/v3/responses"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type toolRequestRecorder struct {
	Tools []struct {
		Type         string          `json:"type"`
		Name         string          `json:"name"`
		Strict       *bool           `json:"strict"`
		Parameters   json.RawMessage `json:"parameters"`
		DeferLoading bool            `json:"defer_loading"`
	} `json:"tools"`
	Stream bool `json:"stream"`
}

func (r *toolRequestRecorder) RoundTrip(req *http.Request) (*http.Response, error) {
	defer req.Body.Close()
	if err := json.NewDecoder(req.Body).Decode(r); err != nil {
		return nil, err
	}
	contentType, body := "application/json", `{"output":[]}`
	if r.Stream {
		contentType, body = "text/event-stream", "data: [DONE]\n\n"
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": {contentType}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}, nil
}

func TestResponsesFunctionToolStrict(t *testing.T) {
	const inputSchema = `{
		"type": "object",
		"properties": {
			"query": {"type": "string"},
			"limit": {"type": "integer"},
			"cursor": {"type": "string"}
		},
		"required": ["query"]
	}`
	var params jsonschema.Schema
	require.NoError(t, json.Unmarshal([]byte(inputSchema), &params))
	search := &schema.ToolInfo{Name: "search", ParamsOneOf: schema.NewParamsOneOfByJSONSchema(&params)}
	deferred := &schema.ToolInfo{Name: "deferred", ParamsOneOf: search.ParamsOneOf}
	enabled := WithToolStrict(&schema.ToolInfo{Name: "enabled", ParamsOneOf: search.ParamsOneOf}, true)
	disabled := WithToolStrict(&schema.ToolInfo{Name: "disabled", ParamsOneOf: search.ParamsOneOf}, false)
	opts := []model.Option{
		model.WithTools([]*schema.ToolInfo{search, enabled}),
		model.WithDeferredTools([]*schema.ToolInfo{deferred, disabled}),
	}
	input := []*schema.AgenticMessage{schema.UserAgenticMessage("search")}

	for _, tc := range []struct {
		name    string
		stream  bool
		setting *bool
		want    bool
	}{
		{"Generate", false, nil, false},
		{"Stream", true, nil, false},
		{"strict", false, ptrOf(true), true},
		{"non-strict", false, ptrOf(false), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := &toolRequestRecorder{}
			ctx := context.Background()
			m, err := NewResponsesModel(ctx, &ResponsesConfig{
				APIKey:     "test",
				Model:      "gpt-4",
				HTTPClient: &http.Client{Transport: request},
				ToolStrict: tc.setting,
			})
			require.NoError(t, err)
			if tc.stream {
				stream, err := m.Stream(ctx, input, opts...)
				require.NoError(t, err)
				defer stream.Close()
				_, err = stream.Recv()
				require.ErrorIs(t, err, io.EOF)
			} else {
				_, err = m.Generate(ctx, input, opts...)
				require.NoError(t, err)
			}

			assert.Equal(t, tc.stream, request.Stream)
			require.Len(t, request.Tools, 5)
			for i, want := range []struct {
				name             string
				strict, deferred bool
			}{
				{"search", tc.want, false},
				{"enabled", true, false},
				{"deferred", tc.want, true},
				{"disabled", false, true},
			} {
				got := request.Tools[i]
				assert.Equal(t, "function", got.Type)
				assert.Equal(t, want.name, got.Name)
				assert.Equal(t, ptrOf(want.strict), got.Strict, want.name)
				assert.Equal(t, want.deferred, got.DeferLoading, want.name)
				assert.JSONEq(t, inputSchema, string(got.Parameters), want.name)
			}
			assert.Equal(t, "tool_search", request.Tools[4].Type)
			assert.Nil(t, request.Tools[4].Strict)
		})
	}
}

func TestWithToolStrictPreservesSharedTool(t *testing.T) {
	shared := &schema.ToolInfo{Name: "search", Extra: map[string]any{"server": "mcp"}}
	enabled := WithToolStrict(shared, true)
	disabled := WithToolStrict(enabled, false)
	require.NotSame(t, shared, enabled)
	require.NotSame(t, enabled, disabled)
	assert.Equal(t, "mcp", disabled.Extra["server"])
	disabled.Extra["server"] = "other"
	assert.Equal(t, "mcp", enabled.Extra["server"])
	assert.Equal(t, true, enabled.Extra[toolStrictKey])
	assert.Equal(t, false, disabled.Extra[toolStrictKey])
	assert.Equal(t, map[string]any{"server": "mcp"}, shared.Extra)
	assert.Nil(t, WithToolStrict(nil, true))
}

func TestResponsesToolSearchStrictRoundTrip(t *testing.T) {
	var output responses.ResponseToolSearchOutputItem
	require.NoError(t, json.Unmarshal([]byte(`{"tools":[
		{"type":"function","name":"enabled","parameters":{"type":"object"},"strict":true},
		{"type":"function","name":"disabled","parameters":{"type":"object"},"strict":false},
		{"type":"function","name":"inherited","parameters":{"type":"object"}}
	]}`), &output))
	block, err := toolSearchToolResultToContentBlock(output)
	require.NoError(t, err)
	tools, err := fromFunctionTools(output.Tools)
	require.NoError(t, err)
	input := []*schema.AgenticMessage{
		{
			Role:          schema.AgenticRoleTypeAssistant,
			ResponseMeta:  responseObjectToResponseMeta(&responses.Response{}),
			ContentBlocks: []*schema.ContentBlock{block},
		},
		{
			Role: schema.AgenticRoleTypeUser,
			ContentBlocks: []*schema.ContentBlock{schema.NewContentBlock(&schema.ToolSearchFunctionToolResult{
				Result: &schema.ToolSearchResult{Tools: tools},
			})},
		},
	}
	for _, strict := range []bool{false, true} {
		m := &ResponsesModel{toolStrict: &strict}
		req := &responses.ResponseNewParams{}
		require.NoError(t, m.populateInput(input, req))
		require.Len(t, req.Input.OfInputItemList, 2)
		for _, item := range req.Input.OfInputItemList {
			require.NotNil(t, item.OfToolSearchOutput)
			require.Len(t, item.OfToolSearchOutput.Tools, 3)
			for i, want := range []bool{true, false, strict} {
				got := item.OfToolSearchOutput.Tools[i].OfFunction
				require.NotNil(t, got)
				assert.True(t, got.Strict.Valid(), got.Name)
				assert.Equal(t, want, got.Strict.Value, got.Name)
				assert.True(t, got.DeferLoading.Value, got.Name)
			}
		}
	}
}

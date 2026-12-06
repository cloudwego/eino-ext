/*
 * Copyright 2025 CloudWeGo Authors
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

package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/bytedance/sonic"
	"github.com/eino-contrib/jsonschema"
	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/mcp"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

type Config struct {
	// Cli is the MCP (Model Control Protocol) client, ref: https://github.com/mark3labs/mcp-go?tab=readme-ov-file#tools
	// Notice: should Initialize with server before use
	Cli client.MCPClient
	// ToolNameList specifies which tools to fetch from MCP server
	// If empty, all available tools will be fetched
	ToolNameList []string
	// ToolCallResultHandler is a function that processes the result after a tool call completes
	// It can be used for custom processing of tool call results
	// If nil, no additional processing will be performed
	ToolCallResultHandler func(ctx context.Context, name string, result *mcp.CallToolResult) (*mcp.CallToolResult, error)

	// CustomHeaders specifies the http headers passed to mcp server when requesting.
	CustomHeaders map[string]string

	// Meta specifies the metadata passed to mcp server when requesting.
	Meta *mcp.Meta
}

func GetTools(ctx context.Context, conf *Config) ([]tool.BaseTool, error) {
	header := http.Header{}
	if conf.CustomHeaders != nil {
		for k, v := range conf.CustomHeaders {
			header.Set(k, v)
		}
	}

	listResults, err := conf.Cli.ListTools(ctx, mcp.ListToolsRequest{
		Header: header,
	})
	if err != nil {
		return nil, fmt.Errorf("list mcp tools fail: %w", err)
	}

	nameSet := make(map[string]struct{})
	for _, name := range conf.ToolNameList {
		nameSet[name] = struct{}{}
	}

	ret := make([]tool.BaseTool, 0, len(listResults.Tools))
	for _, t := range listResults.Tools {
		if len(conf.ToolNameList) > 0 {
			if _, ok := nameSet[t.Name]; !ok {
				continue
			}
		}

		marshaledInputSchema, err := sonic.Marshal(t.InputSchema)
		if err != nil {
			return nil, fmt.Errorf("conv mcp tool input schema fail(marshal): %w, tool name: %s", err, t.Name)
		}
		marshaledInputSchema, err = ensureObjectSchemaProperties(marshaledInputSchema)
		if err != nil {
			return nil, fmt.Errorf("conv mcp tool input schema fail(normalize): %w, tool name: %s", err, t.Name)
		}
		inputSchema := &jsonschema.Schema{}
		err = sonic.Unmarshal(marshaledInputSchema, inputSchema)
		if err != nil {
			return nil, fmt.Errorf("conv mcp tool input schema fail(unmarshal): %w, tool name: %s", err, t.Name)
		}

		ret = append(ret, &toolHelper{
			cli:           conf.Cli,
			customHeaders: conf.CustomHeaders,
			info: &schema.ToolInfo{
				Name:        t.Name,
				Desc:        t.Description,
				ParamsOneOf: schema.NewParamsOneOfByJSONSchema(inputSchema),
			},
			toolCallResultHandler: conf.ToolCallResultHandler,
			meta:                  conf.Meta,
		})
	}

	return ret, nil
}

func ensureObjectSchemaProperties(marshaledInputSchema []byte) ([]byte, error) {
	var inputSchema map[string]json.RawMessage
	if err := sonic.Unmarshal(marshaledInputSchema, &inputSchema); err != nil {
		return nil, err
	}

	var schemaType string
	if err := sonic.Unmarshal(inputSchema["type"], &schemaType); err != nil || schemaType != string(schema.Object) {
		return marshaledInputSchema, nil
	}
	if properties, exists := inputSchema["properties"]; exists {
		var value interface{}
		if err := sonic.Unmarshal(properties, &value); err == nil && value != nil {
			return marshaledInputSchema, nil
		}
	}

	inputSchema["properties"] = json.RawMessage(`{}`)
	return sonic.Marshal(inputSchema)
}

type toolHelper struct {
	cli                   client.MCPClient
	info                  *schema.ToolInfo
	customHeaders         map[string]string
	toolCallResultHandler func(ctx context.Context, name string, result *mcp.CallToolResult) (*mcp.CallToolResult, error)
	meta                  *mcp.Meta
}

func (m *toolHelper) Info(ctx context.Context) (*schema.ToolInfo, error) {
	return m.info, nil
}

func (m *toolHelper) InvokableRun(ctx context.Context, argumentsInJSON string, opts ...tool.Option) (string, error) {
	specOptions := tool.GetImplSpecificOptions(&mcpOptions{
		customHeaders: m.customHeaders,
		meta:          m.meta,
	}, opts...)

	headers := http.Header{}
	if specOptions.customHeaders != nil {
		for k, v := range specOptions.customHeaders {
			headers.Set(k, v)
		}
	}
	if argumentsInJSON == "" {
		argumentsInJSON = "{}"
	}

	result, err := m.cli.CallTool(ctx, mcp.CallToolRequest{
		Request: mcp.Request{
			Method: "tools/call",
		},
		Header: headers,
		Params: mcp.CallToolParams{
			Name:      m.info.Name,
			Arguments: json.RawMessage(argumentsInJSON),
			Meta:      specOptions.meta,
		},
	})
	if err != nil {
		return "", fmt.Errorf("failed to call mcp tool: %w", err)
	}

	if m.toolCallResultHandler != nil {
		result, err = m.toolCallResultHandler(ctx, m.info.Name, result)
		if err != nil {
			return "", fmt.Errorf("failed to execute mcp tool call result handler: %w", err)
		}
	}

	marshaledResult, err := sonic.MarshalString(result)
	if err != nil {
		return "", fmt.Errorf("failed to marshal mcp tool result: %w", err)
	}
	if result.IsError {
		return "", fmt.Errorf("failed to call mcp tool, mcp server return error: %s", marshaledResult)
	}

	return marshaledResult, nil
}

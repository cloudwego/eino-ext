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

package langfuse

import (
	"encoding/json"
	"strings"

	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/components/tool"
)

func toolCallArguments(inputs []callbacks.CallbackInput) any {
	var arguments strings.Builder
	for _, value := range inputs {
		if input := tool.ConvCallbackInput(value); input != nil {
			arguments.WriteString(input.ArgumentsInJSON)
		}
	}
	return toolTextPayload(arguments.String())
}

func toolCallResult(outputs []callbacks.CallbackOutput) any {
	var response strings.Builder
	var parts []any
	for _, value := range outputs {
		output := tool.ConvCallbackOutput(value)
		if output == nil {
			continue
		}
		if output.ToolOutput == nil {
			response.WriteString(output.Response)
			continue
		}
		if text := toolTextPayload(response.String()); text != nil {
			parts = append(parts, text)
			response.Reset()
		}
		parts = append(parts, output.ToolOutput)
	}
	if text := toolTextPayload(response.String()); text != nil {
		parts = append(parts, text)
	}
	if len(parts) == 0 {
		return nil
	}
	return collapseValues(parts)
}

func toolTextPayload(text string) any {
	if text == "" {
		return nil
	}
	raw := json.RawMessage(text)
	if json.Valid(raw) {
		return raw
	}
	return text
}

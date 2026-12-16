/*
 * Copyright 2026 CloudWeGo Authors
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     https://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package agenticopenai

import (
	"reflect"

	"github.com/cloudwego/eino/schema"
)

type blockExtraItemID string
type blockExtraItemStatus string
type blockExtraItemPhase string

const (
	itemIDKey            = "openai-item-id"
	itemStatusKey        = "openai-item-status"
	itemPhaseKey         = "openai-item-phase"
	isToolSearchToolCall = "openai-tool-search-tool-call"
	toolCallNamespaceKey = "openai-tool-call-namespace"
)

func setItemID(block *schema.ContentBlock, itemID string) {
	setBlockExtraValue(block, itemIDKey, blockExtraItemID(itemID))
}

func getItemID(block *schema.ContentBlock) (string, bool) {
	itemID, ok := getBlockExtraValue[blockExtraItemID](block, itemIDKey)
	if ok {
		return string(itemID), true
	}
	itemIDStr, ok := getBlockExtraValue[string](block, itemIDKey)
	return itemIDStr, ok
}

func setNamespace(block *schema.ContentBlock, namespace string) {
	setBlockExtraValue(block, toolCallNamespaceKey, namespace)
}

func getNamespace(block *schema.ContentBlock) (string, bool) {
	return getBlockExtraValue[string](block, toolCallNamespaceKey)
}

func setItemStatus(block *schema.ContentBlock, status string) {
	setBlockExtraValue(block, itemStatusKey, blockExtraItemStatus(status))
}

func GetItemStatus(block *schema.ContentBlock) (string, bool) {
	itemStatus, ok := getBlockExtraValue[blockExtraItemStatus](block, itemStatusKey)
	if ok {
		return string(itemStatus), true
	}
	itemStatusStr, ok := getBlockExtraValue[string](block, itemStatusKey)
	return itemStatusStr, ok
}

func setItemPhase(block *schema.ContentBlock, phase string) {
	if phase != "" {
		setBlockExtraValue(block, itemPhaseKey, blockExtraItemPhase(phase))
	}
}

// GetItemPhase returns the upstream Responses message phase, such as commentary or final_answer.
// A missing phase is unknown; it is not inferred from message text or tool calls.
func GetItemPhase(block *schema.ContentBlock) (string, bool) {
	phase, ok := getBlockExtraValue[blockExtraItemPhase](block, itemPhaseKey)
	if ok {
		return string(phase), true
	}
	return getBlockExtraValue[string](block, itemPhaseKey)
}

func setToolSearchToolCall(block *schema.ContentBlock) {
	setBlockExtraValue(block, isToolSearchToolCall, true)
}

func GetToolSearchToolCall(block *schema.ContentBlock) bool {
	ok, success := getBlockExtraValue[bool](block, isToolSearchToolCall)
	return success && ok
}

func setBlockExtraValue[T any](block *schema.ContentBlock, key string, value T) {
	if block == nil {
		return
	}
	if block.Extra == nil {
		block.Extra = map[string]any{}
	}
	block.Extra[key] = value
}

func getBlockExtraValue[T any](block *schema.ContentBlock, key string) (T, bool) {
	var zero T
	if block == nil {
		return zero, false
	}
	if block.Extra == nil {
		return zero, false
	}
	val, ok := block.Extra[key].(T)
	if !ok {
		return zero, false
	}
	return val, true
}

func concatFirstNonZero[T any](chunks []T) (T, error) {
	for _, chunk := range chunks {
		if !reflect.ValueOf(chunk).IsZero() {
			return chunk, nil
		}
	}
	var zero T
	return zero, nil
}

func concatLast[T any](chunks []T) (T, error) {
	if len(chunks) == 0 {
		var zero T
		return zero, nil
	}
	return chunks[len(chunks)-1], nil
}

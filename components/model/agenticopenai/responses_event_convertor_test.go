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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bytedance/mockey"
	"github.com/bytedance/sonic"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/openai/openai-go/v3/responses"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewStreamReceiverInit(t *testing.T) {
	r := newStreamReceiver(&model.Options{})
	assert.NotNil(t, r.ProcessingAssistantGenTextBlockIndex)
	assert.Equal(t, -1, r.MaxBlockIndex)
	assert.NotNil(t, r.IndexMapper)
	assert.NotNil(t, r.MaxReasoningSummaryIndex)
	assert.NotNil(t, r.ReasoningSummaryIndexMapper)
	assert.NotNil(t, r.TextAnnotationIndexMapper)
	assert.NotNil(t, r.MaxTextAnnotationIndex)
}

func TestGetBlockIndexAndReuse(t *testing.T) {
	r := newStreamReceiver(&model.Options{})
	a := r.getBlockIndex("k1")
	b := r.getBlockIndex("k2")
	c := r.getBlockIndex("k1")
	assert.Equal(t, a, c)
	assert.NotEqual(t, a, b)
	assert.GreaterOrEqual(t, r.MaxBlockIndex, 1)
}

func TestGetReasoningSummaryIndex(t *testing.T) {
	r := newStreamReceiver(&model.Options{})
	i1 := r.isNewReasoningSummaryIndex(1, 1)
	i2 := r.isNewReasoningSummaryIndex(1, 2)
	i3 := r.isNewReasoningSummaryIndex(2, 1)
	i4 := r.isNewReasoningSummaryIndex(1, 1)
	assert.True(t, i1)
	assert.True(t, i2)
	assert.True(t, i3)
	assert.False(t, i4)
}

func TestGetTextAnnotationIndex(t *testing.T) {
	r := newStreamReceiver(&model.Options{})
	i1 := r.getTextAnnotationIndex(1, 1, 1)
	i2 := r.getTextAnnotationIndex(1, 1, 2)
	i3 := r.getTextAnnotationIndex(1, 2, 1)
	i4 := r.getTextAnnotationIndex(2, 1, 1)
	i5 := r.getTextAnnotationIndex(1, 1, 1)
	assert.Equal(t, 0, i1)
	assert.Equal(t, 1, i2)
	assert.Equal(t, 0, i3)
	assert.Equal(t, 0, i4)
	assert.Equal(t, i1, i5)
}

func TestItemAddedEventToContentBlockFunctionToolCall(t *testing.T) {
	mockey.PatchConvey("TestItemAddedEventToContentBlockFunctionToolCall", t, func() {
		r := newStreamReceiver(&model.Options{})
		ev := responses.ResponseOutputItemAddedEvent{
			OutputIndex: 1,
		}

		mockey.Mock(responses.ResponseOutputItemUnion.AsAny).Return(responses.ResponseFunctionToolCall{
			ID:     "id1",
			CallID: "cid",
			Name:   "name",
		}).Build()

		blocks, err := r.itemAddedEventToContentBlock(ev)
		assert.NoError(t, err)
		assert.Equal(t, 1, len(blocks))
		assert.NotNil(t, blocks[0].FunctionToolCall)
		assert.NotNil(t, blocks[0].StreamingMeta)
	})
}

func TestItemAddedEventToContentBlockIgnoredTypes(t *testing.T) {
	mockey.PatchConvey("TestItemAddedEventToContentBlockIgnoredTypes", t, func() {
		r := newStreamReceiver(&model.Options{})

		// Mock AsAny to return different types in sequence
		mockey.Mock(responses.ResponseOutputItemUnion.AsAny).Return(
			mockey.Sequence(
				responses.ResponseOutputMessage{},
			).Then(
				responses.ResponseFunctionWebSearch{},
			).Then(
				responses.ResponseOutputItemMcpListTools{},
			).Then(
				responses.ResponseOutputItemMcpApprovalRequest{},
			).Then(
				responses.ResponseOutputItemMcpCall{},
			),
		).Build()

		ignoredTypes := []string{"OutputMessage", "WebSearch", "McpListTools", "McpApprovalRequest", "McpCall"}

		for range ignoredTypes {
			ev := responses.ResponseOutputItemAddedEvent{
				OutputIndex: 1,
			}
			blocks, err := r.itemAddedEventToContentBlock(ev)
			assert.NoError(t, err)
			assert.Equal(t, 0, len(blocks))
		}
	})
}

func TestItemDoneEventToContentBlocksOutputMessage(t *testing.T) {
	mockey.PatchConvey("TestItemDoneEventToContentBlocksOutputMessage", t, func() {
		r := newStreamReceiver(&model.Options{})
		r.ProcessingAssistantGenTextBlockIndex["mid"] = map[int]bool{0: true, 2: true}

		ev := responses.ResponseOutputItemDoneEvent{
			OutputIndex: 1,
		}

		mockey.Mock(responses.ResponseOutputItemUnion.AsAny).Return(responses.ResponseOutputMessage{
			ID:     "mid",
			Status: responses.ResponseOutputMessageStatusCompleted,
		}).Build()

		blocks, err := r.itemDoneEventToContentBlocks(ev)
		assert.NoError(t, err)
		assert.Equal(t, 2, len(blocks))
		id, ok := getItemID(blocks[0])
		assert.True(t, ok)
		assert.Equal(t, "mid", id)
	})
}

func TestItemDoneEventToContentBlocksReasoning(t *testing.T) {
	mockey.PatchConvey("TestItemDoneEventToContentBlocksReasoning", t, func() {
		r := newStreamReceiver(&model.Options{})
		ev := responses.ResponseOutputItemDoneEvent{
			OutputIndex: 3,
		}

		mockey.Mock(responses.ResponseOutputItemUnion.AsAny).Return(responses.ResponseReasoningItem{
			ID:     "rid",
			Status: responses.ResponseReasoningItemStatusCompleted,
		}).Build()

		blocks, err := r.itemDoneEventToContentBlocks(ev)
		assert.NoError(t, err)
		assert.Equal(t, 1, len(blocks))
		assert.NotNil(t, blocks[0].Reasoning)
	})
}

func TestItemDoneEventToContentBlocksFunctionToolCall(t *testing.T) {
	mockey.PatchConvey("TestItemDoneEventToContentBlocksFunctionToolCall", t, func() {
		r := newStreamReceiver(&model.Options{})
		ev := responses.ResponseOutputItemDoneEvent{
			OutputIndex: 4,
		}

		mockey.Mock(responses.ResponseOutputItemUnion.AsAny).Return(responses.ResponseFunctionToolCall{
			ID:     "fid",
			CallID: "cid",
			Name:   "nm",
		}).Build()

		blocks, err := r.itemDoneEventToContentBlocks(ev)
		assert.NoError(t, err)
		assert.Equal(t, 1, len(blocks))
		assert.NotNil(t, blocks[0].FunctionToolCall)
	})
}

func TestItemDoneEventToContentBlocksWebSearch(t *testing.T) {
	mockey.PatchConvey("TestItemDoneEventToContentBlocksWebSearch", t, func() {
		r := newStreamReceiver(&model.Options{})
		ev := responses.ResponseOutputItemDoneEvent{
			OutputIndex: 5,
		}

		action := responses.ResponseFunctionWebSearchActionUnion{}
		mockey.Mock(responses.ResponseFunctionWebSearchActionUnion.AsAny).Return(responses.ResponseFunctionWebSearchActionSearch{
			Query: "test",
		}).Build()

		mockey.Mock(responses.ResponseOutputItemUnion.AsAny).Return(responses.ResponseFunctionWebSearch{
			ID:     "wid",
			Status: responses.ResponseFunctionWebSearchStatusCompleted,
			Action: action,
		}).Build()

		blocks, err := r.itemDoneEventToContentBlocks(ev)
		assert.NoError(t, err)
		assert.Equal(t, 2, len(blocks))
		assert.NotNil(t, blocks[0].ServerToolCall)
		assert.NotNil(t, blocks[1].ServerToolResult)
	})
}

func TestItemDoneEventToContentBlocksMCPCall(t *testing.T) {
	mockey.PatchConvey("TestItemDoneEventToContentBlocksMCPCall", t, func() {
		r := newStreamReceiver(&model.Options{})
		ev := responses.ResponseOutputItemDoneEvent{
			OutputIndex: 6,
		}

		mockey.Mock(responses.ResponseOutputItemUnion.AsAny).Return(responses.ResponseOutputItemMcpCall{
			ID:          "mid",
			ServerLabel: "server",
			Name:        "tool",
			Arguments:   "{}",
			Output:      "result",
		}).Build()

		blocks, err := r.itemDoneEventToContentBlocks(ev)
		assert.NoError(t, err)
		assert.Equal(t, 2, len(blocks))
		assert.NotNil(t, blocks[0].MCPToolCall)
		assert.NotNil(t, blocks[1].MCPToolResult)
	})
}

func TestItemDoneEventToContentBlocksMCPListTools(t *testing.T) {
	mockey.PatchConvey("TestItemDoneEventToContentBlocksMCPListTools", t, func() {
		r := newStreamReceiver(&model.Options{})
		ev := responses.ResponseOutputItemDoneEvent{
			OutputIndex: 7,
		}

		mockey.Mock(responses.ResponseOutputItemUnion.AsAny).Return(responses.ResponseOutputItemMcpListTools{
			ID:          "lid",
			ServerLabel: "server",
		}).Build()

		blocks, err := r.itemDoneEventToContentBlocks(ev)
		assert.NoError(t, err)
		assert.Equal(t, 1, len(blocks))
		assert.NotNil(t, blocks[0].MCPListToolsResult)
	})
}

func TestItemDoneEventToContentBlocksMCPApprovalRequest(t *testing.T) {
	mockey.PatchConvey("TestItemDoneEventToContentBlocksMCPApprovalRequest", t, func() {
		r := newStreamReceiver(&model.Options{})
		ev := responses.ResponseOutputItemDoneEvent{
			OutputIndex: 8,
		}

		mockey.Mock(responses.ResponseOutputItemUnion.AsAny).Return(responses.ResponseOutputItemMcpApprovalRequest{
			ID:          "aid",
			ServerLabel: "server",
			Name:        "tool",
			Arguments:   "{}",
		}).Build()

		blocks, err := r.itemDoneEventToContentBlocks(ev)
		assert.NoError(t, err)
		assert.Equal(t, 1, len(blocks))
		assert.NotNil(t, blocks[0].MCPToolApprovalRequest)
	})
}

func TestItemDoneEventOutputMessageToContentBlockMissingProcessing(t *testing.T) {
	r := newStreamReceiver(&model.Options{})
	item := responses.ResponseOutputMessage{
		ID:     "mid",
		Status: responses.ResponseOutputMessageStatusCompleted,
	}
	key := makeAssistantMessageItemAddedEventCacheKey(item.ID, 0)
	r.ItemAddedEventCache[key] = item
	_, err := r.itemDoneEventOutputMessageToContentBlock(0, item)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "not found in processing queue")
	assert.NotContains(t, r.ItemAddedEventCache, key)
}

func TestItemDoneEventOutputMessageToContentBlockSuccess(t *testing.T) {
	r := newStreamReceiver(&model.Options{})
	r.ProcessingAssistantGenTextBlockIndex["mid"] = map[int]bool{0: true, 2: true}

	item := responses.ResponseOutputMessage{
		ID:     "mid",
		Status: responses.ResponseOutputMessageStatusCompleted,
	}
	blocks, err := r.itemDoneEventOutputMessageToContentBlock(0, item)
	assert.NoError(t, err)
	assert.Equal(t, 2, len(blocks))

	for _, block := range blocks {
		id, ok := getItemID(block)
		assert.True(t, ok)
		assert.Equal(t, "mid", id)
		status, ok := GetItemStatus(block)
		assert.True(t, ok)
		assert.Equal(t, string(responses.ResponseOutputMessageStatusCompleted), status)
	}
}

func TestContentPartAddedEventToContentBlockInvalidType(t *testing.T) {
	r := newStreamReceiver(&model.Options{})
	// A zero-value part matches none of the known content part types.
	ev := responses.ResponseContentPartAddedEvent{}

	// Unknown content part types are ignored rather than failing the stream.
	block, err := r.contentPartAddedEventToContentBlock(ev)
	assert.NoError(t, err)
	assert.Nil(t, block)
}

func TestContentPartDoneEventToContentBlockInvalidType(t *testing.T) {
	r := newStreamReceiver(&model.Options{})
	// A zero-value part matches none of the known content part types.
	ev := responses.ResponseContentPartDoneEvent{}

	// Unknown content part types are ignored rather than failing the stream.
	block, err := r.contentPartDoneEventToContentBlock(ev)
	assert.NoError(t, err)
	assert.Nil(t, block)
}

func TestContentPartDoneEventToContentBlockNoIndex(t *testing.T) {
	mockey.PatchConvey("TestContentPartDoneEventToContentBlockNoIndex", t, func() {
		r := newStreamReceiver(&model.Options{})
		ev := responses.ResponseContentPartDoneEvent{
			ItemID:       "mid",
			OutputIndex:  1,
			ContentIndex: 2,
		}

		mockey.Mock(responses.ResponseContentPartDoneEventPartUnion.AsAny).Return(responses.ResponseOutputText{}).Build()

		_, err := r.contentPartDoneEventToContentBlock(ev)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "has no processing assistant gen text block index")
	})
}

func TestRefusalDeltaEventToContentBlock(t *testing.T) {
	r := newStreamReceiver(&model.Options{})
	ev := responses.ResponseRefusalDeltaEvent{
		ItemID:       "iid",
		OutputIndex:  1,
		ContentIndex: 1,
		Delta:        "refused",
	}

	block := r.refusalDeltaEventToContentBlock(ev)
	assert.NotNil(t, block.AssistantGenText)
	assert.NotNil(t, block.AssistantGenText.OpenAIExtension)
	assert.NotNil(t, block.AssistantGenText.OpenAIExtension.Refusal)
	assert.Equal(t, "refused", block.AssistantGenText.OpenAIExtension.Refusal.Reason)

	id, ok := getItemID(block)
	assert.True(t, ok)
	assert.Equal(t, "iid", id)
}

func TestOutputTextDeltaEventToContentBlock(t *testing.T) {
	r := newStreamReceiver(&model.Options{})
	ev := responses.ResponseTextDeltaEvent{
		ItemID:       "iid",
		OutputIndex:  1,
		ContentIndex: 1,
		Delta:        "delta text",
	}

	block := r.outputTextDeltaEventToContentBlock(ev)
	assert.NotNil(t, block.AssistantGenText)
	assert.Equal(t, "delta text", block.AssistantGenText.Text)
	assert.NotNil(t, block.StreamingMeta)

	id, ok := getItemID(block)
	assert.True(t, ok)
	assert.Equal(t, "iid", id)
}

func TestAnnotationAddedEventToContentBlockFileCitation(t *testing.T) {
	mockey.PatchConvey("TestAnnotationAddedEventToContentBlockFileCitation", t, func() {
		r := newStreamReceiver(&model.Options{})
		ev := responses.ResponseOutputTextAnnotationAddedEvent{
			ItemID:          "iid",
			OutputIndex:     1,
			ContentIndex:    1,
			AnnotationIndex: 0,
		}

		annoData := responses.ResponseOutputTextAnnotationFileCitation{
			Index:    10,
			FileID:   "fid",
			Filename: "file.txt",
		}

		mockey.Mock(sonic.Marshal).To(func(val any) ([]byte, error) {
			return []byte(`{"type":"file_citation","index":10,"file_id":"fid","filename":"file.txt"}`), nil
		}).Build()

		mockey.Mock(sonic.Unmarshal).To(func(data []byte, v any) error {
			return nil
		}).Build()

		mockey.Mock(responses.ResponseOutputTextAnnotationUnion.AsAny).Return(annoData).Build()

		block, err := r.annotationAddedEventToContentBlock(ev)
		assert.NoError(t, err)
		assert.NotNil(t, block.AssistantGenText)
		assert.NotNil(t, block.AssistantGenText.OpenAIExtension)
		assert.Len(t, block.AssistantGenText.OpenAIExtension.Annotations, 1)
	})
}

func TestReasoningSummaryTextDeltaEventToContentBlock(t *testing.T) {
	r := newStreamReceiver(&model.Options{})
	ev := responses.ResponseReasoningSummaryTextDeltaEvent{
		ItemID:       "iid",
		OutputIndex:  2,
		SummaryIndex: 0,
		Delta:        "summary text",
	}

	block := r.reasoningSummaryTextDeltaEventToContentBlock(ev)
	assert.NotNil(t, block.Reasoning)
	assert.Equal(t, "summary text", block.Reasoning.Text)

	id, ok := getItemID(block)
	assert.True(t, ok)
	assert.Equal(t, "iid", id)
}

func TestReasoningTextDeltaEventToContentBlock(t *testing.T) {
	r := newStreamReceiver(&model.Options{})
	ev := responses.ResponseReasoningTextDeltaEvent{
		ItemID:       "iid",
		OutputIndex:  2,
		ContentIndex: 1,
		Delta:        "raw reasoning text",
	}

	block := r.reasoningTextDeltaEventToContentBlock(ev)
	assert.NotNil(t, block.Reasoning)
	// Raw reasoning text must go to the OpenAI extension, not the summary Text field.
	assert.Equal(t, "", block.Reasoning.Text)
	assert.NotNil(t, block.Reasoning.OpenAIExtension)
	assert.Len(t, block.Reasoning.OpenAIExtension.Content, 1)
	assert.Equal(t, "raw reasoning text", block.Reasoning.OpenAIExtension.Content[0].Text)
	assert.NotNil(t, block.Reasoning.OpenAIExtension.Content[0].Index)
	assert.Equal(t, 1, *block.Reasoning.OpenAIExtension.Content[0].Index)

	id, ok := getItemID(block)
	assert.True(t, ok)
	assert.Equal(t, "iid", id)
}

func TestReasoningTextDeltaEventContentIndexAndSharedBlockIndex(t *testing.T) {
	r := newStreamReceiver(&model.Options{})

	// Two text deltas at different ContentIndex on the same OutputIndex.
	b0 := r.reasoningTextDeltaEventToContentBlock(responses.ResponseReasoningTextDeltaEvent{
		ItemID: "iid", OutputIndex: 2, ContentIndex: 0, Delta: "a",
	})
	b1 := r.reasoningTextDeltaEventToContentBlock(responses.ResponseReasoningTextDeltaEvent{
		ItemID: "iid", OutputIndex: 2, ContentIndex: 1, Delta: "b",
	})
	assert.Equal(t, 0, *b0.Reasoning.OpenAIExtension.Content[0].Index)
	assert.Equal(t, 1, *b1.Reasoning.OpenAIExtension.Content[0].Index)

	// A summary delta and a text delta on the same OutputIndex share the block index,
	// so they concatenate into one logical reasoning block.
	summary := r.reasoningSummaryTextDeltaEventToContentBlock(responses.ResponseReasoningSummaryTextDeltaEvent{
		ItemID: "iid", OutputIndex: 2, SummaryIndex: 0, Delta: "s",
	})
	raw0 := r.reasoningTextDeltaEventToContentBlock(responses.ResponseReasoningTextDeltaEvent{
		ItemID: "iid", OutputIndex: 2, ContentIndex: 0, Delta: "t0",
	})
	raw1 := r.reasoningTextDeltaEventToContentBlock(responses.ResponseReasoningTextDeltaEvent{
		ItemID: "iid", OutputIndex: 2, ContentIndex: 1, Delta: "t1",
	})
	assert.Equal(t, summary.StreamingMeta.Index, raw0.StreamingMeta.Index)
	assert.Equal(t, summary.StreamingMeta.Index, raw1.StreamingMeta.Index)

	// End-to-end concat: the summary and the indexed raw reasoning chunks must
	// merge into a single reasoning block, with the summary in Reasoning.Text and
	// the raw content reassembled in order under OpenAIExtension.Content.
	got, err := schema.ConcatAgenticMessages([]*schema.AgenticMessage{
		{Role: schema.AgenticRoleTypeAssistant, ContentBlocks: []*schema.ContentBlock{summary}},
		{Role: schema.AgenticRoleTypeAssistant, ContentBlocks: []*schema.ContentBlock{raw0}},
		{Role: schema.AgenticRoleTypeAssistant, ContentBlocks: []*schema.ContentBlock{raw1}},
	})
	assert.NoError(t, err)
	assert.Len(t, got.ContentBlocks, 1)
	assert.NotNil(t, got.ContentBlocks[0].Reasoning)
	assert.Equal(t, "s", got.ContentBlocks[0].Reasoning.Text)
	assert.NotNil(t, got.ContentBlocks[0].Reasoning.OpenAIExtension)
	assert.Len(t, got.ContentBlocks[0].Reasoning.OpenAIExtension.Content, 2)
	assert.Equal(t, "t0", got.ContentBlocks[0].Reasoning.OpenAIExtension.Content[0].Text)
	assert.Equal(t, "t1", got.ContentBlocks[0].Reasoning.OpenAIExtension.Content[1].Text)
}

func TestContentPartDoneEventToContentBlockRefusal(t *testing.T) {
	mockey.PatchConvey("TestContentPartDoneEventToContentBlockRefusal", t, func() {
		r := newStreamReceiver(&model.Options{})
		ev := responses.ResponseContentPartDoneEvent{
			ItemID:       "iid",
			OutputIndex:  1,
			ContentIndex: 2,
		}

		// Register the block as the added event would have.
		blockIdx := r.getBlockIndex(makeAssistantGenTextIndexKey(ev.OutputIndex, ev.ContentIndex))
		r.ProcessingAssistantGenTextBlockIndex["iid"] = map[int]bool{blockIdx: true}

		mockey.Mock(responses.ResponseContentPartDoneEventPartUnion.AsAny).
			Return(responses.ResponseOutputRefusal{}).Build()

		block, err := r.contentPartDoneEventToContentBlock(ev)
		assert.NoError(t, err)
		assert.NotNil(t, block.AssistantGenText)
	})
}

func TestContentPartAddedEventToContentBlockReasoningText(t *testing.T) {
	mockey.PatchConvey("TestContentPartAddedEventToContentBlockReasoningText", t, func() {
		r := newStreamReceiver(&model.Options{})
		ev := responses.ResponseContentPartAddedEvent{
			ItemID:       "iid",
			OutputIndex:  1,
			ContentIndex: 2,
		}

		mockey.Mock(responses.ResponseContentPartAddedEventPartUnion.AsAny).
			Return(responses.ResponseContentPartAddedEventPartReasoningText{Text: "raw"}).Build()

		block, err := r.contentPartAddedEventToContentBlock(ev)
		assert.NoError(t, err)
		assert.NotNil(t, block.Reasoning)
		assert.NotNil(t, block.Reasoning.OpenAIExtension)
		assert.Len(t, block.Reasoning.OpenAIExtension.Content, 1)
		assert.Equal(t, "raw", block.Reasoning.OpenAIExtension.Content[0].Text)
		assert.Equal(t, 2, *block.Reasoning.OpenAIExtension.Content[0].Index)

		id, ok := getItemID(block)
		assert.True(t, ok)
		assert.Equal(t, "iid", id)
	})
}

func TestContentPartDoneEventToContentBlockReasoningText(t *testing.T) {
	mockey.PatchConvey("TestContentPartDoneEventToContentBlockReasoningText", t, func() {
		r := newStreamReceiver(&model.Options{})
		ev := responses.ResponseContentPartDoneEvent{
			ItemID:       "iid",
			OutputIndex:  1,
			ContentIndex: 2,
		}

		mockey.Mock(responses.ResponseContentPartDoneEventPartUnion.AsAny).
			Return(responses.ResponseContentPartDoneEventPartReasoningText{}).Build()

		block, err := r.contentPartDoneEventToContentBlock(ev)
		assert.NoError(t, err)
		assert.NotNil(t, block.Reasoning)
		// Terminator chunk carries no text; deltas already streamed it.
		assert.Nil(t, block.Reasoning.OpenAIExtension)
		assert.Equal(t, "", block.Reasoning.Text)

		status, ok := GetItemStatus(block)
		assert.True(t, ok)
		assert.Equal(t, string(responses.ResponseStatusCompleted), status)
	})
}

func TestFunctionCallArgumentsDeltaEventToContentBlock(t *testing.T) {
	r := newStreamReceiver(&model.Options{})
	ev := responses.ResponseFunctionCallArgumentsDeltaEvent{
		ItemID:      "iid",
		OutputIndex: 3,
		Delta:       `{"arg":"val"}`,
	}

	block := r.functionCallArgumentsDeltaEventToContentBlock(ev)
	assert.NotNil(t, block.FunctionToolCall)
	assert.Equal(t, `{"arg":"val"}`, block.FunctionToolCall.Arguments)

	id, ok := getItemID(block)
	assert.True(t, ok)
	assert.Equal(t, "iid", id)
}

func TestMcpListToolsPhaseToContentBlock(t *testing.T) {
	r := newStreamReceiver(&model.Options{})

	block := r.mcpListToolsPhaseToContentBlock("iid", 4, string(responses.ResponseStatusInProgress))
	assert.NotNil(t, block.MCPListToolsResult)
	assert.NotNil(t, block.StreamingMeta)

	id, ok := getItemID(block)
	assert.True(t, ok)
	assert.Equal(t, "iid", id)

	status, ok := GetItemStatus(block)
	assert.True(t, ok)
	assert.Equal(t, string(responses.ResponseStatusInProgress), status)
}

func TestMcpListToolsPhaseToContentBlockEmptyStatus(t *testing.T) {
	r := newStreamReceiver(&model.Options{})

	block := r.mcpListToolsPhaseToContentBlock("iid", 4, "")
	assert.NotNil(t, block.MCPListToolsResult)

	_, ok := GetItemStatus(block)
	assert.False(t, ok)
}

func TestMcpCallArgumentsDeltaEventToContentBlock(t *testing.T) {
	r := newStreamReceiver(&model.Options{})
	ev := responses.ResponseMcpCallArgumentsDeltaEvent{
		ItemID:      "iid",
		OutputIndex: 6,
		Delta:       `{"key":"value"}`,
	}

	block := r.mcpCallArgumentsDeltaEventToContentBlock(ev)
	assert.NotNil(t, block.MCPToolCall)
	assert.Equal(t, `{"key":"value"}`, block.MCPToolCall.Arguments)

	id, ok := getItemID(block)
	assert.True(t, ok)
	assert.Equal(t, "iid", id)
}

func TestMcpCallPhaseToContentBlock(t *testing.T) {
	r := newStreamReceiver(&model.Options{})

	block := r.mcpCallPhaseToContentBlock("iid", 7, string(responses.ResponseStatusFailed))
	assert.NotNil(t, block.MCPToolCall)

	status, ok := GetItemStatus(block)
	assert.True(t, ok)
	assert.Equal(t, string(responses.ResponseStatusFailed), status)
}

func TestWebSearchPhaseToContentBlock(t *testing.T) {
	r := newStreamReceiver(&model.Options{})

	block := r.webSearchPhaseToContentBlock("iid", 8, string(responses.ResponseStatusCompleted))
	assert.NotNil(t, block.ServerToolCall)
	assert.Equal(t, string(ServerToolNameWebSearch), block.ServerToolCall.Name)

	status, ok := GetItemStatus(block)
	assert.True(t, ok)
	assert.Equal(t, string(responses.ResponseStatusCompleted), status)
}

func TestFileSearchPhaseToContentBlock(t *testing.T) {
	r := newStreamReceiver(&model.Options{})

	block := r.fileSearchPhaseToContentBlock("fsid", 9, string(responses.ResponseStatusInProgress))
	assert.NotNil(t, block.ServerToolCall)
	assert.Equal(t, string(ServerToolNameFileSearch), block.ServerToolCall.Name)

	id, ok := getItemID(block)
	assert.True(t, ok)
	assert.Equal(t, "fsid", id)

	status, ok := GetItemStatus(block)
	assert.True(t, ok)
	assert.Equal(t, string(responses.ResponseStatusInProgress), status)
}

func TestFileSearchPhaseToContentBlockEmptyStatus(t *testing.T) {
	r := newStreamReceiver(&model.Options{})

	block := r.fileSearchPhaseToContentBlock("fsid", 10, "")
	assert.NotNil(t, block.ServerToolCall)
	assert.Equal(t, string(ServerToolNameFileSearch), block.ServerToolCall.Name)

	_, ok := GetItemStatus(block)
	assert.False(t, ok)
}

func TestItemDoneEventToContentBlocksFileSearch(t *testing.T) {
	mockey.PatchConvey("TestItemDoneEventToContentBlocksFileSearch", t, func() {
		r := newStreamReceiver(&model.Options{})
		ev := responses.ResponseOutputItemDoneEvent{
			OutputIndex: 11,
		}

		mockey.Mock(responses.ResponseOutputItemUnion.AsAny).Return(responses.ResponseFileSearchToolCall{
			ID:      "fsid",
			Status:  responses.ResponseFileSearchToolCallStatusCompleted,
			Queries: []string{"test query"},
			Results: []responses.ResponseFileSearchToolCallResult{
				{
					FileID:   "file1",
					Filename: "doc.txt",
					Score:    0.85,
					Text:     "matched content",
				},
			},
		}).Build()

		blocks, err := r.itemDoneEventToContentBlocks(ev)
		assert.NoError(t, err)
		assert.Equal(t, 2, len(blocks))
		assert.NotNil(t, blocks[0].ServerToolCall)
		assert.NotNil(t, blocks[1].ServerToolResult)
		assert.Equal(t, string(ServerToolNameFileSearch), blocks[0].ServerToolCall.Name)
		assert.Equal(t, string(ServerToolNameFileSearch), blocks[1].ServerToolResult.Name)
	})
}

func TestItemAddedEventToContentBlockIgnoredFileSearch(t *testing.T) {
	mockey.PatchConvey("TestItemAddedEventToContentBlockIgnoredFileSearch", t, func() {
		r := newStreamReceiver(&model.Options{})

		mockey.Mock(responses.ResponseOutputItemUnion.AsAny).Return(
			responses.ResponseFileSearchToolCall{},
		).Build()

		ev := responses.ResponseOutputItemAddedEvent{
			OutputIndex: 1,
		}
		blocks, err := r.itemAddedEventToContentBlock(ev)
		assert.NoError(t, err)
		assert.Equal(t, 0, len(blocks))
	})
}

func TestMakeIndexKeyFunctions(t *testing.T) {
	assert.Equal(t, "assistant_gen_text:1:2", makeAssistantGenTextIndexKey(1, 2))
	assert.Equal(t, "reasoning:3", makeReasoningIndexKey(3))
	assert.Equal(t, "function_tool_call:4", makeFunctionToolCallIndexKey(4))
	assert.Equal(t, "server_tool_call:5", makeServerToolCallIndexKey(5))
	assert.Equal(t, "server_tool_result:6", makeServerToolResultIndexKey(6))
	assert.Equal(t, "mcp_list_tools_result:7", makeMCPListToolsResultIndexKey(7))
	assert.Equal(t, "mcp_tool_approval_request:8", makeMCPToolApprovalRequestIndexKey(8))
	assert.Equal(t, "mcp_tool_call:9", makeMCPToolCallIndexKey(9))
	assert.Equal(t, "mcp_tool_result:10", makeMCPToolResultIndexKey(10))
}

func TestNewCallbackSender(t *testing.T) {
	_, sw := schema.Pipe[*model.AgenticCallbackOutput](8)
	config := &model.AgenticConfig{}

	s := newCallbackSender(sw, config, false)
	assert.NotNil(t, s)
	assert.Equal(t, sw, s.sw)
	assert.Equal(t, config, s.config)
}

func TestCallbackSenderSendMeta(t *testing.T) {
	sr, sw := schema.Pipe[*model.AgenticCallbackOutput](8)
	r := sr.Copy(1)[0]
	s := newCallbackSender(sw, &model.AgenticConfig{}, false)

	meta := &schema.AgenticResponseMeta{}
	s.sendMeta(meta, nil)

	out, err := r.Recv()
	assert.NoError(t, err)
	assert.NotNil(t, out)
	assert.NotNil(t, out.Message.ResponseMeta)
}

func TestCallbackSenderSendBlock(t *testing.T) {
	sr, sw := schema.Pipe[*model.AgenticCallbackOutput](8)
	r := sr.Copy(1)[0]
	s := newCallbackSender(sw, &model.AgenticConfig{}, false)

	block := schema.NewContentBlock(&schema.AssistantGenText{Text: "test"})
	s.sendBlock(block, nil)

	out, err := r.Recv()
	assert.NoError(t, err)
	assert.NotNil(t, out)
	assert.Len(t, out.Message.ContentBlocks, 1)
}

func TestCallbackSenderSendError(t *testing.T) {
	sr, sw := schema.Pipe[*model.AgenticCallbackOutput](8)
	r := sr.Copy(1)[0]
	s := newCallbackSender(sw, &model.AgenticConfig{}, false)
	s.errHeader = "test error"

	s.sendMeta(nil, errors.New("error"))

	_, err := r.Recv()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "test error")
}

func TestItemDoneEventToContentBlocksToolSearchCall(t *testing.T) {
	mockey.PatchConvey("TestItemDoneEventToContentBlocksToolSearchCall", t, func() {
		r := newStreamReceiver(&model.Options{})
		ev := responses.ResponseOutputItemDoneEvent{
			OutputIndex: 9,
		}

		mockey.Mock(responses.ResponseOutputItemUnion.AsAny).Return(responses.ResponseToolSearchCall{
			ID:        "tsid",
			CallID:    "call1",
			Status:    "completed",
			Execution: responses.ResponseToolSearchCallExecutionServer,
			Arguments: map[string]any{"query": "find tools"},
		}).Build()

		blocks, err := r.itemDoneEventToContentBlocks(ev)
		assert.NoError(t, err)
		assert.Equal(t, 1, len(blocks))
		assert.NotNil(t, blocks[0].ServerToolCall)
	})
}

func TestItemDoneEventToContentBlocksToolSearchOutputItem(t *testing.T) {
	mockey.PatchConvey("TestItemDoneEventToContentBlocksToolSearchOutputItem", t, func() {
		r := newStreamReceiver(&model.Options{})
		ev := responses.ResponseOutputItemDoneEvent{
			OutputIndex: 10,
		}

		mockey.Mock(responses.ResponseOutputItemUnion.AsAny).Return(responses.ResponseToolSearchOutputItem{
			ID:     "tsoid",
			CallID: "call1",
			Status: "completed",
			Tools: []responses.ToolUnion{
				{Type: "function", Name: "tool1", Description: "desc1", Parameters: map[string]any{"type": "object"}},
			},
		}).Build()

		blocks, err := r.itemDoneEventToContentBlocks(ev)
		assert.NoError(t, err)
		assert.Equal(t, 1, len(blocks))
		assert.NotNil(t, blocks[0].ServerToolResult)
	})
}

func TestItemDoneEventToolSearchCallToContentBlocksStreamingMeta(t *testing.T) {
	mockey.PatchConvey("TestItemDoneEventToolSearchCallToContentBlocksStreamingMeta", t, func() {
		r := newStreamReceiver(&model.Options{})

		item := responses.ResponseToolSearchCall{
			ID:        "tsid",
			CallID:    "call1",
			Status:    "completed",
			Execution: responses.ResponseToolSearchCallExecutionServer,
			Arguments: map[string]any{"query": "find tools"},
		}

		block, err := r.itemDoneEventToolSearchCallToContentBlocks(0, item, &model.Options{})
		assert.NoError(t, err)
		assert.NotNil(t, block)
		assert.NotNil(t, block.StreamingMeta)
	})
}

func TestItemDoneEventToolSearchOutputItemToContentBlocksStreamingMeta(t *testing.T) {
	mockey.PatchConvey("TestItemDoneEventToolSearchOutputItemToContentBlocksStreamingMeta", t, func() {
		r := newStreamReceiver(&model.Options{})

		item := responses.ResponseToolSearchOutputItem{
			ID:     "tsoid",
			CallID: "call1",
			Status: "completed",
			Tools: []responses.ToolUnion{
				{Type: "function", Name: "tool1", Description: "desc1", Parameters: map[string]any{"type": "object"}},
			},
		}

		block, err := r.itemDoneEventToolSearchOutputItemToContentBlocks(0, item)
		assert.NoError(t, err)
		assert.NotNil(t, block)
		assert.NotNil(t, block.StreamingMeta)
	})
}

func TestMcpListToolsPhaseToContentBlockWithCache(t *testing.T) {
	r := newStreamReceiver(&model.Options{})

	k := makeMCPListToolsItemAddedEventCacheKey("iid", 4)
	r.ItemAddedEventCache[k] = responses.ResponseOutputItemMcpListTools{
		ID:          "iid",
		ServerLabel: "srv",
	}

	block := r.mcpListToolsPhaseToContentBlock("iid", 4, string(responses.ResponseStatusInProgress))
	assert.NotNil(t, block.MCPListToolsResult)
	assert.Equal(t, "srv", block.MCPListToolsResult.ServerLabel)
}

func TestMcpCallPhaseToContentBlockWithCache(t *testing.T) {
	r := newStreamReceiver(&model.Options{})

	k := makeMCPToolCallItemAddedEventCacheKey("iid", 7)
	r.ItemAddedEventCache[k] = responses.ResponseOutputItemMcpCall{
		ID:                "iid",
		ServerLabel:       "srv",
		Name:              "tool_name",
		ApprovalRequestID: "ar1",
	}

	block := r.mcpCallPhaseToContentBlock("iid", 7, string(responses.ResponseStatusInProgress))
	assert.NotNil(t, block.MCPToolCall)
	assert.Equal(t, "srv", block.MCPToolCall.ServerLabel)
	assert.Equal(t, "tool_name", block.MCPToolCall.Name)
	assert.Equal(t, "ar1", block.MCPToolCall.ApprovalRequestID)
}

func TestWebSearchPhaseToContentBlockEmptyStatus(t *testing.T) {
	r := newStreamReceiver(&model.Options{})

	block := r.webSearchPhaseToContentBlock("iid", 8, "")
	assert.NotNil(t, block.ServerToolCall)
	assert.Equal(t, string(ServerToolNameWebSearch), block.ServerToolCall.Name)

	_, ok := GetItemStatus(block)
	assert.False(t, ok)
}

func TestMcpCallPhaseToContentBlockEmptyStatus(t *testing.T) {
	r := newStreamReceiver(&model.Options{})

	block := r.mcpCallPhaseToContentBlock("iid", 7, "")
	assert.NotNil(t, block.MCPToolCall)

	_, ok := GetItemStatus(block)
	assert.False(t, ok)
}

func TestReasoningSummaryTextDeltaEventNewlinePrepend(t *testing.T) {
	r := newStreamReceiver(&model.Options{})

	// First delta at summaryIndex 0 — no newline
	ev1 := responses.ResponseReasoningSummaryTextDeltaEvent{
		ItemID:       "iid",
		OutputIndex:  2,
		SummaryIndex: 0,
		Delta:        "first",
	}
	block1 := r.reasoningSummaryTextDeltaEventToContentBlock(ev1)
	assert.Equal(t, "first", block1.Reasoning.Text)

	// Second delta at summaryIndex 1 — should prepend newline
	ev2 := responses.ResponseReasoningSummaryTextDeltaEvent{
		ItemID:       "iid",
		OutputIndex:  2,
		SummaryIndex: 1,
		Delta:        "second",
	}
	block2 := r.reasoningSummaryTextDeltaEventToContentBlock(ev2)
	assert.Equal(t, "\nsecond", block2.Reasoning.Text)

	// Third delta at summaryIndex 1 again — no newline (not new)
	ev3 := responses.ResponseReasoningSummaryTextDeltaEvent{
		ItemID:       "iid",
		OutputIndex:  2,
		SummaryIndex: 1,
		Delta:        "more",
	}
	block3 := r.reasoningSummaryTextDeltaEventToContentBlock(ev3)
	assert.Equal(t, "more", block3.Reasoning.Text)
}

func TestItemAddedEventToContentBlockReasoning(t *testing.T) {
	mockey.PatchConvey("TestItemAddedEventToContentBlockReasoning", t, func() {
		r := newStreamReceiver(&model.Options{})
		ev := responses.ResponseOutputItemAddedEvent{
			OutputIndex: 1,
		}

		mockey.Mock(responses.ResponseOutputItemUnion.AsAny).Return(responses.ResponseReasoningItem{
			ID:     "rid",
			Status: "in_progress",
		}).Build()

		blocks, err := r.itemAddedEventToContentBlock(ev)
		assert.NoError(t, err)
		assert.Equal(t, 1, len(blocks))
		assert.NotNil(t, blocks[0].Reasoning)
		assert.NotNil(t, blocks[0].StreamingMeta)
	})
}

func TestItemAddedEventToContentBlockMcpCallCaching(t *testing.T) {
	mockey.PatchConvey("TestItemAddedEventToContentBlockMcpCallCaching", t, func() {
		r := newStreamReceiver(&model.Options{})
		ev := responses.ResponseOutputItemAddedEvent{
			OutputIndex: 2,
		}

		mcpCall := responses.ResponseOutputItemMcpCall{
			ID:          "mcpid",
			ServerLabel: "srv",
			Name:        "tool",
		}
		mockey.Mock(responses.ResponseOutputItemUnion.AsAny).Return(mcpCall).Build()

		blocks, err := r.itemAddedEventToContentBlock(ev)
		assert.NoError(t, err)
		assert.Equal(t, 0, len(blocks))

		k := makeMCPToolCallItemAddedEventCacheKey("mcpid", 2)
		cached, ok := r.ItemAddedEventCache[k]
		assert.True(t, ok)
		cachedItem, ok := cached.(responses.ResponseOutputItemMcpCall)
		assert.True(t, ok)
		assert.Equal(t, "srv", cachedItem.ServerLabel)
	})
}

func TestItemAddedEventToContentBlockMcpListToolsCaching(t *testing.T) {
	mockey.PatchConvey("TestItemAddedEventToContentBlockMcpListToolsCaching", t, func() {
		r := newStreamReceiver(&model.Options{})
		ev := responses.ResponseOutputItemAddedEvent{
			OutputIndex: 3,
		}

		mcpList := responses.ResponseOutputItemMcpListTools{
			ID:          "listid",
			ServerLabel: "srv",
		}
		mockey.Mock(responses.ResponseOutputItemUnion.AsAny).Return(mcpList).Build()

		blocks, err := r.itemAddedEventToContentBlock(ev)
		assert.NoError(t, err)
		assert.Equal(t, 0, len(blocks))

		k := makeMCPListToolsItemAddedEventCacheKey("listid", 3)
		cached, ok := r.ItemAddedEventCache[k]
		assert.True(t, ok)
		cachedItem, ok := cached.(responses.ResponseOutputItemMcpListTools)
		assert.True(t, ok)
		assert.Equal(t, "srv", cachedItem.ServerLabel)
	})
}

func TestCodeInterpreterPhaseToContentBlock(t *testing.T) {
	r := newStreamReceiver(&model.Options{})

	block := r.codeInterpreterPhaseToContentBlock("ciid", 9, string(responses.ResponseStatusInProgress))
	assert.NotNil(t, block.ServerToolResult)
	assert.Equal(t, string(ServerToolNameCodeInterpreter), block.ServerToolResult.Name)

	id, ok := getItemID(block)
	assert.True(t, ok)
	assert.Equal(t, "ciid", id)

	status, ok := GetItemStatus(block)
	assert.True(t, ok)
	assert.Equal(t, string(responses.ResponseStatusInProgress), status)
}

func TestCodeInterpreterPhaseToContentBlockEmptyStatus(t *testing.T) {
	r := newStreamReceiver(&model.Options{})

	block := r.codeInterpreterPhaseToContentBlock("ciid", 10, "")
	assert.NotNil(t, block.ServerToolResult)
	assert.Equal(t, string(ServerToolNameCodeInterpreter), block.ServerToolResult.Name)

	_, ok := GetItemStatus(block)
	assert.False(t, ok)
}

func TestCodeInterpreterCodeDeltaEventToContentBlock(t *testing.T) {
	r := newStreamReceiver(&model.Options{})
	ev := responses.ResponseCodeInterpreterCallCodeDeltaEvent{
		ItemID:      "ciid",
		OutputIndex: 12,
		Delta:       "print('hello",
	}

	block := r.codeInterpreterCodeDeltaEventToContentBlock(ev)
	assert.NotNil(t, block.ServerToolResult)
	assert.Equal(t, string(ServerToolNameCodeInterpreter), block.ServerToolResult.Name)

	result, ok := block.ServerToolResult.Content.(*ServerToolResult)
	assert.True(t, ok)
	assert.NotNil(t, result.CodeInterpreter)
	assert.Equal(t, "print('hello", result.CodeInterpreter.Code)

	id, ok := getItemID(block)
	assert.True(t, ok)
	assert.Equal(t, "ciid", id)
}

func TestItemDoneEventCodeInterpreterToContentBlocks(t *testing.T) {
	mockey.PatchConvey("TestItemDoneEventCodeInterpreterToContentBlocks", t, func() {
		r := newStreamReceiver(&model.Options{})
		ev := responses.ResponseOutputItemDoneEvent{
			OutputIndex: 13,
		}

		mockey.Mock(responses.ResponseOutputItemUnion.AsAny).Return(responses.ResponseCodeInterpreterToolCall{
			ID:          "ciid",
			Status:      responses.ResponseCodeInterpreterToolCallStatusCompleted,
			Code:        "x = 1 + 1\nprint(x)",
			ContainerID: "container123",
			Outputs:     []responses.ResponseCodeInterpreterToolCallOutputUnion{},
		}).Build()

		blocks, err := r.itemDoneEventToContentBlocks(ev)
		assert.NoError(t, err)
		assert.Equal(t, 2, len(blocks))
		assert.NotNil(t, blocks[0].ServerToolCall)
		assert.NotNil(t, blocks[1].ServerToolResult)
		assert.Equal(t, string(ServerToolNameCodeInterpreter), blocks[0].ServerToolCall.Name)
		assert.Equal(t, string(ServerToolNameCodeInterpreter), blocks[1].ServerToolResult.Name)
	})
}

func TestItemAddedEventToContentBlockCodeInterpreter(t *testing.T) {
	mockey.PatchConvey("TestItemAddedEventToContentBlockCodeInterpreter", t, func() {
		r := newStreamReceiver(&model.Options{})

		mockey.Mock(responses.ResponseOutputItemUnion.AsAny).Return(
			responses.ResponseCodeInterpreterToolCall{
				ID:          "ci1",
				Code:        "print('hello')",
				ContainerID: "container123",
				Status:      "in_progress",
				Outputs: []responses.ResponseCodeInterpreterToolCallOutputUnion{
					{
						Type: "logs",
						Logs: "hello",
					},
				},
			},
		).Build()

		ev := responses.ResponseOutputItemAddedEvent{
			OutputIndex: 1,
		}
		blocks, err := r.itemAddedEventToContentBlock(ev)
		assert.NoError(t, err)
		assert.Equal(t, 2, len(blocks))
		assert.NotNil(t, blocks[0].ServerToolCall)
		assert.NotNil(t, blocks[1].ServerToolResult)
	})
}

func TestImageGenerationPhaseToContentBlock(t *testing.T) {
	r := newStreamReceiver(&model.Options{})

	block := r.imageGenerationPhaseToContentBlock("igid", 14, string(responses.ResponseStatusInProgress))
	assert.NotNil(t, block.ServerToolResult)
	assert.Equal(t, string(ServerToolNameImageGeneration), block.ServerToolResult.Name)

	id, ok := getItemID(block)
	assert.True(t, ok)
	assert.Equal(t, "igid", id)

	status, ok := GetItemStatus(block)
	assert.True(t, ok)
	assert.Equal(t, string(responses.ResponseStatusInProgress), status)
}

func TestImageGenerationPartialImageEventToContentBlock(t *testing.T) {
	r := newStreamReceiver(&model.Options{})
	ev := responses.ResponseImageGenCallPartialImageEvent{
		ItemID:          "igid",
		OutputIndex:     15,
		PartialImageB64: "partial_base64_data",
	}

	block := r.imageGenerationPartialImageEventToContentBlock(ev)
	assert.NotNil(t, block.ServerToolResult)
	assert.Equal(t, string(ServerToolNameImageGeneration), block.ServerToolResult.Name)

	result, ok := block.ServerToolResult.Content.(*ServerToolResult)
	assert.True(t, ok)
	assert.NotNil(t, result.ImageGeneration)
	assert.Equal(t, "partial_base64_data", result.ImageGeneration.ImageBase64)

	id, ok := getItemID(block)
	assert.True(t, ok)
	assert.Equal(t, "igid", id)
}

func TestItemDoneEventImageGenerationToContentBlocks(t *testing.T) {
	mockey.PatchConvey("TestItemDoneEventImageGenerationToContentBlocks", t, func() {
		r := newStreamReceiver(&model.Options{})
		ev := responses.ResponseOutputItemDoneEvent{
			OutputIndex: 16,
		}

		mockey.Mock(responses.ResponseOutputItemUnion.AsAny).Return(responses.ResponseOutputItemImageGenerationCall{
			ID:     "igid",
			Status: "completed",
			Result: "full_base64_image",
		}).Build()

		blocks, err := r.itemDoneEventToContentBlocks(ev)
		assert.NoError(t, err)
		assert.Equal(t, 2, len(blocks))
		assert.NotNil(t, blocks[0].ServerToolCall)
		assert.NotNil(t, blocks[1].ServerToolResult)
		assert.Equal(t, string(ServerToolNameImageGeneration), blocks[0].ServerToolCall.Name)
		assert.Equal(t, string(ServerToolNameImageGeneration), blocks[1].ServerToolResult.Name)
	})
}

func TestItemAddedEventToContentBlockIgnoredImageGeneration(t *testing.T) {
	mockey.PatchConvey("TestItemAddedEventToContentBlockIgnoredImageGeneration", t, func() {
		r := newStreamReceiver(&model.Options{})

		mockey.Mock(responses.ResponseOutputItemUnion.AsAny).Return(
			responses.ResponseOutputItemImageGenerationCall{},
		).Build()

		ev := responses.ResponseOutputItemAddedEvent{
			OutputIndex: 1,
		}
		blocks, err := r.itemAddedEventToContentBlock(ev)
		assert.NoError(t, err)
		assert.Equal(t, 0, len(blocks))
	})
}

func TestItemDoneEventShellCallToContentBlock(t *testing.T) {
	mockey.PatchConvey("TestItemDoneEventShellCallToContentBlock", t, func() {
		r := newStreamReceiver(&model.Options{})
		ev := responses.ResponseOutputItemDoneEvent{
			OutputIndex: 20,
		}

		mockey.Mock(responses.ResponseOutputItemUnion.AsAny).Return(responses.ResponseFunctionShellToolCall{
			ID:     "shell1",
			Status: "completed",
			Action: responses.ResponseFunctionShellToolCallAction{
				Commands: []string{"ls"},
			},
			Environment: responses.ResponseFunctionShellToolCallEnvironmentUnion{
				Type: "local",
			},
		}).Build()

		blocks, err := r.itemDoneEventToContentBlocks(ev)
		assert.NoError(t, err)
		assert.Equal(t, 1, len(blocks))
		assert.NotNil(t, blocks[0].ServerToolCall)
		assert.Equal(t, string(ServerToolNameShell), blocks[0].ServerToolCall.Name)
	})
}

func TestItemDoneEventShellOutputToContentBlock(t *testing.T) {
	mockey.PatchConvey("TestItemDoneEventShellOutputToContentBlock", t, func() {
		r := newStreamReceiver(&model.Options{})
		ev := responses.ResponseOutputItemDoneEvent{
			OutputIndex: 21,
		}

		mockey.Mock(responses.ResponseOutputItemUnion.AsAny).Return(responses.ResponseFunctionShellToolCallOutput{
			ID:     "shell_out1",
			Status: "completed",
			Output: []responses.ResponseFunctionShellToolCallOutputOutput{
				{
					Stdout: "output",
					Outcome: responses.ResponseFunctionShellToolCallOutputOutputOutcomeUnion{
						Type:     "exit",
						ExitCode: 0,
					},
				},
			},
		}).Build()

		blocks, err := r.itemDoneEventToContentBlocks(ev)
		assert.NoError(t, err)
		assert.Equal(t, 1, len(blocks))
		assert.NotNil(t, blocks[0].ServerToolResult)
		assert.Equal(t, string(ServerToolNameShell), blocks[0].ServerToolResult.Name)
	})
}

func TestItemAddedEventToContentBlockShell(t *testing.T) {
	mockey.PatchConvey("TestItemAddedEventToContentBlockShellCall", t, func() {
		r := newStreamReceiver(&model.Options{})

		mockey.Mock(responses.ResponseOutputItemUnion.AsAny).Return(
			responses.ResponseFunctionShellToolCall{
				ID:     "shell1",
				CallID: "call_shell1",
				Status: "in_progress",
				Action: responses.ResponseFunctionShellToolCallAction{
					Commands: []string{"ls -la"},
				},
				Environment: responses.ResponseFunctionShellToolCallEnvironmentUnion{
					Type: "local",
				},
			},
		).Build()

		ev := responses.ResponseOutputItemAddedEvent{
			OutputIndex: 1,
		}
		blocks, err := r.itemAddedEventToContentBlock(ev)
		assert.NoError(t, err)
		assert.Equal(t, 1, len(blocks))
		assert.NotNil(t, blocks[0].ServerToolCall)
		assert.Equal(t, string(ServerToolNameShell), blocks[0].ServerToolCall.Name)
	})

	mockey.PatchConvey("TestItemAddedEventToContentBlockShellOutput", t, func() {
		r := newStreamReceiver(&model.Options{})

		mockey.Mock(responses.ResponseOutputItemUnion.AsAny).Return(
			responses.ResponseFunctionShellToolCallOutput{
				ID:     "shellout1",
				CallID: "call_shell1",
				Status: "in_progress",
				Output: []responses.ResponseFunctionShellToolCallOutputOutput{
					{
						Stdout: "output",
						Outcome: responses.ResponseFunctionShellToolCallOutputOutputOutcomeUnion{
							Type:     "exit",
							ExitCode: 0,
						},
					},
				},
			},
		).Build()

		ev := responses.ResponseOutputItemAddedEvent{
			OutputIndex: 1,
		}
		blocks, err := r.itemAddedEventToContentBlock(ev)
		assert.NoError(t, err)
		assert.Equal(t, 1, len(blocks))
		assert.NotNil(t, blocks[0].ServerToolResult)
		assert.Equal(t, string(ServerToolNameShell), blocks[0].ServerToolResult.Name)
	})
}

func TestItemAddedEventToContentBlockOutputMessageCaching(t *testing.T) {
	for _, phase := range []string{"commentary", "final_answer", "", "future_phase"} {
		t.Run("phase="+phase, func(t *testing.T) {
			r := newStreamReceiver(&model.Options{})
			// 同一 ItemID 和 OutputIndex 的不同类型缓存不能互相覆盖或清理。
			mcpKey := makeMCPToolCallItemAddedEventCacheKey("msg-cache", 2)
			mcpItem := responses.ResponseOutputItemMcpCall{ID: "msg-cache", ServerLabel: "server"}
			r.ItemAddedEventCache[mcpKey] = mcpItem

			encoded, err := json.Marshal(map[string]any{
				"output_index": 2, "item": phaseTestMessage("msg-cache", phase, "in_progress", nil),
			})
			require.NoError(t, err)
			var itemAdded responses.ResponseOutputItemAddedEvent
			require.NoError(t, json.Unmarshal(encoded, &itemAdded))
			blocks, err := r.itemAddedEventToContentBlock(itemAdded)
			require.NoError(t, err)
			require.Empty(t, blocks)
			key := makeAssistantMessageItemAddedEventCacheKey("msg-cache", 2)
			cached, ok := r.ItemAddedEventCache[key].(responses.ResponseOutputMessage)
			require.True(t, ok)
			assert.Equal(t, "msg-cache", cached.ID)
			assert.Equal(t, "in_progress", string(cached.Status))
			assert.Equal(t, phase, string(cached.Phase))

			var partAdded responses.ResponseContentPartAddedEvent
			require.NoError(t, json.Unmarshal([]byte(`{
				"item_id":"msg-cache", "output_index":2, "content_index":0,
				"part":{"type":"output_text", "text":"", "annotations":[]}
			}`), &partAdded))
			added, err := r.contentPartAddedEventToContentBlock(partAdded)
			require.NoError(t, err)
			delta := r.outputTextDeltaEventToContentBlock(responses.ResponseTextDeltaEvent{
				ItemID: "msg-cache", OutputIndex: 2, ContentIndex: 0, Delta: "Checking.",
			})
			var partDone responses.ResponseContentPartDoneEvent
			require.NoError(t, json.Unmarshal([]byte(`{
				"item_id":"msg-cache", "output_index":2, "content_index":0,
				"part":{"type":"output_text", "text":"Checking.", "annotations":[]}
			}`), &partDone))
			done, err := r.contentPartDoneEventToContentBlock(partDone)
			require.NoError(t, err)
			for _, block := range []*schema.ContentBlock{added, delta, done} {
				got, known := GetItemPhase(block)
				assert.Equal(t, phase, got)
				assert.Equal(t, phase != "", known)
			}
			updates, err := r.itemDoneEventOutputMessageToContentBlock(2, responses.ResponseOutputMessage{
				ID: "msg-cache", Status: responses.ResponseOutputMessageStatusCompleted,
			})
			require.NoError(t, err)
			require.Len(t, updates, 1)
			assert.Empty(t, updates[0].AssistantGenText.Text)
			assert.NotContains(t, updates[0].Extra, itemPhaseKey)
			assert.NotContains(t, r.ItemAddedEventCache, key)
			assert.Equal(t, mcpItem, r.ItemAddedEventCache[mcpKey])
			assert.NotContains(t, r.ProcessingAssistantGenTextBlockIndex, "msg-cache")
		})
	}
}

func TestResponsesStreamMessagePhase(t *testing.T) {
	cases := []struct {
		name       string
		messages   []phaseTestStreamMessage
		closePart  bool
		doneStatus string
	}{
		{"known commentary with multiple parts", []phaseTestStreamMessage{
			{"commentary", "commentary", []string{"I will inspect.", "Then query."}},
		}, true, "completed"},
		{"final answer", []phaseTestStreamMessage{
			{"final_answer", "final_answer", []string{"The configuration is correct."}},
		}, true, "completed"},
		{"late phase", []phaseTestStreamMessage{
			{"", "commentary", []string{"I will inspect."}},
		}, true, "completed"},
		{"corrected phase", []phaseTestStreamMessage{
			{"final_answer", "commentary", []string{"I will inspect."}},
		}, true, "completed"},
		{"corrected phase with multiple parts", []phaseTestStreamMessage{
			{"final_answer", "commentary", []string{"I will inspect.", "Then query."}},
		}, true, "completed"},
		{"missing phase stays unknown", []phaseTestStreamMessage{
			{"", "", []string{"I will inspect."}},
		}, true, "completed"},
		{"missing done phase preserves added phase", []phaseTestStreamMessage{
			{"commentary", "", []string{"I will inspect."}},
		}, true, "completed"},
		{"separate messages retain separate phases", []phaseTestStreamMessage{
			{"commentary", "commentary", []string{"I will inspect."}},
			{"final_answer", "final_answer", []string{"The configuration is correct."}},
		}, true, "completed"},
		{"item done closes an unfinished part", []phaseTestStreamMessage{
			{"", "final_answer", []string{"The configuration is correct."}},
		}, false, "completed"},
		{"incomplete without phase updates every part", []phaseTestStreamMessage{
			{"", "", []string{"Partial answer.", "More partial text."}},
		}, true, "incomplete"},
		{"incomplete preserves initial phase", []phaseTestStreamMessage{
			{"commentary", "", []string{"Partial answer."}},
		}, true, "incomplete"},
		{"missing status preserves completed while phase changes", []phaseTestStreamMessage{
			{"final_answer", "commentary", []string{"I will inspect."}},
		}, true, ""},
		{"missing final metadata preserves existing values", []phaseTestStreamMessage{
			{"commentary", "", []string{"I will inspect."}},
		}, true, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := newPhaseTestModel(t, "text/event-stream", phaseTestStream(t, tc.messages, tc.closePart, tc.doneStatus))
			stream, err := m.Stream(context.Background(), []*schema.AgenticMessage{
				schema.UserAgenticMessage("Check the configuration."),
			})
			require.NoError(t, err)
			defer stream.Close()

			var chunks []*schema.AgenticMessage
			var classicChunks []*schema.Message
			for {
				chunk, recvErr := stream.Recv()
				if recvErr == io.EOF {
					break
				}
				require.NoError(t, recvErr)
				chunks = append(chunks, chunk)
				classic := &schema.Message{Role: schema.Assistant}
				for _, block := range chunk.ContentBlocks {
					require.NotNil(t, block.AssistantGenText)
					if block.AssistantGenText.Text != "" {
						id, ok := getItemID(block)
						require.True(t, ok)
						var index int
						_, err := fmt.Sscanf(id, "msg-%d", &index)
						require.NoError(t, err)
						phase, known := GetItemPhase(block)
						assert.Equal(t, tc.messages[index].initialPhase, phase)
						assert.Equal(t, tc.messages[index].initialPhase != "", known)
					}
					// 对应业务适配中的 Extra 和 StreamingMeta 复制，核验经典消息拼接也不会拼坏 phase。
					classic.AssistantGenMultiContent = append(classic.AssistantGenMultiContent, schema.MessageOutputPart{
						Type: schema.ChatMessagePartTypeText, Text: block.AssistantGenText.Text,
						Extra: block.Extra, StreamingMeta: &schema.MessageStreamingMeta{Index: block.StreamingMeta.Index},
					})
				}
				classicChunks = append(classicChunks, classic)
			}
			combined, err := schema.ConcatAgenticMessages(chunks)
			require.NoError(t, err)
			classic, err := schema.ConcatMessages(classicChunks)
			require.NoError(t, err)
			var expectedTexts, expectedPhases []string
			for _, message := range tc.messages {
				phase := message.donePhase
				if phase == "" {
					phase = message.initialPhase
				}
				for _, text := range message.texts {
					expectedTexts = append(expectedTexts, text)
					expectedPhases = append(expectedPhases, phase)
				}
			}
			require.Len(t, combined.ContentBlocks, len(expectedTexts))
			// 经典消息只合并相邻同索引的 part；后到更新可能保留为独立空正文 part。
			classicTexts := make(map[int]string)
			classicPhases := make(map[int]string)
			for _, part := range classic.AssistantGenMultiContent {
				require.NotNil(t, part.StreamingMeta)
				index := part.StreamingMeta.Index
				classicTexts[index] += part.Text
				if phase, known := GetItemPhase(&schema.ContentBlock{Extra: part.Extra}); known {
					classicPhases[index] = phase
				}
			}
			require.Len(t, classicTexts, len(expectedTexts))
			for i, block := range combined.ContentBlocks {
				assert.Equal(t, expectedTexts[i], block.AssistantGenText.Text)
				phase, known := GetItemPhase(block)
				assert.Equal(t, expectedPhases[i], phase)
				assert.Equal(t, expectedPhases[i] != "", known)
				status, known := GetItemStatus(block)
				assert.True(t, known)
				expectedStatus := tc.doneStatus
				if expectedStatus == "" {
					expectedStatus = "completed"
				}
				assert.Equal(t, expectedStatus, status)
				assert.Equal(t, expectedTexts[i], classicTexts[i])
				phase, known = classicPhases[i]
				assert.Equal(t, expectedPhases[i], phase)
				assert.Equal(t, expectedPhases[i] != "", known)
			}
		})
	}
}

type phaseTestStreamMessage struct {
	initialPhase string
	donePhase    string
	texts        []string
}

func phaseTestMessage(id, phase, status string, texts []string) map[string]any {
	parts := make([]any, 0, len(texts))
	for _, text := range texts {
		parts = append(parts, map[string]any{"type": "output_text", "text": text, "annotations": []any{}, "logprobs": []any{}})
	}
	item := map[string]any{"type": "message", "id": id, "role": "assistant", "status": status, "content": parts}
	if phase != "" {
		item["phase"] = phase
	}
	return item
}

func phaseTestResponse(items []any, status string) map[string]any {
	return map[string]any{
		"id": "resp-phase", "object": "response", "created_at": 1, "status": status, "output": items,
		"usage": map[string]any{"input_tokens": 1, "output_tokens": 1, "total_tokens": 2},
	}
}

func phaseTestStream(t *testing.T, messages []phaseTestStreamMessage, closePart bool, doneStatus string) string {
	t.Helper()
	var body bytes.Buffer
	sequence := 0
	writeEvent := func(kind string, fields map[string]any) {
		fields["type"] = kind
		fields["sequence_number"] = sequence
		sequence++
		data, err := json.Marshal(fields)
		require.NoError(t, err)
		fmt.Fprintf(&body, "event: %s\ndata: %s\n\n", kind, data)
	}
	writeEvent("response.created", map[string]any{"response": phaseTestResponse([]any{}, "in_progress")})
	var items []any
	for index, message := range messages {
		id := fmt.Sprintf("msg-%d", index)
		writeEvent("response.output_item.added", map[string]any{
			"output_index": index, "item": phaseTestMessage(id, message.initialPhase, "in_progress", nil),
		})
		for partIndex, text := range message.texts {
			writeEvent("response.content_part.added", map[string]any{
				"item_id": id, "output_index": index, "content_index": partIndex,
				"part": map[string]any{"type": "output_text", "text": "", "annotations": []any{}, "logprobs": []any{}},
			})
			writeEvent("response.output_text.delta", map[string]any{
				"item_id": id, "output_index": index, "content_index": partIndex, "delta": text, "logprobs": []any{},
			})
			if closePart {
				writeEvent("response.content_part.done", map[string]any{
					"item_id": id, "output_index": index, "content_index": partIndex,
					"part": map[string]any{"type": "output_text", "text": text, "annotations": []any{}, "logprobs": []any{}},
				})
			}
		}
		item := phaseTestMessage(id, message.donePhase, doneStatus, message.texts)
		writeEvent("response.output_item.done", map[string]any{"output_index": index, "item": item})
		items = append(items, item)
	}
	responseStatus := "completed"
	if doneStatus == "incomplete" {
		responseStatus = "incomplete"
	}
	writeEvent("response."+responseStatus, map[string]any{"response": phaseTestResponse(items, responseStatus)})
	return body.String()
}

func newPhaseTestModel(t *testing.T, contentType, body string) (*ResponsesModel, <-chan map[string]any) {
	t.Helper()
	requests := make(chan map[string]any, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		var request map[string]any
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode Responses request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		requests <- request
		w.Header().Set("Content-Type", contentType)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	zeroRetries := 0
	m, err := NewResponsesModel(context.Background(), &ResponsesConfig{
		BaseURL: server.URL, APIKey: "test-key", Model: "test-model", MaxRetries: &zeroRetries,
	})
	require.NoError(t, err)
	return m, requests
}

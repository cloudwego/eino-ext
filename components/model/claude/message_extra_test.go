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

package claude

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloudwego/eino/schema"
)

func TestConcatMessages(t *testing.T) {
	msgs := []*schema.Message{
		{
			Extra: map[string]any{
				"key_of_string": "hi!",
				"key_of_int":    int(10),
				keyOfThinking:   "how ",
			},
		},
		{
			Extra: map[string]any{
				"key_of_string": "hello!",
				"key_of_int":    int(50),
				keyOfThinking:   "are you",
			},
		},
	}

	msg, err := schema.ConcatMessages(msgs)
	assert.NoError(t, err)
	assert.Equal(t, "hi!hello!", msg.Extra["key_of_string"])
	assert.Equal(t, int(50), msg.Extra["key_of_int"])

	reasoningContent, ok := GetThinking(msg)
	assert.Equal(t, true, ok)
	assert.Equal(t, "how are you", reasoningContent)
}

func TestCacheCreationInputTokens(t *testing.T) {
	t.Run("set and get", func(t *testing.T) {
		msg := &schema.Message{Role: schema.Assistant}
		setCacheCreationInputTokens(msg, 2048)

		tokens, ok := GetCacheCreationInputTokens(msg)
		assert.True(t, ok)
		assert.Equal(t, 2048, tokens)
	})

	t.Run("zero value is not set", func(t *testing.T) {
		msg := &schema.Message{Role: schema.Assistant}
		setCacheCreationInputTokens(msg, 0)

		_, ok := GetCacheCreationInputTokens(msg)
		assert.False(t, ok)
		assert.Nil(t, msg.Extra)
	})

	t.Run("nil message returns false", func(t *testing.T) {
		_, ok := GetCacheCreationInputTokens(nil)
		assert.False(t, ok)
	})

	t.Run("concat uses last value (streaming)", func(t *testing.T) {
		chunks := []*schema.Message{
			{Extra: map[string]any{keyOfCacheCreationInputTokens: 2048}},
			{Content: "hello"},
			{Content: " world"},
		}
		msg, err := schema.ConcatMessages(chunks)
		assert.NoError(t, err)

		tokens, ok := GetCacheCreationInputTokens(msg)
		assert.True(t, ok)
		assert.Equal(t, 2048, tokens)
	})
}

func TestConvOutputMessageCacheCreation(t *testing.T) {
	t.Run("sets cache_creation when present", func(t *testing.T) {
		msg, err := convOutputMessage(&anthropic.Message{
			StopReason: anthropic.StopReasonEndTurn,
			Usage: anthropic.Usage{
				InputTokens:              100,
				CacheReadInputTokens:     1024,
				CacheCreationInputTokens: 2048,
				OutputTokens:             50,
			},
		})
		assert.NoError(t, err)

		tokens, ok := GetCacheCreationInputTokens(msg)
		assert.True(t, ok)
		assert.Equal(t, 2048, tokens)

		assert.Equal(t, 1024, msg.ResponseMeta.Usage.PromptTokenDetails.CachedTokens)
	})

	t.Run("no Extra when no cache activity", func(t *testing.T) {
		msg, err := convOutputMessage(&anthropic.Message{
			StopReason: anthropic.StopReasonEndTurn,
			Usage: anthropic.Usage{
				InputTokens:  100,
				OutputTokens: 50,
			},
		})
		assert.NoError(t, err)

		_, ok := GetCacheCreationInputTokens(msg)
		assert.False(t, ok)
	})
}

func TestCacheCreationInputTokensByTTL(t *testing.T) {
	tests := []struct {
		name      string
		usage     string
		aggregate int
		want      map[CacheTTL]int
	}{
		{
			name:      "mostly five minutes",
			usage:     `{"cache_creation_input_tokens":160,"cache_creation":{"ephemeral_5m_input_tokens":120,"ephemeral_1h_input_tokens":40}}`,
			aggregate: 160,
			want:      map[CacheTTL]int{CacheTTL5m: 120, CacheTTL1h: 40},
		},
		{
			name:      "mostly one hour",
			usage:     `{"cache_creation_input_tokens":160,"cache_creation":{"ephemeral_5m_input_tokens":40,"ephemeral_1h_input_tokens":120}}`,
			aggregate: 160,
			want:      map[CacheTTL]int{CacheTTL5m: 40, CacheTTL1h: 120},
		},
		{
			name:      "aggregate only",
			usage:     `{"cache_creation_input_tokens":160}`,
			aggregate: 160,
		},
		{
			name:  "explicit zero",
			usage: `{"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":0}}`,
			want:  map[CacheTTL]int{CacheTTL5m: 0, CacheTTL1h: 0},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// The SDK exposes the TTL breakdown on the message and message_start.
			// The cumulative message_delta can carry the aggregate without the split.
			message := `{"id":"msg_test","type":"message","role":"assistant","content":[],"usage":` + tc.usage + `}`
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct{ Stream bool }
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				if req.Stream {
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprintf(w, "event: message_start\ndata: "+`{"type":"message_start","message":%s}`+"\n\n", message)
					fmt.Fprintf(w, "event: message_delta\ndata: "+`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"cache_creation_input_tokens":%d}}`+"\n\n", tc.aggregate)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, message)
			}))
			defer server.Close()

			ctx := context.Background()
			model, err := NewChatModel(ctx, &Config{APIKey: "test-key", Model: "test", BaseURL: &server.URL})
			require.NoError(t, err)
			input := []*schema.Message{schema.UserMessage("hello")}
			generated, err := model.Generate(ctx, input)
			require.NoError(t, err)
			stream, err := model.Stream(ctx, input)
			require.NoError(t, err)
			joined, err := schema.ConcatMessageStream(stream)
			require.NoError(t, err)

			for _, msg := range []*schema.Message{generated, joined} {
				assert.Equal(t, tc.aggregate, msg.ResponseMeta.Usage.PromptTokenDetails.CacheWriteTokens)
				for _, ttl := range []CacheTTL{CacheTTL5m, CacheTTL1h} {
					want, present := tc.want[ttl]
					tokens, ok := GetCacheCreationInputTokensByTTL(msg, ttl)
					assert.Equal(t, present, ok, ttl)
					assert.Equal(t, want, tokens, ttl)
				}
			}
		})
	}
}

func TestGetCallbackOutputNoExtra(t *testing.T) {
	cm := &ChatModel{model: "test"}
	msg := &schema.Message{
		Role:    schema.Assistant,
		Content: "hello",
		ResponseMeta: &schema.ResponseMeta{
			Usage: &schema.TokenUsage{
				PromptTokens:     100,
				CompletionTokens: 50,
			},
		},
	}
	setCacheCreationInputTokens(msg, 2048)

	out := cm.getCallbackOutput(msg)
	assert.Nil(t, out.Extra)

	tokens, ok := GetCacheCreationInputTokens(out.Message)
	assert.True(t, ok)
	assert.Equal(t, 2048, tokens)
}

func TestSetMessageBreakpointOfClaude(t *testing.T) {
	msg := &schema.Message{
		Role:    schema.System,
		Content: "test",
		Extra: map[string]any{
			"test": "test",
		},
	}

	msg_ := SetMessageBreakpoint(msg)
	assert.Len(t, msg.Extra, 1)
	assert.Len(t, msg_.Extra, 2)
}

func TestSetToolInfoBreakpointOfClaude(t *testing.T) {
	toolInfo := &schema.ToolInfo{
		Name: "test",
		Desc: "test",
		Extra: map[string]any{
			"test": "test",
		},
	}

	toolInfo_ := SetToolInfoBreakpoint(toolInfo)
	assert.Len(t, toolInfo.Extra, 1)
	assert.Len(t, toolInfo_.Extra, 2)
}

func TestSetMessageCacheControl(t *testing.T) {
	msg := &schema.Message{
		Role:    schema.System,
		Content: "test",
		Extra: map[string]any{
			"test": "test",
		},
	}

	t.Run("with TTL", func(t *testing.T) {
		msg_ := SetMessageCacheControl(msg, &CacheControl{TTL: CacheTTL1h})
		assert.Len(t, msg.Extra, 1)
		assert.Len(t, msg_.Extra, 3) // test + breakpoint + ttl
		assert.True(t, isBreakpointMessage(msg_))
		assert.Equal(t, CacheTTL1h, getMessageBreakpointCacheControl(msg_).TTL)
	})

	t.Run("with nil ctrl", func(t *testing.T) {
		msg_ := SetMessageCacheControl(msg, nil)
		assert.Len(t, msg_.Extra, 2) // test + breakpoint
		assert.True(t, isBreakpointMessage(msg_))
		assert.Nil(t, getMessageBreakpointCacheControl(msg_))
	})

	t.Run("with zero-value ctrl", func(t *testing.T) {
		msg_ := SetMessageCacheControl(msg, &CacheControl{})
		assert.Len(t, msg_.Extra, 2) // test + breakpoint
		assert.True(t, isBreakpointMessage(msg_))
		assert.Nil(t, getMessageBreakpointCacheControl(msg_))
	})
}

func TestSetToolInfoCacheControl(t *testing.T) {
	toolInfo := &schema.ToolInfo{
		Name: "test",
		Desc: "test",
		Extra: map[string]any{
			"test": "test",
		},
	}

	t.Run("with TTL", func(t *testing.T) {
		toolInfo_ := SetToolInfoCacheControl(toolInfo, &CacheControl{TTL: CacheTTL5m})
		assert.Len(t, toolInfo.Extra, 1)
		assert.Len(t, toolInfo_.Extra, 3)
		assert.True(t, isBreakpointTool(toolInfo_))
		assert.Equal(t, CacheTTL5m, getToolBreakpointCacheControl(toolInfo_).TTL)
	})

	t.Run("with nil ctrl", func(t *testing.T) {
		toolInfo_ := SetToolInfoCacheControl(toolInfo, nil)
		assert.Len(t, toolInfo_.Extra, 2)
		assert.True(t, isBreakpointTool(toolInfo_))
		assert.Nil(t, getToolBreakpointCacheControl(toolInfo_))
	})

	t.Run("with zero-value ctrl", func(t *testing.T) {
		toolInfo_ := SetToolInfoCacheControl(toolInfo, &CacheControl{})
		assert.Len(t, toolInfo_.Extra, 2)
		assert.True(t, isBreakpointTool(toolInfo_))
		assert.Nil(t, getToolBreakpointCacheControl(toolInfo_))
	})
}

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

package agenticclaude

import (
	"context"
	"time"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

// RequestParamsModifier returns the Anthropic request parameters to send.
// Treat messages as read-only. Leading system messages move to params.System,
// and adjacent tool results or system messages may be merged, so messages
// and params.Messages do not necessarily have matching indexes.
// The params value is a shallow copy. Copy any slices, maps, or pointers shared with
// the input or model configuration before modifying their contents.
type RequestParamsModifier func(ctx context.Context, messages []*schema.AgenticMessage,
	params anthropic.MessageNewParams) (anthropic.MessageNewParams, error)

type claudeOptions struct {
	requestParamsModifier  RequestParamsModifier
	serverTools            []*ServerToolConfig
	customHeaders          map[string]string
	extraFields            map[string]any
	responseExtraFieldKeys map[string]struct{}
	requestTimeout         time.Duration
}

// WithServerTools specifies server-side tools available to the model.
func WithServerTools(tools []*ServerToolConfig) model.Option {
	return model.WrapImplSpecificOptFn(func(o *claudeOptions) {
		o.serverTools = tools
	})
}

// WithCustomHeaders specifies custom HTTP headers to include in API requests.
func WithCustomHeaders(headers map[string]string) model.Option {
	return model.WrapImplSpecificOptFn(func(o *claudeOptions) {
		o.customHeaders = headers
	})
}

// WithExtraFields sets extra fields to include in the request body.
// These fields will be merged into the top-level JSON request body, overriding any existing fields with the same key.
//
// Example:
//
//	WithExtraFields(map[string]any{
//	    "service_tier": "default",
//	    "metadata": map[string]any{"user_id": "user_123"},
//	})
//
// The resulting request body will be:
//
//	{
//	    "model": "claude-sonnet-4-20250514",
//	    "messages": [...],
//	    "service_tier": "default",
//	    "metadata": {"user_id": "user_123"}
//	}
func WithExtraFields(fields map[string]any) model.Option {
	return model.WrapImplSpecificOptFn(func(o *claudeOptions) {
		o.extraFields = fields
	})
}

// WithRequestParamsModifier applies modifier once per Generate or Stream call
// after request parameters are built and before serialization. An error stops
// the call before the request is sent. WithExtraFields is applied afterward
// and can override fields in the returned parameters.
func WithRequestParamsModifier(modifier RequestParamsModifier) model.Option {
	return model.WrapImplSpecificOptFn(func(o *claudeOptions) {
		o.requestParamsModifier = modifier
	})
}

// WithRequestTimeout sets the timeout for each API request.
// This overrides the RequestTimeout set in Config for a single call.
func WithRequestTimeout(d time.Duration) model.Option {
	return model.WrapImplSpecificOptFn(func(o *claudeOptions) {
		o.requestTimeout = d
	})
}

// WithResponseExtraFields preserves response extra fields with the given
// top-level keys for this call. Passing no keys preserves all extra fields.
// Without this option, no response extra fields are preserved.
func WithResponseExtraFields(keys ...string) model.Option {
	fieldKeys := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		fieldKeys[key] = struct{}{}
	}
	return model.WrapImplSpecificOptFn(func(o *claudeOptions) {
		o.responseExtraFieldKeys = fieldKeys
	})
}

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

package agenticark

import (
	"github.com/cloudwego/eino/components/model"
	"github.com/volcengine/volcengine-go-sdk/service/arkruntime/model/contextmanagement"
	"github.com/volcengine/volcengine-go-sdk/service/arkruntime/model/responses"
)

type arkOptions struct {
	serviceTier       *responses.ResponsesServiceTier_Enum
	promptCacheKey    string
	reasoning         *responses.ResponsesReasoning
	thinking          *responses.ResponsesThinking
	maxToolCalls      *int64
	parallelToolCalls *bool
	text              *responses.ResponsesText

	serverTools []*ServerToolConfig
	mcpTools    []*responses.ToolMcp

	contextManagement *contextmanagement.ContextManagement
	customHeaders     map[string]string

	headPreviousResponseID *string
	expireAtSec            *int64
}

// WithServiceTier overrides Config.ServiceTier for this request.
func WithServiceTier(serviceTier responses.ResponsesServiceTier_Enum) model.Option {
	return model.WrapImplSpecificOptFn(func(o *arkOptions) {
		o.serviceTier = &serviceTier
	})
}

// WithPromptCacheKey overrides the configured key for one request.
// An empty key clears it for that request.
func WithPromptCacheKey(key string) model.Option {
	return model.WrapImplSpecificOptFn(func(o *arkOptions) {
		o.promptCacheKey = key
	})
}

// WithHeadPreviousResponseID sets a response ID from a previous ResponsesAPI call.
// This ID links the current request to a previous conversation context, enabling
// features like conversation continuation and prefix caching.
// In populateCache, an auto-discovered response ID from input messages takes
// priority over this option.
// The referenced response must be cached before use.
func WithHeadPreviousResponseID(id string) model.Option {
	return model.WrapImplSpecificOptFn(func(o *arkOptions) {
		o.headPreviousResponseID = &id
	})
}

func WithReasoning(reasoning *responses.ResponsesReasoning) model.Option {
	return model.WrapImplSpecificOptFn(func(o *arkOptions) {
		o.reasoning = reasoning
	})
}

func WithThinking(thinking *responses.ResponsesThinking) model.Option {
	return model.WrapImplSpecificOptFn(func(o *arkOptions) {
		o.thinking = thinking
	})
}

func WithText(text *responses.ResponsesText) model.Option {
	return model.WrapImplSpecificOptFn(func(o *arkOptions) {
		o.text = text
	})
}

func WithMaxToolCalls(maxToolCalls int64) model.Option {
	return model.WrapImplSpecificOptFn(func(o *arkOptions) {
		o.maxToolCalls = &maxToolCalls
	})
}

func WithParallelToolCalls(parallelToolCalls bool) model.Option {
	return model.WrapImplSpecificOptFn(func(o *arkOptions) {
		o.parallelToolCalls = &parallelToolCalls
	})
}

func WithServerTools(tools []*ServerToolConfig) model.Option {
	return model.WrapImplSpecificOptFn(func(o *arkOptions) {
		o.serverTools = tools
	})
}

func WithMCPTools(tools []*responses.ToolMcp) model.Option {
	return model.WrapImplSpecificOptFn(func(o *arkOptions) {
		o.mcpTools = tools
	})
}

func WithCustomHeaders(headers map[string]string) model.Option {
	return model.WrapImplSpecificOptFn(func(o *arkOptions) {
		o.customHeaders = headers
	})
}

func WithContextManagement(cm *contextmanagement.ContextManagement) model.Option {
	return model.WrapImplSpecificOptFn(func(o *arkOptions) {
		o.contextManagement = cm
	})
}

// WithExpireAtSec sets the expiration Unix timestamp (in seconds) for auto caching or prefix cache.
// This option overrides the ExpireAtSec field in Config.
func WithExpireAtSec(expireAtSec int64) model.Option {
	return model.WrapImplSpecificOptFn(func(o *arkOptions) {
		o.expireAtSec = &expireAtSec
	})
}

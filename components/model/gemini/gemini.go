/*
 * Copyright 2024 CloudWeGo Authors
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

package gemini

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"runtime/debug"
	"strings"
	"time"

	"github.com/bytedance/sonic"
	"github.com/eino-contrib/jsonschema"
	"github.com/google/uuid"
	"google.golang.org/genai"

	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/components"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

var _ model.ToolCallingChatModel = (*ChatModel)(nil)

// NewChatModel creates a new Gemini chat model instance
//
// Parameters:
//   - ctx: The context for the operation
//   - cfg: Configuration for the Gemini model
//
// Returns:
//   - model.ChatModel: A chat model interface implementation
//   - error: Any error that occurred during creation
//
// Example:
//
//	model, err := gemini.NewChatModel(ctx, &gemini.Config{
//	    Client: client,
//	    Model: "gemini-pro",
//	})
func NewChatModel(_ context.Context, cfg *Config) (*ChatModel, error) {
	return &ChatModel{
		cli: cfg.Client,

		model:                       cfg.Model,
		maxTokens:                   cfg.MaxTokens,
		temperature:                 cfg.Temperature,
		topP:                        cfg.TopP,
		topK:                        cfg.TopK,
		responseJSONSchema:          cfg.ResponseJSONSchema,
		enableCodeExecution:         cfg.EnableCodeExecution,
		enableGoogleSearch:          cfg.EnableGoogleSearch,
		enableGoogleSearchRetrieval: cfg.EnableGoogleSearchRetrieval,
		enableComputerUse:           cfg.EnableComputerUse,
		enableURLContext:            cfg.EnableURLContext,
		enableFileSearch:            cfg.EnableFileSearch,
		enableGoogleMaps:            cfg.EnableGoogleMaps,
		safetySettings:              cfg.SafetySettings,
		thinkingConfig:              cfg.ThinkingConfig,
		imageConfig:                 cfg.ImageConfig,
		responseModalities:          cfg.ResponseModalities,
		mediaResolution:             cfg.MediaResolution,
		cache:                       cfg.Cache,
		responseLogprobs:            cfg.ResponseLogprobs,
		logprobs:                    cfg.Logprobs,
	}, nil
}

// Config contains the configuration options for the Gemini model
type Config struct {
	// Client is the Gemini API client instance
	// Required for making API calls to Gemini
	Client *genai.Client

	// Model specifies which Gemini model to use
	// Examples: "gemini-pro", "gemini-pro-vision", "gemini-1.5-flash"
	Model string

	// MaxTokens limits the maximum number of tokens in the response
	// Optional. Example: maxTokens := 100
	MaxTokens *int

	// Temperature controls randomness in responses
	// Range: [0.0, 1.0], where 0.0 is more focused and 1.0 is more creative
	// Optional. Example: temperature := float32(0.7)
	Temperature *float32

	// TopP controls diversity via nucleus sampling
	// Range: [0.0, 1.0], where 1.0 disables nucleus sampling
	// Optional. Example: topP := float32(0.95)
	TopP *float32

	// TopK controls diversity by limiting the top K tokens to sample from
	// Optional. Example: topK := int32(40)
	TopK *int32

	// ResponseJSONSchema defines the structure for JSON responses
	// Optional. Used when you want structured output in JSON format
	ResponseJSONSchema *jsonschema.Schema

	// EnableCodeExecution allows the model to execute code
	// Warning: Be cautious with code execution in production
	// Optional. Default: false
	EnableCodeExecution bool

	EnableGoogleSearch          *genai.GoogleSearch
	EnableGoogleSearchRetrieval *genai.GoogleSearchRetrieval
	EnableComputerUse           *genai.ComputerUse
	EnableURLContext            *genai.URLContext
	EnableFileSearch            *genai.FileSearch
	EnableGoogleMaps            *genai.GoogleMaps

	// SafetySettings configures content filtering for different harm categories
	// Controls the model's filtering behavior for potentially harmful content
	// Optional.
	SafetySettings []*genai.SafetySetting

	ThinkingConfig *genai.ThinkingConfig

	// ImageConfig is the image generation configuration.
	// Note: an error will be returned if this field is set for a model that does not support the configuration options.
	// Optional.
	ImageConfig *genai.ImageConfig

	// ResponseModalities specifies the modalities the model can return.
	// Optional.
	ResponseModalities []GeminiResponseModality

	MediaResolution genai.MediaResolution

	// Cache controls prefix cache settings for the model.
	// Optional. used to CreatePrefixCache for reused inputs.
	Cache *CacheConfig

	// ResponseLogprobs controls whether to return the log probabilities of the
	// tokens that were chosen by the model at each step.
	// When enabled, response logprobs are populated in Message.ResponseMeta.LogProbs.
	// Optional. Default: false. Configure top-K candidates via Logprobs.
	ResponseLogprobs bool

	// Logprobs specifies the number of top candidate tokens to return the
	// log probabilities for at each generation step.
	// Optional. Only takes effect when ResponseLogprobs is true.
	Logprobs *int32
}

// CacheConfig controls prefix cache settings for the model.
type CacheConfig struct {
	// TTL specifies how long cached resources remain valid (now + TTL).
	TTL time.Duration `json:"ttl,omitempty"`
	// ExpireTime sets the absolute expiration timestamp for cached resources.
	ExpireTime time.Time `json:"expireTime,omitempty"`
}

type ChatModel struct {
	cli *genai.Client

	model                       string
	maxTokens                   *int
	topP                        *float32
	temperature                 *float32
	topK                        *int32
	responseJSONSchema          *jsonschema.Schema
	tools                       []*genai.FunctionDeclaration
	origTools                   []*schema.ToolInfo
	toolChoice                  *schema.ToolChoice
	enableCodeExecution         bool
	enableGoogleSearch          *genai.GoogleSearch
	enableGoogleSearchRetrieval *genai.GoogleSearchRetrieval
	enableComputerUse           *genai.ComputerUse
	enableURLContext            *genai.URLContext
	enableFileSearch            *genai.FileSearch
	enableGoogleMaps            *genai.GoogleMaps
	safetySettings              []*genai.SafetySetting
	thinkingConfig              *genai.ThinkingConfig
	imageConfig                 *genai.ImageConfig
	responseModalities          []GeminiResponseModality
	mediaResolution             genai.MediaResolution
	cache                       *CacheConfig
	responseLogprobs            bool
	logprobs                    *int32
}

func (cm *ChatModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (message *schema.Message, err error) {

	ctx = callbacks.EnsureRunInfo(ctx, cm.GetType(), components.ComponentOfChatModel)

	modelName, nInput, genaiConf, cbConf, err := cm.genInputAndConf(input, opts...)
	if err != nil {
		return nil, fmt.Errorf("genInputAndConf for Generate failed: %w", err)
	}

	co := model.GetCommonOptions(&model.Options{
		Tools:      cm.origTools,
		ToolChoice: cm.toolChoice,
	}, opts...)
	ctx = callbacks.OnStart(ctx, &model.CallbackInput{
		Messages:   input,
		Tools:      co.Tools,
		ToolChoice: co.ToolChoice,
		Config:     cbConf,
	})
	defer func() {
		if err != nil {
			callbacks.OnError(ctx, err)
		}
	}()

	if len(input) == 0 {
		return nil, fmt.Errorf("gemini input is empty")
	}
	contents, err := convSchemaMessages(nInput)
	if err != nil {
		return nil, err
	}

	// Generate content using the Gemini API
	result, err := cm.cli.Models.GenerateContent(ctx, modelName, contents, genaiConf)
	if err != nil {
		return nil, fmt.Errorf("send message fail: %w", err)
	}

	// Convert the API response to schema.Message format
	message, err = convResponse(result)
	if err != nil {
		return nil, fmt.Errorf("convert response fail: %w", err)
	}

	callbacks.OnEnd(ctx, convCallbackOutput(message, cbConf))
	return message, nil
}

func (cm *ChatModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (result *schema.StreamReader[*schema.Message], err error) {

	ctx = callbacks.EnsureRunInfo(ctx, cm.GetType(), components.ComponentOfChatModel)

	modelName, nInput, genaiConf, cbConf, err := cm.genInputAndConf(input, opts...)
	if err != nil {
		return nil, fmt.Errorf("genInputAndConf for Stream failed: %w", err)
	}

	co := model.GetCommonOptions(&model.Options{
		Tools:      cm.origTools,
		ToolChoice: cm.toolChoice,
	}, opts...)
	ctx = callbacks.OnStart(ctx, &model.CallbackInput{
		Messages:   input,
		Tools:      co.Tools,
		ToolChoice: co.ToolChoice,
		Config:     cbConf,
	})
	defer func() {
		if err != nil {
			callbacks.OnError(ctx, err)
		}
	}()

	if len(input) == 0 {
		return nil, fmt.Errorf("gemini input is empty")
	}

	contents, err := convSchemaMessages(nInput)
	if err != nil {
		return nil, fmt.Errorf("convert schema message fail: %w", err)
	}
	resultIter := cm.cli.Models.GenerateContentStream(ctx, modelName, contents, genaiConf)

	sr, sw := schema.Pipe[*model.CallbackOutput](1)
	go func() {
		defer func() {
			pe := recover()

			if pe != nil {
				_ = sw.Send(nil, newPanicErr(pe, debug.Stack()))
			}
			sw.Close()
		}()
		for resp, err_ := range resultIter {
			if err_ != nil {
				// The SDK can report a JSON error when cancellation interrupts an
				// SSE event. Preserve the request's context error for both callbacks
				// and stream consumers instead of reporting the partial event.
				if ctxErr := ctx.Err(); ctxErr != nil {
					err_ = ctxErr
				}
				sw.Send(nil, err_)
				return
			}
			message, err_ := convResponse(resp)
			if err_ != nil {
				sw.Send(nil, err_)
				return
			}
			closed := sw.Send(convCallbackOutput(message, cbConf), nil)
			if closed {
				return
			}
		}
	}()
	srList := sr.Copy(2)
	callbacks.OnEndWithStreamOutput(ctx, srList[0])
	return schema.StreamReaderWithConvert(srList[1], func(t *model.CallbackOutput) (*schema.Message, error) {
		return t.Message, nil
	}), nil
}

func (cm *ChatModel) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	if len(tools) == 0 {
		return nil, errors.New("no tools to bind")
	}
	gTools, err := cm.toGeminiTools(tools)
	if err != nil {
		return nil, fmt.Errorf("convert to gemini tools fail: %w", err)
	}

	tc := schema.ToolChoiceAllowed
	ncm := *cm
	ncm.toolChoice = &tc
	ncm.tools = gTools
	ncm.origTools = tools
	return &ncm, nil
}

func (cm *ChatModel) BindTools(tools []*schema.ToolInfo) error {
	if len(tools) == 0 {
		return errors.New("no tools to bind")
	}
	gTools, err := cm.toGeminiTools(tools)
	if err != nil {
		return err
	}

	cm.tools = gTools
	cm.origTools = tools
	tc := schema.ToolChoiceAllowed
	cm.toolChoice = &tc
	return nil
}

func (cm *ChatModel) BindForcedTools(tools []*schema.ToolInfo) error {
	if len(tools) == 0 {
		return errors.New("no tools to bind")
	}
	gTools, err := cm.toGeminiTools(tools)
	if err != nil {
		return err
	}

	cm.tools = gTools
	cm.origTools = tools
	tc := schema.ToolChoiceForced
	cm.toolChoice = &tc
	return nil
}

// CreatePrefixCache assembles inputs the same as Generate/Stream and writes
// the final system instruction, tools, and messages into a reusable prefix cache.
func (cm *ChatModel) CreatePrefixCache(ctx context.Context, prefixMsgs []*schema.Message, opts ...model.Option) (
	*genai.CachedContent, error) {

	modelName, inputMsgs, genaiConf, _, err := cm.genInputAndConf(prefixMsgs, opts...)
	if err != nil {
		return nil, fmt.Errorf("genInputAndConf for CreatePrefixCache failed: %w", err)
	}

	contents, err := convSchemaMessages(inputMsgs)
	if err != nil {
		return nil, err
	}

	cachedContent, err := cm.cli.Caches.Create(ctx, modelName, &genai.CreateCachedContentConfig{
		Contents:          contents,
		SystemInstruction: genaiConf.SystemInstruction,
		Tools:             genaiConf.Tools,
		ToolConfig:        genaiConf.ToolConfig,
		TTL: func() time.Duration {
			if cm.cache != nil {
				return cm.cache.TTL
			}
			return 0
		}(),
		ExpireTime: func() time.Time {
			if cm.cache != nil {
				return cm.cache.ExpireTime
			}
			return time.Time{}
		}(),
	})
	if err != nil {
		return nil, fmt.Errorf("create cache failed: %w", err)
	}

	return cachedContent, nil
}

func populateToolChoice(m *genai.GenerateContentConfig, toolChoice *schema.ToolChoice, allowedToolNames []string) error {
	if toolChoice == nil {
		return nil
	}

	validateAllowedToolNames := func() error {
		if len(allowedToolNames) > 0 {
			toolsMap := make(map[string]bool, len(m.Tools))
			for _, tools := range m.Tools {
				for _, functions := range tools.FunctionDeclarations {
					toolsMap[functions.Name] = true
				}
			}
			for _, name := range allowedToolNames {
				if !toolsMap[name] {
					return fmt.Errorf("allowed tool %s not found in request tools", name)
				}
			}
		}
		return nil
	}
	switch *toolChoice {
	case schema.ToolChoiceForbidden:
		m.ToolConfig = &genai.ToolConfig{FunctionCallingConfig: &genai.FunctionCallingConfig{
			Mode: genai.FunctionCallingConfigModeNone,
		}}
		return nil
	case schema.ToolChoiceAllowed:
		if len(allowedToolNames) > 0 {
			if err := validateAllowedToolNames(); err != nil {
				return err
			}
			m.ToolConfig = &genai.ToolConfig{FunctionCallingConfig: &genai.FunctionCallingConfig{
				Mode:                 genai.FunctionCallingConfigModeValidated,
				AllowedFunctionNames: allowedToolNames,
			}}
			return nil
		}
		m.ToolConfig = &genai.ToolConfig{FunctionCallingConfig: &genai.FunctionCallingConfig{
			Mode: genai.FunctionCallingConfigModeAuto,
		}}
		return nil
	case schema.ToolChoiceForced:
		if len(m.Tools) == 0 {
			return fmt.Errorf("tool choice is forced but tool is not provided")
		}

		if len(allowedToolNames) > 0 {
			if err := validateAllowedToolNames(); err != nil {
				return err
			}
		}

		m.ToolConfig = &genai.ToolConfig{FunctionCallingConfig: &genai.FunctionCallingConfig{
			Mode:                 genai.FunctionCallingConfigModeAny,
			AllowedFunctionNames: allowedToolNames,
		}}
		return nil
	default:
		return fmt.Errorf("unknown tool choice %s", *toolChoice)
	}

}

func (cm *ChatModel) genInputAndConf(input []*schema.Message, opts ...model.Option) (string, []*schema.Message, *genai.GenerateContentConfig, *model.Config, error) {
	commonOptions := model.GetCommonOptions(&model.Options{
		Temperature: cm.temperature,
		MaxTokens:   cm.maxTokens,
		TopP:        cm.topP,
		Tools:       nil,
		ToolChoice:  cm.toolChoice,
	}, opts...)
	geminiOptions := model.GetImplSpecificOptions(&options{
		TopK:               cm.topK,
		ResponseJSONSchema: cm.responseJSONSchema,
		ResponseModalities: cm.responseModalities,
		ImageConfig:        cm.imageConfig,
		Logprobs:           cm.logprobs,
	}, opts...)
	conf := &model.Config{}

	m := &genai.GenerateContentConfig{}
	if commonOptions.Model != nil {
		conf.Model = *commonOptions.Model
	} else {
		conf.Model = cm.model
	}
	m.SafetySettings = cm.safetySettings

	tools := cm.tools
	if commonOptions.Tools != nil {
		var err error
		tools, err = cm.toGeminiTools(commonOptions.Tools)
		if err != nil {
			return "", nil, nil, nil, err
		}
	}

	if len(tools) > 0 {
		t := &genai.Tool{
			FunctionDeclarations: make([]*genai.FunctionDeclaration, len(tools)),
		}
		copy(t.FunctionDeclarations, tools)
		m.Tools = append(m.Tools, t)
	}
	if cm.enableCodeExecution {
		m.Tools = append(m.Tools, &genai.Tool{
			CodeExecution: &genai.ToolCodeExecution{},
		})
	}
	if cm.enableGoogleSearch != nil {
		m.Tools = append(m.Tools, &genai.Tool{
			GoogleSearch: cm.enableGoogleSearch,
		})
	}
	if cm.enableGoogleSearchRetrieval != nil {
		m.Tools = append(m.Tools, &genai.Tool{
			GoogleSearchRetrieval: cm.enableGoogleSearchRetrieval,
		})
	}
	if cm.enableComputerUse != nil {
		m.Tools = append(m.Tools, &genai.Tool{
			ComputerUse: cm.enableComputerUse,
		})
	}
	if cm.enableURLContext != nil {
		m.Tools = append(m.Tools, &genai.Tool{
			URLContext: cm.enableURLContext,
		})
	}
	if cm.enableFileSearch != nil {
		m.Tools = append(m.Tools, &genai.Tool{
			FileSearch: cm.enableFileSearch,
		})
	}
	if cm.enableGoogleMaps != nil {
		m.Tools = append(m.Tools, &genai.Tool{
			GoogleMaps: cm.enableGoogleMaps,
		})
	}

	m.MediaResolution = cm.mediaResolution

	if commonOptions.MaxTokens != nil {
		conf.MaxTokens = *commonOptions.MaxTokens
		m.MaxOutputTokens = int32(*commonOptions.MaxTokens)
	}
	if commonOptions.TopP != nil {
		conf.TopP = *commonOptions.TopP
		m.TopP = commonOptions.TopP
	}
	if commonOptions.Temperature != nil {
		conf.Temperature = *commonOptions.Temperature
		m.Temperature = commonOptions.Temperature
	}
	if geminiOptions.TopK != nil {
		topK := float32(*geminiOptions.TopK)
		m.TopK = &topK
	}

	err := populateToolChoice(m, commonOptions.ToolChoice, commonOptions.AllowedToolNames)
	if err != nil {
		return "", nil, nil, nil, err
	}

	// When using built-in tools (e.g. GoogleSearch, URLContext) alongside function calling,
	// the Gemini API requires IncludeServerSideToolInvocations to be enabled.
	hasBuiltInTools := cm.enableGoogleSearch != nil || cm.enableGoogleSearchRetrieval != nil ||
		cm.enableCodeExecution || cm.enableComputerUse != nil || cm.enableURLContext != nil ||
		cm.enableFileSearch != nil || cm.enableGoogleMaps != nil
	if hasBuiltInTools && len(tools) > 0 {
		if cm.cli.ClientConfig().Backend == genai.BackendVertexAI {
			return "", nil, nil, nil, fmt.Errorf("combining built-in tools with function calling requires IncludeServerSideToolInvocations, which is not supported by the Vertex AI backend")
		}
		if m.ToolConfig == nil {
			m.ToolConfig = &genai.ToolConfig{}
		}
		m.ToolConfig.IncludeServerSideToolInvocations = genai.Ptr(true)
		// AUTO mode is not supported when IncludeServerSideToolInvocations is enabled; default to VALIDATED.
		if m.ToolConfig.FunctionCallingConfig == nil {
			m.ToolConfig.FunctionCallingConfig = &genai.FunctionCallingConfig{Mode: genai.FunctionCallingConfigModeValidated}
		} else if mode := m.ToolConfig.FunctionCallingConfig.Mode; mode == genai.FunctionCallingConfigModeAuto || mode == genai.FunctionCallingConfigModeUnspecified || mode == "" {
			m.ToolConfig.FunctionCallingConfig.Mode = genai.FunctionCallingConfigModeValidated
		}
	}

	if geminiOptions.ResponseJSONSchema != nil {
		m.ResponseMIMEType = "application/json"
		m.ResponseJsonSchema = geminiOptions.ResponseJSONSchema
	}

	if len(geminiOptions.ResponseModalities) > 0 {
		m.ResponseModalities = make([]string, len(geminiOptions.ResponseModalities))
		for i, v := range geminiOptions.ResponseModalities {
			m.ResponseModalities[i] = string(v)
		}
	}

	nInput := make([]*schema.Message, len(input))
	copy(nInput, input)
	if len(input) > 1 && input[0].Role == schema.System {
		var err error
		m.SystemInstruction, err = convSchemaMessage(input[0])
		if err != nil {
			return "", nil, nil, nil, fmt.Errorf("failed to convert system instruction: %w", err)
		}
		nInput = input[1:]
	}

	m.ThinkingConfig = cm.thinkingConfig
	if geminiOptions.ThinkingConfig != nil {
		m.ThinkingConfig = geminiOptions.ThinkingConfig
	}

	if geminiOptions.ImageConfig != nil {
		m.ImageConfig = geminiOptions.ImageConfig
	}

	if geminiOptions.ExtraFields != nil || geminiOptions.CustomHeaders != nil {
		m.HTTPOptions = &genai.HTTPOptions{
			ExtraBody: geminiOptions.ExtraFields,
			Headers:   geminiOptions.CustomHeaders,
		}
	}

	if len(geminiOptions.Labels) > 0 {
		if cm.cli.ClientConfig().Backend != genai.BackendVertexAI {
			return "", nil, nil, nil, fmt.Errorf("labels are only supported on the Vertex AI backend")
		}
		m.Labels = geminiOptions.Labels
	}

	if len(geminiOptions.CachedContentName) > 0 {
		m.CachedContent = geminiOptions.CachedContentName
		// remove system instruction and tools when using cached content
		m.SystemInstruction = nil
		m.Tools = nil
		m.ToolConfig = nil
	}

	m.ResponseLogprobs = cm.responseLogprobs
	if geminiOptions.ResponseLogprobs != nil {
		m.ResponseLogprobs = *geminiOptions.ResponseLogprobs
	}
	if geminiOptions.Logprobs != nil {
		m.Logprobs = geminiOptions.Logprobs
	}

	return conf.Model, nInput, m, conf, nil
}

func (cm *ChatModel) toGeminiTools(tools []*schema.ToolInfo) ([]*genai.FunctionDeclaration, error) {
	gTools := make([]*genai.FunctionDeclaration, len(tools))
	for i, tool := range tools {
		funcDecl := &genai.FunctionDeclaration{
			Name:        tool.Name,
			Description: tool.Desc,
		}

		var err error
		funcDecl.ParametersJsonSchema, err = tool.ToJSONSchema()
		if err != nil {
			return nil, fmt.Errorf("convert to json schema fail: %w", err)
		}

		gTools[i] = funcDecl
	}

	return gTools, nil
}

// convToolMessageToPart converts a tool response message into a Gemini part.
func convToolMessageToPart(toolName string, msg *schema.Message) (*genai.Part, error) {
	if len(msg.UserInputMultiContent) > 0 {
		return convMultiModalToolMessageToPart(toolName, msg.UserInputMultiContent)
	}
	response := make(map[string]any)
	err := sonic.UnmarshalString(msg.Content, &response)
	if err != nil {
		response = map[string]any{"output": msg.Content}
	}

	return genai.NewPartFromFunctionResponse(toolName, response), nil
}

func convMultiModalToolMessageToPart(toolName string, inputs []schema.MessageInputPart) (*genai.Part, error) {
	var text *string
	var parts []*genai.FunctionResponsePart
	for _, input := range inputs {
		displayName := getMultiModalToolResultDisplayName(input)
		switch input.Type {
		case schema.ChatMessagePartTypeText:
			if text != nil {
				tmp := *text + input.Text
				text = &tmp
			} else {
				text = &input.Text
			}

		case schema.ChatMessagePartTypeImageURL:
			if input.Image == nil {
				return nil, fmt.Errorf("image field must not be nil when Type is ChatMessagePartTypeImageURL in tool message")
			}
			if err := validateMediaFileID(input.Image.MessagePartCommon); err != nil {
				return nil, err
			}
			part, err := toFunctionResponsePart(input.Image.Base64Data, mediaFileURI(input.Image.URL, input.Image.FileID), input.Image.MIMEType, input.Type, displayName)
			if err != nil {
				return nil, err
			}
			parts = append(parts, part)

		case schema.ChatMessagePartTypeVideoURL:
			if input.Video == nil {
				return nil, fmt.Errorf("video field must not be nil when Type is ChatMessagePartTypeVideoURL in tool message")
			}
			if err := validateMediaFileID(input.Video.MessagePartCommon); err != nil {
				return nil, err
			}
			part, err := toFunctionResponsePart(input.Video.Base64Data, mediaFileURI(input.Video.URL, input.Video.FileID), input.Video.MIMEType, input.Type, displayName)
			if err != nil {
				return nil, err
			}
			parts = append(parts, part)

		case schema.ChatMessagePartTypeAudioURL:
			if input.Audio == nil {
				return nil, fmt.Errorf("audio field must not be nil when Type is ChatMessagePartTypeAudioURL in tool message")
			}
			if err := validateMediaFileID(input.Audio.MessagePartCommon); err != nil {
				return nil, err
			}
			part, err := toFunctionResponsePart(input.Audio.Base64Data, mediaFileURI(input.Audio.URL, input.Audio.FileID), input.Audio.MIMEType, input.Type, displayName)
			if err != nil {
				return nil, err
			}
			parts = append(parts, part)

		case schema.ChatMessagePartTypeFileURL:
			if input.File == nil {
				return nil, fmt.Errorf("file field must not be nil when Type is ChatMessagePartTypeFileURL in tool message")
			}
			if err := validateMediaFileID(input.File.MessagePartCommon); err != nil {
				return nil, err
			}
			part, err := toFunctionResponsePart(input.File.Base64Data, mediaFileURI(input.File.URL, input.File.FileID), input.File.MIMEType, input.Type, displayName)
			if err != nil {
				return nil, err
			}
			parts = append(parts, part)

		default:
			return nil, fmt.Errorf("unknown part type: %s", input.Type)
		}
	}
	response := make(map[string]any)
	if text != nil {
		err := sonic.UnmarshalString(*text, &response)
		if err != nil {
			response = map[string]any{"output": *text}
		}
	}

	return genai.NewPartFromFunctionResponseWithParts(toolName, response, parts), nil
}

func convSchemaMessages(messages []*schema.Message) ([]*genai.Content, error) {
	var result []*genai.Content

	for i := 0; i < len(messages); i++ {
		message := messages[i]
		if message == nil {
			continue
		}

		content, err := convSchemaMessage(message)
		if err != nil {
			return nil, fmt.Errorf("convert schema message fail at index %d: %w", i, err)
		}
		if content != nil {
			result = append(result, content)
		}
	}

	return mergeAdjacentToolContents(result), nil
}

// mergeAdjacentToolContents merges adjacent tool response contents into a single content.
// Gemini requires all tool responses to be in a single message when responding to parallel tool calls.
func mergeAdjacentToolContents(contents []*genai.Content) []*genai.Content {
	if len(contents) <= 1 {
		return contents
	}

	result := make([]*genai.Content, 0, len(contents))

	for _, content := range contents {
		// Check if current content is a tool response (has FunctionResponse parts)
		if len(result) > 0 && isToolResponseContent(content) && isToolResponseContent(result[len(result)-1]) {
			// Merge into the previous content
			result[len(result)-1].Parts = append(result[len(result)-1].Parts, content.Parts...)
		} else {
			result = append(result, content)
		}
	}

	return result
}

// isToolResponseContent checks if a content contains tool response parts.
func isToolResponseContent(content *genai.Content) bool {
	if content == nil || len(content.Parts) == 0 {
		return false
	}
	for _, part := range content.Parts {
		if part.FunctionResponse == nil {
			return false
		}
	}
	return true
}

func convSchemaMessage(message *schema.Message) (*genai.Content, error) {
	if message == nil {
		return nil, nil
	}

	if message.Role == schema.Tool {
		toolName := message.ToolName
		if len(toolName) == 0 {
			// For compatibility with Gemini, which does not provide a tool call id, this wrapper assigns the tool name to the tool call id field,
			// falling back to the original toolCallId if tool name is empty.
			toolName = message.ToolCallID
		}
		part, err := convToolMessageToPart(toolName, message)
		if err != nil {
			return nil, err
		}
		return &genai.Content{
			Role:  roleUser,
			Parts: []*genai.Part{part},
		}, nil
	}

	role, err := toGeminiRole(message.Role)
	if err != nil {
		return nil, err
	}

	content := &genai.Content{
		Role: role,
	}

	// Restore reasoning content as a thought part (required for gemini-3-pro-preview and later)
	if message.ReasoningContent != "" {
		thoughtPart := &genai.Part{
			Text:    message.ReasoningContent,
			Thought: true,
		}
		content.Parts = append(content.Parts, thoughtPart)
	}

	addToolCallPart := func() error {
		for i := range message.ToolCalls {
			call := &message.ToolCalls[i]
			args := make(map[string]any)
			err := sonic.UnmarshalString(call.Function.Arguments, &args)
			if err != nil {
				return fmt.Errorf("unmarshal schema tool call arguments to map[string]any fail: %w", err)
			}

			part := genai.NewPartFromFunctionCall(call.Function.Name, args)
			// Restore thought signature on the functionCall part if present.
			// Per Gemini docs (https://cloud.google.com/vertex-ai/generative-ai/docs/thought-signatures):
			// - Signatures must be returned exactly as received on functionCall parts
			// - For parallel calls: only first functionCall has signature
			// - For sequential calls: each functionCall has its own signature
			// - Omitting required signature causes 400 error on Gemini 3 Pro
			if sig := getToolCallThoughtSignature(call); len(sig) > 0 {
				part.ThoughtSignature = sig
			}
			content.Parts = append(content.Parts, part)
		}
		return nil
	}

	if len(message.UserInputMultiContent) > 0 && len(message.AssistantGenMultiContent) > 0 {
		return nil, fmt.Errorf("a message cannot contain both UserInputMultiContent and AssistantGenMultiContent")
	}
	if len(message.UserInputMultiContent) > 0 {
		if message.Role != schema.User {
			return nil, fmt.Errorf("user input multi content only support user role, got %s", message.Role)
		}
		parts, err := convInputMedia(message.UserInputMultiContent)
		if err != nil {
			return nil, err
		}
		content.Parts = append(content.Parts, parts...)
		return content, nil
	} else if len(message.AssistantGenMultiContent) > 0 {
		if message.Role != schema.Assistant {
			return nil, fmt.Errorf("assistant gen multi content only support assistant role, got %s", message.Role)
		}
		parts, err := convOutputMedia(message.AssistantGenMultiContent)
		if err != nil {
			return nil, err
		}
		content.Parts = append(content.Parts, parts...)
		if err = addToolCallPart(); err != nil {
			return nil, err
		}
		return content, nil
	}
	if message.Content != "" {
		textPart := genai.NewPartFromText(message.Content)
		// For non-functionCall responses, restore thought signature on the final text part.
		// Per Gemini docs (https://cloud.google.com/vertex-ai/generative-ai/docs/thought-signatures):
		// - The final Part (text, inlineData, etc.) may contain a thought_signature
		// - Returning this signature is recommended for best performance but not strictly required
		if len(message.ToolCalls) == 0 {
			if sig := getMessageThoughtSignature(message); len(sig) > 0 {
				textPart.ThoughtSignature = sig
			}
		}
		content.Parts = append(content.Parts, textPart)
	}
	if err := addToolCallPart(); err != nil {
		return nil, err
	}
	if len(message.MultiContent) > 0 {
		log.Printf("MultiContent field is deprecated, please use UserInputMultiContent or AssistantGenMultiContent instead")
		parts, err := convMedia(message.MultiContent)
		if err != nil {
			return nil, err
		}
		content.Parts = parts
	}
	return content, nil
}

func convInputMedia(contents []schema.MessageInputPart) ([]*genai.Part, error) {
	result := make([]*genai.Part, 0, len(contents))
	for _, content := range contents {
		switch content.Type {
		case schema.ChatMessagePartTypeText:
			result = append(result, genai.NewPartFromText(content.Text))
		case schema.ChatMessagePartTypeImageURL:
			if content.Image == nil {
				return nil, fmt.Errorf("image field must not be nil when Type is ChatMessagePartTypeImageURL in user message")
			}
			if err := validateMediaFileID(content.Image.MessagePartCommon); err != nil {
				return nil, err
			}
			p, err := toGenAIDataPart(content.Image.Base64Data, mediaFileURI(content.Image.URL, content.Image.FileID), content.Image.MIMEType, schema.ChatMessagePartTypeImageURL)
			if err != nil {
				return nil, err
			}
			result = append(result, p)

		case schema.ChatMessagePartTypeAudioURL:
			if content.Audio == nil {
				return nil, fmt.Errorf("audio field must not be nil when Type is ChatMessagePartTypeAudioURL in user message")
			}
			if err := validateMediaFileID(content.Audio.MessagePartCommon); err != nil {
				return nil, err
			}
			p, err := toGenAIDataPart(content.Audio.Base64Data, mediaFileURI(content.Audio.URL, content.Audio.FileID), content.Audio.MIMEType, schema.ChatMessagePartTypeAudioURL)
			if err != nil {
				return nil, err
			}
			result = append(result, p)

		case schema.ChatMessagePartTypeVideoURL:
			if content.Video == nil {
				return nil, fmt.Errorf("video field must not be nil when Type is ChatMessagePartTypeVideoURL in user message")
			}

			if err := validateMediaFileID(content.Video.MessagePartCommon); err != nil {
				return nil, err
			}
			p, err := toGenAIDataPart(content.Video.Base64Data, mediaFileURI(content.Video.URL, content.Video.FileID), content.Video.MIMEType, schema.ChatMessagePartTypeVideoURL)
			if err != nil {
				return nil, err
			}

			if content.Video.Extra != nil {
				if videoMetaData := GetInputVideoMetaData(content.Video); videoMetaData != nil {
					p.VideoMetadata = videoMetaData
				}
			}

			result = append(result, p)

		case schema.ChatMessagePartTypeFileURL:
			if content.File == nil {
				return nil, fmt.Errorf("file field must not be nil when Type is ChatMessagePartTypeFileURL in user message")
			}
			if err := validateMediaFileID(content.File.MessagePartCommon); err != nil {
				return nil, err
			}
			p, err := toGenAIDataPart(content.File.Base64Data, mediaFileURI(content.File.URL, content.File.FileID), content.File.MIMEType, schema.ChatMessagePartTypeFileURL)
			if err != nil {
				return nil, err
			}
			result = append(result, p)
		}
	}
	return result, nil
}

func convOutputMedia(contents []schema.MessageOutputPart) ([]*genai.Part, error) {
	result := make([]*genai.Part, 0, len(contents))
	for _, content := range contents {
		sig, ok := GetThoughtSignatureFromExtra(content.Extra)
		switch content.Type {
		case schema.ChatMessagePartTypeText:
			p := tryRestoreSpecialPart(content)
			if p == nil {
				p = genai.NewPartFromText(content.Text)
			}
			if ok {
				p.ThoughtSignature = sig
			}
			result = append(result, p)

		case schema.ChatMessagePartTypeImageURL:
			if content.Image == nil {
				return nil, fmt.Errorf("image field must not be nil when Type is ChatMessagePartTypeImageURL in assistant message")
			}
			p, err := toGenAIDataPart(content.Image.Base64Data, content.Image.URL, content.Image.MIMEType, schema.ChatMessagePartTypeImageURL)
			if err != nil {
				return nil, err
			}
			if ok {
				p.ThoughtSignature = sig
			}
			result = append(result, p)

		case schema.ChatMessagePartTypeAudioURL:
			if content.Audio == nil {
				return nil, fmt.Errorf("audio field must not be nil when Type is ChatMessagePartTypeAudioURL in assistant message")
			}
			p, err := toGenAIDataPart(content.Audio.Base64Data, content.Audio.URL, content.Audio.MIMEType, schema.ChatMessagePartTypeAudioURL)
			if err != nil {
				return nil, err
			}
			if ok {
				p.ThoughtSignature = sig
			}
			result = append(result, p)

		case schema.ChatMessagePartTypeVideoURL:
			if content.Video == nil {
				return nil, fmt.Errorf("video field must not be nil when Type is ChatMessagePartTypeVideoURL in assistant message")
			}
			p, err := toGenAIDataPart(content.Video.Base64Data, content.Video.URL, content.Video.MIMEType, schema.ChatMessagePartTypeVideoURL)
			if err != nil {
				return nil, err
			}
			if ok {
				p.ThoughtSignature = sig
			}
			result = append(result, p)
		}
	}
	return result, nil
}

func toGenAIDataPart(b64 *string, url *string, mimeType string, partType schema.ChatMessagePartType) (*genai.Part, error) {
	if b64 != nil {
		data, err := decodeBase64Data(*b64)
		if err != nil {
			return nil, fmt.Errorf("failed to decode [%s] base64 data: %w", partType, err)
		}
		return genai.NewPartFromBytes(data, mimeType), nil
	} else if url != nil {
		return genai.NewPartFromFile(genai.File{URI: *url, MIMEType: mimeType}), nil
	}
	return nil, fmt.Errorf("[%s] is empty", partType)
}

func toFunctionResponsePart(b64 *string, url *string, mimeType string, partType schema.ChatMessagePartType, displayName string) (*genai.FunctionResponsePart, error) {
	if b64 != nil {
		data, err := decodeBase64Data(*b64)
		if err != nil {
			return nil, fmt.Errorf("failed to decode [%s] base64 data: %w", partType, err)
		}
		return &genai.FunctionResponsePart{
			InlineData: &genai.FunctionResponseBlob{
				Data:        data,
				MIMEType:    mimeType,
				DisplayName: displayName,
			},
		}, nil
	} else if url != nil {
		return &genai.FunctionResponsePart{
			FileData: &genai.FunctionResponseFileData{
				FileURI:     *url,
				MIMEType:    mimeType,
				DisplayName: displayName,
			},
		}, nil
	}
	return nil, fmt.Errorf("[%s] is empty", partType)
}

func tryRestoreSpecialPart(part schema.MessageOutputPart) *genai.Part {
	if sp, ok := part.Extra[specialParteKey]; ok && sp != nil {
		switch v := sp.(type) {
		case *genai.ExecutableCode:
			return &genai.Part{ExecutableCode: v}
		case *genai.CodeExecutionResult:
			return &genai.Part{CodeExecutionResult: v}
		default:
			return nil
		}
	}
	return nil
}

func convMedia(contents []schema.ChatMessagePart) ([]*genai.Part, error) {
	result := make([]*genai.Part, 0, len(contents))
	for _, content := range contents {
		switch content.Type {
		case schema.ChatMessagePartTypeText:
			result = append(result, genai.NewPartFromText(content.Text))
		case schema.ChatMessagePartTypeImageURL:
			if content.ImageURL != nil {
				if content.ImageURL.URI != "" {
					result = append(result, genai.NewPartFromURI(content.ImageURL.URI, content.ImageURL.MIMEType))
				} else {
					data, err := decodeBase64Data(content.ImageURL.URL)
					if err != nil {
						return nil, fmt.Errorf("failed to decode base64 data URL: %w", err)
					}
					result = append(result, genai.NewPartFromBytes(data, content.ImageURL.MIMEType))
				}
			}
		case schema.ChatMessagePartTypeAudioURL:
			if content.AudioURL != nil {
				if content.AudioURL.URI != "" {
					result = append(result, genai.NewPartFromURI(content.AudioURL.URI, content.AudioURL.MIMEType))
				} else {
					data, err := decodeBase64Data(content.AudioURL.URL)
					if err != nil {
						return nil, fmt.Errorf("failed to decode base64 data URL: %w", err)
					}
					result = append(result, genai.NewPartFromBytes(data, content.AudioURL.MIMEType))
				}
			}
		case schema.ChatMessagePartTypeVideoURL:
			if content.VideoURL != nil {
				if content.VideoURL.Extra != nil {
					videoMetaData := GetVideoMetaData(content.VideoURL)
					if videoMetaData != nil {
						result = append(result, &genai.Part{
							VideoMetadata: videoMetaData,
						})
					}
				}
				if content.VideoURL.URI != "" {
					result = append(result, genai.NewPartFromURI(content.VideoURL.URI, content.VideoURL.MIMEType))
				} else {
					data, err := decodeBase64Data(content.VideoURL.URL)
					if err != nil {
						return nil, fmt.Errorf("failed to decode base64 data URL: %w", err)
					}
					result = append(result, genai.NewPartFromBytes(data, content.VideoURL.MIMEType))
				}
			}
		case schema.ChatMessagePartTypeFileURL:
			if content.FileURL != nil {
				if content.FileURL.URI != "" {
					result = append(result, genai.NewPartFromURI(content.FileURL.URI, content.FileURL.MIMEType))
				} else {
					data, err := decodeBase64Data(content.FileURL.URL)
					if err != nil {
						return nil, fmt.Errorf("failed to decode base64 data URL: %w", err)
					}
					result = append(result, genai.NewPartFromBytes(data, content.FileURL.MIMEType))
				}
			}
		}
	}
	return result, nil
}

// decodeBase64Data decodes a base64 data URL string into raw bytes.
// It correctly handles the "data:[<mediatype>];base64," prefix.
func decodeBase64Data(dataURL string) ([]byte, error) {
	// Check if a web URL is passed by mistake.
	if strings.HasPrefix(dataURL, "http") {
		return nil, fmt.Errorf("invalid input: expected base64 data or data URL, but got a web URL starting with 'http'. Please fetch the content from the URL first")
	}
	// Find the comma that separates the prefix from the data
	commaIndex := strings.Index(dataURL, ",")
	if commaIndex == -1 {
		// If no comma, assume it's a raw base64 string and try to decode it directly.
		decoded, err := base64.StdEncoding.DecodeString(dataURL)
		if err != nil {
			return nil, fmt.Errorf("failed to decode raw base64 data: %w", err)
		}
		return decoded, nil
	}

	// Extract the base64 part of the data URL
	base64Data := dataURL[commaIndex+1:]

	// Decode the base64 string
	decoded, err := base64.StdEncoding.DecodeString(base64Data)
	if err != nil {
		return nil, fmt.Errorf("failed to decode base64 data from data URL: %w", err)
	}

	return decoded, nil
}

func convResponse(resp *genai.GenerateContentResponse) (*schema.Message, error) {
	if len(resp.Candidates) == 0 {
		return nil, fmt.Errorf("gemini result is empty")
	}

	message, err := convCandidate(resp.Candidates[0])
	if err != nil {
		return nil, fmt.Errorf("convert candidate fail: %w", err)
	}

	if resp.UsageMetadata != nil {
		if message.ResponseMeta == nil {
			message.ResponseMeta = &schema.ResponseMeta{}
		}
		message.ResponseMeta.Usage = &schema.TokenUsage{
			PromptTokens: int(resp.UsageMetadata.PromptTokenCount),
			PromptTokenDetails: schema.PromptTokenDetails{
				CachedTokens: int(resp.UsageMetadata.CachedContentTokenCount),
			},
			CompletionTokens: int(resp.UsageMetadata.CandidatesTokenCount) + int(resp.UsageMetadata.ThoughtsTokenCount),
			TotalTokens:      int(resp.UsageMetadata.TotalTokenCount),
			CompletionTokensDetails: schema.CompletionTokensDetails{
				ReasoningTokens: int(resp.UsageMetadata.ThoughtsTokenCount),
			},
		}
	}
	return message, nil
}

func convCandidate(candidate *genai.Candidate) (*schema.Message, error) {
	result := &schema.Message{
		ResponseMeta: &schema.ResponseMeta{
			FinishReason: string(candidate.FinishReason),
		},
	}

	if candidate.LogprobsResult != nil {
		if lp := convLogprobs(candidate.LogprobsResult); lp != nil {
			result.ResponseMeta.LogProbs = lp
		}
	}

	if candidate.GroundingMetadata != nil {
		setGroundMetadata(result, candidate.GroundingMetadata)
	}

	if candidate.Content != nil {
		if candidate.Content.Role == roleUser {
			result.Role = schema.User
		} else {
			result.Role = schema.Assistant
		}

		var (
			texts          []string
			outParts       []schema.MessageOutputPart
			contentBuilder strings.Builder
		)
		// Process parts and extract thought signatures per Gemini docs:
		// https://cloud.google.com/vertex-ai/generative-ai/docs/thought-signatures
		//
		// Signature placement rules:
		// - functionCall parts: signature stored on ToolCall.Extra (required for Gemini 3 Pro)
		// - output parts (text/inlineData/...): signature stored on MessageOutputPart.Extra
		// - message.Extra is only used when output parts are absent
		for _, part := range candidate.Content.Parts {
			// Store thought signature at message level for non-functionCall parts
			if len(part.ThoughtSignature) > 0 && part.FunctionCall == nil {
				setMessageThoughtSignature(result, part.ThoughtSignature)
			}

			if part.Thought {
				result.ReasoningContent = part.Text
			} else if len(part.Text) > 0 {
				texts = append(texts, part.Text)
				contentBuilder.WriteString(part.Text)
				outPart := schema.MessageOutputPart{
					Type: schema.ChatMessagePartTypeText,
					Text: part.Text,
				}
				setMessageOutputPartThoughtSignature(&outPart, part.ThoughtSignature)
				outParts = append(outParts, outPart)
			}
			if part.FunctionCall != nil {
				fc, err := convFC(part)
				if err != nil {
					return nil, err
				}
				// Store thought signature on the tool call if present
				// Per Gemini docs: for parallel calls, only first functionCall has signature;
				// for sequential calls, each functionCall has its own signature
				if len(part.ThoughtSignature) > 0 {
					setToolCallThoughtSignature(fc, part.ThoughtSignature)
				}
				result.ToolCalls = append(result.ToolCalls, *fc)
			}
			if part.CodeExecutionResult != nil {
				p := schema.MessageOutputPart{
					Type: schema.ChatMessagePartTypeText,
					Text: part.CodeExecutionResult.Output,
					Extra: map[string]any{
						specialParteKey: part.CodeExecutionResult,
					},
				}
				setMessageOutputPartThoughtSignature(&p, part.ThoughtSignature)
				outParts = append(outParts, p)
			}
			if part.ExecutableCode != nil {
				p := schema.MessageOutputPart{
					Type: schema.ChatMessagePartTypeText,
					Text: part.ExecutableCode.Code,
					Extra: map[string]any{
						specialParteKey: part.ExecutableCode,
					},
				}
				setMessageOutputPartThoughtSignature(&p, part.ThoughtSignature)
				outParts = append(outParts, p)
			}
			if part.InlineData != nil && part.InlineData.Data != nil {
				outPart, err := toMultiOutPart(part)
				if err != nil {
					return nil, err
				}
				setMessageOutputPartThoughtSignature(&outPart, part.ThoughtSignature)
				outParts = append(outParts, outPart)
			}
		}
		result.Content = contentBuilder.String()
		if len(texts) > 1 {
			for _, text := range texts {
				result.MultiContent = append(result.MultiContent, schema.ChatMessagePart{
					Type: schema.ChatMessagePartTypeText,
					Text: text,
				})
			}
		}
		if len(outParts) > 0 {
			if result.Extra != nil {
				delete(result.Extra, thoughtSignatureKey)
				if len(result.Extra) == 0 {
					result.Extra = nil
				}
			}
			result.AssistantGenMultiContent = outParts
		}
	}
	return result, nil
}

func toMultiOutPart(part *genai.Part) (schema.MessageOutputPart, error) {
	if part == nil {
		return schema.MessageOutputPart{}, nil
	}
	res := schema.MessageOutputPart{}
	if part.InlineData != nil {
		mimeType := part.InlineData.MIMEType
		multiMediaData := part.InlineData.Data
		encodedStr := base64.StdEncoding.EncodeToString(multiMediaData)
		switch {
		case strings.HasPrefix(mimeType, "image/"):
			res.Type = schema.ChatMessagePartTypeImageURL
			res.Image = &schema.MessageOutputImage{
				MessagePartCommon: schema.MessagePartCommon{
					Base64Data: &encodedStr,
					MIMEType:   mimeType,
				},
			}
		default:
			return schema.MessageOutputPart{}, fmt.Errorf("unsupported media type from Gemini model response: MIMEType=%s", mimeType)
		}
	}

	return res, nil
}

// convFC converts a Gemini function call part to a schema.ToolCall.
// Note: Gemini does not provide tool call IDs, so we generate a UUID for compatibility.
func convFC(part *genai.Part) (*schema.ToolCall, error) {
	if part == nil || part.FunctionCall == nil {
		return nil, fmt.Errorf("part or function call is nil")
	}

	tp := part.FunctionCall
	args, err := sonic.MarshalString(tp.Args)
	if err != nil {
		return nil, fmt.Errorf("marshal gemini tool call arguments fail: %w", err)
	}

	toolCall := &schema.ToolCall{
		ID: uuid.NewString(),
		Function: schema.FunctionCall{
			Name:      tp.Name,
			Arguments: args,
		},
	}

	return toolCall, nil
}

func convCallbackOutput(message *schema.Message, conf *model.Config) *model.CallbackOutput {
	callbackOutput := &model.CallbackOutput{
		Message: message,
		Config:  conf,
	}
	if message.ResponseMeta != nil && message.ResponseMeta.Usage != nil {
		callbackOutput.TokenUsage = &model.TokenUsage{
			PromptTokens: message.ResponseMeta.Usage.PromptTokens,
			PromptTokenDetails: model.PromptTokenDetails{
				CachedTokens: message.ResponseMeta.Usage.PromptTokenDetails.CachedTokens,
			},
			CompletionTokens: message.ResponseMeta.Usage.CompletionTokens,
			TotalTokens:      message.ResponseMeta.Usage.TotalTokens,
			CompletionTokensDetails: model.CompletionTokensDetails{
				ReasoningTokens: message.ResponseMeta.Usage.CompletionTokensDetails.ReasoningTokens,
			},
		}
	}
	return callbackOutput
}

func (cm *ChatModel) IsCallbacksEnabled() bool {
	return true
}

type GeminiResponseModality string

const (
	GeminiResponseModalityText  GeminiResponseModality = "TEXT"
	GeminiResponseModalityImage GeminiResponseModality = "IMAGE"
	GeminiResponseModalityAudio GeminiResponseModality = "AUDIO"
)

const (
	roleModel = "model"
	roleUser  = "user"
)

func toGeminiRole(role schema.RoleType) (string, error) {
	switch role {
	case schema.Assistant:
		return roleModel, nil
	case schema.System:
		// not documented but works in practice with correct priority
		return "system", nil
	case schema.User, schema.Tool:
		return roleUser, nil
	default:
		return "", fmt.Errorf("unsupported role: %s", role)
	}
}

const typ = "Gemini"

func convLogprobs(lp *genai.LogprobsResult) *schema.LogProbs {
	if lp == nil || len(lp.ChosenCandidates) == 0 {
		return nil
	}
	out := &schema.LogProbs{
		Content: make([]schema.LogProb, 0, len(lp.ChosenCandidates)),
	}
	for i, chosen := range lp.ChosenCandidates {
		if chosen == nil {
			continue
		}
		item := schema.LogProb{
			Token:   chosen.Token,
			LogProb: float64(chosen.LogProbability),
		}
		if i < len(lp.TopCandidates) && lp.TopCandidates[i] != nil {
			item.TopLogProbs = make([]schema.TopLogProb, 0, len(lp.TopCandidates[i].Candidates))
			for _, c := range lp.TopCandidates[i].Candidates {
				if c == nil {
					continue
				}
				item.TopLogProbs = append(item.TopLogProbs, schema.TopLogProb{
					Token:   c.Token,
					LogProb: float64(c.LogProbability),
				})
			}
		}
		out.Content = append(out.Content, item)
	}
	if len(out.Content) == 0 {
		return nil
	}
	return out
}

func (cm *ChatModel) GetType() string {
	return typ
}

type panicErr struct {
	info  any
	stack []byte
}

func (p *panicErr) Error() string {
	return fmt.Sprintf("panic error: %v, \nstack: %s", p.info, string(p.stack))
}

func newPanicErr(info any, stack []byte) error {
	return &panicErr{
		info:  info,
		stack: stack,
	}
}

func validateMediaFileID(common schema.MessagePartCommon) error {
	if common.Base64Data != nil || common.URL != nil || common.FileID == nil {
		return nil
	}
	if *common.FileID == "" {
		return fmt.Errorf("FileID must not be empty")
	}
	return nil
}

func mediaFileURI(url, fileID *string) *string {
	if url != nil {
		return url
	}
	return fileID
}

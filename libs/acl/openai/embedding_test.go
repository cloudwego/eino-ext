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

package openai

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bytedance/mockey"
	"github.com/meguminnnnnnnnn/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEmbedStrings(t *testing.T) {

	ctx := context.Background()

	embedClient, err := NewEmbeddingClient(ctx, &EmbeddingConfig{
		ByAzure:    true,
		BaseURL:    "https://xxxx.com/api",
		APIKey:     "{your-api-key}",
		APIVersion: "2024-06-01",
		Model:      "gpt-4o-2024-05-13",
	})

	assert.NoError(t, err)

	defer mockey.Mock(mockey.GetMethod(embedClient.cli, "CreateEmbeddings")).Return(
		openai.EmbeddingResponse{
			Object: "xx",
			Data: []openai.Embedding{
				{
					Index:     0,
					Embedding: []float32{1, 2, 3},
				},
			},
			Model: openai.AdaEmbeddingV2,
			Usage: openai.Usage{
				PromptTokens:     100,
				CompletionTokens: 300,
				TotalTokens:      400,
			},
		}, nil).Build().Patch().UnPatch()

	embeddings, err := embedClient.EmbedStrings(ctx, []string{"how are you"})
	assert.NoError(t, err)
	assert.Len(t, embeddings, 1)
	assert.Equal(t, []float64{1, 2, 3}, embeddings[0])
}

func TestEmbedStringsUsesResponseIndices(t *testing.T) {
	for _, tc := range []struct {
		name string
		data string
		want [][]float64
	}{
		{
			name: "out of order",
			data: `[{"index":1,"embedding":[2]},{"index":0,"embedding":[1]}]`,
			want: [][]float64{{1}, {2}},
		},
		{
			name: "indices omitted",
			data: `[{"embedding":[2]},{"embedding":[1]}]`,
			want: [][]float64{{2}, {1}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"object":"list","data":`+tc.data+`}`)
			}))
			defer server.Close()

			ctx := context.Background()
			client, err := NewEmbeddingClient(ctx, &EmbeddingConfig{BaseURL: server.URL, Model: "embedding-test", HTTPClient: server.Client()})
			require.NoError(t, err)
			embeddings, err := client.EmbedStrings(ctx, []string{"first", "second"})
			require.NoError(t, err)
			assert.Equal(t, tc.want, embeddings)
		})
	}
}

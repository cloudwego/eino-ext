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
	"encoding/json"
	"testing"

	"github.com/bytedance/mockey"
	"github.com/stretchr/testify/assert"
)

func TestFloat64FromFloat32(t *testing.T) {
	tests := []struct {
		in       float32
		wantVal  float64
		wantJSON string
	}{
		{in: 0, wantVal: 0, wantJSON: "0"},
		{in: 0.1, wantVal: 0.1, wantJSON: "0.1"},
		{in: 0.2, wantVal: 0.2, wantJSON: "0.2"},
		{in: 0.3, wantVal: 0.3, wantJSON: "0.3"},
		{in: 0.7, wantVal: 0.7, wantJSON: "0.7"},
		{in: 0.9, wantVal: 0.9, wantJSON: "0.9"},
		{in: 1.0, wantVal: 1.0, wantJSON: "1"},
	}

	for _, tt := range tests {
		got := float64FromFloat32(tt.in)
		assert.Equal(t, tt.wantVal, got)
		b, err := json.Marshal(got)
		assert.NoError(t, err)
		assert.Equal(t, tt.wantJSON, string(b))
	}
}

func TestCoalesce(t *testing.T) {
	mockey.PatchConvey("TestCoalesce", t, func() {
		mockey.PatchConvey("x is not zero", func() {
			x := "1"
			y := ""
			got := coalesce(x, y)
			assert.Equal(t, x, got)
		})

		mockey.PatchConvey("x and y is pointer", func() {
			x := ptrOf("1")
			y := ptrOf("")
			got := coalesce(x, y)
			assert.Equal(t, x, got)
		})

		mockey.PatchConvey("x and y is nil pointer", func() {
			var x, y *string
			got := coalesce(x, y)
			assert.Equal(t, x, got)
		})
	})
}

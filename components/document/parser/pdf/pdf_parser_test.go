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

package pdf

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/cloudwego/eino/components/document/parser"
	"github.com/stretchr/testify/assert"
)

func TestLoader_Load(t *testing.T) {
	t.Run("TestLoader_Load", func(t *testing.T) {
		ctx := context.Background()

		f, err := os.Open("./testdata/test_pdf.pdf")
		assert.NoError(t, err)

		p, err := NewPDFParser(ctx, nil)
		assert.NoError(t, err)

		docs, err := p.Parse(ctx, f, WithToPages(true), parser.WithExtraMeta(map[string]any{"test": "test"}))
		assert.NoError(t, err)
		assert.Equal(t, 2, len(docs))
		assert.True(t, len(docs[0].Content) > 0)
		assert.Equal(t, map[string]any{"test": "test"}, docs[0].MetaData)
		assert.True(t, len(docs[0].Content) > 0)
		assert.Equal(t, map[string]any{"test": "test"}, docs[1].MetaData)
	})
}

func buildMinimalPDF(objects []string) []byte {
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects)+1)
	for i, obj := range objects {
		offsets[i+1] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", i+1, obj)
	}
	xrefOffset := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n", len(objects)+1)
	buf.WriteString("0000000000 65535 f \n")
	for i := 1; i <= len(objects); i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xrefOffset)
	return buf.Bytes()
}

func pdfStreamObject(content string) string {
	return fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content)
}

func TestPDFParser_PerPageFontResources(t *testing.T) {
	toUnicodeA := strings.Join([]string{
		"/CIDInit /ProcSet findresource begin",
		"12 dict begin",
		"begincmap",
		"1 begincodespacerange",
		"<00> <FF>",
		"endcodespacerange",
		"1 beginbfchar",
		"<01> <0041>",
		"endbfchar",
		"endcmap",
		"end",
		"end",
	}, "\n")
	toUnicodeB := strings.Join([]string{
		"/CIDInit /ProcSet findresource begin",
		"12 dict begin",
		"begincmap",
		"1 begincodespacerange",
		"<00> <FF>",
		"endcodespacerange",
		"1 beginbfchar",
		"<01> <0042>",
		"endbfchar",
		"endcmap",
		"end",
		"end",
	}, "\n")
	pageStream := "BT /F0 12 Tf <01> Tj ET"

	pdfBytes := buildMinimalPDF([]string{
		// 1: Catalog
		"<< /Type /Catalog /Pages 2 0 R >>",
		// 2: Pages
		"<< /Type /Pages /Kids [3 0 R 7 0 R] /Count 2 >>",
		// 3: Page 1 (binds /F0 -> obj 5, which decodes <01> as "A")
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Resources << /Font << /F0 5 0 R >> >> /Contents 4 0 R >>",
		// 4: Page 1 content stream
		pdfStreamObject(pageStream),
		// 5: Font 1
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /ToUnicode 6 0 R >>",
		// 6: ToUnicode CMap for Font 1
		pdfStreamObject(toUnicodeA),
		// 7: Page 2 (binds /F0 -> obj 9, which decodes <01> as "B")
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Resources << /Font << /F0 9 0 R >> >> /Contents 8 0 R >>",
		// 8: Page 2 content stream
		pdfStreamObject(pageStream),
		// 9: Font 2
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /ToUnicode 10 0 R >>",
		// 10: ToUnicode CMap for Font 2
		pdfStreamObject(toUnicodeB),
	})

	ctx := context.Background()
	p, err := NewPDFParser(ctx, nil)
	assert.NoError(t, err)

	docs, err := p.Parse(ctx, bytes.NewReader(pdfBytes), WithToPages(true))
	assert.NoError(t, err)
	assert.Len(t, docs, 2)
	assert.Equal(t, "A", strings.TrimSpace(docs[0].Content))
	assert.Equal(t, "B", strings.TrimSpace(docs[1].Content))
}

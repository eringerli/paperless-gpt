package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"testing"

	"paperless-gpt/ocr"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseFrontmatterMetadataFullDocument(t *testing.T) {
	fm := "title: Invoice ACME\ntags: [Rechnung, Steuer]\ncorrespondent: ACME AG\ndocument_type: Rechnung\ncreated_date: 15.03.2024\n"
	md, ok := parseFrontmatterMetadata(fm)
	require.True(t, ok)
	assert.Equal(t, "Invoice ACME", md.Title)
	assert.Equal(t, []string{"Rechnung", "Steuer"}, md.Tags)
	assert.Equal(t, "ACME AG", md.Correspondent)
	assert.Equal(t, "Rechnung", md.DocumentType)
	assert.Equal(t, "2024-03-15", md.CreatedDate)
}

func TestParseFrontmatterMetadataEmptyFieldsPreserved(t *testing.T) {
	// An empty field must stay empty so the consumer preserves the existing
	// document value.
	fm := "title: \ntags:\ncorrespondent:\n"
	md, ok := parseFrontmatterMetadata(fm)
	require.True(t, ok)
	assert.Equal(t, "", md.Title)
	assert.Nil(t, md.Tags)
	assert.Equal(t, "", md.Correspondent)
	assert.Equal(t, "", md.DocumentType)
	assert.Equal(t, "", md.CreatedDate)
	assert.True(t, md.IsZero())
}

func TestParseFrontmatterMetadataTagsAsCommaString(t *testing.T) {
	md, ok := parseFrontmatterMetadata("tags: Rechnung, Steuer\n")
	require.True(t, ok)
	assert.Equal(t, []string{"Rechnung", "Steuer"}, md.Tags)
}

func TestParseFrontmatterMetadataInvalidYAML(t *testing.T) {
	_, ok := parseFrontmatterMetadata("title: [unbalanced\n")
	assert.False(t, ok)
	_, ok = parseFrontmatterMetadata("   ")
	assert.False(t, ok)
}

func TestNormalizeFrontmatterDate(t *testing.T) {
	assert.Equal(t, "2024-03-15", normalizeFrontmatterDate("2024-03-15"))
	assert.Equal(t, "2024-03-15", normalizeFrontmatterDate("15.03.2024"))
	assert.Equal(t, "2024-03-15", normalizeFrontmatterDate("2024-3-15"))
	assert.Equal(t, "", normalizeFrontmatterDate("not a date"))
	assert.Equal(t, "", normalizeFrontmatterDate(""))
}

func TestApplyFrontmatterMetadataOverrideAndPreserve(t *testing.T) {
	md := FrontmatterMetadata{Title: "New Title", Tags: []string{"A", "B"}}
	suggestion := DocumentSuggestion{
		SuggestedTitle:         "Old Title",
		SuggestedTags:          []string{"Existing"},
		SuggestedCorrespondent: "KeepMe",
	}
	applyFrontmatterMetadata(md, &suggestion)
	assert.Equal(t, "New Title", suggestion.SuggestedTitle)
	assert.Equal(t, []string{"Existing", "A", "B"}, suggestion.SuggestedTags)
	assert.True(t, suggestion.KeepOriginalTags)
	// Empty frontmatter fields leave the suggestion untouched.
	assert.Equal(t, "KeepMe", suggestion.SuggestedCorrespondent)
	assert.Equal(t, "", suggestion.SuggestedCreatedDate)
}

func TestApplyFrontmatterMetadataZeroDoesNothing(t *testing.T) {
	suggestion := DocumentSuggestion{SuggestedTitle: "Keep"}
	applyFrontmatterMetadata(FrontmatterMetadata{}, &suggestion)
	assert.Equal(t, "Keep", suggestion.SuggestedTitle)
	assert.Nil(t, suggestion.SuggestedTags)
}

// End-to-end: whole-document OCR through the real ProcessDocumentOCR path.
// The prompt answer carries a YAML frontmatter: the body becomes the
// transcription and the frontmatter fields land in processedDoc.Metadata.
func TestProcessDocumentOCRWholeDocumentFrontmatter(t *testing.T) {
	env := newTestEnv(t)
	defer env.teardown()
	require.NoError(t, env.db.AutoMigrate(&OCRPageResult{}))

	pdfContent, err := os.ReadFile("tests/pdf/five-pager.pdf")
	require.NoError(t, err)

	const documentID = 1040
	env.setMockResponse(fmt.Sprintf("/api/documents/%d/download/", documentID), func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(pdfContent)
	})
	env.client.CacheFolder = t.TempDir()
	// Whole-document prompt rendering fetches the live entity lists.
	env.setMockResponse("/api/tags/", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"results": [{"id": 1, "name": "Rechnung"}], "next": null}`))
	})

	provider := &frontmatterOCRProvider{
		text: "---\ntitle: Invoice ACME\ntags: [Rechnung]\ncreated_date: 15.03.2024\n---\nHello body text",
	}
	app := &App{
		Client:             env.client,
		Database:           env.db,
		ocrProvider:        provider,
		ocrProcessMode:     "image_whole_document",
		pdfSkipExistingOCR: false,
	}

	processed, err := app.ProcessDocumentOCR(context.Background(), documentID, OCROptions{
		LimitPages:     0,
		ProcessMode:    "image_whole_document",
		PromptOverride: "FRONTMATTER PROMPT",
	}, "")
	require.NoError(t, err)
	require.NotNil(t, processed)

	assert.Equal(t, "Hello body text", processed.Text)
	assert.Equal(t, "Invoice ACME", processed.Metadata.Title)
	assert.Equal(t, []string{"Rechnung"}, processed.Metadata.Tags)
	assert.Equal(t, "2024-03-15", processed.Metadata.CreatedDate)
	assert.Equal(t, "", processed.Metadata.Correspondent)
}

// A prompt answer without frontmatter is used as-is and no metadata is set.
func TestProcessDocumentOCRWholeDocumentNoFrontmatter(t *testing.T) {
	env := newTestEnv(t)
	defer env.teardown()
	require.NoError(t, env.db.AutoMigrate(&OCRPageResult{}))

	pdfContent, err := os.ReadFile("tests/pdf/five-pager.pdf")
	require.NoError(t, err)

	const documentID = 1041
	env.setMockResponse(fmt.Sprintf("/api/documents/%d/download/", documentID), func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(pdfContent)
	})
	env.client.CacheFolder = t.TempDir()
	// Whole-document prompt rendering fetches the live entity lists.
	env.setMockResponse("/api/tags/", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"results": [], "next": null}`))
	})

	provider := &frontmatterOCRProvider{text: "plain text answer"}
	app := &App{
		Client:             env.client,
		Database:           env.db,
		ocrProvider:        provider,
		ocrProcessMode:     "image_whole_document",
		pdfSkipExistingOCR: false,
	}

	processed, err := app.ProcessDocumentOCR(context.Background(), documentID, OCROptions{
		LimitPages:     0,
		ProcessMode:    "image_whole_document",
		PromptOverride: "PLAIN PROMPT",
	}, "")
	require.NoError(t, err)
	require.NotNil(t, processed)

	assert.Equal(t, "plain text answer", processed.Text)
	assert.True(t, processed.Metadata.IsZero())
}

// frontmatterOCRProvider returns a fixed answer, mimicking an LLM prompt that
// produces a YAML frontmatter block.
type frontmatterOCRProvider struct {
	text string
}

func (p *frontmatterOCRProvider) ProcessMultiImage(_ context.Context, _ [][]byte) (*ocr.OCRResult, error) {
	return &ocr.OCRResult{Text: p.text}, nil
}

func (p *frontmatterOCRProvider) ProcessImage(_ context.Context, _ []byte, _ int) (*ocr.OCRResult, error) {
	return &ocr.OCRResult{Text: p.text}, nil
}

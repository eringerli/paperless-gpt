package main

import (
	"context"
	"testing"
	"text/template"

	"github.com/Masterminds/sprig/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRenderOCRPrompt_WithContent(t *testing.T) {
	tmpl, err := template.New("test").Funcs(sprig.FuncMap()).Parse(
		`OCR this.{{- if .Content}} Existing text: {{.Content}}{{- end}}`)
	require.NoError(t, err)

	templateMutex.Lock()
	origTemplate := ocrTemplate
	ocrTemplate = tmpl
	templateMutex.Unlock()
	defer func() {
		templateMutex.Lock()
		ocrTemplate = origTemplate
		templateMutex.Unlock()
	}()

	result, err := renderOCRPrompt("existing tesseract text")
	require.NoError(t, err)
	assert.Contains(t, result, "existing tesseract text")
	assert.Contains(t, result, "OCR this.")
}

func TestRenderOCRPrompt_WithoutContent(t *testing.T) {
	tmpl, err := template.New("test").Funcs(sprig.FuncMap()).Parse(
		`OCR this.{{- if .Content}} Existing text: {{.Content}}{{- end}}`)
	require.NoError(t, err)

	templateMutex.Lock()
	origTemplate := ocrTemplate
	ocrTemplate = tmpl
	templateMutex.Unlock()
	defer func() {
		templateMutex.Lock()
		ocrTemplate = origTemplate
		templateMutex.Unlock()
	}()

	result, err := renderOCRPrompt("")
	require.NoError(t, err)
	assert.Equal(t, "OCR this.", result)
	assert.NotContains(t, result, "Existing text")
}

func TestRenderOCRPrompt_LanguageIncluded(t *testing.T) {
	t.Setenv("LLM_LANGUAGE", "German")

	tmpl, err := template.New("test").Funcs(sprig.FuncMap()).Parse(
		`Language: {{.Language}}`)
	require.NoError(t, err)

	templateMutex.Lock()
	origTemplate := ocrTemplate
	ocrTemplate = tmpl
	templateMutex.Unlock()
	defer func() {
		templateMutex.Lock()
		ocrTemplate = origTemplate
		templateMutex.Unlock()
	}()

	result, err := renderOCRPrompt("")
	require.NoError(t, err)
	assert.Equal(t, "Language: German", result)
}

func TestRenderOCRWholeDocumentPrompt_WithContent(t *testing.T) {
	tmpl, err := template.New("test").Funcs(sprig.FuncMap()).Parse(
		`Whole document OCR.{{- if .Content}} Existing text: {{.Content}}{{- end}}`)
	require.NoError(t, err)

	templateMutex.Lock()
	origTemplate := ocrWholeDocTemplate
	ocrWholeDocTemplate = tmpl
	templateMutex.Unlock()
	defer func() {
		templateMutex.Lock()
		ocrWholeDocTemplate = origTemplate
		templateMutex.Unlock()
	}()

	result, err := renderOCRWholeDocumentPrompt(context.Background(), &App{}, "existing tesseract text")
	require.NoError(t, err)
	assert.Contains(t, result, "existing tesseract text")
	assert.Contains(t, result, "Whole document OCR.")
}

func TestRenderOCRWholeDocumentPrompt_WithoutContent(t *testing.T) {
	tmpl, err := template.New("test").Funcs(sprig.FuncMap()).Parse(
		`Whole document OCR.{{- if .Content}} Existing text: {{.Content}}{{- end}}`)
	require.NoError(t, err)

	templateMutex.Lock()
	origTemplate := ocrWholeDocTemplate
	ocrWholeDocTemplate = tmpl
	templateMutex.Unlock()
	defer func() {
		templateMutex.Lock()
		ocrWholeDocTemplate = origTemplate
		templateMutex.Unlock()
	}()

	result, err := renderOCRWholeDocumentPrompt(context.Background(), &App{}, "")
	require.NoError(t, err)
	assert.Equal(t, "Whole document OCR.", result)
	assert.NotContains(t, result, "Existing text")
}

// The whole-document prompt gets the live paperless-ngx entity lists, so a
// frontmatter prompt can constrain metadata suggestions to existing entities.
func TestRenderOCRWholeDocumentPrompt_LiveEntityLists(t *testing.T) {
	tmpl, err := template.New("test").Funcs(sprig.FuncMap()).Parse(
		`types={{ .AvailableDocumentTypes | join "," }} corr={{ .AvailableCorrespondents | join "," }} tags={{ .AvailableTags | join "," }} today={{ .Today }}`)
	require.NoError(t, err)

	templateMutex.Lock()
	origTemplate := ocrWholeDocTemplate
	ocrWholeDocTemplate = tmpl
	templateMutex.Unlock()
	defer func() {
		templateMutex.Lock()
		ocrWholeDocTemplate = origTemplate
		templateMutex.Unlock()
	}()

	app := &App{Client: &mockPaperlessClient{}}
	result, err := renderOCRWholeDocumentPrompt(context.Background(), app, "")
	require.NoError(t, err)
	assert.Contains(t, result, "types=Invoice")
	assert.Contains(t, result, "corr=Vendor")
	assert.Contains(t, result, "tags=invoice")
	assert.Contains(t, result, "today="+getTodayDate())
}

// A failed entity fetch must degrade to an unset field, not fail the OCR run.
func TestRenderOCRWholeDocumentPrompt_FetchFailureDegrades(t *testing.T) {
	tmpl, err := template.New("test").Funcs(sprig.FuncMap()).Parse(
		`OCR.{{- if .AvailableCorrespondents}} corr={{ .AvailableCorrespondents | join "," }}{{- end}}`)
	require.NoError(t, err)

	templateMutex.Lock()
	origTemplate := ocrWholeDocTemplate
	ocrWholeDocTemplate = tmpl
	templateMutex.Unlock()
	defer func() {
		templateMutex.Lock()
		ocrWholeDocTemplate = origTemplate
		templateMutex.Unlock()
	}()

	app := &App{Client: &mockPaperlessClient{CorrespondentsError: assert.AnError}}
	result, err := renderOCRWholeDocumentPrompt(context.Background(), app, "")
	require.NoError(t, err)
	assert.Equal(t, "OCR.", result)
}

// A Prompt Override in whole-document mode gets the same live entity lists as
// the saved template.
func TestRenderOCRWholeDocumentPromptOverride_LiveEntityLists(t *testing.T) {
	app := &App{Client: &mockPaperlessClient{}}
	result, err := renderOCRWholeDocumentPromptOverride(context.Background(), app,
		`fm: {{ .AvailableDocumentTypes | join "," }}|{{ .AvailableCorrespondents | join "," }}`, "")
	require.NoError(t, err)
	assert.Contains(t, result, "fm: Invoice|Vendor")
}

// Plain (non whole-document) overrides keep the old data set.
func TestRenderOCRPromptOverride_NoEntityLists(t *testing.T) {
	result, err := renderOCRPromptOverride(`{{ if .AvailableTags }}tags{{ else }}plain{{ end }}`, "")
	require.NoError(t, err)
	assert.Equal(t, "plain", result)
}

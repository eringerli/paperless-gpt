package main

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"text/template"

	"github.com/Masterminds/sprig/v3"
)

// maxOCRExistingContentLen caps the existing-content reference injected into the
// OCR prompt. Vision model context is shared with image tokens, so we keep
// this modest. 8000 chars ≈ 2000 tokens — plenty for cross-referencing.
const maxOCRExistingContentLen = 8000

// ocrPromptTemplateData returns the per-document data every OCR prompt
// template receives.
func ocrPromptTemplateData(existingContent string) map[string]interface{} {
	if len(existingContent) > maxOCRExistingContentLen {
		existingContent = existingContent[:maxOCRExistingContentLen]
	}
	return map[string]interface{}{
		"Language": getLikelyLanguage(),
		"Content":  existingContent,
	}
}

// ocrFrontmatterExtraData fetches the live paperless-ngx entity lists — the
// same lists the per-field metadata prompts get — so a whole-document
// frontmatter prompt can ask the model to pick correspondent/document-type/tag
// values from existing entities instead of inventing new ones. Filtering and
// tag cleanup match the per-field path (filterCorrespondentsForPrompt,
// removeSystemTags). A failed fetch leaves that field unset so the template
// guard skips the block; it never fails the OCR run.
func (app *App) ocrFrontmatterExtraData(ctx context.Context) map[string]interface{} {
	data := map[string]interface{}{}
	if app == nil || app.Client == nil {
		return data
	}
	if correspondents, err := app.Client.GetAllCorrespondents(ctx); err == nil {
		names := make([]string, 0, len(correspondents))
		for name := range correspondents {
			names = append(names, name)
		}
		sort.Strings(names)
		data["AvailableCorrespondents"] = filterCorrespondentsForPrompt(names, "", "", correspondentPromptLimit)
		data["BlackList"] = correspondentBlackList
	} else {
		log.Debugf("OCR frontmatter prompt: fetching correspondents failed: %v", err)
	}
	if tags, err := app.Client.GetAllTags(ctx); err == nil {
		names := make([]string, 0, len(tags))
		for name := range tags {
			if name == manualTag {
				continue
			}
			names = append(names, name)
		}
		sort.Strings(names)
		data["AvailableTags"] = removeSystemTags(names)
	} else {
		log.Debugf("OCR frontmatter prompt: fetching tags failed: %v", err)
	}
	if docTypes, err := app.Client.GetAllDocumentTypes(ctx); err == nil {
		names := make([]string, 0, len(docTypes))
		for _, docType := range docTypes {
			names = append(names, docType.Name)
		}
		sort.Strings(names)
		data["AvailableDocumentTypes"] = names
	} else {
		log.Debugf("OCR frontmatter prompt: fetching document types failed: %v", err)
	}
	data["CreateNewTags"] = createNewTags
	data["Today"] = getTodayDate()
	return data
}

// renderOCRPrompt renders the OCR template with per-document data.
// This follows the same pattern as getSuggestedTitle, getSuggestedTags, etc.
// which all render their templates per-document with the document's content.
func renderOCRPrompt(existingContent string) (string, error) {
	templateMutex.RLock()
	defer templateMutex.RUnlock()

	var buf bytes.Buffer
	err := ocrTemplate.Execute(&buf, ocrPromptTemplateData(existingContent))
	if err != nil {
		return "", fmt.Errorf("error executing OCR template: %w", err)
	}
	return buf.String(), nil
}

// renderOCRWholeDocumentPrompt renders the whole-document OCR template with
// per-document data plus the live paperless-ngx entity lists, for
// image_whole_document mode where all page images are sent in a single LLM
// request. The entity lists let a frontmatter prompt constrain correspondent,
// document-type and tag suggestions to existing entities.
func renderOCRWholeDocumentPrompt(ctx context.Context, app *App, existingContent string) (string, error) {
	templateMutex.RLock()
	defer templateMutex.RUnlock()

	templateData := ocrPromptTemplateData(existingContent)
	for key, value := range app.ocrFrontmatterExtraData(ctx) {
		templateData[key] = value
	}

	var buf bytes.Buffer
	err := ocrWholeDocTemplate.Execute(&buf, templateData)
	if err != nil {
		return "", fmt.Errorf("error executing OCR whole-document template: %w", err)
	}
	return buf.String(), nil
}

// renderOCRPromptOverride renders a run-scoped prompt template (Prompt
// Override) with the same data the saved template gets. The override never
// touches the saved template.
func renderOCRPromptOverride(override string, existingContent string) (string, error) {
	return executeOCRPromptOverride(override, ocrPromptTemplateData(existingContent))
}

// renderOCRWholeDocumentPromptOverride renders a run-scoped Prompt Override
// for image_whole_document mode with the saved-template data plus the live
// entity lists — the frontmatter feature works identically for saved prompts
// and overrides.
func renderOCRWholeDocumentPromptOverride(ctx context.Context, app *App, override string, existingContent string) (string, error) {
	templateData := ocrPromptTemplateData(existingContent)
	for key, value := range app.ocrFrontmatterExtraData(ctx) {
		templateData[key] = value
	}
	return executeOCRPromptOverride(override, templateData)
}

func executeOCRPromptOverride(override string, templateData map[string]interface{}) (string, error) {
	tmpl, err := template.New("ocr_prompt_override").Funcs(sprig.FuncMap()).Parse(override)
	if err != nil {
		return "", fmt.Errorf("invalid prompt override: %w", err)
	}

	var buf bytes.Buffer
	err = tmpl.Execute(&buf, templateData)
	if err != nil {
		return "", fmt.Errorf("error executing prompt override: %w", err)
	}
	return buf.String(), nil
}

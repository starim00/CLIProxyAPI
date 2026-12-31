package helps

import (
	"errors"
	"strings"

	"github.com/MoeForge/moego/ojson"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
)

// GeminiSupportsFlex follows https://ai.google.dev/gemini-api/docs/flex-inference.
// Unsupported models can silently fall back to standard billing.
func GeminiSupportsFlex(model string) bool {
	switch strings.TrimPrefix(model, "models/") {
	case "gemini-4-carbon", "gemini-4-neon", "gemini-helium", "gemini-4-hydrogen",
		"gemini-3.8-flash", "gemini-3.8-flash-tts", "gemini-3.8-flash-lite-tts",
		"gemini-3.6-flash", "gemini-3.5-flash-lite", "gemini-3.1-flash-lite",
		"gemini-3.1-pro-preview", "gemini-3-flash-preview", "gemini-2.5-flash-lite":
		return true
	}
	return false
}

// ApplyGeminiFlexDoc runs after translation and before user payload rules.
func ApplyGeminiFlexDoc(doc *ojson.Doc, opts executor.Options, model string, interactions bool) error {
	if opts.Metadata[executor.GeminiFlexMetadataKey] != true {
		return nil
	}
	// Different keys may map the same alias to different upstream models.
	if !GeminiSupportsFlex(model) {
		return errors.New("selected upstream model does not support Gemini Flex")
	}
	field, other := "serviceTier", "service_tier"
	if interactions {
		field, other = other, field
	}
	if err := doc.Delete(other); err != nil {
		return err
	}
	return doc.Set(field, "flex")
}

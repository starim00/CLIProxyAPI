package handlers

import (
	"errors"
	"net/http"
	"strings"

	"github.com/MoeForge/moego/ojson"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/constant"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/interfaces"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/runtime/executor/helps"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/thinking"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
)

const flexSuffix = "-flex"

// WithModelVariants adds opt-in routes without changing the registered model or its credentials.
func (h *BaseAPIHandler) WithModelVariants(models []map[string]any) []map[string]any {
	return appendModelVariants(h.WithAntiTruncationModels(models), "", flexSuffix, h.geminiFlexAvailable)
}

func (h *BaseAPIHandler) geminiFlexAvailable(model string) bool {
	if h == nil || strings.HasSuffix(model, flexSuffix) || (h.AuthManager != nil && h.AuthManager.HomeEnabled()) {
		return false
	}
	return supportsFlexRoute(model, constant.Gemini) || supportsFlexRoute(model, constant.GeminiInteractions)
}

func supportsFlexRoute(model, provider string) bool {
	if provider != constant.Gemini && provider != constant.GeminiInteractions {
		return false
	}
	info := registry.GetGlobalRegistry().GetModelInfo(model, provider)
	if info == nil {
		return false
	}
	if info.MetadataModelID != "" {
		model = info.MetadataModelID
	}
	return helps.GeminiSupportsFlex(model)
}

func flexUnavailable() *interfaces.ErrorMessage {
	return &interfaces.ErrorMessage{StatusCode: http.StatusBadRequest, Error: errors.New("Gemini Flex is unavailable for this model, provider or endpoint")}
}

type modelVariant uint8

const (
	standardModel modelVariant = iota
	antiTruncationModel
	geminiFlexModel
)

func (h *BaseAPIHandler) resolveModelVariant(model string, body []byte, protocol string, image bool) (string, []byte, modelVariant, *interfaces.ErrorMessage) {
	id := thinking.ParseSuffix(model).ModelName
	base, flex := strings.CutSuffix(id, flexSuffix)
	if !flex || len(registry.GetGlobalRegistry().GetModelProviders(id)) != 0 {
		name, payload, selected, err := h.resolveAntiTruncationModel(model, body, protocol, image)
		if selected {
			return name, payload, antiTruncationModel, err
		}
		return name, payload, standardModel, err
	}
	if image || !h.geminiFlexAvailable(base) {
		return "", nil, standardModel, flexUnavailable()
	}
	model = base + model[len(id):]
	if ojson.GetBytesNoCopy(body, "model").Exists() {
		doc := ojson.NewDoc(body)
		if err := doc.Set("model", model); err != nil {
			return "", nil, standardModel, flexUnavailable()
		}
		body = doc.Bytes()
	}
	return model, body, geminiFlexModel, nil
}

func (v modelVariant) providers(model string, providers []string) ([]string, *interfaces.ErrorMessage) {
	if v != geminiFlexModel {
		return antiTruncationProviders(providers, v == antiTruncationModel)
	}
	id := thinking.ParseSuffix(model).ModelName
	var supported []string
	for _, provider := range providers {
		if supportsFlexRoute(id, provider) {
			supported = append(supported, provider)
		}
	}
	if len(supported) == 0 {
		return nil, flexUnavailable()
	}
	return supported, nil
}

func (v modelVariant) setMetadata(meta map[string]any, body []byte) {
	meta[executor.AntiTruncationMetadataKey] = v == antiTruncationModel
	if v == geminiFlexModel {
		meta[executor.GeminiFlexMetadataKey] = true
		meta[executor.ServiceTierMetadataKey] = "flex"
		return
	}
	setServiceTierMetadata(meta, body)
}

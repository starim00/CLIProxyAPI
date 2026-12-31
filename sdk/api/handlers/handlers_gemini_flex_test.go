package handlers_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MoeForge/moego/ojson"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/runtime/executor"
	_ "github.com/router-for-me/CLIProxyAPI/v8/internal/translator"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/api/handlers"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

func TestGeminiFlexRoutes(t *testing.T) {
	const model = "gemini-3.8-flash"
	const alias = "team/chat"
	type wire struct{ path, model, tier, snakeTier string }
	requests := make(chan wire, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		doc := ojson.NewDoc(body)
		requests <- wire{r.URL.Path, doc.Get("model").String(), doc.Get("serviceTier").String(), doc.Get("service_tier").String()}
		reply := `{"candidates":[{"content":{"role":"model","parts":[{"text":"ok"}]},"finishReason":"STOP"}]}`
		if strings.HasSuffix(r.URL.Path, ":streamGenerateContent") {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: "+reply+"\n\n")
			return
		}
		if strings.HasSuffix(r.URL.Path, "/interactions") {
			reply = `{"id":"i1","object":"interaction","status":"completed","steps":[],"service_tier":"flex"}`
			if doc.Get("stream").Bool() {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, "event: interaction.completed\ndata: {\"event_type\":\"interaction.completed\",\"interaction\":"+reply+"}\n\nevent: done\ndata: [DONE]\n\n")
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, reply)
	}))
	defer server.Close()

	cfg := &config.Config{GeminiKey: []config.GeminiKey{{
		APIKey: "fixture", BaseURL: server.URL, Prefix: "team",
		Models: []config.GeminiModel{{Name: model, Alias: "chat"}},
	}}}
	mgr := auth.NewManager(nil, nil, nil)
	mgr.SetConfig(cfg)
	mgr.RegisterExecutor(executor.NewGeminiExecutor(cfg))
	mgr.RegisterExecutor(executor.NewGeminiInteractionsExecutor(cfg))
	reg := registry.GetGlobalRegistry()
	for _, provider := range []string{"gemini", "gemini-interactions"} {
		a := &auth.Auth{ID: "flex-" + provider, Provider: provider, Status: auth.StatusActive,
			Attributes: map[string]string{"api_key": "fixture", "base_url": server.URL}}
		id := model
		if provider == "gemini" {
			a.Prefix, id = "team", alias
		}
		if _, err := mgr.Register(t.Context(), a); err != nil {
			t.Fatal(err)
		}
		reg.RegisterClient(a.ID, provider, []*registry.ModelInfo{{ID: id, MetadataModelID: model, Type: "gemini"}})
		mgr.RefreshSchedulerEntry(a.ID)
		t.Cleanup(func() { reg.UnregisterClient(a.ID) })
	}
	h := handlers.NewBaseAPIHandlers(&cfg.SDKConfig, mgr)
	for _, tc := range []struct {
		id, protocol, body string
		stream             bool
		want               wire
	}{
		{alias, "openai", `{"messages":[{"role":"user","content":"hi"}]}`, false, wire{"/v1beta/models/" + model + ":generateContent", model, "", ""}},
		{alias + "-flex", "openai", `{"model":"team/chat-flex","messages":[{"role":"user","content":"hi"}]}`, false, wire{"/v1beta/models/" + model + ":generateContent", model, "flex", ""}},
		{alias + "-flex(high)", "gemini", `{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"service_tier":"priority"}`, true, wire{"/v1beta/models/" + model + ":streamGenerateContent", model, "flex", ""}},
		{model + "-flex", "interactions", `{"model":"gemini-3.8-flash-flex","input":"hi"}`, false, wire{"/v1beta/interactions", model, "", "flex"}},
		{model + "-flex", "interactions", `{"model":"gemini-3.8-flash-flex","input":"hi","stream":true}`, true, wire{"/v1beta/interactions", model, "", "flex"}},
	} {
		t.Run(tc.id, func(t *testing.T) {
			if tc.stream {
				ch, _, errs := h.ExecuteStreamWithAuthManager(t.Context(), tc.protocol, tc.id, []byte(tc.body), "")
				if ch != nil {
					for range ch {
					}
				}
				for err := range errs {
					if err != nil {
						t.Fatal(err.Error)
					}
				}
			} else if _, _, err := h.ExecuteWithAuthManager(t.Context(), tc.protocol, tc.id, []byte(tc.body), ""); err != nil {
				t.Fatal(err.Error)
			}
			if got := <-requests; got != tc.want {
				t.Fatalf("upstream route = %+v, want %+v", got, tc.want)
			}
		})
	}

	cfg.Payload.Filter = []config.PayloadFilterRule{{
		Models: []config.PayloadModelRule{{Name: model, Protocol: "gemini"}},
		Params: []string{"serviceTier"},
	}}
	if _, _, err := h.ExecuteWithAuthManager(t.Context(), "gemini", alias+"-flex", []byte(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`), ""); err != nil {
		t.Fatal(err.Error)
	}
	if got := <-requests; got.tier != "" || got.snakeTier != "" {
		t.Fatal("Flex injection restored a field removed by payload rules")
	}

	reg.RegisterClient("flex-other", "vertex", []*registry.ModelInfo{{ID: alias, MetadataModelID: model}})
	t.Cleanup(func() { reg.UnregisterClient("flex-other") })
	_, err := h.ExecuteModel(t.Context(), handlers.ModelExecutionRequest{
		EntryProtocol: "openai", ForcedProvider: "vertex", Model: alias + "-flex",
	})
	if err == nil || err.StatusCode != http.StatusBadRequest {
		t.Fatal("a same-name Vertex route must not receive Gemini Flex requests")
	}
}

func TestGeminiFlexCatalog(t *testing.T) {
	r := registry.GetGlobalRegistry()
	r.RegisterClient("flex-catalog", "gemini", []*registry.ModelInfo{
		{ID: "team/chat", MetadataModelID: "gemini-4-neon"},
		{ID: "team/embed", MetadataModelID: "gemini-embedding-2"},
		{ID: "team/other", MetadataModelID: "gemini-4-argon"},
	})
	r.RegisterClient("flex-vertex", "vertex", []*registry.ModelInfo{{ID: "team/vertex", MetadataModelID: "gemini-4-neon"}})
	t.Cleanup(func() {
		r.UnregisterClient("flex-catalog")
		r.UnregisterClient("flex-vertex")
	})
	h := handlers.NewBaseAPIHandlers(&config.SDKConfig{}, nil)
	models := []map[string]any{{"id": "team/chat"}, {"id": "team/embed"}, {"id": "team/other"}, {"id": "team/vertex"}}
	list := h.WithModelVariants(models)
	if len(list) != 5 || list[4]["id"] != "team/chat-flex" || len(h.WithModelVariants(list)) != 5 || models[0]["id"] != "team/chat" {
		t.Fatalf("unexpected variants: %v", list)
	}
	native := h.WithModelVariants([]map[string]any{{"name": "models/team/chat"}})
	if len(native) != 2 || native[1]["name"] != "models/team/chat-flex" {
		t.Fatalf("unexpected native catalog: %v", native)
	}
}

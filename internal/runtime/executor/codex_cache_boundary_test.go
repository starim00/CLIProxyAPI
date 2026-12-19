package executor

import (
	"context"
	"fmt"
	"testing"

	"github.com/MoeForge/moego/ojson"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	cliproxyauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	cliproxyexecutor "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
	sdktranslator "github.com/router-for-me/CLIProxyAPI/v8/sdk/translator"
)

func TestChatCacheBoundary(t *testing.T) {
	raw := []byte(`{"model":"gpt-6.3-astra","prompt_cache_options":{"mode":"implicit"},"messages":[
		{"role":"system","content":"policy"},{"role":"user","content":"previous"},
		{"role":"assistant","content":"reply"},
		{"role":"user","content":[{"type":"text","text":"stable"},{"type":"text","text":"question","prompt_cache_breakpoint":{"mode":"explicit"}}]},
		{"role":"user","content":"temp"}]}`)
	for _, mode := range []string{"key", "filter", "siwc"} {
		for _, ws := range []bool{false, true} {
			for _, stream := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/ws=%t/stream=%t", mode, ws, stream), func(t *testing.T) {
					server, requests := codexIncludeCaptureUpstream(t)
					cfg := &config.Config{}
					auth := codexAPIKeyTestAuth(server.URL)
					if mode == "siwc" {
						auth = codexSIWCTestAuth(server.URL)
					}
					const path = "input.3.content.1.prompt_cache_breakpoint"
					if mode == "filter" {
						cfg.Payload.Filter = []config.PayloadFilterRule{{
							Models: []config.PayloadModelRule{{Name: "*", Protocol: "codex"}},
							Params: []string{"prompt_cache_options", path},
						}}
					}
					var e cliproxyauth.ProviderExecutor = NewCodexExecutor(cfg)
					if ws {
						e = NewCodexWebsocketsExecutor(cfg)
					}
					req := cliproxyexecutor.Request{Model: "gpt-6.3-astra", Payload: raw}
					opts := cliproxyexecutor.Options{SourceFormat: sdktranslator.FormatOpenAI, Stream: stream}
					if stream {
						res, err := e.ExecuteStream(context.Background(), auth, req, opts)
						if err != nil {
							t.Fatal(err)
						}
						for chunk := range res.Chunks {
							if chunk.Err != nil {
								t.Fatal(chunk.Err)
							}
						}
					} else if _, err := e.Execute(context.Background(), auth, req, opts); err != nil {
						t.Fatal(err)
					}
					body := <-requests
					point := ojson.GetBytes(body, path+".mode").String()
					option := ojson.GetBytes(body, "prompt_cache_options.mode").String()
					if mode == "key" {
						if point != "explicit" || option != "implicit" || ojson.GetBytes(body, "input.3.content.1.text").String() != "question" {
							t.Errorf("wrong marker or position: %q %q", point, option)
						}
					} else if point != "" || option != "" {
						t.Error("marker leaked through filtering")
					}
				})
			}
		}
	}
}

package coding

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/MichaelKinsy/PiG/ai"
)

// dyna patch P27. simple-options.ts clamps a simple request to the model's remaining room, with 4096 tokens reserved. The registry still owns auth and the model's output limit.
func TestSelectedContextWindowSizesSimpleRequests(t *testing.T) {
	for _, api := range []struct {
		name, field string
		fallback    bool
		floor       int
	}{
		{"openai-completions", "max_completion_tokens", false, 1},
		{"openai-responses", "max_output_tokens", false, 16},
		{"anthropic-messages", "max_tokens", false, 1},
		{"anthropic-messages", "max_tokens", true, 1},
	} {
		name := api.name
		if api.fallback {
			name += "/header-only"
		}
		t.Run(name, func(t *testing.T) {
			received := make(chan int, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer fixture" && r.Header.Get("X-Api-Key") != "fixture" {
					t.Error("missing registry auth")
				}
				var body map[string]json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				var budget int
				if err := json.Unmarshal(body[api.field], &budget); err != nil {
					t.Error(err)
				}
				select {
				case received <- budget:
				default:
					t.Error("duplicate request")
				}
				w.WriteHeader(http.StatusBadRequest)
			}))
			defer server.Close()
			provider := map[string]any{
				"baseUrl": server.URL, "api": api.name,
				"models": []any{map[string]any{"id": "shared", "contextWindow": 272_000, "maxTokens": 128_000, "reasoning": true}},
			}
			if api.fallback {
				// Without an API key, the runtime rebuilds the provider from the registry entry. The leaf must still clamp thinking to the selected window.
				provider["authHeader"] = false
				provider["headers"] = map[string]string{"x-api-key": "fixture"}
			} else {
				provider["apiKey"] = "fixture"
			}
			services := registryTestServices(t, "", map[string]any{"example": provider})
			model, err := BuildModel("example/shared", services)
			if err != nil {
				t.Fatal(err)
			}
			for _, tc := range []struct {
				name               string
				window, used, want int
				preserve           bool
			}{
				{"expanded", 1_000_000, 269_000, 128_000, true},
				{"reduced", 100_000, 90_000, 100_000 - 90_000 - 4096 - 1, true},
				{"ordinary copy", 1_000_000, 269_000, api.floor, false},
			} {
				selected := *model
				selected.Capabilities.ContextWindow = tc.window
				selected.PreserveContextWindow = tc.preserve
				selected.Capabilities.MaxOutputTokens = 42
				request := ai.Context{Messages: []ai.Message{
					ai.UserMessage{Content: ai.UserText("hi")},
					ai.AssistantMessage{Provider: "example", Model: "shared", API: ai.API(api.name), Content: []ai.AssistantContentBlock{ai.TextContent{Text: "hello"}}, StopReason: ai.StopReasonStop, Usage: ai.Usage{TotalTokens: tc.used}},
					ai.UserMessage{Content: ai.UserText("go")},
				}}
				result := services.ModelRuntime().StreamSimple(t.Context(), &selected, request, ai.StreamOptions{Thinking: ai.ThinkingLevelHigh}).Result()
				select {
				case got := <-received:
					if got != tc.want {
						t.Errorf("%s: %s = %d, want %d", tc.name, api.field, got, tc.want)
					}
				default:
					t.Fatalf("no request: %s", result.ErrorMessage)
				}
			}
		})
	}
}

func TestSelectedContextWindowSurvivesRefreshAndSameModelTransfers(t *testing.T) {
	received := make(chan int, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Budget int `json:"max_completion_tokens"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		select {
		case received <- request.Budget:
		default:
			t.Error("unexpected extra request")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, `data: {"choices":[{"index":0,"delta":{"content":"done"},"finish_reason":"stop"}],"usage":{"prompt_tokens":79999,"completion_tokens":1,"total_tokens":80000}}`+"\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)
	dir := t.TempDir()
	writeRegistry := func(window, limit int) {
		t.Helper()
		config := fmt.Sprintf(`{"providers":{"example":{"apiKey":"fixture","baseUrl":%q,"api":"openai-completions","models":[{"id":"shared","contextWindow":%d,"maxTokens":%d}]}}}`, server.URL, window, limit)
		if err := os.WriteFile(filepath.Join(dir, "models.json"), []byte(config), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeRegistry(272_000, 128_000)
	services, err := CreateAgentSessionServices(CreateAgentSessionServicesOptions{CWD: t.TempDir(), AgentDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(services.Close)
	selected := *services.ModelRuntime().GetModel("example", "shared")
	selected.Capabilities.ContextWindow = 1_000_000
	selected.PreserveContextWindow = true
	created, err := CreateAgentSessionFromServices(CreateAgentSessionFromServicesOptions{Services: services, Model: &selected, SkipBuiltinTools: true})
	if err != nil {
		t.Fatal(err)
	}
	session := created.Session
	drainSessionEvents(t, session)
	send := func(want int) {
		t.Helper()
		if _, err := session.Send(t.Context(), "go"); err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-received:
			if got != want {
				t.Errorf("session sent max_completion_tokens=%d, want %d", got, want)
			}
		default:
			t.Fatal("no session request")
		}
	}
	send(128_000)
	for _, window := range []int{1_000_000, 272_000} {
		writeRegistry(window, 60_000)
		services.Registry().ModelRegistry.Refresh()
		if got := session.Model(); !got.PreserveContextWindow || got.Capabilities.ContextWindow != 1_000_000 || got.Capabilities.MaxOutputTokens != 60_000 {
			t.Errorf("refresh to %d: preserved=%v, window=%d, limit=%d", window, got.PreserveContextWindow, got.Capabilities.ContextWindow, got.Capabilities.MaxOutputTokens)
		}
	}
	catalog := services.ModelRuntime().GetModel("example", "shared")
	if catalog.PreserveContextWindow || catalog.Capabilities.ContextWindow != 272_000 {
		t.Fatal("session override reached the shared catalog")
	}
	smaller := *catalog
	smaller.PreserveContextWindow = true
	smaller.Capabilities.ContextWindow = 100_000
	for _, target := range []*ai.Model{&smaller, catalog, &selected} {
		result, err := session.TransferModel(t.Context(), target, ModelTransferOptions{ThinkingLevel: ai.ThinkingOff})
		if err != nil || result.Path != TransferUnchanged {
			t.Fatalf("same model transfer: %+v, %v", result, err)
		}
		live, ok := session.liveCompactionRequest(session.Model())
		if !ok || live.Model.PreserveContextWindow != target.PreserveContextWindow || live.Model.Capabilities.ContextWindow != target.Capabilities.ContextWindow {
			t.Errorf("live summary did not inherit transferred window %d (preserve=%v)", target.Capabilities.ContextWindow, target.PreserveContextWindow)
		}
		send(min(60_000, target.Capabilities.ContextWindow-80_000-4096-1))
	}
}

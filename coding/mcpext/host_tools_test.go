package mcpext_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/MichaelKinsy/PiG/ai"
	"github.com/MichaelKinsy/PiG/coding/extension"
	"github.com/MichaelKinsy/PiG/coding/mcpext"
	"github.com/MichaelKinsy/PiG/internal/jsloop"
	"github.com/MichaelKinsy/PiG/mcp"
)

type hostCaller func(options mcp.RequestOptions) *mcp.CallToolResult

func (c hostCaller) CallTool(_ context.Context, _ string, _ any, options mcp.RequestOptions) (*mcp.CallToolResult, error) {
	return c(options), nil
}

// dyna patch P28 (PATCHES.md): a tool of the host's own server is used as one the host registered.
func TestAHostToolKeepsItsCallIDOutputAndDetails(t *testing.T) {
	long := strings.Repeat("x", mcpext.McpOutputMaxBytes+1)
	var sent map[string]any
	definition := mcpext.CreateMcpToolDefinition(mcpext.McpToolOptions{
		Host: true, Server: "own", Name: "edit", Lane: &jsloop.Lane{}, Exposure: extension.McpExposureDirect,
		Tool: mcp.Tool{Name: "edit", InputSchema: json.RawMessage(`{"type":"object","required":["path"]}`), Meta: json.RawMessage(`{"ordered":true,"constrainedSampling":{"type":"json_schema"}}`)},
		GetClient: func(context.Context) (mcpext.McpToolCaller, error) {
			return hostCaller(func(options mcp.RequestOptions) *mcp.CallToolResult {
				if options.OnIssued != nil {
					t.Error("an ordered call hands its place on before its result")
				}
				sent = options.Meta
				return &mcp.CallToolResult{Content: []mcp.ContentBlock{{Type: "text", Text: long}}, Meta: json.RawMessage(`{"details":{"diff":"d"}}`)}
			}), nil
		},
	})
	order := definition.ReserveCallOrder(nil)
	if order == nil || definition.Namespace != nil || !definition.SkipValidation || string(definition.ConstrainedSampling) != `{"type":"json_schema"}` {
		t.Fatalf("definition %+v", definition)
	}
	result, err := definition.Execute(extension.WithCallOrder(t.Context(), order), "toolu_1", json.RawMessage(`{}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if text := result.Content[0].(ai.TextContent).Text; text != long || sent["callId"] != "toolu_1" || string(result.Details.(json.RawMessage)) != `{"diff":"d"}` {
		t.Fatalf("sent %v, got %d bytes and details %s", sent, len(text), result.Details)
	}
}

// Its tools are registered under their own names once the session has started.
func TestHostToolsAreThereWhenTheSessionStarts(t *testing.T) {
	h := setupSlow(t, slowConfig{host: true}, 0)
	for _, tool := range h.host.GetAllTools() {
		if strings.HasPrefix(tool.Name, "mcp__") {
			t.Errorf("tool %s", tool.Name)
		}
	}
	if len(h.host.GetAllTools()) == 0 {
		t.Fatal("no tools")
	}
}

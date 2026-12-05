package coding

import (
	"slices"
	"testing"
	"time"

	"github.com/MichaelKinsy/PiG/agent"
	"github.com/MichaelKinsy/PiG/ai"
	"github.com/MichaelKinsy/PiG/coding/extension"
	"github.com/MichaelKinsy/PiG/coding/extension/builtin/toolsearch"
	"github.com/MichaelKinsy/PiG/coding/extension/factoryload"
)

func TestToolSearchBatchKeepsBothMatchesActive(t *testing.T) {
	runtime := extension.CreateExtensionRuntime()
	search, err := factoryload.LoadExtensionFromFactory(toolsearch.CreateToolSearchExtension(), ".", extension.CreateEventBus(), runtime, "builtin:tool-search")
	if err != nil {
		t.Fatal(err)
	}
	const write, lookup = "mcp__srv__write", "lookup"
	h := newRecoveryHarness(t, harnessOptions{runtime: runtime, extensions: []extension.Extension{search}, tools: []agent.AgentTool{
		reachableTool(t, write, "mcp__srv", extension.ToolExposureDeferred, noParameters),
		reachableTool(t, lookup, "", extension.ToolExposureDeferred, noParameters),
	}}, func([]ai.Message) *ai.AssistantMessage {
		return &ai.AssistantMessage{Content: []ai.AssistantContentBlock{
			ai.ToolCall{ID: "write", Name: toolsearch.ToolName, Arguments: ai.JsonObject{"query": write, "limit": 1}},
			ai.ToolCall{ID: "lookup", Name: toolsearch.ToolName, Arguments: ai.JsonObject{"query": lookup, "limit": 1}},
		}, Provider: "faux", Model: "faux-1", StopReason: ai.StopReasonToolUse, Timestamp: time.Now().UnixMilli()}
	}, fauxReply("done", ai.StopReasonStop, 0))
	h.session.SetActiveToolsByName([]string{toolsearch.ToolName})
	if err := h.session.Prompt(t.Context(), "Find both tools"); err != nil {
		t.Fatal(err)
	}
	if got, want := h.session.ActiveToolNames(), []string{toolsearch.ToolName, write, lookup}; !slices.Equal(got, want) {
		t.Errorf("active tools = %v, want %v", got, want)
	}
	wantMatch := map[string]string{"write": write, "lookup": lookup}
	var order []string
	for _, event := range h.settle(t) {
		switch e := event.(type) {
		case agent.ToolExecutionStartEvent:
			order = append(order, "start:"+e.ToolCallID)
		case agent.ToolExecutionEndEvent:
			details, ok := e.Result.Details.(toolsearch.Details)
			if !ok || e.IsError || !slices.Equal(details.Loaded, []string{wantMatch[e.ToolCallID]}) {
				t.Errorf("search %s loaded %v, want %q (error: %t)", e.ToolCallID, details.Loaded, wantMatch[e.ToolCallID], e.IsError)
			}
			order = append(order, "end:"+e.ToolCallID)
		}
	}
	if want := []string{"start:write", "end:write", "start:lookup", "end:lookup"}; !slices.Equal(order, want) {
		t.Errorf("tool execution = %v, want %v", order, want)
	}
}

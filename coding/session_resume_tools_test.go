package coding

import (
	"context"
	"slices"
	"testing"

	"github.com/MichaelKinsy/PiG/agent"
)

// pi-mono #10785: resuming a session resets the active tools to the registration defaults. agent-session.ts restores them from the transcript only when no initial
// loadout is given (_initialActiveToolNames === undefined), but sdk.ts always passes one, so _restoreToolsFromTranscript never runs on resume and the next turn records the
// removal of every tool the user had enabled dynamically. The transcript's active tools are restored on resume, subject to the allowlist and denylist.
func TestResumeRestoresTheTranscriptsActiveTools(t *testing.T) {
	svcs := newTestServices(t)
	sessionDir := t.TempDir()
	tools := func() []agent.AgentTool { return []agent.AgentTool{&fakeTool{name: "alpha"}, &fakeTool{name: "beta"}} }
	first, err := NewSession(svcs, SessionOptions{Model: fakeModel(), Tools: tools(), SessionDir: sessionDir})
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for range first.Events() { //nolint:revive // drain
		}
	}()
	// beta is recorded and then removed: a tool the branch never mentioned would activate on resume (Pi bd3c9b82).
	if _, err := first.Send(context.Background(), "with both"); err != nil {
		t.Fatal(err)
	}
	first.SetActiveToolsByName([]string{"alpha"})
	if _, err := first.Send(context.Background(), "with alpha only"); err != nil {
		t.Fatal(err)
	}
	path := first.Path()
	_ = first.Close()

	resumed, err := NewSession(svcs, SessionOptions{Model: fakeModel(), Tools: tools(), SessionDir: sessionDir, ResumePath: path})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resumed.Close() }()
	if got := resumed.ActiveToolNames(); !slices.Equal(got, []string{"alpha"}) {
		t.Fatalf("active tools after resume = %v, want [alpha] as the transcript declares, not the defaults", got)
	}
}

// P23: a provider worker omits native tools, not the extension loadout of
// the conversation it resumes. Only currently permitted tools may return.
func TestBuiltinlessContextUpdatesRestorePermittedTools(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts SessionOptions
		want []string
	}{
		{"resume", SessionOptions{ContextUpdates: true}, []string{"inactive_tool"}},
		{"excluded", SessionOptions{ContextUpdates: true, ExcludedTools: map[string]struct{}{"inactive_tool": {}}}, nil},
		{"fixed selection", SessionOptions{ContextUpdates: true, AllowedTools: map[string]struct{}{"active_tool": {}}}, []string{"active_tool"}},
		{"stock", SessionOptions{}, []string{"active_tool"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.opts.SkipBuiltinTools = true
			session := resumeDefaultToolsPort(t, changedToolsSessionManager(t), tc.opts)
			if got := session.ActiveToolNames(); !slices.Equal(got, tc.want) {
				t.Fatalf("active tools = %v, want %v", got, tc.want)
			}
		})
	}
}

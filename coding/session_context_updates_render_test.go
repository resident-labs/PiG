package coding

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MichaelKinsy/PiG/ai"
	"github.com/MichaelKinsy/PiG/coding/extension"
)

// dyna patch P26 (PATCHES.md): a host that renders a prompt with ApplyHostPromptSections, ai.GetCurrentSystemPrompt,
// ContextUpdateText and PromptSectionTexts sends a model the bytes a Session sends: its first head, preamble included,
// and each later context update, here with a Dyna session's prompt (a custom preamble, project context, cwd and host
// sections) changed, added to and removed from across four prompts.
func TestAHostRendersTheHeadAndTheUpdatesASessionSends(t *testing.T) {
	done := fauxReply("done", ai.StopReasonStop, 0)
	agents := []extension.SystemPromptContextFile{{Path: "/work/AGENTS.md", Content: "# Rules\n\nStage files by name."}}
	resources := func(preamble string) *SystemPromptResources {
		return &SystemPromptResources{CustomPrompt: preamble, CustomPromptSet: true, ContextFiles: agents}
	}
	h := newRecoveryHarness(t, harnessOptions{contextUpdates: true, resources: resources("You are an agent.\nFollow the owner's rules.")}, done, done, done, done)
	var heads []string
	stream := h.session.Agent().EffectiveStreamFunction()
	h.session.Agent().SetStreamFunction(func(ctx context.Context, model *ai.Model, transcript ai.TranscriptContext, options ai.StreamOptions) (*ai.AssistantMessageEventStream, error) {
		// A provider renders the system prompt of the request's first message this way (openai.go, google.go, mistral.go).
		heads = append(heads, ai.GetCurrentSystemPrompt(transcript.Messages()[:1]))
		return stream(ctx, model, transcript, options)
	})
	text := func(lines ...string) *string { return new(strings.Join(lines, "\n")) }
	goal := []string{"g1: ship it", "1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11"}
	changedGoal := append([]string{"g1: ship it today"}, goal[1:11]...)
	changedGoal = append(changedGoal, "eleven")
	// The host's own rendering gives the project context and cwd as sections of its own, and PiG's preamble raw.
	project := text("Project-specific instructions and guidelines:", "", `<project_instructions path="/work/AGENTS.md">`, "# Rules", "", "Stage files by name.", "</project_instructions>")
	cwd := new(filepath.ToSlash(h.session.CWD()))
	rounds := []struct {
		preamble string
		host     ai.OrderedSections
	}{
		{"You are an agent.\nFollow the owner's rules.", ai.OrderedSections{
			{Name: "model_instructions", Value: new("Think before you act.")},
			{Name: "dyna_goal", Value: text(goal...)},
			{Name: "dyna_time", Value: new("Turn started: 20:43 UTC.")},
		}},
		{"You are an agent.\nFollow the owner's rules.\nReport plainly.", ai.OrderedSections{
			{Name: "model_instructions", Value: new("Think before you act.")},
			{Name: "dyna_goal", Value: text(changedGoal...)},
			{Name: "dyna_time", Value: new("Turn started: 20:51 UTC.")},
			{Name: "dyna_holds", Value: new("You still hold: goal g1.")},
		}},
		{"You are an agent.\nFollow the owner's rules.\nReport plainly.", ai.OrderedSections{
			{Name: "dyna_goal", Value: text(changedGoal...)},
			{Name: "dyna_time", Value: new("Turn started: 20:51 UTC.")},
			{Name: "dyna_holds", Value: new("")},
		}},
		{"You are an agent.\nFollow the owner's rules.\nReport plainly.", ai.OrderedSections{
			{Name: "dyna_goal", Value: text(changedGoal...)},
			{Name: "dyna_time", Value: new("Turn started: 20:51 UTC.")},
		}},
	}
	var held map[string]string
	for i, round := range rounds {
		h.session.SetSystemPromptResources(*resources(round.preamble))
		if err := h.session.SetHostPromptSections(round.host); err != nil {
			t.Fatal(err)
		}
		if err := h.session.Prompt(t.Context(), "prompt"); err != nil {
			t.Fatal(err)
		}
		desired, err := ApplyHostPromptSections(ai.OrderedSections{{Name: "preamble", Value: &round.preamble}}, append(ai.OrderedSections{{Name: "project_context", Value: project}, {Name: "cwd", Value: cwd}}, round.host...))
		if err != nil {
			t.Fatal(err)
		}
		updates := contextUpdates(t, h, i)
		if i == 0 {
			want := ai.GetCurrentSystemPrompt([]ai.Message{ai.SystemMessage{Sections: desired}})
			if heads[0] != want || !strings.HasPrefix(want, round.preamble+"\n\n<project_context>\n") || len(updates) != 0 {
				t.Fatalf("the Session's head\n%q\nthe host's\n%q", heads[0], want)
			}
		} else {
			want, changed := ContextUpdateText(held, desired)
			if !changed {
				if len(updates) != len(contextUpdates(t, h, i-1)) {
					t.Fatalf("prompt %d: the host saw no change, the Session sent %q", i, updates[len(updates)-1])
				}
			} else if len(updates) == 0 || updates[len(updates)-1] != want {
				t.Fatalf("prompt %d: the Session's updates\n%q\nthe host's\n%q", i, updates, want)
			}
			if heads[i] != heads[0] {
				t.Fatalf("prompt %d rewrote the head", i)
			}
		}
		held = PromptSectionTexts(desired)
	}
	// The rounds reach every kind of change: the raw preamble's diff, two hunks of one section, a new section, and an
	// empty and a dropped section removed.
	second, third := contextUpdates(t, h, 1), contextUpdates(t, h, 2)
	for _, part := range []string{"Changed section preamble:\n@@ -1,2 +1,3 @@\n You are an agent.\n Follow the owner's rules.\n+Report plainly.", "\n@@ -10,5 +10,5 @@\n", "New section dyna_holds:\n<dyna_holds>\n"} {
		if !strings.Contains(second[len(second)-1], part) {
			t.Fatalf("the second update lacks %q: %q", part, second[len(second)-1])
		}
	}
	if got := third[len(third)-1]; got != "[Context update]\nRemoved section dyna_holds.\n\nRemoved section model_instructions.\n[/Context update]" {
		t.Fatalf("the third update %q", got)
	}
}

// A host section cannot take the name of the raw preamble or of the section only a Session's head holds (dyna patch P7),
// whether a Session or the host renders it.
func TestAHostSectionCannotBeThePreambleOrTheDeferredTools(t *testing.T) {
	h := newRecoveryHarness(t, harnessOptions{contextUpdates: true})
	for _, name := range []string{"preamble", deferredToolsSection} {
		sections := ai.OrderedSections{{Name: "goal", Value: new("g")}, {Name: name, Value: new("x")}}
		if _, err := ApplyHostPromptSections(nil, sections); err == nil {
			t.Fatalf("ApplyHostPromptSections accepted %s", name)
		}
		if err := h.session.SetHostPromptSections(sections); err == nil {
			t.Fatalf("SetHostPromptSections accepted %s", name)
		}
	}
}

package coding

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/MichaelKinsy/PiG/agent"
	"github.com/MichaelKinsy/PiG/ai"
	"github.com/MichaelKinsy/PiG/coding/extension"
	"github.com/MichaelKinsy/PiG/extensions/sdk/json"
)

func steerInput(text, id string) SteerInput {
	return SteerInput{Text: text, Options: &QueueInputOptions{Members: map[string]json.RawMessage{"deliveryId": json.RawMessage(`"` + id + `"`)}}}
}

// dyna patch P29 (PATCHES.md): nothing is queued before every input was processed, then all of it is, in order.
func TestSteerAllReachesOneRequest(t *testing.T) {
	var h *recoveryHarness
	var early []string
	h = newRecoveryHarness(t, harnessOptions{extension: extension.Extension{Handlers: map[string][]extension.HandlerFn{"input": {func(args ...any) (any, error) {
		if text := args[0].(extension.InputEvent).Text; text == "third" {
			early = h.session.GetSteeringMessages()
		}
		return nil, nil
	}}}}}, fauxReply("done", ai.StopReasonStop, 0), fauxReply("read both", ai.StopReasonStop, 0))
	h.session.Agent().SetSteeringMode(agent.QueueModeAll)
	err := h.session.Prompt(t.Context(), "first", &PromptOptions{PreflightResult: func(PromptDisposition) {
		if err := h.session.SteerAll(t.Context(), []SteerInput{steerInput("second", "2"), steerInput("third", "3")}); err != nil {
			t.Error(err)
		}
		if queued := h.session.GetSteeringMessages(); !slices.Equal(queued, []string{"second", "third"}) {
			t.Errorf("queued %q", queued)
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(early) > 0 {
		t.Fatalf("queued %q before the batch was complete", early)
	}
	data, err := os.ReadFile(h.session.Path())
	if err != nil {
		t.Fatal(err)
	}
	second, third := strings.Index(string(data), `"deliveryId":"2"`), strings.Index(string(data), `"deliveryId":"3"`)
	if second < 0 || third < second || strings.Contains(string(data)[second:third], `"role":"assistant"`) {
		t.Fatalf("session file:\n%s", data)
	}
}

func TestSteerAllRefusesTheWholeBatch(t *testing.T) {
	h := newRecoveryHarness(t, harnessOptions{}, fauxReply("done", ai.StopReasonStop, 0))
	bad := SteerInput{Text: "bad", Options: &QueueInputOptions{Members: map[string]json.RawMessage{"role": json.RawMessage(`"x"`)}}}
	if err := h.session.SteerAll(t.Context(), []SteerInput{steerInput("good", "1"), bad}); err == nil {
		t.Fatal("accepted")
	}
	if queued := h.session.GetSteeringMessages(); len(queued) > 0 {
		t.Fatalf("queued %q", queued)
	}
}

package coding

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MichaelKinsy/PiG/agent"
	"github.com/MichaelKinsy/PiG/ai"
	"github.com/MichaelKinsy/PiG/internal/codingagent/compaction"
)

// dyna patch P22 (PATCHES.md): Session.Summarize summarizes the whole branch in one tool-free request and changes nothing.

// summarizeProbe records every request and answers each with the reply of its index. A request past the replies fails,
// or, when waiting is set, closes it and waits for its context to end.
type summarizeProbe struct {
	mu       sync.Mutex
	requests [][]ai.Message
	replies  []scriptedResponse
	waiting  chan struct{}
	waitOnce sync.Once
}

func (p *summarizeProbe) ID() string   { return "faux" }
func (p *summarizeProbe) Close() error { return nil }
func (p *summarizeProbe) Stream(ctx context.Context, transcript ai.TranscriptContext, _ ai.StreamOptions) (*ai.AssistantMessageEventStream, error) {
	messages := transcript.Messages()
	p.mu.Lock()
	p.requests = append(p.requests, messages)
	index := len(p.requests) - 1
	p.mu.Unlock()
	if index >= len(p.replies) {
		if p.waiting == nil {
			return nil, errors.New("no scripted reply")
		}
		p.waitOnce.Do(func() { close(p.waiting) })
		<-ctx.Done()
		return nil, ctx.Err()
	}
	message := p.replies[index](messages)
	if message.StopReason == ai.StopReasonError {
		return newSessionTestStream(ai.StartEvent{Partial: message}, ai.ErrorEvent{Reason: ai.StopReasonError, Error: message}), nil
	}
	return newSessionTestStream(ai.StartEvent{Partial: message}, ai.DoneEvent{Reason: message.StopReason, Message: message}), nil
}

func (p *summarizeProbe) requestCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.requests)
}

func (p *summarizeProbe) request(index int) []ai.Message {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.requests[index]
}

// summarizeSession is a session on probe with one turn for each prompt.
func summarizeSession(t *testing.T, services *AgentSessionServices, probe *summarizeProbe, prompts ...string) *Session {
	t.Helper()
	model := &ai.Model{ID: "faux-1", DisplayName: "faux-1", Provider: probe, Capabilities: ai.ModelCapabilities{ContextWindow: 128_000}}
	sess, err := NewSession(services, SessionOptions{Model: model})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sess.Close() })
	for _, prompt := range prompts {
		if _, err := sess.Send(t.Context(), prompt); err != nil {
			t.Fatal(err)
		}
	}
	return sess
}

// summaryPromptText is the text of a standalone summary request's user message, which holds the serialized conversation.
func summaryPromptText(t *testing.T, request []ai.Message) string {
	t.Helper()
	prompt, ok := request[len(request)-1].(ai.UserMessage)
	if !ok {
		t.Fatalf("last message of the summary request = %T, want the user message with the conversation", request[len(request)-1])
	}
	blocks, ok := prompt.Content.(ai.UserContentBlocks)
	if !ok {
		t.Fatalf("summary prompt content = %T, want blocks", prompt.Content)
	}
	return ai.ContentText(blocks)
}

func reply(text string) scriptedResponse { return fauxReply(text, ai.StopReasonStop, 0) }

// The summary request holds the newest turn, which Compact keeps out of its summary, the oldest one, and the instructions.
func TestSummarizeReadsTheNewestTurn(t *testing.T) {
	probe := &summarizeProbe{replies: []scriptedResponse{reply("answer one"), reply("answer two"), reply("newest answer"), reply("## Goal\nthe summary")}}
	sess := summarizeSession(t, newTestServices(t), probe, "question one", "question two", "newest question")
	summary, err := sess.Summarize(t.Context(), "name the next step")
	if err != nil || summary != "## Goal\nthe summary" {
		t.Fatalf("Summarize = %q, %v", summary, err)
	}
	if got := probe.requestCount(); got != 4 {
		t.Fatalf("requests = %d, want the three turns and one summary request", got)
	}
	text := summaryPromptText(t, probe.request(3))
	for _, want := range []string{"[User]: question one", "[Assistant]: answer one", "[User]: newest question", "[Assistant]: newest answer", compaction.SUMMARIZATION_PROMPT[:80], "Additional focus: name the next step"} {
		if !strings.Contains(text, want) {
			t.Errorf("the summary request lacks %q:\n%s", want, text)
		}
	}
}

// The summary request declares no tools, though the agent's requests do.
func TestSummarizeSendsNoTools(t *testing.T) {
	probe := &summarizeProbe{replies: []scriptedResponse{reply("answer"), reply("the summary")}}
	sess := summarizeSession(t, newTestServices(t), probe, "question")
	if tools := ai.GetDeclaredTools(probe.request(0)); len(tools) == 0 {
		t.Fatal("the agent's request declares no tools, so this test would prove nothing")
	}
	if _, err := sess.Summarize(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	if tools := ai.GetDeclaredTools(probe.request(1)); len(tools) != 0 {
		t.Fatalf("the summary request declares %d tools, want none", len(tools))
	}
}

// A summary is one request: an answer that calls a tool gets no reminder, an error the session's retry settings would
// retry is not retried, a request the provider rejects as too long is not sent again with fewer messages, and a summary
// cut off by the output limit is not returned in part.
func TestSummarizeFailsAfterOneRequest(t *testing.T) {
	for _, tc := range []struct {
		name  string
		first scriptedResponse
		want  string
	}{
		{"tool call", fauxToolCall("read"), "Summarization attempted to call a tool"},
		{"retryable error", fauxError("please retry your request"), "please retry your request"},
		{"overflow", fauxError("prompt is too long: 500000 tokens > 200000 maximum"), "prompt is too long"},
		{"length", fauxReply("a partial summ", ai.StopReasonLength, 0), "generation hit the token cap"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probe := &summarizeProbe{replies: []scriptedResponse{reply("answer"), tc.first, reply("a late summary")}}
			sess := summarizeSession(t, newTestServices(t), probe, "question")
			summary, err := sess.Summarize(t.Context(), "")
			if err == nil || !strings.Contains(err.Error(), tc.want) || summary != "" {
				t.Fatalf("Summarize = %q, %v; want an error with %q", summary, err, tc.want)
			}
			if got := probe.requestCount(); got != 2 {
				t.Fatalf("requests = %d, want the turn and one summary request", got)
			}
		})
	}
}

// The session file, the messages, the model, the thinking level and the live request a compaction extends are as they were.
func TestSummarizeChangesNothingInTheSession(t *testing.T) {
	probe := &summarizeProbe{replies: []scriptedResponse{reply("answer one"), reply("answer two"), reply("the summary")}}
	sess := summarizeSession(t, newTestServices(t), probe, "question one", "question two")
	file, err := os.ReadFile(sess.Path())
	if err != nil || len(file) == 0 {
		t.Fatalf("session file: %d bytes, %v", len(file), err)
	}
	messages, entries, live := sess.Messages(), len(sess.inner.GetEntries()), sess.lastRequest.Load()
	model, thinking := sess.Model(), sess.ThinkingLevel()
	if _, err := sess.Summarize(t.Context(), "focus"); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(sess.Path())
	if err != nil || !bytes.Equal(after, file) {
		t.Fatalf("the session file changed (%v):\n%s", err, after)
	}
	if got := sess.Messages(); !reflect.DeepEqual(got, messages) {
		t.Fatalf("messages changed: %d, want %d", len(got), len(messages))
	}
	if got := len(sess.inner.GetEntries()); got != entries {
		t.Fatalf("entries = %d, want %d", got, entries)
	}
	if sess.lastRequest.Load() != live {
		t.Fatal("the summary request replaced the live request a compaction extends")
	}
	if !ai.ModelsAreEqual(sess.Model(), model) || sess.ThinkingLevel() != thinking || !sess.IsIdle() {
		t.Fatalf("model %v thinking %q idle %v changed", sess.Model(), sess.ThinkingLevel(), sess.IsIdle())
	}
}

// After a compaction the summary request holds the compaction's summary as the previous one, the message its cut kept,
// and the turn since; the turns it summarized are not in it.
func TestSummarizeAfterACompactionReadsItsSummaryAndTheMessagesSince(t *testing.T) {
	probe := &summarizeProbe{replies: []scriptedResponse{
		reply("answer one"), reply("answer two"), reply("answer three"), reply("the previous summary"), reply("answer four"), reply("## Goal\nthe whole summary"),
	}}
	sess := summarizeSession(t, newTestServicesSmallKeep(t), probe, "question one", "question two", "question three")
	if _, err := sess.Compact(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := sess.Send(t.Context(), "question four"); err != nil {
		t.Fatal(err)
	}
	summary, err := sess.Summarize(t.Context(), "")
	if err != nil || summary != "## Goal\nthe whole summary" {
		t.Fatalf("Summarize = %q, %v", summary, err)
	}
	if got := probe.requestCount(); got != 6 {
		t.Fatalf("requests = %d, want three turns, the compaction, a turn and the summary", got)
	}
	text := summaryPromptText(t, probe.request(5))
	for _, want := range []string{"<previous-summary>\nthe previous summary", compaction.UPDATE_SUMMARIZATION_PROMPT[:80], "[Assistant]: answer three", "[User]: question four", "[Assistant]: answer four"} {
		if !strings.Contains(text, want) {
			t.Errorf("the summary request lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "question one") {
		t.Errorf("the summary request holds a compacted turn:\n%s", text)
	}
}

// Cancelling the context ends the summary request in flight, and a deadline ends the summary wherever it is.
func TestCancellingTheContextEndsASummary(t *testing.T) {
	for _, tc := range []struct {
		name string
		want error
	}{{"cancel", context.Canceled}, {"deadline", context.DeadlineExceeded}} {
		t.Run(tc.name, func(t *testing.T) {
			probe := &summarizeProbe{replies: []scriptedResponse{reply("answer")}, waiting: make(chan struct{})}
			sess := summarizeSession(t, newTestServices(t), probe, "question")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.want == context.DeadlineExceeded {
				ctx, cancel = context.WithTimeout(ctx, 100*time.Millisecond)
				defer cancel()
			}
			done := make(chan error, 1)
			go func() {
				_, err := sess.Summarize(ctx, "")
				done <- err
			}()
			if tc.want == context.Canceled {
				select {
				case <-probe.waiting:
				case err := <-done:
					t.Fatalf("Summarize returned %v before its request", err)
				}
				cancel()
			}
			select {
			case err := <-done:
				if !errors.Is(err, tc.want) {
					t.Fatalf("Summarize error = %v, want %v", err, tc.want)
				}
			case <-time.After(30 * time.Second):
				t.Fatal("Summarize did not return after its context ended")
			}
			if !sess.IsIdle() {
				t.Fatal("the session is not idle after the summary ended")
			}
		})
	}
}

// A running turn or compaction refuses a summary, which neither stops it nor sends a request.
func TestSummarizeRefusesABusySession(t *testing.T) {
	for _, tc := range []struct {
		name  string
		start func(context.Context, *Session) error
		busy  func(*Session) bool
	}{
		{"streaming", func(ctx context.Context, sess *Session) error {
			_, err := sess.Send(ctx, "another question")
			return err
		}, (*Session).IsStreaming},
		{"compacting", func(ctx context.Context, sess *Session) error {
			_, err := sess.Compact(ctx, "")
			return err
		}, (*Session).IsCompacting},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probe := &summarizeProbe{replies: []scriptedResponse{reply("answer one"), reply("answer two")}, waiting: make(chan struct{})}
			sess := summarizeSession(t, newTestServicesSmallKeep(t), probe, "question one", "question two")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			started := make(chan error, 1)
			go func() { started <- tc.start(ctx, sess) }()
			select {
			case <-probe.waiting:
			case err := <-started:
				t.Fatalf("the %s work ended before its request: %v", tc.name, err)
			}
			summary, err := sess.Summarize(t.Context(), "")
			if !errors.Is(err, ErrSummarizeWhileBusy) || summary != "" {
				t.Fatalf("Summarize = %q, %v; want ErrSummarizeWhileBusy", summary, err)
			}
			if !tc.busy(sess) {
				t.Fatal("Summarize stopped the work in progress")
			}
			if got := probe.requestCount(); got != 3 {
				t.Fatalf("requests = %d, want the two turns and the one in progress", got)
			}
			cancel()
			<-started
		})
	}
}

// An empty conversation has nothing to summarize: no request is sent.
func TestSummarizeOfAnEmptySessionSendsNoRequest(t *testing.T) {
	probe := &summarizeProbe{}
	sess := summarizeSession(t, newTestServices(t), probe)
	summary, err := sess.Summarize(t.Context(), "focus")
	if summary != "" || err != nil {
		t.Fatalf("Summarize = %q, %v; want empty", summary, err)
	}
	if got := probe.requestCount(); got != 0 {
		t.Fatalf("requests = %d, want none", got)
	}
}

// A conversation that does not fit the model's context window is refused before any request: the summary is never
// sent in parts or with part of the conversation.
func TestSummarizeRefusesAConversationOverTheContextWindow(t *testing.T) {
	probe := &summarizeProbe{}
	model := &ai.Model{ID: "faux-1", DisplayName: "faux-1", Provider: probe, Capabilities: ai.ModelCapabilities{ContextWindow: 1000}}
	sess, err := NewSession(newTestServices(t), SessionOptions{Model: model})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sess.Close() })
	for i := range 3 {
		for _, message := range []agent.AgentMessage{
			{User: &agent.UserMessage{Role: agent.RoleUser, Content: ai.UserContentBlocks{ai.TextContent{Text: fmt.Sprintf("question %d %s", i, strings.Repeat("word ", 1000))}}}},
			{Assistant: &agent.AssistantMessage{Role: agent.RoleAssistant, Content: []ai.AssistantContentBlock{ai.TextContent{Text: fmt.Sprintf("answer %d", i)}}}},
		} {
			if _, err := sess.inner.AppendMessage(message); err != nil {
				t.Fatal(err)
			}
		}
	}
	sess.refreshContext()
	if _, err := sess.Summarize(t.Context(), ""); !errors.Is(err, ErrSummaryTooLarge) {
		t.Fatalf("Summarize error = %v, want ErrSummaryTooLarge", err)
	}
	if got := probe.requestCount(); got != 0 {
		t.Fatalf("requests = %d, want none", got)
	}
}

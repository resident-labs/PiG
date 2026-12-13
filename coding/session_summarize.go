package coding

import (
	"context"
	"errors"
	"fmt"

	"github.com/MichaelKinsy/PiG/ai"
	icodingagent "github.com/MichaelKinsy/PiG/internal/codingagent"
	"github.com/MichaelKinsy/PiG/internal/codingagent/compaction"
)

// ErrSummarizeWhileBusy is Summarize's refusal while a run or a compaction is in progress.
var ErrSummarizeWhileBusy = errors.New("coding: Summarize: a run or a compaction is in progress")

// ErrSummaryTooLarge is Summarize's refusal of a conversation whose summary request would not fit the model's context window.
var ErrSummaryTooLarge = errors.New("coding: Summarize: the conversation does not fit the model's context window")

// Summarize returns a summary of the current branch as the model sees it: the latest compaction's summary, if there is
// one, and every message after it, the newest turn included. instructions are added to the summary prompt as Compact's
// custom instructions are.
//
// It sends one request, without tools, on the session's model, refuses an answer that calls a tool, and changes nothing
// in the session: no entry, message, setting, model or compaction state, and the live request a compaction extends stays
// the agent's. An empty conversation returns "" without a request. It refuses with ErrSummarizeWhileBusy while a run or
// a compaction is in progress, without stopping it, and with ErrSummaryTooLarge before any request when the conversation
// would not fit the model's context window. A failed request is not retried or sent again in parts: a provider error,
// including one that says the request is too long, and a summary cut off by the output limit fail it. Cancelling ctx
// ends the request and returns ctx's error; Abort and AbortCompaction do not, since Summarize is not a run.
//
// dyna patch P22 (PATCHES.md): Compact leaves the newest keepRecentTokens out of its summary, refuses a short or just
// compacted conversation, and appends a compaction entry. A host that hands a conversation to a new one needs all of it
// summarized and the conversation left as it was.
func (s *Session) Summarize(ctx context.Context, instructions string) (string, error) {
	if !s.IsIdle() {
		return "", ErrSummarizeWhileBusy
	}
	s.mu.Lock()
	branch := s.currentBranch()
	s.mu.Unlock()
	prep := compaction.PrepareSummary(branch, instructions)
	if prep == nil {
		return "", nil
	}
	model := s.Model()
	if model == nil {
		return "", errors.New(icodingagent.FormatNoModelSelectedMessage())
	}
	// Pi's standalone request, not the live request P16 extends: that one declares the session's tools, and its overflow
	// trimming and tool-call reminder send further requests.
	request, err := s.prepareSummarizationRequest(ctx, model)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", err
	}
	if window := request.model.Capabilities.ContextWindow; window > 0 && prep.Tokens > window {
		return "", fmt.Errorf("%w: about %d tokens for %s/%s, which holds %d", ErrSummaryTooLarge, prep.Tokens, providerID(request.model), request.model.ID, window)
	}
	streamFn := request.streamFn
	if streamFn == nil {
		streamFn = compaction.CompleterStreamFn(request.completer)
	}
	// No retry policy: one attempt, which ctx bounds. The reserve no longer bounds a summary's output (Pi #9512), so it is zero.
	summary, _, err := compaction.GenerateSummaryWithUsage(ctx, prep.Messages, request.model, 0, request.apiKey, request.headers, instructions, prep.PreviousSummary, request.thinkingLevel, streamFn, request.env, nil, ai.RetryCallbacks{}, "")
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return summary, err
}

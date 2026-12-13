package compaction

import (
	"github.com/MichaelKinsy/PiG/agent"
	"github.com/MichaelKinsy/PiG/internal/codingagent"
)

// SummaryPreparation is what a summary of a whole branch reads (dyna patch P22, PATCHES.md).
type SummaryPreparation struct {
	// PreviousSummary is the summary of the branch's latest compaction, empty without one.
	PreviousSummary string
	// Messages are the messages the model sees after that compaction, its kept range and the newest turn included,
	// without system messages.
	Messages []agent.AgentMessage
	// Tokens estimates the input of the one request [GenerateSummary] sends for them: its system prompt, the serialized
	// conversation, the previous summary, the prompt and the custom instructions.
	Tokens int
}

// PrepareSummary selects what a summary of pathEntries, a root-to-leaf branch, reads: everything the model sees on it.
// PrepareCompaction leaves the newest keepRecentTokens out of its summary, and nothing when the branch ends in a
// compaction. PrepareSummary returns nil when the model would read nothing.
func PrepareSummary(pathEntries []codingagent.SessionEntry, customInstructions string) *SummaryPreparation {
	projection := codingagent.ProjectSessionPath(pathEntries)
	var previousSummary string
	if latest := codingagent.LatestCompactionEntryOf(projection); latest != nil {
		previousSummary = latest.Summary
	}
	messages := projectedMessages(projection.Entries)
	conversation := SerializeConversation(convertToLlm(messages))
	if conversation == "" && previousSummary == "" {
		return nil
	}
	prompt := SUMMARIZATION_PROMPT
	if previousSummary != "" {
		prompt = UPDATE_SUMMARIZATION_PROMPT
	}
	chars := jsLength(SummarizationSystemPrompt) + jsLength(conversation) + jsLength(previousSummary) + jsLength(prompt) + jsLength(customInstructions)
	return &SummaryPreparation{PreviousSummary: previousSummary, Messages: messages, Tokens: ceilQuarter(chars)}
}

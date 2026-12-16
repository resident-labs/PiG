# Dyna patches

This is resident-labs/PiG, Dyna's fork of PiG. The branch `dyna` is the pinned PiG release plus the patches below; Dyna's
`next/go.mod` replaces `github.com/MichaelKinsy/PiG` with an exact commit of it. Each patch is small, additive and leaves
every existing behaviour as it was, so it can be offered upstream as it stands. A patch's code names it as
`dyna patch P<n>`.

Base: PiG v0.7.0 + main (40b509fbdf).

## P1 Members on a user message

What: `agent.NewUserMessage(content, timestamp, members)` builds a user message that carries members besides role,
content and timestamp. `PromptOptions.Members` and `QueueInputOptions.Members` put them on a prompt's, steer's or
follow-up's message. They are written with the message to the session file, as members of a decoded message PiG does not
model already are, and no provider request carries them, since a request is built from the message's fields. A member
named role, content or timestamp, or one that is not JSON, is refused (`agent.ValidateUserMembers`) before input handlers
see the input, so nothing is queued or started.

Why: a host that runs PiG in process needs to know which of its inputs a session file already holds, for example after
its own process restarted mid-turn. Dyna labels each input with `deliveryId`, as its Pi fork did, so the session file
format is unchanged across the move to PiG.

Locked by: `TestUserMessageMembersAreRecordedAndNotSent`, `TestUserMessageMembersCannotReplaceTheMessage`,
`TestAUserMessageWithoutMembersIsPlain` (agent), `TestPromptAndSteerMembersAreRecorded`,
`TestAnInputWithAMemberOfTheMessageIsRefused` (coding).

Upstream: not offered (owner's decision pending).

## P2 Continue a recovered session

What: `Session.ContinueRecovered(ctx, ContinueOptions{Interrupted, Started})` resumes a session whose process ended
during a run. A final attempt that failed is left out of the model's context, as a retry leaves it out. Each tool call of
the last assistant message that has no result gets an error result with the `Interrupted` text, written to the session
file, and is not run again. The run then continues from the last message; a session that ends with an answer returns
`ErrNothingToContinue`.

Why: Pi resumes a session only with a new prompt. A host that restarts mid-run must not send its inputs twice, so it
finishes the run they started. Dyna's Pi fork had the same as RPC `continue`.

Locked by: `TestContinueRecordsInterruptedToolCalls`, `TestContinueReadsAPendingInput`,
`TestContinueLeavesOutAFailedAttempt`, `TestContinueAfterAnAnswerIsRefused`, `TestContinueAnswersOnlyTheCallsWithoutResults` (coding).

Upstream: not offered (owner's decision pending).

## P3 Compaction trigger tokens

What: `CompactionSettings.TriggerTokens` starts automatic compaction once the context passes that many tokens, when that
comes before the reserve's threshold (`contextWindow - reserveTokens`); zero keeps the reserve's rule. It is serialized
only when set. `Session.SetCompactionTriggerTokens(n)` sets it for one session, unsaved, as a per-process flag would.

Why: Pi compacts only near the end of the window. A host that runs several profiles on one model compacts each
conversation at its own size without writing shared settings. Dyna's Pi fork had the same as
`--compaction-trigger-tokens`.

Locked by: `TestTriggerTokensStartCompactionSooner` (internal/codingagent/compaction),
`TestSessionCompactionTriggerTokens` (coding).

Upstream: not offered (owner's decision pending).

## P4 Model transfer

What: `Session.TransferModel(ctx, target, ModelTransferOptions{ThinkingLevel, CompactionTriggerTokens})` moves the
conversation to a model between runs. A conversation that fits the target and is small switches at once (`unchanged`
or `switched`). Otherwise it is compacted first, on the model the branch records, because that model can read all of
it and still has its prompt cache; that includes a conversation over 100,000 tokens that fits but moves to another
model. The first attempt extends the old model's live request when present (P16). Only a failed or unavailable old
model gives the target a compaction attempt, sharing the ten-minute deadline. After a provider timeout, the target is
tried only if more than half the budget remains. If no summary fits, a conversation that fits stays whole, and one that
does not gets a compaction entry written without a model, whose summary names the session file and tells the new model
to read it (`boundary`), with the previous summary when it fits, and the tail the cut point keeps within the limit.
Cancellation stops either attempt without changing the model (`aborted`). Standalone summaries do not replace the live
request or restart its cache warmer. `ModelTransferResult.Reason` identifies the model that summarized or explains why
the transfer could not use a summary. The session file keeps every entry on all paths. Other uses of `runAutoCompaction`
are unchanged.

Why: Pi checks the context against a new model only at its next request, when it may already be too large, and then
compacts on the new model with a cold cache. Dyna's Pi fork had the same as `AgentSession.transferModel` and RPC
`transfer_model`; upstream issue #6426 asked for the check.

Locked by: `TestTransferOfASmallConversation`, `TestTransferCompactsOnTheOldModelFirst`,
`TestTransferFallsBackToTheNewModelAfterAnError`, `TestTransferLeavesABoundaryWhenNoSummaryFits`,
`TestAStoppedTransferKeepsTheModel`, `TestTransferFallsBackAfterATimeoutOnlyWithMostOfTheBudgetLeft`,
`TestFailedFallbackDoesNotReplaceTheLiveCompactionPrefix`, `TestSameModelTransferIgnoresAnEmptyRecordedModelID`,
`TestTransferFallsBackWhenTheRecordedModelIsNoLongerRegistered`, `TestCompactionExtendsTheAgentsLatestRequest/transfer`,
`TestTransferOfALargeConversationToAnotherModelCompacts`, `TestATransferOverTheTriggerOnlyKeepsTheConversation`,
`TestABoundaryKeepsATailOnlyWithinTheTrigger`, `TestABoundaryKeepsNoTailOverTheLimit`,
`TestATransferSummarizesOnTheModelTheBranchRecords`, `TestATransferWhoseSummaryTimesOutMovesAnyway` (coding).

Upstream: not offered (owner's decision pending).

## P5 Context updates

What: `SessionOptions.ContextUpdates` (and `CreateAgentSessionFromServicesOptions.ContextUpdates`) delivers a change to
the prompt's sections after the first system message as one user message instead of a mid-conversation system message:
a custom `context_update` message whose content is `[Context update]`, then each changed section as line diffs
(`tools.UnifiedHunks`, jsdiff's hunks with three lines of context, without the `\ No newline at end of file` line the Pi
fork's diff has, which only says a section has no final newline), each new section whole and each removed one by name,
then `[/Context update]`. Its details record the sections it delivers, so a resumed session, and the next request,
compare against the latest update, or against the system messages when one with sections follows it. The head is never
rewritten, so the cached prefix holds on every provider. `Session.SetHostPromptSections` sets sections the host adds
after the built ones, each wrapped in a tag of its name. With ContextUpdates the Session also rereads its own loader's
context files and skills before each request (`DefaultResourceLoader.RefreshPromptResources`; skills from the folders
its last reload found), and a running run's options take them when they changed, so an AGENTS.md or skill edit between
two tool calls reaches the next request. It also lists tools in the prompt by name, so the same tools render the same
whatever order they became active in. Without ContextUpdates nothing changes.

Why: Pi sends a changed section as a system message, which most providers fold into the head, so a change rewrites the
cached prefix. Dyna's Pi fork had this as `context-updates.ts` with `set_prompt_sections` and its P13 refresh; Dyna's
state sections and its agents' AGENTS.md files change through a session's life.

Locked by: `TestHostSectionsChangeThroughContextUpdates`, `TestAContextUpdateArrivesBeforeTheNextRequestOfARun`,
`TestAResumedSessionSendsOnlyTheChangeSinceItsLastUpdate`, `TestAHostSectionWithABadNameIsRefused`,
`TestTheLatestOfAnUpdateAndASystemMessageHoldsTheSections`, `TestAnAgentsFileEditReachesTheNextRequest`,
`TestAToolActiveAgainChangesNoSection`, `TestHostSectionsReachASessionWithAPlainPrompt`, `TestASkillEditReachesTheNextRequest`
(coding).

## P6 Tool search ranking (upstreamed in v0.7.0)

What: `toolsearch.Bm25Ranker` ranks with the name and the namespace as fields of their own. `Document` has `Name`,
`Text` (description, schema descriptions, property names) and `NamespaceText`. A query term in the name counts 3
times its IDF, one in the namespace 0.5 times, and BM25 length normalization applies to the description only. A
tool whose whole local name (the last `__` segment) is in the query gets a bonus of the sum of the query terms'
IDF. A query that is exactly a tool's name (normalized, or a suffix after `__`) ranks that tool first. Among the
rest, a tool that matches more query terms ranks above one that matches fewer, then the score decides.

Status: upstream `MichaelKinsy/PiG` `main` (`40b509fbdf`) now carries Pi's equivalent BM25 name/namespace/exact/coverage ranker; the fork uses upstream's `toolsearch.go` directly (keeping only P7's `DeferredToolsDescription`).

Why: the upstream fixes (earendil-works/pi #11625 name ranking and #11632 query coverage ranking) came after PiG's
pin, and Dyna's Node fork carries them. Without them a model that searches for a tool by its name gets tools that
only mention the words. This patch changes the order and the scores `tool_search` and `searchTools()` return, so
`toolsearch_oracle_test.go` compares only the tokenizer and the document name with the pinned Pi.

Locked by: `TestBm25RankerRanksAToolFirstWhenTheQueryIsItsName`,
`TestBm25RankerRanksANameMatchAboveMentionsInDescriptions`,
`TestBm25RankerRanksAToolFirstWhenTheQueryContainsItsWholeName`,
`TestBm25RankerRanksAToolMatchingMoreQueryTermsFirstWhateverTheScores`,
`TestBm25RankerRanksTheExactNameAboveAToolThatCoversTheSameTermsWithAHigherScore`, `TestBm25ScoresMatchUpstream`
(toolsearch).

Upstream: not offered (owner's decision pending).

## P7 Deferred tools in the head

What: with `SessionOptions.ContextUpdates` (P5), a head (the first system message, and each compaction's) holds a
`deferred_tools` section that names, by name only, every registered tool with `deferred` or `codemode` exposure that
is not active, grouped by the prefix its namespace gives it: a namespace's line names its tools that take no action,
and a tool whose schema has an `action` string enum gets its own `- name: actions` line. A namespace lists at most 80
tools and a tool 80 actions; the rest are counted as `+N more; tool_search finds them`. The first line says how they
are reached: `tool_search`, a codemode script, or both, as active; with neither, or nothing to list, there is no
section. Between heads every request carries the section the head delivered, so a `tool_search` load changes no
section and adds only its `toolsAdded` system message: the system prompt and the request's tools stay byte-identical.
A compaction's head also holds the sections as they are then, not the conversation's first ones
(`Session.compactionHead`, `AppendCompactionWithSections`), so the conversation after it needs no update.
`deferred_tools` is a reserved host section name. `mcpext.Options.DeferredToolsSection` drops the MCP extension's
`mcp_servers` section and makes the first prompt wait for every enabled server, so the head names their tools;
`toolsearch.Options.DeferredToolsSection` gives `tool_search` a description that points at the section. Without them
nothing changes.

Why: a model that does not know what a search can reach searches blind, and listing servers alone names no tools.
Dyna's Pi fork had this as P15 (`renderDeferredToolsSection`, `_headSections`), built only with a head so the cached
prefix holds. Names sort byte-wise here, not with JavaScript's `localeCompare`.

Locked by: `TestTheFirstHeadNamesTheDeferredTools`, `TestALoadChangesNoSection`,
`TestACompactionHeadHoldsTheCurrentSections`, `TestTheDeferredToolsSectionCountsWhatItLeavesOut`,
`TestTheDeferredToolsSectionIsReserved`, `TestTheDeferredToolsSectionSortsByName` (coding), `TestAgentSessionMCPWithDeferredToolsSectionWaitsForEveryServerAndListsNone`
(mcpext), `TestToolSearchDescriptionNamesTheDeferredToolsSection` (toolsearch).

Upstream: not offered (owner's decision pending).

## P8 Active effort at the top level

What: `ai.StreamOptions.ActiveEffortAtTopLevel` makes an Anthropic request that carries mid-conversation effort markers
send the active effort as its top-level `output_config.effort`, where Pi sends `"low"` (previously `"high"`). A request without markers
already sends the active effort there, so the option changes nothing for it. `SessionOptions.ActiveEffortAtTopLevel`
(and `CreateAgentSessionFromServicesOptions.ActiveEffortAtTopLevel`) sets it on every request of a Session through
`buildRequestOptions`, compaction and branch summaries included. Without it nothing changes.

Why: Dyna's Pi fork has sent the active effort at the top level since its "v2 effort fix" (`third_party/pi/DYNA.md`,
pack level 11), so a session keeps the effort its profile chose on turns that carry markers, not "high". Upstream keeps `"high"` (Pi e3bc05e87).

Locked by: `TestActiveEffortAtTopLevelReplacesTheHighDefault` (ai), `TestActiveEffortAtTopLevelReachesEveryRequest`,
`TestCreateAgentSessionFromServicesPassesActiveEffortAtTopLevel`
(coding).

Upstream: not offered (owner's decision pending).

## P9 A Package install ends with its context

What: `packagemanager.WithContext(ctx)` is an `InstallOption` that runs the processes of a new install under `ctx`: the npm install of an npm Package, and the `git clone`, the `git checkout` of its ref and the dependency install of a git Package. When `ctx` ends they are killed and the install fails with `ctx`'s error. Only that install path takes a context: updating an existing git checkout (`EnsureGitRef`'s fetch, reset and clean), the metadata queries (`RunCmd`, `RunPackageCapture`, git.go's `GetLocalGitUpdateTarget`), `temporary.go`, and the update and removal operations (`package_manager.go`, `package_update_operations.go`) run as before. `RunPackageProcessContext` is `RunPackageProcess` with a context (which keeps its signature and runs under `context.Background()`), `InstallPackageArtifacts` takes install options, and `PackageManager.ResolveContext(ctx, onMissing)` passes its context to the installs of `installMissing` (`Resolve` is `ResolveContext` with `context.Background()`). `DefaultResourceLoader.discover` calls `ResolveContext`, so the context of `ReloadWith` ends the installs of a reload.

Why: a host that reloads a loader under a deadline, as Dyna's box does to check a Package before it keeps it, cannot otherwise stop the install: the reload's goroutine kept running npm or git, and wrote into a folder the host had already removed.

Locked by: `TestDefaultLoaderEndsAnInstallWithItsContext` (coding): a fake npm that hangs on `install` makes `ReloadWith` return the deadline's error within seconds, and the process is gone. `TestDefaultLoaderEndsAGitInstallWithItsContext` (coding) does the same for a git Package whose clone, checkout or dependency install hangs.

Upstream: not offered (owner's decision pending).

## P10 Inline extensions first

What: `DefaultResourceLoaderOptions.InlineExtensionsFirst` loads `ExtensionFactories` ahead of the Package and settings extensions instead of after them. Registrations are first-wins by tool name, so an inline extension's tool then wins a clash with a Package's.

Why: Pi loads `--extension` paths before Packages, so a host's own extension, which Dyna's `dyna.js` was in Pi, wins. Without the option a host had to reorder `ExtensionsOverride`'s result by the `<inline:` path convention.

Locked by: `TestDefaultResourceLoaderInlineExtensionsFirst` (coding): the order of the extension paths with and without the option.

Upstream: not offered (owner's decision pending).

## P11 A compaction head declares the executable tools; tool_search has a default limit

What: two parts.
(1) With `SessionOptions.ContextUpdates`, a compaction's head (`Session.appendCompaction` and the compaction draft of a session boundary, both through `Session.compactionHead`) declares the session's executable tools: its `toolsAdded` holds the schemas of `agent.state.tools`, not the tools the transcript declares. `AppendCompactionWithSections` takes the tools as a last argument; nil keeps the transcript's. Without `ContextUpdates` nothing changes.
(2) `toolsearch.Options.DefaultLimit` is the number of tools a `tool_search` call without a `limit` loads, and the number the model-visible schema states (`Defaults to N.`). Zero keeps `toolsearch.DefaultLimit` (8), so PiG's behaviour is unchanged without it. An explicit `limit` argument wins. `searchTools()` in codemode scripts only ranks, loads nothing, and keeps `toolsearch.DefaultLimit`.

Why: (1) a host's compaction hook (`session_before_compact` calling `ctx.SetActiveTools`) can unload a tool. The head named the transcript's tools, so the unloaded tool was declared again and then removed by a `toolsRemoved` note, and the saving arrived one compaction late. (2) Dyna wants a search to load 3 tools, and the schema text must not tell the model 8.

Files: `coding/session_context_updates.go`, `coding/session_boundaries.go`, `internal/codingagent/session.go`, `internal/codingagent/session_manager_projection.go`, `coding/extension/builtin/toolsearch/tool.go`.

Drop it: if upstream declares the executable tools in a compaction head, remove the `tools` argument and the `compactionHead` tools; if it makes the default limit configurable, use its option and delete `Options.DefaultLimit`.

Locked by: `TestACompactionHeadDeclaresTheToolsAHookLeftActive`, `TestACompactionHeadWithoutAHookDeclaresEveryTool`, `TestABoundaryCompactionHeadDeclaresTheExecutableTools` (coding), `TestToolSearchDefaultLimitStaysEightWithoutTheOption`, `TestToolSearchDefaultLimitOptionSetsTheLimitAndTheSchemaText`, `TestToolSearchExplicitLimitWinsOverTheDefaultLimitOption` (toolsearch), `TestSearchToolsKeepsTheDefaultLimitOfEight` (codemode).

Upstream: not offered (owner's decision, 2026-11-04).

## P12 A call to a deferred tool by its exact name loads the tool and runs the call

What: `agent.AgentOptions.ResolveUnloadedTool` (also `Agent.SetResolveUnloadedTool`, `AgentLoopConfig.ResolveUnloadedTool`, `ToolCallHooks.ResolveUnloadedTool`) is asked by `prepareToolCall`, the one place a call's tool name is resolved, when the name is not among the run's tools. A tool it returns runs the call, through the tool's own argument validation and the hooks as any call; nil keeps `Tool <name> not found`. `coding.Session` sets it to `loadDeferredTool` (`coding/session_tools.go`): with `SessionOptions.ContextUpdates`, a name that is exactly an admitted tool of exposure deferred or codemode and not active, while `tool_search` or `codemode` is active (the conditions under which the `deferred_tools` section lists it), is activated as `SetActiveToolsByName` does for a `tool_search` load, and its tool is returned. Matching is by the registry's typed entry for the exact name: another case, a prefix or a suffix finds none. A tool a call of the same batch already activated is returned as well. Without `ContextUpdates` nothing changes.

Why: after a compaction the model remembers tools the host unloaded, and the head names them in `deferred_tools`; its direct calls failed with "not found" and the transcript filled with failed calls.

Interaction with unloading: the tool joins the active tools after the ones already there, with no eviction, as a `tool_search` load does. PiG has no load limit or eviction; P11's limit of 3 is the number of matches one `tool_search` call loads, and unloading is a host's `session_before_compact` hook calling `SetActiveToolsByName`. A tool loaded by a call is unloaded by that hook like any other.

Files: `agent/tool_execution.go`, `agent/agent.go`, `agent/agent_loop.go`, `agent/run_tool_call.go`, `agent/standalone_loop.go`, `coding/session_tools.go`, `coding/session.go`.

Drop it: if upstream resolves calls to deferred tools, use its mechanism and delete the resolver.

Locked by: `TestADirectCallToADeferredToolLoadsItAndRunsTheCall`, `TestADirectCallToACodemodeListedToolLoadsIt`, `TestADirectCallAfterACompactionUnloadedTheToolRunsAndKeepsItLoaded`, `TestADirectCallToAnUnknownToolStaysNotFound`, `TestOnlyTheExactNameOfADeferredToolLoads`, `TestAnAutoLoadAddsOneToolAndEvictsNothing`, `TestAnAutoLoadedToolValidatesItsArguments`, `TestADirectCallWithoutContextUpdatesStaysNotFound` (coding).

Upstream: not offered (owner's decision, 2026-11-04).

## P13 Dyna native OpenAI Responses watchdog and detailed summary

What: only native OpenAI Responses with provider ID `openai`, no Azure/Codex and no custom Fetch, selects an additional request-start semantic budget and the detailed reasoning summary default. `StreamOptions.StallTimeoutMs` defaults to 180000 ms; positive overrides; zero or less disables the additional budget. The watchdog covers connection establishment and non-SSE error bodies, preserves typed `StreamStallError` / `PIG_STREAM_STALL` failures through existing retries, and stops its timer/cancellation callback at EOF or Close. Its progress policy reuses D131's unchanged scanner. Explicit summary values win; marginal summary cost is not measured (D192).

Exclusions: Anthropic, Completions, Azure, Codex SSE/WebSocket, Google/Vertex, Mistral, pi-messages, Bedrock, other Responses providers, images/non-stream requests and every custom Fetch retain fork-base behavior. They receive no new wrapper, budget forwarding or summary default. The original D131 timers and diagnostic names remain unchanged.

Why: Dyna sol uses native OpenAI Responses SSE. The owner limited P13 to that route on 2026-11-05.

Files: `ai/openai_responses.go`, `ai/openai_responses_stall.go`, `ai/sse_event_idle.go`, `ai/transport_diagnostic.go`, `ai/types.go`, `docs/parity/divergences/D131.md`, `docs/parity/divergences/D192.md`.

Locked by: native request-phase, retry/backoff/limit, progress and cleanup tests in `ai/stream_stall_test.go`; base-compatible excluded-route guards in `ai/stream_stall_exclusions_test.go`; `TestResponsesRequestAsksForADetailedReasoningSummaryByDefault`; unchanged legacy D131, TLS, Fetch and image regressions.

Upstream: not offered (owner's decision, 2026-11-04).

## P14 gpt-6.1-terra in the generated openai catalog (dropped — upstreamed)

Dropped on merge of `MichaelKinsy/PiG` `main` (`40b509fbdf`): upstream's `ai/models_generated.go` now includes `gpt-6.1-terra` across `openai`, `openai-codex`, `azure`, `amazon-bedrock`, and `cloudflare-ai-gateway`.

## P15 Compaction chunks are sized with the reserve's summary budget (superseded by P16)

What: `splitForContextWindow` estimates the summary a chunk request carries and the one it asks for at the reserve's budget (0.8 × reserveTokens), capped by the model's output limit, instead of the whole output limit.

Why: with a 128,000 output limit a 272,000-token window left about 11,000 tokens a chunk, so a sol compaction at 256k was 22 sequential requests each rewriting the whole summary: 94–135k output tokens and 30–80 minutes (Dyna transcripts, 2026-11-05 to 11-08). A chunk whose request still overflows is halved as before (D167).

Files: `internal/codingagent/compaction/compaction.go`, `internal/codingagent/compaction/split_budget_test.go`.

Locked by: `TestSplitForContextWindowDoesNotReserveTheWholeOutputLimit`; the D167 tests still pass.

Upstream: not offered (owner's decision, 2026-11-04).

## P16 Compaction extends the live request instead of chunking a serialized copy

What: a compaction sends the session's latest request unchanged (same transcript, system message, tools, options and session ID, prompt caching on), the messages added since, and one user message asking for the summary (`LIVE_SUMMARIZATION_PROMPT`), as opencode's `summarize` does. A request the provider rejects as too long is sent again without the oldest fifth of the conversation (system messages kept, cut at a user or assistant message), as Codex trims its history. A reply that calls a tool gets one reminder. The D167 compaction chunking (`splitForContextWindow`, `generateSummaryAdaptive`, the split-turn chunk move) and P15 are removed; `GenerateSummary*` is Pi's single request again. Pi's standalone serialized request stays only when there is no live request to extend: before the first request, after a model change or a rewrite of the conversation, or with a caller-supplied completer or stream function.

Why: Pi's summary request re-reads the whole serialized conversation with caching off. On sol a 256k compaction took 30–80 minutes (P15's numbers); the live request reads the prefix from the prompt cache and is one request. Owner, 2026-11-08: "properly remove it. Don't bust cache but use the simple system that opencode does."

Files: `internal/codingagent/compaction/live.go`, `internal/codingagent/compaction/compaction.go`, `coding/session_summarization_auth.go`, `coding/session_cache_warming.go`, `coding/session.go`; removed chunk tests in `over_window_history_test.go`, `over_window_review_test.go`, `split_budget_test.go`.

Locked by: `TestCompactLiveExtendsTheLiveRequest`, `TestCompactLiveDropsTheOldestMessagesOnOverflow`, `TestDropOldestCutsOneLongTurnAtAnAssistantMessage`, `TestCompactLiveNudgesOnceAfterAToolCall`; branch-summary halving (still D167) unchanged.

Upstream: not offered (owner's decision, 2026-11-04).

## P18 Select only system-message bodies when restoring the tool loadout (upstreamed in main)

What: upstream `main` (`40b509fbdf`) added `Session.GetBranchSystemMessages()` in `internal/codingagent/session.go`, which filters branch slot metadata before decoding in the same way. `coding/session.go` uses `inner.GetBranchSystemMessages()`; `GetSystemMessages` and the lock tests remain in place.

Locked by: TestSystemMessagesMatchWholeBranchAcrossCompactionAndForks and TestP18ReplayMatchesWholeBranchIncludingPreCompactionToolErrors.

Upstream: not offered (owner decision, 2026-11-04).

## P20 Smaller tool output budgets for embedded sessions

What: `SessionOptions.ReadMaxLines` and `ReadMaxBytes` override the native read tool's caps without changing file reads, image handling or paging. `codemode.Options.DefaultMaxOutputTokens` sets the script output budget and mentions it in the help; a script can still set `max_output_tokens` itself. Zero preserves PiG's limits.

Why: Dyna keeps tool output in later requests, so smaller defaults reduce recurring input while users can still recover the full result.

Locked by: `TestReadConfiguredOutputCaps` and `TestConfiguredOutputBudget`.

Upstream: not offered (owner decision, 2026-11-04).

## P21 Tool searches in the same model response run in order

What: `tool_search` uses the agent's sequential execution mode. Each search sees the active tools left by the previous call in the batch before adding its own matches; two searches no longer overwrite each other's changes.

Locked by: `TestToolSearchBatchKeepsBothMatchesActive`.

Upstream: not offered.

## P22 A read-only summary of the whole branch

What: `Session.Summarize(ctx, instructions)` returns a summary of the current branch as the model sees it: the latest compaction's summary, if there is one, and every message after it, its kept range and the newest turn included (`compaction.PrepareSummary`). `instructions` is appended as Compact's "Additional focus". It sends Pi's standalone summary request (`GenerateSummaryWithUsage` through `prepareSummarizationRequest`, the summarization system prompt and the serialized conversation, with `UPDATE_SUMMARIZATION_PROMPT` after a compaction), which declares no tools; an answer that calls a tool fails with `Summarization attempted to call a tool`. It does not extend the live request (P16): that request declares the session's tools, and its overflow trimming and tool-call reminder send more requests. One request, with no summarization retry policy (the provider's own `retry.provider` retries still apply inside it, as for every request): a provider error, a request the provider rejects as too long, and a summary cut off by the output limit fail it, and a conversation whose estimated request is larger than the model's context window fails with `ErrSummaryTooLarge` before any request. Cancelling `ctx` ends the request and returns `ctx`'s error; `Abort` and `AbortCompaction` do not reach it, because it is not a run and does not mark the session busy. It refuses with `ErrSummarizeWhileBusy` while a run or a compaction is in progress (`!IsIdle()`) and stops neither. An empty conversation returns `""` without a request. Nothing in the session changes: no entry, message, setting, model, thinking level or compaction state, and the request goes through the standalone summary stream, so the live request P16 extends and the cache warmer stay the agent's.

Why: Dyna starts a fresh native conversation on every model, provider or account change and hands it a private summary of the one it leaves. Compact summarizes only what is older than `keepRecentTokens`, so it leaves out the latest results and the next step; it refuses a short conversation ("Nothing to compact") and one just compacted ("Already compacted"); and it appends a compaction entry.

Files: `coding/session_summarize.go`, `internal/codingagent/compaction/whole_summary.go`.

Locked by: `TestSummarizeReadsTheNewestTurn`, `TestSummarizeSendsNoTools`, `TestSummarizeFailsAfterOneRequest`, `TestSummarizeChangesNothingInTheSession`, `TestSummarizeAfterACompactionReadsItsSummaryAndTheMessagesSince`, `TestCancellingTheContextEndsASummary`, `TestSummarizeRefusesABusySession`, `TestSummarizeOfAnEmptySessionSendsNoRequest`, `TestSummarizeRefusesAConversationOverTheContextWindow` (coding).

Upstream: not offered.

## P23 Skip the built-in tools of a session created from services

What: `CreateAgentSessionFromServicesOptions.SkipBuiltinTools` passes `SessionOptions.SkipBuiltinTools` through: the built-in tools (read, bash, edit, write, grep, find, ls) are not registered at all, so no registered tool has source `builtin`. Custom and extension tools still register. With `ContextUpdates`, omitting built-ins alone does not override the transcript’s active tools on resume. Current registry filters and explicit selections still apply. `NoTools: "builtin"` is unchanged: it registers the built-ins and leaves them inactive.

Why: Dyna's split runtime worker runs PiG with none of its built-in tools in the registry. Only `SessionOptions.SkipBuiltinTools` keeps them out, and a session created from services could not set it.

Files: `coding/create_agent_session.go`, `coding/session_tool_registry.go`.

Locked by: `TestCreateAgentSessionFromServicesSkipsTheBuiltinTools`, `TestBuiltinlessContextUpdatesRestorePermittedTools` (coding).

Upstream: not offered.

## P24 Read tool options outside the module

What: `coding.ReadToolOptions` is an alias of the internal `tools.ReadToolOptions`, and `CreateReadToolDefinition(cwd, *ReadToolOptions)` takes it, so a caller outside the module sets the read tool's `MaxLines` and `MaxBytes` caps (P20) and `AutoResizeImages` directly: `coding.CreateReadToolDefinition(dir, &coding.ReadToolOptions{MaxLines: n, MaxBytes: b})`. The type and the definition are unchanged.

Why: Dyna's compute box builds PiG's read tool with line and byte caps. The options type was internal, so it filled it through a JSON round trip.

Files: `coding/tool_definitions.go`.

Locked by: `TestCreateReadToolDefinitionTakesTheCapsThroughThePublicOptions` (coding).

Upstream: not offered.

## P25 Bash tool options outside the module

What: `coding.BashToolOptions` is an alias of the internal `tools.BashToolOptions`, and `coding.CreateBashToolDefinition(cwd, *BashToolOptions)` builds the bash tool's definition as a session's built-in bash is built, so a caller outside the module runs it with a `CommandPrefix` (the `shellCommandPrefix` setting a session applies). The tool itself is unchanged.

Why: Dyna's compute box runs a workflow agent's bash for a harness outside the box with the agent's own environment ahead of each command, and declares the same tool there. The definition and its options were internal.

Files: `coding/tool_definitions.go`.

Locked by: `TestCreateBashToolDefinitionRunsAfterThePublicCommandPrefix` (coding).

Upstream: not offered.

## P26 Prompt rendering outside the module

What: `coding.ApplyHostPromptSections(base, host)` gives the sections a Session's prompt holds when `SetHostPromptSections` adds host after the built sections base: each host section is wrapped in a tag of its name (`<name>`, a newline, its text, a newline, `</name>`), takes the place of a base section of its name, and is left out when it has no text. Base's sections are kept as they are, so the preamble stays raw. A host section named preamble or `deferred_tools` (P7's reserved name), or whose name is not a section name, is refused, as `SetHostPromptSections`, which calls it, refuses it. `ai.GetCurrentSystemPrompt` renders the result as a provider renders a head that holds it. `coding.ContextUpdateText(held, desired)` is the content of P5's context update, and false when nothing changed. `coding.PromptSectionTexts(sections)` is what a model holds once it has read sections in a head or an update, the next update's `held` and what an update records. The Session's own P5 path calls all three, so its prompt and its updates are unchanged.

Why: Dyna's Antigravity adapter sends the model the prompt and the updates its PiG sessions send. It repeated the update's wording in its own code, with another diff, and could not build PiG's tagged sections.

Files: `coding/session_context_updates.go`, `coding/session_transcript.go`.

Drop it: with P5, whose rendering it exposes.

Locked by: `TestAHostRendersTheHeadAndTheUpdatesASessionSends`, `TestAHostSectionCannotBeThePreambleOrTheDeferredTools` (coding).

Upstream: not offered.

## P27 Keep a host-selected context window when sizing requests

What: On a local copy of an `ai.Model`, a host sets `Capabilities.ContextWindow` and `PreserveContextWindow = true`. A registry refresh keeps that window and still updates the other model metadata. Simple requests use it both when choosing an output budget and when a provider adjusts that budget for thinking. A transfer between profiles of the same model applies the target's window to the session and its next live summary without recording a model change. Transferring to an ordinary registry model clears the override. The flag is not serialized. Hosts reapply it on resume.

Why: Dyna profiles with different context windows can share a provider and model ID. Compaction used the profile's window, but the runtime refreshed the request from the shared registry and could cut the output to a single token or allow more output than would fit.

Files: `ai/types.go`, `coding/model.go`, `coding/services.go`, `coding/session.go`, `coding/session_summarization_auth.go`, `coding/session_transfer.go`.

Locked by: `TestSelectedContextWindowSizesSimpleRequests`, `TestSelectedContextWindowSurvivesRefreshAndSameModelTransfers` (coding).

Upstream: not offered.

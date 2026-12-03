# InOut Stage 2: Claude-aware - Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** InOut knows what the Claude in each tab is doing (needs you, working, done), tells A when one is waiting, takes A to it, and gives each Claude the floatterm's commands (`inout look`, `offer`, `tab new`, `goto`, `notes-path`) plus an MCP server, so sessions flag A only when they're stuck on A and keep their own tabs tidy.

**Architecture:** Claude Code's hooks run `inout hook`, which hands each event to the server over the existing socket as a one-shot `call`. The server keeps Claude's state on each tab record (saved in `tabs.json`, so a restart keeps it), reads the context figure from the session's transcript, and sends it to windows in the `tabs` message. The commands and `inout mcp` are thin clients making the same calls. Nothing new runs inside the holder.

**Tech Stack:** stage 1's (Go, Bubble Tea v2, Lip Gloss v2, `x/vt` from `third_party/x-vt`, `creack/pty`), plus `github.com/modelcontextprotocol/go-sdk` (its `mcp` package, latest tagged release, pinned in `go.mod`) for `inout mcp`.

**Spec:** `docs/superpowers/specs/2026-12-02-inout-design.md` (stage 2, "Carrying over from the floatterm" with the MCP tool table and "Claude keeps its own tabs tidy", "When no window is open", "Several windows", the parity rows for stage 2). Scope: `docs/roadmap.md`, Stage 2.

**Reference behaviour (the floatterm, which stage 2 copies unless this plan says otherwise):** `~/.config/nvim/bin/floatterm-claude-hook`, `floatterm-look`, `floatterm-offer`, `floatterm-tab`, `floatterm-goto`, `floatterm-notes-path`, and `~/.config/nvim/lua/floatterm/claude.lua` (state machine), `look.lua` (flag), `emoji.lua` (the emoji set), `notes.lua` (`path_for_tab`), `claude_notes.lua` (`for_you`, the wording for when to flag). The look for live rows and toasts is on the canvas at https://claude.ai/artifact/UdhShd3SY9D2d6bo4HipVV, boards "Live Claude rows, project colours, key popup" and "Rail mode and a toast".

## Global Constraints

- Everything in stage 1's Global Constraints still holds (`docs/superpowers/plans/2026-12-02-stage-1-terminal.md`).
- Work on a branch `stage-2` made from `main`. Every task commits there. No pull requests: at the end the branch is rebased on `main`, `main` fast-forwarded to it and pushed (Task 23).
- `inout hook` never holds Claude up: it always exits 0, gives up on the server after 1 s in total, never starts a server, and writes nothing to stdout except the SessionStart note.
- The commands Claude runs (`look`, `offer`, `tab new`, `goto`, `notes-path`) never start a server. Outside an InOut tab, or with no server answering, each says so on stderr in the words its task gives and exits 1.
- A tab is lit up purple only when Claude is actually stuck on A: a question it needs answered, something held for A's OK, something only A can do, a failure it can't fix. Never for progress updates, status reports, answers to "is it done?", a finding Claude is already acting on, or work still running in the background. Every piece of text InOut gives Claude about flagging uses the wording in Task 8 (the SessionStart note) or Task 17 (the MCP instructions). Stage 2 flags only through `inout look` and MCP `flag`: the safety net (the small Claude that writes each turn's summary) comes with notes in stage 4.
- InOut ignores floatterm tabs and the floatterm ignores InOut's: `inout hook` and every InOut command treat `FLOATTERM_TAB_ID` being set as "not an InOut tab". The floatterm hook stays installed beside `inout hook`.
- Only the Claude started directly in a tab changes that tab's state (the tab's own program, or a child of the tab's shell). A `claude -p` that Claude runs inherits `INOUT_TAB_ID` and is ignored.
- Which tabs `read_tab` and `send_to_tab` may touch (decided by A, 3 December, decision d536): `read_tab` any tab in the same git project as the caller, `send_to_tab` only tabs this session opened. The rule lives in one function, `server.mayTouch` (Task 17), and nowhere else.
- Claude Code's hook payload field names, as sent: `hook_event_name`, `session_id`, `transcript_path`, `cwd`, `prompt`, `notification_type`, `message`, `reason`, `background_tasks` (each with `status`), `tool_name`, `tool_input`, `model`.
- Notes files are the floatterm's: `<project root>/.nvim/fterm/notes/<note id>.md`, note ids `YYYYMMDD-xxxx` (4 of `a-z0-9`).
- User-facing text in UK English, plain words, no em-dashes (use " - ").

## Review Focus

1. **A `claude -p` started by the tab's Claude fires hooks** with the same `INOUT_TAB_ID`. The tab's state doesn't move. Test in Task 9.
2. **A hook fires while the server is restarting or down.** `inout hook` exits 0 within 1 s, the SessionStart note is still printed, and the next event the server does get puts the state right. Test in Task 9.
3. **The transcript is missing, huge, or its last line is half written** when the context figure is read. The tab keeps its last figure, nothing errors, and reading never takes the tabs lock. Test in Task 10.
4. **Text from Claude with quotes, newlines, emoji or 10 KB of it** (a look line, a first prompt, a tab name, `send_to_tab` text). It arrives intact where it's meant to be kept whole, and is cut to 200 characters with "…" where it's shown on one line. Test in Task 12 and Task 17.
5. **Two windows show the tab that offers a file.** Both show the pop-up, the first pick wins, the other window's pop-up closes, and the command prints that one pick. Test in Task 13.

---

### Task 1: The spec and roadmap catch up with 3 December's decisions

**Files:**
- Modify: `docs/superpowers/specs/2026-12-02-inout-design.md`, `docs/roadmap.md`

- [ ] **Step 1: Edit the spec.** Remove every item under "Open Questions" (the look was settled in stage 1) and the heading. Add rows to "Decided", headed "These were decided by A on 3 December 2026" if the table needs a second date:
  - Vim in Claude's prompt box: Claude Code's own vim mode. InOut passes keys through and draws no editor over it.
  - Context figure for live rows: read from the session's transcript (`transcript_path`, in every hook payload). The last main-chain assistant message's `input_tokens + cache_creation_input_tokens + cache_read_input_tokens`, against the model's window (200k, or 1M for 1M-context models), overridable in settings.
  - Purple flag: only when Claude is stuck on A (the four cases in Global Constraints above, and what never counts). Stage 2 flags only through `inout look` and MCP `flag`; the safety net arrives with notes in stage 4.
  - `read_tab` reads any tab in the same git project; `send_to_tab` types only into tabs this session opened.
  - In "Carrying over", replace "Which tabs `read_tab` and `send_to_tab` may touch is A's call (see Open Questions)." with the rule above.
- [ ] **Step 2: Edit the roadmap.** Remove both Open Questions (and the heading), and "(Where the context figure comes from needs checking first.)" from the live rows line.
- [ ] **Step 3: Commit** - `git commit -m "Record 3 December's decisions on vim in Claude's prompt, the context figure, flagging and read/send scope"`

---

### Task 2: Copy mode counts columns per grapheme, as the emulator does

Why: `cells()` in `internal/app/copymoves.go` walks runes and asks `ansi.StringWidth` of each, so an emoji with a skin tone, a variation selector (VS16, `❤️`) or a zero-width joiner (`👨‍👩‍👧`) takes more columns than the emulator gave it, and copy mode's cursor and selections drift right by a column for every such character on the row. The emulator splits text with `ansi.FirstGraphemeCluster(..., ansi.GraphemeWidth)` (`third_party/x-vt/utf8.go`), so `cells()` must too.

**Files:**
- Modify: `internal/app/copymoves.go` (`cells`)
- Test: `internal/app/copymode_test.go`

**Interfaces:**
- Produces: `cells(text string) []string` unchanged in signature: one entry per display column, a cluster of width 2 followed by `""`, width 0 clusters joined to the entry before.

- [ ] **Step 1: Write the failing tests**
  - `TestCellsMatchEmulator`: for each of `"👍🏽x"`, `"❤️x"`, `"👨‍👩‍👧x"`, `"éx"`, `"中x"`, `"🇬🇧x"`, write the string into a 20-column `vt.NewEmulator` and find the column whose cell content is `x`; `slices.Index(cells(s), "x")` equals it.
  - `TestCopyWordAfterZWJEmoji`: copy mode on a row `👨‍👩‍👧 word`, cursor at column 0, `w` then `yiw` copies `word`.
- [ ] **Step 2: Run to fail** - `go test ./internal/app/ -run 'TestCells|TestCopyWordAfter'` - FAIL on the VS16, ZWJ, skin tone and flag cases.
- [ ] **Step 3: Rewrite `cells`** to loop `cluster, w := ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)`.
- [ ] **Step 4: Run to pass** - same command, then `go test ./internal/app/...`.
- [ ] **Step 5: Commit** - `git commit -m "Count copy mode's columns per grapheme so emoji with joiners and selectors don't shift the cursor"`

---

### Task 3: A tab that reconnects to its holder resets the window's scroll and copy mode

Why: when a holder connection drops and the server reconnects (`Tabs.watch` → `ts.reconnect`, `internal/server/tabs.go`), the tab gets a new `Term` with history rebuilt from the replay, so line numbers the window holds no longer match. The app only resets on its own reconnect to the server (`reconnectedMsg` in `internal/app/model.go`), not on one tab's.

**Files:**
- Modify: `internal/protocol/protocol.go` (`TabInfo.Gen`), `internal/server/tabs.go` (`Tab.Gen`, bumped where `reconnect` swaps the `Term`), `internal/server/server.go` (`tabsMessage`), `internal/app/model.go`, `internal/app/scroll.go`
- Test: `internal/server/tabs_test.go`, `internal/app/scroll_test.go`

**Interfaces:**
- Produces: `TabInfo.Gen int` (`json:"gen"`): starts at 0, goes up by one each time the server attaches that tab to a new `Term` while it runs. The app, on a `tabs` message where a tab's `Gen` differs from the one it last saw, drops that tab's held history and, if it is the tab in copy mode or scrolled back, leaves copy mode and returns to live.

- [ ] **Step 1: Write the failing tests**
  - Server: `TestReconnectBumpsGen`: a tab running `sleep 30`; the test dials the tab's holder socket itself (the holder replaces the server's connection, so the server's `Term` detaches and `watch` reconnects); within 5 s an `EventChanged` arrives and `Get(id).Gen == 1`, the program pid unchanged.
  - App: `TestGenChangeLeavesCopyMode`: model in copy mode on tab A (gen 0) gets `tabs` with A at gen 1 → mode is the tab, view live, A's history cache empty. `TestGenChangeOtherTabKeepsScroll`: scrolled back on A, tab B's gen changes → still scrolled back.
- [ ] **Step 2: Run to fail** - `go test ./internal/server/ -run TestReconnectBumpsGen ./internal/app/ -run TestGenChange`
- [ ] **Step 3: Implement**
- [ ] **Step 4: Run to pass** - `go test -race ./internal/server/... ./internal/app/...`
- [ ] **Step 5: Commit** - `git commit -m "Reset a window's scroll and copy mode when its tab reconnects to its holder"`

---

### Task 4: The tabs lock: no file writes under it, and float locks that go away

Why: `resolveProject` calls `ts.colours.For(root)` while holding `ts.mu`, and `For` writes `projects.json` when it picks a colour, so every tab waits on a disk write. `floatLock(owner)` adds an entry for any owner id it's given and only `drop` removes one, so a `NewFloat` for an owner that doesn't exist (or calls after the owner went) leaves entries behind for ever.

**Files:**
- Modify: `internal/projects/projects.go`, `internal/server/tabs.go`
- Test: `internal/projects/projects_test.go`, `internal/server/tabs_test.go`

**Interfaces:**
- Produces:
  - `func (c *Colours) For(root string) (colour string, picked bool)`: no longer saves. `func (c *Colours) Save() error`: writes `projects.json` (tmp, fsync, rename, as `store.Save`), one write at a time.
  - `Tabs.saveColours func() error` (default `ts.colours.Save`, replaceable in tests), called after `ts.mu` is released when `picked`.
  - `func (ts *Tabs) lockFloat(owner string) (unlock func())`: a reference-counted per-owner lock; the map entry is deleted when the last holder unlocks. `drop` no longer touches the map.

- [ ] **Step 1: Write the failing tests**
  - `TestForDoesNotSave` (projects): `For` on a new root leaves no file until `Save`.
  - `TestColourSaveOutsideTabsLock`: `saveColours` blocks on a channel; while it blocks, `ts.List()` returns within 100 ms.
  - `TestFloatLocksEmptyAfterUse`: 50 `NewFloat` calls for ids that don't exist, plus a real owner's float made and the owner closed; afterwards `len(ts.floatLocks) == 0`.
- [ ] **Step 2: Run to fail** - `go test ./internal/projects/ ./internal/server/ -run 'TestForDoesNotSave|TestColourSave|TestFloatLocks'`
- [ ] **Step 3: Implement**
- [ ] **Step 4: Run to pass** - `go test -race ./internal/projects/... ./internal/server/...`
- [ ] **Step 5: Commit** - `git commit -m "Write projects.json outside the tabs lock and let per-owner float locks go when unused"`

---

### Task 5: Closing a tab always stops its program, and tests stop leaking holders

Why: `TestCloseHangsUpProgram` is flaky and server tests leave `sleep 60` holders running. The suspected cause (A's note): a `Close` that reaches the holder before the program has its own process group makes `hangup()` (`internal/holder/holder.go`) send `SIGHUP` to a group that doesn't exist yet, and nothing tries again. Confirm the cause before changing code (superpowers:systematic-debugging): `go test -run TestCloseHangsUpProgram -count=300 ./internal/holder/` and log `hangup`'s `kill` errors.

**Files:**
- Modify: `internal/holder/holder.go` (`hangup`), `internal/server/tabs_test.go`, `internal/server/server_test.go`, `internal/server/restore_test.go` (shared cleanup helper)
- Test: `internal/holder/holder_test.go`

**Interfaces:**
- Produces: `hangup()` sends `SIGHUP` to the program's group and to its pid; if the group kill fails with `ESRCH`, it tries again every 10 ms for up to 1 s. If the program is still running 3 s after `Close`, the holder sends `SIGKILL` to the group and the pid. `WireVersion` doesn't change (no protocol change).
- Test helper (server package): `cleanupHolders(t *testing.T)`, registered by every test that starts real holders: after the test, for each `holders/*.sock` in the test's state dir, dial it and `SIGKILL` the program's group and the holder's pid.

- [ ] **Step 1: Write the failing tests**
  - `TestCloseRightAfterStart`: 100 times, start a holder running `sleep 60` and send `Close` the moment `Dial` returns; each program is gone within 5 s.
  - `TestCloseIgnoringHangup`: a program that ignores `SIGHUP` (`trap "" HUP; exec sleep 60` under `sh -c`, so `sleep` inherits the ignore) is gone within 5 s of `Close`.
  - After the server package's tests, `pgrep -f 'sleep 60'` started by them finds none (run by hand in Step 4, not in CI).
- [ ] **Step 2: Run to fail** - `go test ./internal/holder/ -run 'TestCloseRightAfterStart|TestCloseIgnoringHangup' -count=1`
- [ ] **Step 3: Implement** the fix for the cause Step 1 confirmed, the timed `SIGKILL`, and `cleanupHolders`.
- [ ] **Step 4: Run to pass** - `go test -race -count=3 ./internal/holder/... ./internal/server/...`, then `pgrep -fl 'sleep 60'` shows nothing from the run.
- [ ] **Step 5: Commit** - `git commit -m "Make sure Close stops a tab's program, and stop tests leaving holders running"`

---

### Task 6: A failed Info request doesn't make the next 10 seconds wait

Why: `Term.Info` (`internal/term/term.go`) sets `infoAsked` before sending. If `t.conn.Send(holder.InfoRequest, nil)` fails, `infoAsked` stays newer than `infoTime`, so for `infoGiveUp` (10 s) every call counts as `waiting` and sits out the full `infoTimeout` (1 s) for an answer that will never come.

**Files:**
- Modify: `internal/term/term.go` (`Info`)
- Test: `internal/term/term_test.go`

- [ ] **Step 1: Write the failing test** - `TestInfoAfterFailedSend`: a `Term` whose connection's `Send` fails (close the holder conn from the test's side); five `Info()` calls in a row take under 100 ms in total and return the last answer held.
- [ ] **Step 2: Run to fail** - `go test ./internal/term/ -run TestInfoAfterFailedSend`
- [ ] **Step 3: Implement** - on a failed send, put `infoAsked` back to what it was and return the held answer at once.
- [ ] **Step 4: Run to pass** - `go test -race ./internal/term/...`
- [ ] **Step 5: Commit** - `git commit -m "Don't wait on Info answers that were never asked for"`

---

### Task 7: Claude's state from hook events

The state machine on its own, with no server or socket, copied from `lua/floatterm/claude.lua`.

**Files:**
- Create: `internal/claude/state.go`, `internal/claude/event.go`
- Modify: `internal/store/store.go` (new record fields)
- Test: `internal/claude/state_test.go`, `internal/claude/event_test.go`, `internal/store/store_test.go`

**Interfaces:**
- Produces:
  - `type State string` with `Working = "working"`, `NeedsYou = "needs_you"`, `Done = "done"`, and `""` for none yet.
  - `type Session struct { ID string; Transcript string; Model string; PID int; State State; Since time.Time; NeedsYou string; LastPrompt string; LastAction string; Context Context; Look string; LookFlagged bool; Prompts []int }` with lower-camel JSON tags. `type Context struct { Used, Window int }`.
  - `type Event struct { Name, SessionID, TranscriptPath, Cwd, Prompt, NotificationType, Message, Reason, Model, ToolName, ToolSummary string; Running int }` (`Running`: background tasks still running).
  - `func ParseEvent(r io.Reader) (Event, error)`: decodes only the fields above. `Running` counts `background_tasks` entries whose `status` is missing or contains (case-insensitive) any of `run`, `pend`, `progress`, `start`, `queue`, `wait`, `active`. `ToolSummary`: for `Bash` the `tool_input.description`, else the command's first 40 characters; for `Edit`, `Write`, `Read`, `NotebookEdit` the base name of `tool_input.file_path`; otherwise empty. Both cut to 40 characters with "…".
  - `type Effect struct { Became State; Ended bool; EndedByUser bool; FirstPrompt bool }`.
  - `func Apply(s Session, e Event, now time.Time) (Session, Effect)`:
    - `SessionStart`: `ID`, `Transcript`, `Model` from the event; state unchanged.
    - `UserPromptSubmit`: `Working` (and `Since = now` if it wasn't working), `NeedsYou` and `LookFlagged` cleared, `LastPrompt` = the prompt's first non-blank line trimmed to 80 characters with "…" (kept as it was when the prompt is empty: a turn Claude started itself). `FirstPrompt` when `LastPrompt` was empty before.
    - `Notification`: only when `NotificationType` is empty or one of `permission_prompt`, `elicitation_dialog`, `elicitation_url_dialog`, `agent_needs_input`; then `NeedsYou` state, `NeedsYou` = the message on one line, `Became: NeedsYou`.
    - `PostToolUse`: from `NeedsYou` back to `Working`; always `LastAction` = `ToolName` plus `" " + ToolSummary` when there is one.
    - `Stop`: `Working` if `Running > 0`, else `Done` with `Became: Done`; `NeedsYou` cleared.
    - `SessionEnd`: `Ended`, and `EndedByUser` when `Reason` is `prompt_input_exit`, `clear` or `logout`.
    - Any move into a state sets `Since = now`; moving off `NeedsYou` clears `NeedsYou`.
  - `func Answered(s Session) Session`: a key typed in the tab: `NeedsYou` → `Working`.
  - `store.TabRecord` gains `Claude *claude.Session` (`claude,omitempty`), `Resume string` (`resume,omitempty`: a session to resume on restore for a shell tab whose Claude stopped without being ended), `Emoji string`, `Group string`, `Parent string`, `OpenedBy *Opener` (`{Tab, Session string}`), `Found []Found` (`{ID, Path string; Line int; Picked string; At time.Time}`), `NoteID string`, all `omitempty`.

- [ ] **Step 1: Write the failing tests** - `TestApply` table: each row above, including Notification of type `idle_prompt` and `auth_success` changing nothing, Stop with one `running` and one `completed` task staying `Working`, Stop with a task whose status is `"failed"` going `Done`, PostToolUse from `Done` leaving state alone but setting `LastAction`, a 200-character multi-line prompt giving an 80-character first line ending "…". `TestParseEvent` on fixture payloads for each event name in `internal/claude/testdata/`, one PostToolUse with a 5 MB `tool_response` parsed in under 200 ms. `TestSaveLoadRoundTrip` in store extended with every new field.
- [ ] **Step 2: Run to fail** - `go test ./internal/claude/... ./internal/store/...`
- [ ] **Step 3: Implement**
- [ ] **Step 4: Run to pass**
- [ ] **Step 5: Commit** - `git commit -m "Work out Claude's state from its hook events"`

---

### Task 8: One-shot calls over the socket, and `inout hook`

**Files:**
- Create: `internal/client/call.go`, `internal/proc/proc_darwin.go`, `internal/proc/proc_other.go`, `internal/cli/hook.go`
- Modify: `internal/protocol/protocol.go`, `internal/server/server.go` (a connection whose first message is `call`), `cmd/inout/main.go` (`hook`)
- Test: `internal/client/call_test.go`, `internal/proc/proc_test.go`, `internal/cli/hook_test.go`

**Interfaces:**
- Produces:
  - Protocol: `TypeCall = "call"`, `TypeReply = "reply"`; `Message` gains `Op string` (`op`), `Caller string` (`caller`: the calling tab's `INOUT_TAB_ID`), `Args json.RawMessage` (`args`), `Data json.RawMessage` (`data`), `Error string` (`error`). A connection that opens with `call` gets exactly one `reply` and is closed; it is never a window.
  - `func client.Call(ctx context.Context, op, caller string, args, out any) error`: dials the socket without ever starting a server; `client.ErrNoServer` when nothing answers; the reply's `Error` as an error.
  - `func (s *Server) call(m protocol.Message) protocol.Message`: dispatch by `Op` to `func(caller string, args json.RawMessage) (any, error)` handlers registered in a map, so later tasks each add theirs.
  - `func proc.Parent(pid int) int`, `func proc.Name(pid int) string`, `func proc.Alive(pid int) bool` (darwin through `unix.SysctlKinfoProc("kern.proc.pid", pid)`; other platforms read `/proc`).
  - `inout hook` (`internal/cli/hook.go`, `func Hook(stdin io.Reader, stdout io.Writer, env func(string) string) int`, always 0):
    1. Not an InOut tab (`INOUT_TAB_ID` empty or `FLOATTERM_TAB_ID` set): return.
    2. Claude's pid: start from the parent pid; step over at most two parents named `sh`, `bash`, `zsh`, `dash` or `fish`; the one reached must be named `claude*` or `node`, else return.
    3. Read stdin, `ParseEvent`.
    4. On `SessionStart`, print to stdout `{"hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"<note>"}}` with the note below, JSON-escaped, before talking to the server.
    5. `client.Call` op `hook`, args `{"pid": <claude pid>, "event": <Event>}`, with a 1 s deadline for everything. Errors are dropped.
  - The SessionStart note (exact copy): `You're running in a tab of InOut, the user's terminal app. They have several tabs going and only see this one's output when they switch to it, so a turn that ends with something for them can easily be missed. Only when you are actually stuck on them (a question you need answered, something held back until they say so, something only they can do, a failure you can't fix yourself), run inout look "<one short line on what it is>" as your last step, or use the inout MCP server's flag tool. It lights this tab up purple in their tab bar with that line. Never for a progress update, a status report, an answer to whether something's done, a finding you're already acting on, or work still running in the background. Questions still go in the decisions pane if it's on.`

- [ ] **Step 1: Write the failing tests**
  - `TestCallRoundTrip`: a server with a test handler for op `echo`; `Call` gets its answer; an unknown op returns an error naming it; a window connected at the same time sees no `tabs` or `screen` traffic caused by the call.
  - `TestCallNoServer`: no socket → `ErrNoServer` in under 100 ms, and no server process started.
  - `TestParentAndName`: the test process's parent is `os.Getppid()`; `Name(os.Getpid())` is the test binary's name.
  - `TestHookOutsideInOut`: no `INOUT_TAB_ID`, or `FLOATTERM_TAB_ID` set → no output, no call.
  - `TestHookSessionStartNote`: SessionStart payload, no server → stdout is the exact JSON with the note, returns 0 in under 1.2 s.
  - `TestHookNotFromClaude`: parent named `python3` → no call (inject the pid walk as a func for the test).
- [ ] **Step 2: Run to fail** - `go test ./internal/client/... ./internal/proc/... ./internal/cli/...`
- [ ] **Step 3: Implement**
- [ ] **Step 4: Run to pass**
- [ ] **Step 5: Commit** - `git commit -m "Add one-shot calls to the server and inout hook"`

---

### Task 9: The server keeps each tab's Claude state

**Files:**
- Create: `internal/server/claude.go`
- Modify: `internal/server/tabs.go`, `internal/server/restore.go`, `internal/server/client.go` (keys answer a needs-you), `internal/server/server.go` (`tabsMessage`), `internal/protocol/protocol.go` (`TabInfo` fields)
- Test: `internal/server/claude_test.go`, `internal/server/restore_test.go`

**Interfaces:**
- Consumes: `claude.Apply`, `claude.Answered` (Task 7), the call dispatch and `proc` (Task 8).
- Produces:
  - Op `hook` handler → `func (ts *Tabs) Hook(tabID string, pid int, e claude.Event) bool` (false when not taken).
  - A hook is taken only from the Claude started directly in the tab: `pid` is the tab's program (`Term.ProgramPID()`), or, for a tab not started as `claude`, `proc.Parent(pid)` is the program. Once a Claude is recorded (`Session.PID`), another pid is taken only if the recorded one is no longer started in the tab.
  - `SessionStart` makes the tab `Kind: "claude"`, sets `ClaudeSession` to the event's id (what restore resumes) and `Cwd` to the event's `cwd` (resolved with `filepath.EvalSymlinks`; `claude --resume` has to run there), and clears `Resume`.
  - `SessionEnd` with `EndedByUser`: `Kind: "shell"`, `Claude` and `ClaudeSession` cleared (`Reason == "clear"` keeps nothing either: the next SessionStart follows). Without `EndedByUser`: the same but `Resume` = the session id.
  - Every 5 s while any tab has `Claude.PID`: a Claude no longer alive or no longer started in the tab is treated as a `SessionEnd` not ended by the user.
  - `Restore` (Task 6 of stage 1): a shell tab with `Resume` comes back as `["claude", "--resume", Resume]` in its `Cwd`, kind `claude`.
  - A `key` message for a tab whose state is `NeedsYou` applies `claude.Answered` (keys only: not paste, wheel or mouse).
  - Each state change is an `EventChanged` and is saved with the record.
  - `TabInfo` gains `State string`, `Since int64` (unix seconds), `NeedsYou string`, `LastAction string`, `ContextUsed int`, `ContextWindow int`, `Look string`, `Emoji string`, `Group string`, `Parent string`, `Offering bool`, `Found int` (unacted found items), `Prompts []int`. Each `omitempty`. (Later tasks fill the ones this task doesn't.)

- [ ] **Step 1: Write the failing tests** (real holders; the "Claude" is a script started as the tab's program or typed into a shell tab, and the test sends `hook` calls with its pid)
  - Prompt → `working`; Notification `permission_prompt` → `needs_you` with its message; PostToolUse → `working`; Stop → `done`; SessionEnd `prompt_input_exit` → shell, no `Resume`; SessionEnd `other` → shell with `Resume`.
  - Review Focus 1: a hook from a grandchild of the tab's program (`claude -p` stand-in) changes nothing.
  - A `claude` typed in a shell tab (child of the shell) is taken; a second one started behind it with `&` is not while the first runs.
  - Killing the Claude script with `SIGKILL` → within 10 s the tab is a shell with `Resume`.
  - Restore with `Resume` and a fake `claude` on `PATH` → it gets `--resume <id>`.
  - A `key` on a needs-you tab → `working`; a `wheel` → still `needs_you`.
  - Review Focus 2: send `restart` to the server between a Notification and a PostToolUse (the hook for the latter fails); the new server still shows `needs_you` (saved), and the next Stop makes it `done`.
- [ ] **Step 2: Run to fail** - `go test ./internal/server/ -run 'Claude|Hook|Resume'`
- [ ] **Step 3: Implement**
- [ ] **Step 4: Run to pass** - `go test -race ./internal/server/...`
- [ ] **Step 5: Commit** - `git commit -m "Keep each tab's Claude state from its hooks, and resume a Claude that stopped without being ended"`

---

### Task 10: The context figure from the transcript

**Files:**
- Create: `internal/claude/transcript.go`
- Modify: `internal/server/claude.go`, `internal/settings/settings.go`
- Test: `internal/claude/transcript_test.go`, `internal/server/claude_test.go`, `internal/settings/settings_test.go`

**Interfaces:**
- Produces:
  - `func ReadContext(path, model string, windows map[string]int) (Context, bool)`: reads at most the last 4 MB of the file and walks its lines from the end. The first complete JSON line with `"type": "assistant"`, `isSidechain` not true and `message.usage` present gives `Used = input_tokens + cache_creation_input_tokens + cache_read_input_tokens`. `Window`: `windows[<message.model>]`, then `windows[model]` (the session's model from SessionStart), else 1,000,000 when either model id contains `[1m]` or `Used > 200000`, else 200,000. `false` when nothing usable was found.
  - Setting `contextWindows` (`map[string]int`, default empty): model id → window in tokens.
  - The server reads it after every `Stop`, and after `PostToolUse` at most once per 5 s per tab, in a goroutine, never holding `ts.mu` while reading. A `false` keeps the last figure.

- [ ] **Step 1: Write the failing tests** - transcripts in `testdata/`: last main-chain message counts, a later sidechain message is skipped, a half-written last line is skipped, `[1m]` model gives 1M, 250k used with an unknown model gives 1M, `contextWindows` overrides, a missing file and an empty file give `false`; Review Focus 3: a 50 MB transcript reads in under 100 ms; on the server, a `Stop` hook with a transcript sets `ContextUsed`/`ContextWindow` on the tab, and a `Stop` whose transcript has gone keeps them.
- [ ] **Step 2: Run to fail** - `go test ./internal/claude/ ./internal/server/ ./internal/settings/ -run 'Context|Transcript'`
- [ ] **Step 3: Implement**
- [ ] **Step 4: Run to pass**
- [ ] **Step 5: Commit** - `git commit -m "Read how full each Claude's context window is from its transcript"`

---

### Task 11: An emoji per tab

**Files:**
- Create: `internal/emoji/emoji.go`
- Modify: `internal/server/tabs.go`, `internal/server/restore.go`, `internal/settings/settings.go` (`tabIcons`)
- Test: `internal/emoji/emoji_test.go`, `internal/server/tabs_test.go`

**Interfaces:**
- Produces:
  - `emoji.Set []string`: the 83 emoji of `M.SET` in `lua/floatterm/emoji.lua`, in the same order.
  - `func Pick(used map[string]bool, r *rand.Rand) string`: a random one not in `used`, any from `Set` once all are used.
  - `func Dedupe(emojis []string, r *rand.Rand) []string`: in tab order, an empty one, one not in `Set`, or one used by a tab above gets a fresh `Pick`.
  - The server gives every listed tab (not floats) an emoji when it's added, runs `Dedupe` after `Start`, and saves it with the record. `TabInfo.Emoji` carries it.
  - Setting `tabIcons`: `"emoji"` (default) or `"off"`.

- [ ] **Step 1: Write the failing tests** - `TestPickAvoidsUsed`, `TestPickAllUsed`, `TestDedupeKeepsFirst`; server: three new tabs have three different emoji, a float has none, emoji survive `Start`, two saved records with the same emoji come back different with the first unchanged.
- [ ] **Step 2: Run to fail** - `go test ./internal/emoji/... ./internal/server/ -run Emoji`
- [ ] **Step 3: Implement**
- [ ] **Step 4: Run to pass**
- [ ] **Step 5: Commit** - `git commit -m "Give every tab its own emoji"`

---

### Task 12: `inout look`, the purple flag

**Files:**
- Create: `internal/cli/look.go`, `internal/app/note.go`
- Modify: `internal/server/claude.go`, `internal/server/client.go` (a `show` that focuses a flagged tab clears it), `internal/protocol/protocol.go` (`TypeNote`), `cmd/inout/main.go`, `internal/theme/theme.go` (`Look`)
- Test: `internal/cli/look_test.go`, `internal/server/claude_test.go`, `internal/app/look_test.go`

**Interfaces:**
- Produces:
  - Op `look`, args `{"text": "..."}` → `"flagged"` or `"shown"`. Text is trimmed, runs of whitespace with a newline become one space, and cut to 200 characters ending "…". Empty text is an error, "give a line".
  - If a window is focused on the tab: that window gets `{"type":"note","tab":<id>,"text":...}`, `LookFlagged` is set, the reply is `"shown"`. Otherwise `Look` and `LookFlagged` are set and the reply is `"flagged"`.
  - A window's `show` focusing a tab with `Look` clears `Look` and sends that window the `note`.
  - `inout look <text...>` (`func Look(args []string, stdout, stderr io.Writer, env func(string) string) int`): joins its arguments with spaces, prints the reply. Messages (exact): no text → `inout look: give a line: inout look "<what it is>"`; not an InOut tab → `inout look: not running in an InOut tab, so there's no tab to light up: say it in your reply`; no server or no answer in 3 s → `inout look: InOut didn't take it: say it in your reply`.
  - App: a `note` shows a box at the top right of the tab area, titled ` Claude found `, border and title in `theme.Look` (purple), at most 70 columns, wrapped on words, for 6 s, nothing dimmed. The tab bar row of a tab with `Look` has a `theme.Look` background with the look line on its second row in place of the state (Task 14 draws the rest).

- [ ] **Step 1: Write the failing tests** - server: `look` on an unfocused tab → `flagged`, `TabInfo.Look` set; focused → `shown` and that window got the note; focusing the flagged tab clears it and sends the note; Review Focus 4: a 10 KB text with newlines, quotes and emoji is stored as one line of 200 characters ending "…"; a UserPromptSubmit clears `LookFlagged` but not `Look`. CLI: the three error messages and exit codes. App: a `note` draws the box in the top right, gone after 6 s (inject the clock), nothing dimmed.
- [ ] **Step 2: Run to fail** - `go test ./internal/server/ ./internal/cli/ ./internal/app/ -run Look`
- [ ] **Step 3: Implement**
- [ ] **Step 4: Run to pass**
- [ ] **Step 5: Commit** - `git commit -m "Add inout look: Claude lights its tab up purple when it's stuck on you"`

---

### Task 13: `inout offer`, its pop-up, and Found

**Files:**
- Create: `internal/cli/offer.go`, `internal/app/offer.go`
- Modify: `internal/server/claude.go`, `internal/server/client.go` (`pick`), `internal/protocol/protocol.go` (`TypeOffer`, `TypePick`), `internal/app/tabbar.go` (`f`, `📄`, `↗`), `internal/app/keypress.go` (confirmations over `Dim`), `cmd/inout/main.go`
- Test: `internal/cli/offer_test.go`, `internal/server/claude_test.go`, `internal/app/offer_test.go`

**Interfaces:**
- Produces:
  - Op `offer`, args `{"path", "line"}` → the offer's id. The path must be a readable file (else "no file at <path>"); it's made absolute with symlinks resolved. The offer joins the tab's `Found` (newest last, the oldest dropped past 10) with `Picked` empty.
  - Op `offer-result`, args `{"id"}` → `""` while waiting, else `"viewed"`, `"edited"`, `"copied"` or `"not opened"`.
  - A window focused on a tab with an unpicked offer gets `{"type":"offer", "tab", "id", "path", "line"}` and shows the pop-up centred over `Dim(screen, 0.3)`: the file's path, then `v  View`, `e  Edit`, `y  Copy full path`, `n  Don't open` (`Esc` is `n`). Keys do nothing for the first 400 ms it shows, so typing doesn't pick one. A pick sends `{"type":"pick", "tab", "id", "choice"}`; the first pick for an id wins and the server sends every other window showing it a `pick` so its pop-up closes.
  - View and Edit open a `command` tab running `settings.View` / `settings.Edit` plus `+<line>` when there is one, then the path, in the file's folder, placed right after the offering tab and focused in the window that picked. Copy writes the path through the app's clipboard writer.
  - Tab bar: `📄` before the name while an offer is unpicked; `↗` while a found item has `Picked` empty or `"not opened"`. `f` in tab-bar mode brings back the pop-up for that tab's newest found item (with several, a numbered list first, a number picks one, `Esc` goes back to the bar); picking from it updates that item.
  - The close-tab and quit-all confirmations now draw over `Dim(screen, 0.3)` too. The key popup and the toasts never do.
  - `inout offer <file> [--line N]`: prints the result after waiting up to `INOUT_OFFER_WAIT` seconds (default 10), checking every 250 ms, or `still waiting`. Messages (exact): not one file → `inout offer: give one file: inout offer <file> [--line N]`; missing → `inout offer: no file at <file>`; not an InOut tab → the absolute path on stdout then `inout offer: not running in an InOut tab, so it couldn't be offered: give the user the path above`; no server → the path on stdout then `inout offer: InOut didn't take the offer: give the user the path above`.

- [ ] **Step 1: Write the failing tests** - server: `offer` then a `pick` of `view` → `offer-result` is `viewed` and a tab running `nvim -R +12 <path>` (settings `view` as a test command) sits after the offering tab; Found keeps 10; Review Focus 5: two windows focused on the tab both get the offer, the first `pick` wins, the second window gets the closing `pick`, the result is the first choice; offers survive a server restart. App: keys in the first 400 ms do nothing; `y` copies the path (inject the writer); the screen behind is dimmed; `f` on a tab with two found items lists them; a close confirmation draws over a dimmed screen. CLI: each message above; `INOUT_OFFER_WAIT=1` with nobody picking prints `still waiting`.
- [ ] **Step 2: Run to fail** - `go test ./internal/server/ ./internal/cli/ ./internal/app/ -run 'Offer|Found|Confirm'`
- [ ] **Step 3: Implement**
- [ ] **Step 4: Run to pass**
- [ ] **Step 5: Commit** - `git commit -m "Add inout offer with its view, edit, copy pop-up and Found"`

---

### Task 14: The tab bar shows Claude: states, live rows, rail symbols

**Files:**
- Modify: `internal/app/tabbar.go`, `internal/app/rail.go`, `internal/app/strip.go`, `internal/theme/theme.go`
- Test: `internal/app/model_test.go`, `internal/app/rail_test.go`, golden files in `internal/app/testdata/`

**Interfaces:**
- Consumes: `TabInfo` fields from Tasks 9 to 13.
- Produces:
  - Theme tokens `NeedsYou`, `Working`, `Done`, `Look`, values from the canvas boards (none equal to a project colour).
  - First row of a tab: `<number> <emoji> <name>` (no emoji with `tabIcons` off), the name preceded by `📄` or `↗` as Task 13 says, and the group as a muted label at the right end when the tab has one (headings are stage 3).
  - Second row of a Claude tab, the live row: `● needs you` (in `NeedsYou`); `◌ <time working> · <LastAction>` (time as `45s`, `4m`, `1h 5m`, refreshed each second by a tick that runs only while some tab is working); `✓ done`; with the context percentage (`ContextUsed * 100 / ContextWindow`, e.g. `38%`) right-aligned when known, in `Running` at 80% and over. A flagged tab's second row is its look line instead and the whole row takes the `Look` background. Shell tabs keep `running` / `idle` and the folder.
  - Rail: `●`, `◌`, `✓` in their colours for Claude tabs, `✦` in `Look` for a flagged tab, stage 1's symbols otherwise.
  - Strip: `● <n> waiting` at its left while any tab needs you or is flagged.

- [ ] **Step 1: Write the failing tests** - golden views at 120×30 (four tabs: needs you, working with a last action and 38%, done at 85%, flagged; and the rail of the same); the working time reads `4m` after a 4-minute clock step; the strip shows `● 2 waiting`; at 40×8 every line still fits.
- [ ] **Step 2: Run to fail** - `go test ./internal/app/...`
- [ ] **Step 3: Implement**, matching the canvas board "Live Claude rows, project colours, key popup".
- [ ] **Step 4: Run to pass** - regenerate goldens only after checking each by eye (`go test ./internal/app/ -update` if the stage 1 helper has it).
- [ ] **Step 5: Commit** - `git commit -m "Show each Claude's state, time working, last action and context in the tab bar"`

---

### Task 15: `inout tab new`, `inout goto`, `inout notes-path`

**Files:**
- Create: `internal/cli/tab.go`, `internal/cli/goto.go`, `internal/cli/notes.go`, `internal/server/notes.go`
- Modify: `internal/server/tabs.go` (`OpenedBy`, `Group`, `Parent`, placing), `internal/server/server.go` (most recently used window), `cmd/inout/main.go`
- Test: `internal/cli/tab_test.go`, `internal/server/calls_test.go`

**Interfaces:**
- Produces:
  - Op `new-tab`, args `{"kind": "claude"|"shell"|"command", "cwd", "prompt", "argv", "name", "group", "under": bool}` → the new tab's id. Never changes any window's focus. `cwd` defaults to the caller's `Cwd`. A Claude tab with a prompt runs `["claude", "--session-id", <uuid>, <prompt>]` (if Step 3 finds `claude` takes `--` before a prompt, put it there, so a prompt starting with `-` is still a prompt). `OpenedBy` = the caller's tab id and its current `Claude.ID`. `under` sets `Parent` to the caller. The tab goes right after the caller and any tabs already after it with the caller as `Parent`. `group` is stored as given; the same name joins the same group.
  - Op `goto`, args `{"id"}` → `"ok"`. The window that last sent input focuses the tab. Errors: `no tab has the id <id>`, `no InOut window is open`.
  - Op `notes-path` → the caller's notes file: gives the tab a `NoteID` (`YYYYMMDD-` + 4 random `a-z0-9`, not already a file) if it has none, makes `<Project>/.nvim/fterm/notes/`, writes `# <tab name>\n` to `<id>.md` if missing, returns the absolute path.
  - Commands, each printing the reply: `inout tab new [--under] [--claude <prompt>] [--label <name>] [--cwd <dir>] [--group <name>]` (the floatterm's flags plus `--group`; `--cwd` must be a folder, else `inout tab: no folder at <dir>`); `inout goto <id>`; `inout notes-path`. Outside an InOut tab: `inout tab: not running in an InOut tab, so there's no tab bar to open it in`, `inout goto: not running in an InOut tab, so there's no window to switch`, `inout notes-path: not running in an InOut tab, so there are no notes`. No server: `inout <name>: InOut didn't answer`.

- [ ] **Step 1: Write the failing tests** - `new-tab` with a prompt and a fake `claude` gets the prompt intact as its last argument (Review Focus 4: quotes, newlines, a leading `-`); no window's focus moves; `--under` places after the caller's last child; `OpenedBy` is set; `goto` moves only the most recently used of two windows; `goto` with no window errors; `notes-path` makes the file with its heading once and returns the same path the second time, under the main checkout for a worktree. CLI: flags parse into args; each message above.
- [ ] **Step 2: Run to fail** - `go test ./internal/server/ ./internal/cli/ -run 'NewTab|Goto|Notes'`
- [ ] **Step 3: Implement** (and check `claude --help` by hand for `--`)
- [ ] **Step 4: Run to pass**
- [ ] **Step 5: Commit** - `git commit -m "Add inout tab new, inout goto and inout notes-path"`

---

### Task 16: Getting to what needs you: notifications, opening on it, go-to and toasts

**Files:**
- Create: `internal/server/notify.go`, `internal/app/toast.go`
- Modify: `internal/server/claude.go`, `internal/server/client.go` (`welcome`), `internal/protocol/protocol.go` (`Message.NeedsYou`), `internal/keys/keys.go`, `internal/app/model.go`, `internal/settings/settings.go` (`notify`)
- Test: `internal/server/notify_test.go`, `internal/app/toast_test.go`, `internal/keys/keys_test.go`

**Interfaces:**
- Produces:
  - `Server.notify func(title, text string)`, by default `osascript -e 'display notification <text> with title "InOut"'` (both passed as AppleScript strings with `"` and `\` escaped), run in a goroutine. Sent when a Claude tab becomes needs-you (`<emoji> <name> needs you: <message, or "Claude is waiting">`), becomes done (`<emoji> <name> has finished`), or its Claude stops without being ended (`<emoji> <name>: Claude stopped unexpectedly`). Not sent when some window is focused on that tab, or with setting `notify` false (default true). Whether or not a window is open.
  - Waiting order: tabs that need you or are flagged, oldest `Since` first.
  - `welcome` carries `needsYou` (the first in waiting order). The app focuses it on its first connection only (not after a reconnect).
  - Action `go-to-needs-you`, label "Go to what needs me", direct `ctrl+shift+g`, prefix `g`: the toast's tab while a toast shows, else the first tab in waiting order other than the current one; nothing when none.
  - Toasts: when a tab this window isn't focused on becomes needs-you, flagged or done, a card at the top right of the tab area (inside it, 1 cell in, at most 36 columns): `<symbol> <emoji> <name>`, then `needs you`, the look line, or `finished`, then `ctrl+shift+g go there` (the user's key for the action). 4 s each, a newer one replaces it, nothing dimmed, keys still go to the tab.

- [ ] **Step 1: Write the failing tests** - server: a needs-you transition calls `notify` once with the text above; none when a window is focused on the tab; none with `notify` false; `welcome.needsYou` is the oldest waiting tab. App: first connect focuses `needsYou`, a reconnect doesn't; `ctrl+shift+g` goes to the oldest waiting tab, and to the toast's tab while one shows; a done transition on another tab shows a toast that's gone after 4 s; the focused tab's transitions show none. Keys: `ctrl+shift+g` and prefix `g` resolve to the action and can be rebound.
- [ ] **Step 2: Run to fail** - `go test ./internal/server/ ./internal/app/ ./internal/keys/ -run 'Notify|Toast|NeedsYou'`
- [ ] **Step 3: Implement**, the toast matching the canvas board "Rail mode and a toast".
- [ ] **Step 4: Run to pass**
- [ ] **Step 5: Commit** - `git commit -m "Notify, open on, jump to and toast the tabs that need you"`

---

### Task 17: `inout mcp`

**Files:**
- Create: `internal/mcp/server.go`, `internal/mcp/instructions.go`, `internal/server/scope.go`, `internal/server/calls.go`
- Modify: `cmd/inout/main.go`, `go.mod`
- Test: `internal/mcp/server_test.go`, `internal/server/scope_test.go`, `internal/server/calls_test.go`

**Interfaces:**
- Consumes: ops `look`, `offer`, `offer-result`, `new-tab`, `goto`, `notes-path` (Tasks 12, 13, 15); `term.PlainLines` and `Term.Paste`.
- Produces:
  - New ops: `whoami` → `{id, number, name, emoji, project, parent, group, state}`; `list` → every listed tab `{id, number, name, emoji, project, parent, group, state, idleSeconds, openedByMe}` (`idleSeconds`: since its last output); `update-tab` `{id, name, group, position}` (position 1-based in the bar; a name sets `Renamed`); `close-tab` `{id}`; `read-tab` `{id, lines}` (default 50, at most 500: the last lines of scrollback then screen as plain text, wrapped rows joined, trailing blank lines dropped); `send-tab` `{id, text, enter}` (pasted as typed text, then `\r` when `enter`).
  - `func mayTouch(op string, caller, target store.TabRecord) error` in `internal/server/scope.go`, the only place the rule lives (decided by A, d536): `read-tab` needs `target.Project == caller.Project`; `send-tab` and `close-tab` need `target.OpenedBy` equal to `{caller.ID, caller.Claude.ID}`; `update-tab` allows that or the caller itself. Refusals read "tab <n> wasn't opened by this session" or "tab <n> is in another project".
  - `inout mcp`: a stdio MCP server (`mcp.NewServer` with name `inout`, the version from `version.Version`, and `Instructions` below). It reads `INOUT_TAB_ID` once. Tools, each a call to its op: `whoami`, `list_tabs`, `flag` (`text`), `offer_file` (`path`, `line`; waits like `inout offer` and returns the result), `new_tab` (`kind`, `cwd`, `prompt`, `argv`, `name`, `group`), `goto_tab` (`id`), `update_tab` (`id` default this tab, `name`, `group`, `position`), `close_tab` (`id`), `read_tab` (`id`, `lines`), `send_to_tab` (`id`, `text`, `enter`), `notes_path`. Each tool's description is one plain sentence from the spec's table. Outside an InOut tab every tool returns the text "Not running in an InOut tab, so there's nothing to do here." as a normal result; with no server, "InOut isn't running." Op errors come back as tool errors with the op's text.
  - `Instructions` (exact copy):

    ```
    You're in a tab of InOut, the user's terminal app. Keep your tabs tidy:
    - Run your own commands inside yourself, as you do now. Open a tab only for something that needs the user, such as a command waiting for a password or a login, and then offer them the tab ("I've opened tab 7 for the login, want to go there?") rather than switching to it.
    - Put related tabs in a group you name (new_tab with group, or update_tab to move one in later). Using an existing group's name joins it, so several sessions on the same piece of work end up together.
    - Name your tab from what you're working on in a few words (update_tab), and rename it only when the work changes, not every turn.
    - Close tabs you opened once they're done and nothing in them needs the user.
    - Never change or close a tab you didn't open, never rearrange what the user arranged, and never switch the user's window (goto_tab) unless they asked to be taken somewhere.
    - Project colours come from InOut, not from you.
    Use flag only when you are actually stuck on the user: a question you need answered, something held back until they say so, something only they can do, or a failure you can't fix yourself. One short line saying what. Never for a progress update, a status report, an answer to whether something's done, a finding you're already acting on, or work still running in the background.
    To show the user a file (a plan to approve, say), use offer_file rather than opening it yourself.
    ```

- [ ] **Step 1: Write the failing tests**
  - `TestMayTouch` table: read in the same project allowed, in another refused; send to a tab this session opened allowed, to one another session (or this tab's earlier session, before a `/clear`) opened refused; update of the caller itself allowed.
  - Calls: `read-tab` on a shell that printed 600 numbered lines returns the last 500 with a wrapped line joined; Review Focus 4: `send-tab` of a 10 KB multi-line text with quotes reaches `cat` intact; `close-tab` of a tab this session opened closes it; `list` marks `openedByMe`.
  - MCP, through the SDK's in-memory transport: `tools/list` has the eleven tools; `initialize` returns the instructions; outside an InOut tab `whoami` returns the "Not running" text; `flag` reaches a test server's `look`.
- [ ] **Step 2: Run to fail** - `go test ./internal/mcp/... ./internal/server/ -run 'MayTouch|ReadTab|SendTab|CloseTab|List'`
- [ ] **Step 3: Implement** (`go get github.com/modelcontextprotocol/go-sdk@latest`)
- [ ] **Step 4: Run to pass**
- [ ] **Step 5: Commit** - `git commit -m "Add inout mcp so Claude can see and tidy its tabs"`

---

### Task 18: `inout install-claude`

Puts `inout hook` and `inout mcp` into Claude Code's user config, beside the floatterm's hook, as `install-claude-hooks.sh` does for the floatterm.

**Files:**
- Create: `internal/cli/install.go`
- Modify: `cmd/inout/main.go`
- Test: `internal/cli/install_test.go`

**Interfaces:**
- Produces: `inout install-claude [--uninstall]`, settings file `~/.claude/settings.json` unless `CLAUDE_SETTINGS_FILE` is set.
  - Adds, for each of `SessionStart`, `UserPromptSubmit`, `Notification`, `PostToolUse`, `Stop`, `SessionEnd`, a hook entry `{"type": "command", "command": "\"<absolute path of the running inout>\" hook"}` in the shape the floatterm's entries already use there. Every other key, entry and the key order stay as they were (edit through an order-keeping JSON object, written back with 2-space indent). Running it twice adds nothing. `--uninstall` removes only entries whose command ends in `inout" hook`.
  - Registers the MCP server with `claude mcp add --scope user inout -- <absolute inout path> mcp` unless `claude mcp get inout` already succeeds; `--uninstall` runs `claude mcp remove --scope user inout`.
  - Prints one line per change made ("Added inout hook for SessionStart.", "Registered the inout MCP server.").

- [ ] **Step 1: Write the failing tests** (temp settings file holding the floatterm's six entries and other keys; fake `claude` on `PATH` logging its argv) - install adds six entries and keeps the floatterm's and the key order byte-for-byte outside the hooks; twice adds nothing; uninstall leaves the original file exactly; `mcp add` runs once with the right argv, and not when `mcp get` succeeds.
- [ ] **Step 2: Run to fail** - `go test ./internal/cli/ -run Install`
- [ ] **Step 3: Implement**
- [ ] **Step 4: Run to pass**
- [ ] **Step 5: Commit** - `git commit -m "Add inout install-claude for the hooks and the MCP server"`

---

### Task 19: Jump between your own messages

**Files:**
- Modify: `internal/server/claude.go`, `internal/term/term.go` (`CursorLine`), `internal/app/copymode.go`, `internal/app/scroll.go`, `internal/app/keypress.go` (`keepsScroll`), `internal/app/gutter.go`
- Test: `internal/server/claude_test.go`, `internal/app/copymode_test.go`, `internal/app/scroll_test.go`

**Interfaces:**
- Produces:
  - `func (t *Term) CursorLine() int`: the cursor row's line number, numbered as `HistoryPage` names lines (`Dropped` + history index, the screen's rows after).
  - On `UserPromptSubmit` the server appends `CursorLine()` to `Claude.Prompts` (last 200 kept) and sends them as `TabInfo.Prompts`.
  - In copy mode and while scrolled back, `[` and `]` go to the previous and next prompt line (copy mode moves the cursor there; scrolled back puts it on the view's top row, fetching history as needed); `keepsScroll` keeps both. On the live screen they go to the program as before. The gutter draws `›` before the number on prompt lines.

- [ ] **Step 1: Write the failing tests** - server: two prompt hooks after printing 100 and 300 lines record two increasing lines; app: copy mode with prompts at lines 120 and 340, cursor at 400, `[` → 340, `[` → 120, `]` → 340; scrolled back, `[` keeps the view scrolled and moves it; on the live screen `[` is sent as a `key`; the gutter shows `›` on those rows.
- [ ] **Step 2: Run to fail** - `go test ./internal/server/ ./internal/app/ -run Prompt`
- [ ] **Step 3: Implement**
- [ ] **Step 4: Run to pass**
- [ ] **Step 5: Commit** - `git commit -m "Jump between your own messages in a Claude tab's scrollback with [ and ]"`

---

### Task 20: Motion

**Files:**
- Create: `internal/app/motion.go`
- Modify: `internal/app/rail.go`, `internal/app/popup.go`, `internal/app/palette.go`, `internal/app/offer.go`, `internal/app/tabbar.go`, `internal/settings/settings.go` (`motion`)
- Test: `internal/app/motion_test.go`

**Interfaces:**
- Produces:
  - Setting `motion`: `"auto"` (default: on unless macOS Reduce motion is on, read once at start from `defaults read com.apple.universalaccess reduceMotion`), `"on"`, `"off"`.
  - Frames come from a `tea.Tick` every 16 ms that runs only while something moves.
  - The tab bar slides between full and rail over 150 ms; the tab is resized once, when it ends.
  - Popups that ease in (key popup, palette, offer, confirmations) grow from 60% to full size around their centre (their corner, for the key popup) over 120 ms.
  - A tab that just became done has its bar row in `Done` at full strength for 600 ms, fading back over the last 300 ms, once.
  - With motion off every view is its final state at once.

- [ ] **Step 1: Write the failing tests** - with motion off, the view straight after opening the palette equals the settled view; with it on, the view at 60 ms differs and the view at 200 ms equals the settled one; the rail slide sends one resize, at the end; a done transition's row background at 100 ms is `Done` and at 700 ms is the usual one; no tick is scheduled when nothing moves.
- [ ] **Step 2: Run to fail** - `go test ./internal/app/ -run Motion`
- [ ] **Step 3: Implement**
- [ ] **Step 4: Run to pass**
- [ ] **Step 5: Commit** - `git commit -m "Add small motion, off when Reduce motion is on"`

---

### Task 21: Help as a pop-up you can dock down the right

A asked (3 December) for help to be a pop-up that, once open, can be docked to the right of the window. Start from `internal/app/help.go` as it is on `main` when this task begins (stage 1's full-screen help page: every key from the keymap, then the README's sections, scrolling and `/` search).

**Files:**
- Modify: `internal/app/help.go`, `internal/layout/layout.go`, `internal/app/model.go` (`tabArea`, `barWidth` users), `internal/app/palette.go` (a "Help" entry), `internal/keys/keys.go` (prefix `?` stays on `help`), `internal/paths/paths.go`
- Create: `internal/app/appstate.go`
- Test: `internal/app/help_test.go`, `internal/layout/layout_test.go`

**Interfaces:**
- Produces:
  - `layout.TabAreaFor(cols, rows, barCols, panelCols int) (w, h int)`: the one calculation of the tab area, now also taking the docked panel's width off the right. Every caller passes it; the app's `tabArea()` passes the help panel's width when docked, else 0. A change in it goes out as the same resize a window resize sends.
  - `layout.PanelCols(cols int) int`: 40, or `cols / 3` when that is smaller; 0 below 80 columns.
  - The help pop-up: opened by the prefix then `?`, the direct key the help action already has, and a palette entry "Help". A box over the tab area (as big as the palette, over `Dim(screen, 0.3)`), titled ` Help `, listing every action grouped and ordered as `Keymap.Popup()` groups the key popup, each with its current binding from the user's keymap (direct key and prefix key), then the README sections stage 1's page shows. Moves with `keys.Nav` (vim moves when vim is on), `/` searches with `n`/`N`. Footer: `d dock · / search · esc close`.
  - `d` docks it: the box becomes a panel down the right of the window, full height above the strip, nothing dimmed, the tab area narrower by `PanelCols`. Docked, it stays as you work and switch tabs; keys go to the tab as usual and never to the panel. The help action (prefix `?`, its direct key, or the palette) moves focus into the docked panel, where its keys work and the footer reads `d undock · / search · esc close`; `d` there undocks it back to the pop-up, `Esc` closes it either way. Below 80 columns `d` does nothing and the strip says "Too narrow to dock help"; an already docked panel hides until the window is wide enough again.
  - `appstate.go`: `type appState struct { HelpDocked bool }` saved as JSON at `paths.AppState()` (`<state dir>/app.json`, written tmp then renamed). Loaded when the app starts: if docked, the panel shows (unfocused) from the start. Written when docking changes.
  - The key popup after the prefix doesn't change.

- [ ] **Step 1: Write the failing tests**
  - `TestTabAreaForPanel` (layout): 120×30 with a 28-column bar and a 40-column panel gives 52 columns; `PanelCols` for 120, 90 and 79.
  - `TestHelpListsKeysAsPopupGroups`: groups and their order match `Keymap.Popup()`; a rebound `next-tab` shows its new key.
  - `TestHelpOpensFromPrefixAndPalette`: prefix then `?`, and palette "Help", each open the pop-up over a dimmed screen.
  - `TestHelpDock`: `d` docks; a `show` goes out with the tab narrowed by 40; `j` typed afterwards goes to the tab as a `key`; switching tabs keeps the panel; the help action focuses it and `d` undocks; `Esc` closes from both.
  - `TestHelpDockRemembered`: docking writes `app.json`; a new model with the same state dir starts with the panel docked and unfocused.
  - `TestHelpVimAndSearch`: `G`, `gg` and `/next-tab` then `n` move inside the panel with vim on; with vim off `j` doesn't move.
  - `TestHelpTooNarrow`: at 70 columns `d` leaves the pop-up and the strip says "Too narrow to dock help".
- [ ] **Step 2: Run to fail** - `go test ./internal/layout/... ./internal/app/ -run 'Help|TabAreaFor'`
- [ ] **Step 3: Implement**
- [ ] **Step 4: Run to pass** - `go test ./internal/app/... ./internal/layout/...` (goldens for the docked panel at 120×30)
- [ ] **Step 5: Commit** - `git commit -m "Make help a pop-up that can dock down the right of the window"`

---

### Task 22: The floatterm hands over inside InOut tabs (in `~/.config/nvim`)

A separate repo (AaronMachin/nvim-config), committed and pushed there on its own. Read `~/.config/nvim/CLAUDE.md` first and follow it; tests run with `make test` and must not touch live state.

**Files:**
- Modify: `~/.config/nvim/bin/floatterm-look`, `floatterm-offer`, `floatterm-tab`, `floatterm-goto`, `floatterm-notes-path`, `~/.config/nvim/README.md` (one line)
- Test: `~/.config/nvim/tests/forward_spec.lua`

**Interfaces:**
- Produces: at the top of each script, after its usage comment: when `FLOATTERM_TAB_ID` is empty, `INOUT_TAB_ID` is set and `inout` is on `PATH`, `exec inout <look|offer|tab|goto|notes-path> "$@"`. `floatterm-tab new ...` becomes `inout tab new ...` with its flags unchanged. The floatterm hook needs no change (InOut tabs have no `$NVIM`, so it already does nothing there).

- [ ] **Step 1: Write the failing spec** - for each script, run it with `INOUT_TAB_ID=x`, no `FLOATTERM_TAB_ID`, and a fake `inout` first on `PATH` that writes its argv to a file; the argv is the InOut command with the arguments unchanged. With `FLOATTERM_TAB_ID` set as well, the fake is never run.
- [ ] **Step 2: Run to fail** - `make test FILE=tests/forward_spec.lua`
- [ ] **Step 3: Add the forwarding lines and the README line** ("Inside an InOut tab, the floatterm's commands for Claude hand over to `inout`.")
- [ ] **Step 4: Run to pass** - `make test`
- [ ] **Step 5: Commit and push in `~/.config/nvim`** - `git commit -m "Hand the floatterm's commands for Claude over to inout inside InOut tabs"` then `git push`.

---

### Task 23: README, help, trying it, and merging

**Files:**
- Modify: `README.md` (help reads its sections, so they show in the help pop-up too)
- Test: `internal/app/help_test.go`

- [ ] **Step 1: README** in A's shared-document voice: what changes when Claude runs in a tab (states, live rows, flag, offers and Found, toasts, notifications, `ctrl+shift+g`, `[` and `]` in copy mode, help as a pop-up you can dock with `d`), the commands for Claude (`inout look`, `offer`, `tab new`, `goto`, `notes-path`, `inout mcp`), `inout install-claude`, the new settings (`notify`, `motion`, `tabIcons`, `contextWindows`), that it runs alongside the floatterm, and that Claude's own vim mode is what to use in its prompt box.
- [ ] **Step 2: Help test** - `TestHelpListsGoToNeedsYou`; run `go test ./internal/app/ -run Help`.
- [ ] **Step 3: Run everything** - `make test lint`. Expected: PASS, no vet findings.
- [ ] **Step 4: Try it by hand** - `make install`, `inout install-claude`, open a Claude tab and: ask it something that needs a permission prompt from another tab (the bar shows `● needs you`, a toast and a notification arrive, `ctrl+shift+g` goes there, a key turns it to working); ask it to run `inout look "test"` (purple, cleared on arrival with the note); `inout offer README.md` and pick View; check the context figure against Claude's own `/context`; in a floatterm tab check `floatterm-look` still lights the floatterm and InOut doesn't move.
- [ ] **Step 5: Commit** - `git commit -m "Describe stage 2 in the README"`
- [ ] **Step 6: Merge** - `git fetch && git rebase origin/main`, `make test`, then `git checkout main && git merge --ff-only stage-2 && git push`.

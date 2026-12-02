# InOut Stage 1: A Terminal Worth Living In - Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A full-screen terminal app whose tabs keep running through closing the app, a new build or a server crash, come back after a Mac restart, pass every key through correctly, scroll back, copy text, show a popup of next keys after a prefix, move the same way in every list with or without vim keys, and find any tab or action from a command palette.

**Architecture:** One Go binary, `inout`, run as separate processes. `inout hold` (one per tab) runs the program in a pty and keeps its last 8 MB of output. `inout server` keeps an `x/vt` emulator per tab rebuilt from its holder, the tab records, and serves app windows; it can restart at any time and reconnects to the holders. `inout` (no arguments) is the Bubble Tea app: it starts the server if needed, attaches over a Unix socket, draws the tab bar, the active tab's screen and the key strip, and sends input back. Screens travel as changed lines only.

**Tech Stack:** Go, `charm.land/bubbletea/v2` v2.2.0, `charm.land/lipgloss/v2` v2.1.1, `github.com/charmbracelet/x/vt` at `v0.1.2-0.20261201154430-9873cb51a918`, `github.com/charmbracelet/ultraviolet` (as pulled in by those), `github.com/creack/pty` v1.1.24, `github.com/google/uuid`, `golang.org/x/sys/unix`.

**Spec:** `docs/superpowers/specs/2026-12-02-inout-design.md` (stage 1, plus "How it fits together", "After an upgrade or a crash", "After the Mac restarts", "Several windows" and "What the test app showed").

**Reference:** the throwaway test app at `/private/tmp/claude-501/-Users-aaronmachin-controlplane-control-plane/bbe56139-fcc1-4199-90ae-7e7c1cb64f1a/scratchpad/spike/main.go` shows working wiring for pty + `x/vt` + Bubble Tea v2 (`uv.KeyPressEvent(msg)` conversion, `tea.NewCursor`). It may be gone by the time you read this; nothing depends on it. The look mockup is at https://claude.ai/artifact/UdhShd3SY9D2d6bo4HipVV (Task 14). Its boards for the ideas added on 3 December are "Live Claude rows, project colours, key popup", "Palette: dimmed behind, with peek" and "Rail mode and a toast"; only their stage 1 parts are built here. The roadmap is `docs/roadmap.md`.

## Global Constraints

- Module path `github.com/AaronMachin/inout`. Binary `inout`. Go version as `go mod tidy` sets it.
- macOS only for now. Nothing Linux-hostile without reason (no cgo).
- No tmux, Zellij or any other layer between InOut and the programs in its tabs.
- Settings: `~/.config/inout/settings.json`. Server socket: `~/.config/inout/inout.sock`. State: `~/.local/share/inout/` (`tabs.json`, `server.log`, `holders/<tab id>.sock`, `holders/<tab id>.exit`, `holders/<tab id>.log`). Every path overridable with `INOUT_CONFIG_DIR` / `INOUT_STATE_DIR` so tests never touch the real ones.
- Every tab's program gets `INOUT_TAB_ID=<tab id>` and `INOUT_SOCKET=<server socket path>` in its environment, plus `TERM=xterm-256color` and `COLORTERM=truecolor`. `FLOATTERM_TAB_ID` and `NVIM` are removed from it.
- A holder never depends on the server being up, and the server never assumes a holder from its own build: the holder protocol carries a version and the server speaks every version it knows.
- User-facing text in UK English, no em-dashes.
- One set of tabs for everything (grouping is stage 3). New tabs open in the current tab's working folder.

## Review Focus

1. **The server restarts while Claude streams an answer.** The program keeps running, nothing it writes in the gap is lost (the holder buffers it), and the new server shows the same screen once it replays. Test in Task 7.
2. **A program exits while no server is connected.** Its holder writes the exit code to `<id>.exit` and stops; the next server removes the tab and the exit file instead of restoring it. Test in Task 3 and Task 6.
3. **A tab's program exits while two windows show it.** The tab disappears from both, each window moves to the neighbouring tab, and with no tabs left each shows the empty state. Test in Task 7 and Task 9.
4. **A burst of output** (`cat` of a 5 MB file, Claude streaming a long answer). The app keeps responding to keys, screen updates to each client are coalesced to at most one every 16 ms, and nothing queues without bound, in the holder, the server or the app. Test in Task 3 and Task 7.
5. **Wide characters at line ends** (emoji, CJK, combining marks in the last column), including when a replay starts mid-character. Cells stay aligned in diffs and scrollback. Test in Task 4 and Task 7.

---

### Task 1: Kitty keyboard flags and key encoding

Why: programs like Claude ask for the "kitty keyboard protocol" so Shift+Enter and Ctrl+Shift keys reach them intact. `x/vt` neither tracks the request nor encodes keys that way (`key.go:38` TODO), which is why Shift+Enter broke in the test app.

**Files:**
- Create: `go.mod`, `internal/kitty/flags.go`, `internal/kitty/encode.go`
- Test: `internal/kitty/flags_test.go`, `internal/kitty/encode_test.go`

**Interfaces:**
- Produces:
  - `type Flags int` with constants `Disambiguate = 1`, `ReportEvents = 2`, `ReportAlternates = 4`, `ReportAllKeys = 8`, `ReportText = 16`.
  - `type Stack struct` with `Push(f Flags)`, `Pop(n int)`, `Set(f Flags, mode int)` (mode 1 replace, 2 add bits, 3 remove bits), `Current() Flags`, `Snapshot() []Flags`, `Restore([]Flags)`. Pop past empty leaves 0. Max depth 16 (oldest dropped).
  - `func Encode(k uv.Key, f Flags) (seq string, ok bool)`: `ok` false means "not mine, use legacy encoding" (always false when `f == 0`).

- [ ] **Step 1: Write the failing tests**

`TestStack`: push 1, push 3 → Current 3; Pop(1) → 1; Set(8, 2) → 9; Set(1, 3) → 8; Pop(5) → 0; 20 pushes then Pop(16) → 0; `Restore(Snapshot())` round-trips.

`TestEncodeDisambiguate` (table, flags `Disambiguate`), key → expected:

| Key | Sequence |
| --- | --- |
| `a` | `a` |
| Shift+`a` (Text `A`) | `A` |
| Enter | `\r` |
| Shift+Enter | `\x1b[13;2u` |
| Ctrl+Enter | `\x1b[13;5u` |
| Tab | `\t` |
| Shift+Tab | `\x1b[9;2u` |
| Backspace | `\x7f` |
| Esc | `\x1b[27u` |
| Ctrl+n | `\x1b[110;5u` |
| Ctrl+Shift+n | `\x1b[110;6u` |
| Alt+a | `\x1b[97;3u` |
| Up | `\x1b[A` |
| Shift+Up | `\x1b[1;2A` |
| Ctrl+Alt+Right | `\x1b[1;7C` |
| F5 | `\x1b[15~` |
| Shift+F5 | `\x1b[15;2~` |
| Space | ` ` |
| Ctrl+Space | `\x1b[32;5u` |

`TestEncodeLegacyFallback`: every key above with flags 0 returns `ok == false`.
`TestEncodeReportAllKeys` (flags `Disambiguate|ReportAllKeys`): `a` → `\x1b[97u`, Enter → `\x1b[13u`.

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/kitty/...`
Expected: FAIL, package has no non-test files.

- [ ] **Step 3: Implement `Stack` and `Encode`**

Follow the kitty keyboard protocol spec (https://sw.kovidgoyal.net/kitty/keyboard-protocol/): modifier value is 1 + (shift 1, alt 2, ctrl 4, super 8); arrows/Home/End/F1-F4 keep their legacy final byte with `1;mod`; other functional keys use `~` forms; text keys with no modifiers other than Shift send their text unless `ReportAllKeys`. Event types and alternate keys (flags 2 and 4) are not encoded in stage 1: treat them as `Disambiguate`.

- [ ] **Step 4: Run the tests**

Run: `go test ./internal/kitty/...`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add go.mod go.sum internal/kitty
git commit -m "Encode keys the kitty keyboard way for programs that ask for it"
```

---

### Task 2: Settings and saved tab records

**Files:**
- Create: `internal/paths/paths.go`, `internal/settings/settings.go`, `internal/store/store.go`
- Test: `internal/paths/paths_test.go`, `internal/settings/settings_test.go`, `internal/store/store_test.go`

**Interfaces:**
- Produces:
  - `paths.ConfigDir()`, `paths.StateDir()`, `paths.Socket()`, `paths.Settings()`, `paths.Tabs()`, `paths.ServerLog()`, `paths.HolderSocket(id string)`, `paths.HolderExit(id string)`, `paths.HolderLog(id string)`, all `string`, honouring `INOUT_CONFIG_DIR` / `INOUT_STATE_DIR`.
  - `type Settings struct { Prefix string; Shell string; Scrollback int; View []string; Edit []string; Keys map[string]string; Vim bool; KeyPopup KeyPopup }` with `json` tags `prefix`, `shell`, `scrollback`, `view`, `edit`, `keys`, `vim`, `keyPopup`. `type KeyPopup struct { Corner string; DelayMs int }` (`corner`, `delayMs`), `Corner` one of `bottom-right`, `top-right`, `bottom-left`, `top-left`. `func Load(path string) (Settings, error)`: missing file gives defaults; unknown fields ignored; a broken file returns defaults plus an error the app shows once.
  - Defaults: `Prefix: "ctrl+space"`, `Shell: $SHELL or "/bin/zsh"`, `Scrollback: 10000`, `View: ["nvim","-R"]`, `Edit: ["nvim"]`, `Keys: {}` (action name → key, overriding Task 9's defaults), `Vim: true`, `KeyPopup: {Corner: "bottom-right", DelayMs: 300}`. Because `Vim` defaults to true, a file that doesn't mention `vim` must load as true (decode over the defaults, not into a zero value).
  - `type Modes struct { Kitty []int; AltScreen bool; Mouse []int }` (the terminal modes the server restores before a replay).
  - `type TabRecord struct { ID string; Name string; Renamed bool; Kind string; Cwd string; Project string; Argv []string; ClaudeSession string; Order int; Modes Modes }` (`Project` is the git root of `Cwd`, the main checkout for a worktree, or `Cwd` itself outside git), `Kind` one of `"shell"`, `"claude"`, `"command"`.
  - `func Save(path string, tabs []TabRecord) error` (write to `<path>.tmp`, then rename), `func LoadTabs(path string) ([]TabRecord, error)` (missing file → empty, no error).

- [ ] **Step 1: Write the failing tests**

`TestLoadDefaults` (no file), `TestLoadOverrides` (file sets `prefix` to `ctrl+b`, everything else default, `Vim` still true), `TestLoadVimOff` (`{"vim": false}`), `TestLoadBroken` (`{` → defaults and non-nil error), `TestSaveLoadRoundTrip` (including `Modes`), `TestSaveLeavesNoTmp`, `TestPathsHonourEnv` (with `t.Setenv`).

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/paths/... ./internal/settings/... ./internal/store/...`
Expected: FAIL

- [ ] **Step 3: Implement the three packages**

- [ ] **Step 4: Run the tests**

Expected: PASS

- [ ] **Step 5: Commit** - `git commit -m "Add settings and saved tab records"`

---

### Task 3: The holder

The one part that never restarts while its tab is open, so keep it small (aim under 400 lines) and its protocol stable.

**Files:**
- Create: `internal/holder/holder.go`, `internal/holder/ring.go`, `internal/holder/wire.go`, `internal/holder/dial.go`
- Modify: `cmd/inout/main.go` (create; `inout hold --id <id> --cols N --rows N --cwd <dir> -- <argv...>` runs `holder.Run`)
- Test: `internal/holder/holder_test.go`, `internal/holder/ring_test.go`, `internal/holder/wire_test.go`

**Interfaces:**
- Produces:
  - Wire format, both directions: frames of `[1 byte type][4 bytes big-endian length][payload]`. `WireVersion = 1`.
    - holder → server: `Hello` (JSON `{"version":1,"pid":<program pid>,"started":"<RFC 3339>"}`), `Output` (raw bytes), `Info` (JSON `{"pid":<foreground pid>,"name":"<comm>","cwd":"<dir>"}`), `Exit` (JSON `{"code":<int>}`).
    - server → holder: `Input` (raw bytes), `Resize` (JSON `{"cols":N,"rows":N}`), `InfoRequest` (empty), `Close` (empty: hang up the program).
  - `func WriteFrame(w io.Writer, t byte, p []byte) error`, `func ReadFrame(r io.Reader) (t byte, p []byte, err error)` (payload limit 16 MB).
  - `type Ring` with `NewRing(size int) *Ring`, `Write(p []byte)`, `Bytes() []byte` (oldest first). Size 8 MB in the holder.
  - `func Run(o Options) error` where `type Options struct { ID string; Argv []string; Cwd string; Env []string; Cols, Rows int; Socket string; ExitFile string }`:
    - starts the program in a pty (same environment rules as Global Constraints), `Setsid` so it survives the server;
    - listens on `Socket`; one server connection at a time (a new one replaces the old);
    - on connect: `Hello`, then `Output` with `Ring.Bytes()`, then live `Output`;
    - with no server connected, output still goes into the ring and the pty is still drained (the program never blocks on a full pty);
    - `Info` answers from `TIOCGPGRP` on the pty, `ps -o comm=` and `lsof -a -p <pid> -d cwd -Fn`;
    - when the program exits: sends `Exit` if a server is connected, always writes `{"code":N}` to `ExitFile`, removes `Socket`, exits.
  - `func Dial(socket string) (*Conn, error)` with `(*Conn).Hello() HelloInfo`, `Frames() <-chan Frame`, `Send(t byte, p []byte) error`, `Close()`: the server side's client.

- [ ] **Step 1: Write the failing tests**
  - `TestFrameRoundTrip`, `TestRingKeepsNewest` (write 10 KB into a 4 KB ring, `Bytes()` is the last 4 KB).
  - `TestReplayOnConnect`: holder running `sh -c 'echo one; sleep 5'`; connect after 200 ms; first `Output` contains `one`.
  - `TestOutputWhileNobodyConnected`: program prints `two` before any connection; it's in the replay.
  - `TestReconnectReplacesOld`: second `Dial` gets the replay; the first connection's `Frames` closes.
  - `TestInputAndResize`: `Input` `echo hi\r` to a shell gives output `hi`; `Resize` 50×12 then `stty size` prints `12 50`.
  - Review Focus 2: `sh -c 'exit 4'` with no server connected writes `{"code":4}` to the exit file and removes the socket.
  - Review Focus 4: `cat` of 5 MB with no server reading: the program finishes (pty drained), the ring holds the last 8 MB or all of it.
  - `TestInfo`: `InfoRequest` on a holder running `sh` in a temp dir answers with `name` `sh` and that `cwd`.
  - `TestSurvivesParentExit`: start the holder through a parent process that then exits; the holder still answers.
- [ ] **Step 2: Run to fail** - `go test ./internal/holder/...`
- [ ] **Step 3: Implement**
- [ ] **Step 4: Run to pass** - `go test -race ./internal/holder/...`
- [ ] **Step 5: Commit** - `git commit -m "Add the holder: one small process per tab that keeps its program running"`

---

### Task 4: One tab's terminal on the server

**Files:**
- Create: `internal/term/term.go`, `internal/term/modes.go`
- Test: `internal/term/term_test.go`, `internal/term/modes_test.go`

**Interfaces:**
- Consumes: `kitty.Stack`, `kitty.Encode` (Task 1), `store.Modes` (Task 2), `holder.Dial` / `holder.Conn` (Task 3).
- Produces:
  - `func Attach(c *holder.Conn, cols, rows, scrollback int, m store.Modes) *Term`: makes a `vt.Emulator` (guarded by the Term's own mutex, not `SafeEmulator`), restores `m` (kitty stack, alternate screen, mouse modes) into it, then feeds it every `Output` frame (the replay first). Bytes the emulator wants to send to the program (`emu.Read`) go to the holder as `Input`.
  - `func (t *Term) Changed() <-chan struct{}`: one buffered slot, signalled after output is applied (never blocks).
  - `func (t *Term) Exited() <-chan int`: the exit code, from an `Exit` frame.
  - `func (t *Term) Detached() <-chan struct{}`: the holder connection dropped without an `Exit` (holder died).
  - `func (t *Term) SendKey(k uv.Key)`: `kitty.Encode` with the current flags, else `emu.SendKey(uv.KeyPressEvent(k))`.
  - `func (t *Term) Paste(text string)`, `func (t *Term) Resize(cols, rows int)` (emulator and holder).
  - `func (t *Term) Wheel(up bool, x, y int, mod uv.KeyMod)`: if the program has mouse tracking on, send it a wheel event; else if it's on the alternate screen, send Up/Down arrow keys (3 per notch); else do nothing (the app scrolls its own view). `func (t *Term) WantsWheel() bool`: true in the first two cases.
  - `func (t *Term) Screen() (lines []string, cursor uv.Position, cursorHidden bool)`: one styled string per row (split `emu.Render()` on `\n`, padded to the row count).
  - `func (t *Term) History(from, count int) []string` (index 0 the oldest, via `Scrollback().Line(i).Render()`), `func (t *Term) HistoryLen() int`.
  - `func (t *Term) PlainLines(from, count int) []Plain` where `type Plain struct { Text string; Wrapped bool }` over history followed by the screen; `Wrapped` true when the row continues on the next (use `uv.Line`'s wrap marker if it has one; otherwise true when the last cell is non-blank and the row is full).
  - `func (t *Term) Info() (pid int, name, cwd string)` (asks the holder, 1 s timeout, cached for 2 s).
  - `func (t *Term) Modes() store.Modes`: for saving with the record.
  - `func (t *Term) Close()`: sends `Close` to the holder.
- `modes.go` registers handlers on the emulator with `RegisterCsiHandler`:
  - `ansi.Command('>', 0, 'u')` push, `('<', 0, 'u')` pop, `('=', 0, 'u')` set, `('?', 0, 'u')` query: reply `\x1b[?<flags>u` through the emulator's input pipe. These return true.
  - `ansi.Command('?', 0, 'h')` and `('?', 0, 'l')` record modes 1000, 1002, 1003, 1006 (mouse tracking) and 1049/1047/47 (alternate screen) for `WantsWheel` and `Modes`, and return false so `x/vt` still handles them.

- [ ] **Step 1: Write the failing tests** (each starts a real holder with `holder.Run` in a goroutine on a temp socket)
  - `TestEchoReachesScreen`: send `echo hi\r` as keys, wait on `Changed` (2 s timeout), `Screen` contains `hi`.
  - `TestKittyQueryAndShiftEnter`: program `sh -c "printf '\033[?u'; exec cat -v"` receives the reply `\x1b[?0u`; then a program that pushes flags (`printf '\033[>1u'`) and `cat -v`: `SendKey(Shift+Enter)` echoes `^[[13;2u`.
  - `TestLegacyWhenNoFlags`: `cat -v`, `SendKey(Ctrl+n)` echoes `^N`.
  - `TestModesSurviveReattach`: program pushes kitty flags then prints 9 MB (more than the ring); a new `Attach` with the saved `Modes()` still encodes Shift+Enter as `^[[13;2u`.
  - `TestHistoryFillsOnScroll`: `seq 1 200` in 40×10; `HistoryLen() >= 180`; `History(0,1)[0]` contains `1`.
  - `TestPlainLinesWrapped`: a 90-character line in 40 columns gives `Wrapped` true, true, false.
  - Review Focus 5: 39 `x` then `😀` in 40 columns wraps the emoji whole; a replay that begins halfway through a multi-byte character skips to the next valid character without shifting later cells.
  - `TestWheelAltScreenSendsArrows`: program enables `\x1b[?1049h` then `cat -v`; `Wheel(true,...)` echoes `^[[A` three times; `WantsWheel()` true. `TestWheelMainScreenNotWanted`: plain shell, false.
  - `TestExitCode`: `sh -c 'exit 3'` → `Exited` gives 3.
- [ ] **Step 2: Run to fail** - `go test ./internal/term/...`
- [ ] **Step 3: Implement**
- [ ] **Step 4: Run to pass** - `go test -race ./internal/term/...`
- [ ] **Step 5: Commit** - `git commit -m "Rebuild each tab's screen on the server from its holder, passing keys through intact"`

---

### Task 5: The socket protocol between app and server

**Files:**
- Create: `internal/protocol/protocol.go`
- Test: `internal/protocol/protocol_test.go`

**Interfaces:**
- Produces: one JSON object per line, `type Message struct { Type string; ID string; Tab string; ... }` with these `Type` values and fields (JSON names in brackets):
  - client → server: `hello` (`version`, `cols`, `rows`), `resize` (`cols`, `rows`), `focus` (`tab`), `key` (`tab`, `key` as `{text, mod, code, shifted, base}`), `paste` (`tab`, `text`), `wheel` (`tab`, `up`, `x`, `y`, `mod`), `history` (`id`, `tab`, `from`, `count`, `plain`), `new` (`kind`, `argv`, `cwd`, `name`), `close` (`tab`), `rename` (`tab`, `name`), `move` (`tab`, `to`), `restart` (restart the server only), `shutdown` (close every tab and stop).
  - server → client: `welcome` (`version`), `tabs` (`tabs`: list of `{id, name, kind, cwd, running, order}`), `screen` (`tab`, `rows`, `lines` as a map row → styled string, `full` bool, `cursor {x,y,hidden}`, `wantsWheel`), `history` (`id`, `total`, `lines` or `plain`), `error` (`id`, `text`).
- `func NewEncoder(w io.Writer) *Encoder` / `(*Encoder).Send(m Message) error` (safe for concurrent use), `func NewDecoder(r io.Reader) *Decoder` / `(*Decoder).Next() (Message, error)`. Lines up to 16 MB.
- `func KeyFrom(k uv.Key) Key` and `func (k Key) UV() uv.Key`.

- [ ] **Step 1: Write the failing tests** - round-trip every message type; `KeyFrom(...).UV()` equals the original for Shift+Enter and Ctrl+Shift+n; a 1 MB `screen` line decodes.
- [ ] **Step 2: Run to fail** - `go test ./internal/protocol/...`
- [ ] **Step 3: Implement**
- [ ] **Step 4: Run to pass**
- [ ] **Step 5: Commit** - `git commit -m "Add the socket protocol between the app and the server"`

---

### Task 6: The server's tabs, reconnecting and restoring

**Files:**
- Create: `internal/server/tabs.go`, `internal/server/restore.go`, `internal/server/spawn.go`
- Test: `internal/server/tabs_test.go`, `internal/server/restore_test.go`

**Interfaces:**
- Consumes: `holder.Dial` (Task 3), `term.Attach` (Task 4), `store` and `settings` (Task 2).
- Produces:
  - `func SpawnHolder(id string, argv []string, cwd string, cols, rows int) error`: starts `os.Executable() hold ...` detached (`Setsid`, stdin `/dev/null`, output to `paths.HolderLog(id)`), waits up to 2 s for its socket.
  - `type Tab struct { Record store.TabRecord; Term *term.Term; LastUser string }`.
  - `type Tabs struct` with `New(kind, cwd, name string, argv []string) (*Tab, error)`, `Close(id string)`, `Rename(id, name string)`, `Move(id string, to int)`, `Get(id string) *Tab`, `List() []*Tab` (by `Order`), and `Events() <-chan Event` where `type Event struct { Kind string; Tab string }` with kinds `"added"`, `"removed"`, `"changed"`, `"output"`.
  - New tab argv by kind: `"shell"` → `[settings.Shell, "-l"]`; `"claude"` → `["claude", "--session-id", <new uuid>]` with the uuid stored in `ClaudeSession`; `"command"` → the argv given.
  - A tab whose program exits is removed (`"removed"`), and its exit file deleted. Name defaults to `Term.Info()` name, refreshed every 2 s until `Renamed`.
  - Saving: any added, removed, renamed, moved, cwd or modes change saves `tabs.json` within 1 s (one save per burst).
  - `func Start(t *Tabs, records []store.TabRecord)`, run when the server starts, for each record in `Order`:
    - holder socket answers → `term.Attach` with the saved `Modes` (the program kept running);
    - exit file present → drop the record, delete the file (Review Focus 2);
    - neither (the Mac restarted, or the holder died) → restore: shells start fresh in `Cwd`; Claude tabs start `["claude", "--resume", ClaudeSession]`; command tabs come back as a shell in `Cwd`; a missing `Cwd` falls back to `$HOME`. Restored Claude tabs start 1.5 s apart.
  - A `Detached` term (holder died while the server ran) is restored the same way.

- [ ] **Step 1: Write the failing tests** (temp `INOUT_STATE_DIR`; the test binary is built once into `t.TempDir()` and used via an `INOUT_BIN` override for `SpawnHolder`)
  - new/close/rename/move emit the right events and save within 1 s.
  - exiting program removes its tab and its exit file.
  - `Start` with a live holder reattaches: the program's pid is unchanged and its earlier output is on the screen.
  - `Start` with only an exit file drops the record.
  - `Start` with neither, and a fake `claude` on `PATH` (a script writing its argv to a file), gets `--resume <id>`; missing cwd uses `$HOME`; command tabs come back as shells.
  - killing a holder while the server runs restores that tab.
- [ ] **Step 2: Run to fail** - `go test ./internal/server/...`
- [ ] **Step 3: Implement**
- [ ] **Step 4: Run to pass** - `go test -race ./internal/server/...`
- [ ] **Step 5: Commit** - `git commit -m "Keep tabs in the server, reconnect to their holders, and restore after a Mac restart"`

---

### Task 7: The server's socket and clients

**Files:**
- Create: `internal/server/server.go`, `internal/server/client.go`, `internal/layout/layout.go`
- Modify: `cmd/inout/main.go` (`inout server` runs `server.Run`)
- Test: `internal/server/server_test.go`, `internal/layout/layout_test.go`

**Interfaces:**
- Consumes: `Tabs`, `Start` (Task 6), `protocol` (Task 5).
- Produces:
  - `func Run(ctx context.Context, socket string, s settings.Settings, version string) error`: removes a stale socket only if nothing answers on it, listens, calls `Start` with `tabs.json`, serves clients. `restart` or `ctx` ending: stop serving and exit, leaving every holder running. `shutdown`: `Close` every tab, then exit.
  - `layout.TabArea(cols, rows int) (w, h int)`: `cols - 28` by `rows - 1` when `cols >= 60`, else `cols` by `rows - 1`; never below 1×1.
  - Per client: own focused tab and size. On `hello` replies `welcome`, `tabs`, and a full `screen` of its focused tab (first by order if none). Sends `tabs` after any tab event.
  - Screens: on `output` for a client's focused tab, at most one `screen` per 16 ms per client, with only rows whose styled string changed since the last one sent to that client (`full` true after a focus change or resize). Per-client outbound queue of 1 pending screen (newer replaces older) plus control messages, so a slow client never blocks the server.
  - Sizing: `key`, `paste`, `wheel` and `resize` make the sender the tab's `LastUser` and resize the tab to `layout.TabArea` of that client's size.
  - `history` answers from `Term.History` or `Term.PlainLines`. `new` with empty `cwd` uses the client's focused tab's `Term.Info()` cwd, else `$HOME`.

- [ ] **Step 1: Write the failing tests** (server on a temp socket, test clients)
  - hello → welcome, tabs, full screen.
  - `new` shell, `key` `echo hi\r`, a screen with `hi` arrives.
  - Review Focus 1: a tab runs `sh -c 'for i in $(seq 1 400); do echo line $i; sleep 0.01; done; sleep 10'`; after 1 s send `restart`; start a new `Run`; after reconnecting, the program's pid is unchanged and history holds `line 1` to the latest line with none missing.
  - Review Focus 3: two clients focused on one tab, its program exits; both get `tabs` without it and are refocused on the neighbour (next by order, else previous); with none left, `tabs` is empty.
  - Review Focus 4: `cat` of 5 MB into a tab; a `key` round-trip still answers in under 500 ms, and the client got at most one `screen` per 16 ms window.
  - Review Focus 5: a row with an emoji in the last column changes; the diff carries the whole row.
  - Sizing: client A (100×30) types, tab is 72×29; client B (80×20) types, tab is 52×19.
  - `shutdown` stops every holder; `restart` stops none.
  - `TestTabArea` for 100×30, 59×20 and 1×1.
- [ ] **Step 2: Run to fail** - `go test ./internal/server/... ./internal/layout/...`
- [ ] **Step 3: Implement**
- [ ] **Step 4: Run to pass** - `go test -race ./internal/server/...`
- [ ] **Step 5: Commit** - `git commit -m "Serve tabs to app windows over a socket, sending only changed lines"`

---

### Task 8: Starting, attaching and upgrading

**Files:**
- Create: `internal/client/client.go`, `internal/version/version.go`
- Modify: `cmd/inout/main.go`
- Test: `internal/client/client_test.go`

**Interfaces:**
- Produces:
  - `version.Version` (set with `-ldflags "-X github.com/AaronMachin/inout/internal/version.Version=..."`, default `"dev"`; `make build` sets it to `git describe --always --dirty`).
  - `func Connect(ctx context.Context, cols, rows int) (*Conn, error)`: dial the socket; if nothing answers, remove the socket file and start `os.Executable() server` detached (`Setsid`, stdin `/dev/null`, output appended to `paths.ServerLog()`), then retry for up to 3 s. On `welcome` with a different version, send `restart`, wait for the socket to go, start the new server, reconnect once. Holders are never touched.
  - `type Conn struct` with `Send(protocol.Message) error` and `Messages() <-chan protocol.Message`.
  - `cmd/inout/main.go`: no args → the app (Task 9); `server` → `server.Run`; `hold` → `holder.Run`; `version`; `keys` → Task 10's key echo; `restart` → asks a running server to restart (for after `make install`).

- [ ] **Step 1: Write the failing tests** (built test binary via `INOUT_BIN`)
  - no server → `Connect` starts one and gets `welcome`.
  - stale socket file with no listener → same.
  - server reporting another version → it's replaced, and a tab running `sleep 30` before the swap has the same pid after it.
- [ ] **Step 2: Run to fail** - `go test ./internal/client/...`
- [ ] **Step 3: Implement**
- [ ] **Step 4: Run to pass**
- [ ] **Step 5: Commit** - `git commit -m "Start the server when needed and swap it for a new build without stopping any tab"`

---

### Task 9: The app: tab bar, screen, keys, the key popup and vim mode

**Files:**
- Create: `internal/app/model.go`, `internal/app/tabbar.go`, `internal/app/screen.go`, `internal/app/strip.go`, `internal/app/popup.go`, `internal/keys/keys.go`, `internal/keys/nav.go`, `internal/theme/theme.go`
- Test: `internal/app/model_test.go`, `internal/keys/keys_test.go`, `internal/keys/nav_test.go`

**Interfaces:**
- Consumes: `client.Conn` (Task 8) behind `type Server interface { Send(protocol.Message) error; Messages() <-chan protocol.Message }` so tests use a fake; `layout.TabArea` (Task 7).
- Produces:
  - `keys.Action` names: `new-tab`, `new-claude-tab`, `next-tab`, `prev-tab`, `move-tab-earlier`, `move-tab-later`, `go-to-tab-1` … `go-to-tab-9`, `close-tab`, `rename-tab`, `copy-mode`, `tab-bar`, `palette`, `rail`, `zoom`, `detach`, `quit-all`. Each action has a label ("New Claude tab") used by the popup and the palette.
  - Direct keys (the floatterm's): `ctrl+t` new-tab, `ctrl+shift+n` next-tab, `ctrl+shift+p` prev-tab, `ctrl+alt+left` / `ctrl+alt+up` move-tab-earlier, `ctrl+alt+right` / `ctrl+alt+down` move-tab-later, `ctrl+x` copy-mode, `ctrl+shift+b` tab-bar, `ctrl+alt+p` palette.
  - Prefix (`settings.Prefix`, default `ctrl+space`) then: `t` new-tab, `c` new-claude-tab, `n` next-tab, `p` prev-tab, `1`-`9` go-to-tab, `<` / `>` move, `x` close-tab, `r` rename-tab, `[` copy-mode, `b` tab-bar, `:` and `/` palette, `R` rail, `z` zoom, `d` detach, `Q` quit-all, and the prefix again sends the prefix key to the tab. Any other key closes the popup and does nothing. (`g` is kept free for stage 2's "go to what needs me".)
  - `settings.Keys` overrides any action's direct key (`"next-tab": "ctrl+]"`). `func keys.Resolve(s settings.Settings) Keymap`, `func (Keymap) Direct(k string) (Action, bool)`, `func (Keymap) AfterPrefix(k string) (Action, bool)`, `func (Keymap) Popup() []PopupGroup` (`{Title, Items []PopupItem{Key, Label}}`, groups Tabs, Claude, View, in the order above).
  - Key popup: after the prefix, if no second key arrives within `KeyPopup.DelayMs`, a bordered popup of the next keys (grouped, from `Popup()`) draws over the tab's screen in `KeyPopup.Corner`, 1 cell in from the edges. Nothing behind it is dimmed and the tab's screen keeps updating. A key pressed before the delay acts without the popup ever drawing. The bottom strip only ever shows the short hint ("ctrl+space commands", the direct keys) and mode names.
  - `keys.Nav`: one way of moving that every list and mode uses (tab bar mode, the palette, copy mode, confirmations, and later popups). `type Move int` with `Up`, `Down`, `Left`, `Right`, `Top`, `Bottom`, `HalfPageUp`, `HalfPageDown`, `WordNext`, `WordPrev`, `LineStart`, `LineEnd`, `Search`, `SearchNext`, `SearchPrev`, `Accept`, `Cancel`, `Command`. `func NewNav(vim bool) *Nav`, `func (*Nav) Feed(k string) (m Move, count int, ok bool)`. Always: arrows, `pgup`/`pgdown`, `home`/`end`, `enter` Accept, `esc` Cancel, `ctrl+n`/`ctrl+p` Down/Up. Vim on adds `h/j/k/l`, `gg` (two keys, so `Feed("g")` returns `ok=false` and waits) / `G`, `ctrl+u`/`ctrl+d`, `w`/`b`, `0`/`$`, `/`, `n`/`N`, `:` Command, and counts (`3j` gives Down with count 3). Vim off: those letters are not moves, so they can be typed into a filter.
  - Keys typed while a tab's screen has focus always go to the tab's program, vim mode or not. `Nav` only applies inside InOut's own lists and modes.
  - Tab bar mode (`ctrl+shift+b` or prefix `b`): moves through `Nav` (so `j`/`k` with vim on, arrows always), `Enter` opens it, `x` closes (asks "Close <name>? y/n" first when something is running), `r` renames, `K`/`J` move it, `1`-`9` open, `Esc` back to the tab. The strip lists these while in the mode.
  - `theme.Theme` holds every colour and border as named tokens (`Accent`, `Muted`, `Text`, `Surface`, `Selected`, `Border`); every view takes styles from it. Placeholder values from the test app until Task 14.
  - Layout: tab bar 26 columns plus a 2-column border on the left when the window is at least 60 columns wide; tab area per `layout.TabArea`; one strip row at the bottom.
  - Each tab in the bar is two lines: `<number>  <name>`, then the folder (`~` for `$HOME`, shortened from the left to fit) and `running` / `idle` for a shell. The bar scrolls to keep the selection in view.
  - Empty state (no tabs): the tab area says "No tabs. Ctrl+t for a new tab, or <prefix> c for Claude."
  - Closing a tab with a running program asks first, as above. `detach` quits the app and leaves everything running. `quit-all` asks "Close every tab and stop InOut? y/n", then sends `shutdown`.
  - Request kitty keyboard reporting from the host terminal (`View.KeyboardEnhancements` with disambiguation on) so Ctrl+Shift and Shift+Enter arrive distinct.

- [ ] **Step 1: Write the failing tests**
  - `TestResolveDefaultsAndOverride`; `TestPrefixPrefixSendsPrefix`; `TestStripOrder`.
  - `TestNavAlwaysKeys` (arrows, enter, esc, vim off and on); `TestNavVimKeys` (`gg`, `G`, `3j`, `ctrl+d`); `TestNavVimOffLettersAreNotMoves`; `TestPopupGroups`.
  - Key popup: prefix then a pause past the delay draws the popup in the configured corner with the tab's screen undimmed around it; prefix then `t` inside the delay sends `new` and never draws it; each of the four corners places it inside the tab area.
  - With vim on, `j` typed while the tab has focus is sent to the tab as `key`, not treated as a move.
  - Model with a fake server: `ctrl+t` sends `new`; `ctrl+shift+n` sends `focus` for the next tab; a plain key sends `key` to the focused tab; Shift+Enter is sent as `key` with Shift, not intercepted.
  - Prefix then `x` on a tab whose `running` is true shows the confirmation; `n` cancels, `y` sends `close`.
  - Review Focus 3: a `tabs` message without the focused tab refocuses the neighbour; an empty list renders the empty-state text.
  - `View` at 40×8 and 20×4 doesn't panic, has no tab bar, and every line fits the width.
  - `screen` messages update only the rows given; `full` replaces all.
- [ ] **Step 2: Run to fail** - `go test ./internal/app/... ./internal/keys/...`
- [ ] **Step 3: Implement**
- [ ] **Step 4: Run to pass**
- [ ] **Step 5: Commit** - `git commit -m "Add the app: tab bar, tab screen, direct keys, the key popup and vim mode"`

---

### Task 10: Scrollback, copy mode and the key echo

**Files:**
- Create: `internal/app/scroll.go`, `internal/app/copymode.go`, `internal/app/keyecho.go`
- Test: `internal/app/scroll_test.go`, `internal/app/copymode_test.go`

**Interfaces:**
- Consumes: `history` messages and `wantsWheel` on `screen` (Tasks 5 and 7).
- Produces:
  - Wheel: if the focused tab's last `screen` said `wantsWheel`, send `wheel`; else scroll the app's own view 3 lines per notch, fetching lines with `history` (at most 2 screens of history held in memory). The strip shows "↑ 42 lines back · any key returns". Any key returns to the live screen and is still sent to the tab.
  - Copy mode (`ctrl+x` or prefix `[`): the view freezes where it is; the cursor moves through `keys.Nav` (arrows always; `h/j/k/l`, `w/b`, `0/$`, `gg/G`, `Ctrl+u/Ctrl+d` with vim on); `v` starts a selection, `V` a line selection; `y` copies and leaves copy mode; `/` searches back through history (plain text), `n`/`N` next and previous; `q` or `Esc` leaves. A mouse drag also selects, and releasing copies. The strip lists the keys.
  - Copying joins rows whose `Wrapped` is true into one line and trims trailing spaces, then writes to the clipboard with `pbcopy`. The strip says "Copied 3 lines".
  - Relative line numbers (A, 3 December): a gutter down the left of the terminal area only, numbering the tab's rows (never the tab bar, strip or popups), in every kind of tab and in the floating terminal later. The cursor's row shows its absolute line number, the others their distance from it, as vim's `relativenumber`. Setting `lineNumbers`: `"copy"` (default: shown in copy mode and while scrolled back), `"always"`, `"off"`. While shown, the gutter's width comes out of the tab's columns, so the `show` size sent to the server shrinks to match and the program redraws (no overlap). Add the field to `settings.Settings` with validation.
  - Copy mode selections with counts, vim on: `v` (characters), `V` (lines), `Ctrl+v` (a block), `o` swaps the ends, `y` copies the selection, `yy` the line, `y$` to line end, `yiw` the word, `yip` the paragraph (rows between blank lines); moves `w`/`b`/`e`, `f`/`t`/`F`/`T` + a character, `{`/`}`, `H`/`M`/`L`, `gg`/`G`, and a count before any move (`5k`, `12j`, `3w`). Vim off: Shift+arrows extend a selection, Enter copies it, and the mouse drag works in both.
  - `inout keys`: a small Bubble Tea program that prints each key it receives by name (`shift+enter`, `ctrl+shift+n`) until `ctrl+c` twice, so key problems in a terminal can be checked without guessing.

- [ ] **Step 1: Write the failing tests** - wheel with `wantsWheel` sends `wheel`; the gutter shows relative numbers with the cursor row absolute, appears in copy mode and while scrolled back with `"copy"`, always with `"always"`, never with `"off"`, and narrows the `show` size by its width while shown; `5k` then `V` then `2j` then `y` copies 3 whole lines; `Ctrl+v` block copy takes the same columns from each row; `yiw` copies the word under the cursor; vim off, Shift+Right 3 times then Enter copies 3 characters; without it requests `history` and shows the "lines back" text; a key after scrolling returns to live and is still sent; a copy-mode selection over a wrapped line yields one line; `y` calls the clipboard writer (inject a `func(string) error`); search finds a line 500 rows back.
- [ ] **Step 2: Run to fail** - `go test ./internal/app/...`
- [ ] **Step 3: Implement**
- [ ] **Step 4: Run to pass**
- [ ] **Step 5: Try it by hand in Warp** - `make build`, run `./inout`, and check against the test app's failures: Shift+Enter makes a new line in Claude; Claude gets Ctrl+Shift combos; the wheel scrolls back after a long Claude answer; `inout keys` names Shift+Enter correctly. Then, with a Claude mid-answer, run `make install && inout restart`: the answer carries on and the screen comes back. If the wheel still does nothing, use `inout keys` and the server log to see whether wheel events reach the app before changing code.
- [ ] **Step 6: Commit** - `git commit -m "Scroll back, select and copy, and add inout keys for checking key handling"`

---

### Task 11: The command palette

**Files:**
- Create: `internal/app/palette.go`, `internal/app/dim.go`
- Test: `internal/app/palette_test.go`

**Interfaces:**
- Consumes: `keys.Nav` and the action labels (Task 9), the tab list the app already holds.
- Produces:
  - `palette` action (`ctrl+alt+p`, prefix `:` or `/`) opens a centred box over the tab area (at most 100 columns wide and 70% of the height). The first line is the query, with `❯` as its prompt, or `:` when opened with `:` in vim mode.
  - Two sections, in this order: open tabs (emoji, name, project on the right), then every action (label, its key on the right, as the user's keymap has it). Results are fuzzy matched on the query and the best match is highlighted. `tab` jumps to the next section.
  - Moving is `keys.Nav` with letters always going into the query: in the palette only the always-keys and `ctrl+j`/`ctrl+k` move, whatever the vim setting. `enter` opens the tab or runs the action, `esc` closes.
  - In `:` form, text after an action's name is its argument: `:rename holder ring` renames the current tab.
  - `dim.go`: `func Dim(view string, amount float64) string` lowers the brightness of every foreground and background colour in a rendered view (plain cells become the muted colour). The palette draws over `Dim(screen, 0.3)`. Later stages use it for offer popups, confirmations and Asks; the key popup and toasts never use it.
  - The space on the palette's right is left for stage 3's peek; in stage 1 the palette is a single column.

- [ ] **Step 1: Write the failing tests** - `TestPaletteListsTabsThenActions`; `TestPaletteFuzzyMatch` (`kit` puts "Kitty key encoding" first); `TestPaletteEnterRunsAction` (fake server gets `new` for "New tab"); `TestPaletteRenameArgument`; `TestPaletteLettersGoToQuery` (with vim on, `j` adds to the query); `TestDimLowersColours` (a red foreground becomes darker, text unchanged); `View` with the palette open at 40×8 fits the width.
- [ ] **Step 2: Run to fail** - `go test ./internal/app/...`
- [ ] **Step 3: Implement**
- [ ] **Step 4: Run to pass**
- [ ] **Step 5: Commit** - `git commit -m "Add the command palette over tabs and actions"`

---

### Task 12: Rail mode, zoom and a colour per project

**Files:**
- Create: `internal/app/rail.go`, `internal/projects/projects.go`
- Modify: `internal/app/tabbar.go`, `internal/app/model.go`, `internal/server/tabs.go` (sets `TabRecord.Project`)
- Test: `internal/app/rail_test.go`, `internal/projects/projects_test.go`

**Interfaces:**
- Consumes: `TabRecord.Project` (Task 2), `theme.Theme` (Task 9), the `tabs` message (Task 5; add `project` and `colour` to each tab in it).
- Produces:
  - `func projects.Root(dir string) string`: the git root of `dir`, the main checkout's root for a worktree (`git rev-parse --path-format=absolute --git-common-dir`, minus `/.git`), or `dir` outside git.
  - `type Colours struct` saved at `<state dir>/projects.json` (`{"<root>": "#7dcfff"}`). `func (*Colours) For(root string) string` returns the saved colour or picks the first unused colour from `theme.ProjectColours` (a list of 8, none equal to a state colour), saves it, and returns it. A colour once picked never changes on its own; if all 8 are used, colours repeat in order.
  - The server sets `Project` when a tab starts and whenever its working folder changes, and sends each tab's colour in `tabs`.
  - In the tab bar each tab row has a 2-column left edge in its project's colour. The terminal's border and its title label use the active tab's project colour.
  - `rail` action (prefix `R`): the tab bar becomes 4 columns: one symbol per tab (`›` shell, `✎` editor, `✳` Claude for now; stage 2 swaps in state symbols), the active one highlighted, a thin rule in the project colour between projects. The bar switches to rail on its own below 100 columns and back above it unless the user chose rail.
  - `zoom` action (prefix `z`): only the tab's screen and the strip show. Pressing it again brings back whichever bar was showing.
  - Both change the tab area, so they resize the tab (same path as a window resize).

- [ ] **Step 1: Write the failing tests** - `TestRootPlainDir`, `TestRootWorktree` (make a repo and a worktree in `t.TempDir()`), `TestColoursStableAndSaved`, `TestColoursSkipUsed`; rail view at 120×30 is 4 columns wide and shows one symbol per tab; zoom leaves no bar; toggling zoom twice restores rail if rail was on; below 100 columns the bar is a rail; switching to rail sends a resize for the tab.
- [ ] **Step 2: Run to fail** - `go test ./internal/app/... ./internal/projects/...`
- [ ] **Step 3: Implement**
- [ ] **Step 4: Run to pass**
- [ ] **Step 5: Commit** - `git commit -m "Add rail mode, zoom and a colour per project"`

---

### Task 13: The floating terminal

A asked for this on 3 December: a key (`Ctrl+\`) that opens a floating terminal over the current tab for quick commands, one per tab, with its own row of tabs to switch between them, following the tab you're on. The canvas board "Floating terminal (Ctrl+\)" shows it.

**Files:**
- Create: `internal/app/float.go`
- Modify: `internal/server/tabs.go` (float tabs), `internal/protocol/protocol.go`, `internal/keys/keys.go`, `internal/app/model.go`, `internal/app/tabbar.go`
- Test: `internal/app/float_test.go`, `internal/server/tabs_test.go`

**Interfaces:**
- Consumes: `Tabs.New` (Task 6), the `show` message (Ruling D in the ledger: the client tells the server which tabs it shows and at what size), `Dim` is not used here.
- Produces:
  - `TabRecord.FloatOf string`: set on a floating terminal's record to the id of the tab it belongs to. A tab has at most one. Float tabs are kind `"shell"`, start in their owner's current working folder, are saved and restored like any tab, and close when their owner closes. `tabs` messages include them with `floatOf` set; the tab bar never lists them, and marks a tab that has one with `⌗`.
  - `new` gains `floatOf` (the server makes the owner's float, or returns the existing one's id).
  - Action `float` (direct `ctrl+\`, prefix `\`; label "Floating terminal"). Pressing it with no float showing: shows the current tab's float, creating it on first use. Pressing it while the float shows: hides it (its shell keeps running). The prefix then `ctrl+\` sends a real `ctrl+\` to whichever terminal has focus.
  - While shown: a box over the tab area, inset 8% from the left, right and top and 10% from the bottom, nothing dimmed behind. Its top row lists every float, one per owner (`⌗ <owner number> <owner name>`), the shown one highlighted; its bottom row shows `ctrl+\ hide`. Keys go to the float's program. `ctrl+shift+n` / `ctrl+shift+p` move between floats inside it (and the main tab underneath follows to that float's owner). Changing the main tab any other way while the float shows switches to the new tab's float, creating it if needed.
  - The app sends `show` with two entries while the float shows: the main tab at its size and the float at the box's inner size, focused on the float.

- [ ] **Step 1: Write the failing tests** - server: `new` with `floatOf` creates one float and a second call returns the same id; closing the owner closes its float; floats survive `Start` like any tab. App: `ctrl+\` with a fake server sends `new` with `floatOf`, then `show` with two entries; `ctrl+\` again hides it and sends `show` with one; `ctrl+shift+n` inside the float moves to the next owner's float and the main tab follows; the tab bar doesn't list floats and shows `⌗` on their owners; prefix then `ctrl+\` sends `key` ctrl+\ to the focused terminal; at 40×8 the float view fits.
- [ ] **Step 2: Run to fail** - `go test ./internal/app/... ./internal/server/...`
- [ ] **Step 3: Implement**
- [ ] **Step 4: Run to pass** - `go test -race ./...`
- [ ] **Step 5: Commit** - `git commit -m "Add a floating terminal per tab on Ctrl+\\"`

---

### Task 14: The look

Starts once A has finished editing the mockup at https://claude.ai/artifact/UdhShd3SY9D2d6bo4HipVV and it's been read back.

**Files:**
- Modify: `internal/theme/theme.go`, `internal/app/tabbar.go`, `internal/app/strip.go`
- Test: `internal/app/model_test.go` (golden views)

- [ ] **Step 1: Write golden-view tests** for the agreed mockup at 120×30 (tab bar with 4 tabs in two projects, one selected; the key popup in the bottom-right corner; the palette over a dimmed screen; rail mode; the floating terminal; copy mode strip), stored under `internal/app/testdata/`.
- [ ] **Step 2: Run to fail**
- [ ] **Step 3: Apply the agreed tokens and layout** (stage 1 parts only: what later stages add, such as states, groups and the summary box, waits for them)
- [ ] **Step 4: Run to pass** - `go test ./...`
- [ ] **Step 5: Commit** - `git commit -m "Apply InOut's look"`

---

### Task 15: README and build

**Files:**
- Create: `README.md`, `Makefile`

- [ ] **Step 1: Write the README** in A's shared-document voice: what InOut is (one sentence), install (`make install` copies to `~/.local/bin/inout`, then `inout restart`), the direct keys, the prefix and its keys, the key popup and its setting, vim mode (on by default, and how to turn it off), the palette, rail and zoom, the floating terminal, copy mode keys, where settings and state live, `inout keys`, and that the floatterm is the reference for what's coming.
- [ ] **Step 2: `Makefile`** targets `build` (with the version ldflag), `install`, `test` (`go test -race ./...`), `lint` (`go vet ./...`).
- [ ] **Step 3: Run `make test lint`** - Expected: PASS, no vet findings.
- [ ] **Step 4: Commit** - `git commit -m "Add the README and Makefile"`

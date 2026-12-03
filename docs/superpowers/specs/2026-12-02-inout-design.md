# InOut design

This document outlines InOut, a full-screen terminal app for working with Claude Code sessions. It replaces the floating terminal in A's nvim config (`~/.config/nvim/lua/floatterm`, called "the floatterm" below). The floatterm stays where it is and keeps working, but gets no new features once InOut is in use.

## Why

The floatterm has grown into about 15,000 lines of Lua, and most of that is managing Claude sessions rather than being a terminal. Living inside nvim now gets in the way of what A wants to change:

- It can't be made to look how A wants, because nvim draws the screen.
- The key bindings are nvim's first. Showing which keys can follow a key combo (like nvim's which-key panel) needs workarounds from inside a terminal buffer.
- It doesn't feel like a terminal app, and it has to be opened from inside nvim.
- Every tab is a child of one nvim process, so quitting nvim ends every session. `restore.lua` (about 1,100 lines) exists to bring them back.

A looked at herdr (https://herdr.dev/tui/), a Rust terminal app for coding agents, and liked how it looks. InOut takes its look as a reference, not its layout or its keys.

## Goals

- Everything the floatterm does today, apart from the nvim-only parts listed under "Dropped", before A switches over. The floatterm's README (`~/.config/nvim/README.md`, the floating terminal section) is the feature list to match.
- Built in stages, each usable on its own, so progress can be tried as it lands.
- Key bindings that work like the floatterm's, with a popup of next keys after a prefix key, and a vim mode built in from the start rather than added later.
- Sessions keep running when the app is closed or crashes.
- Looks good. The test app's look (rounded borders, a purple accent, a vertical tab bar) is a placeholder. The real design gets worked out with mockups before stage 1's look is built.

## Non-goals

- Supporting coding agents other than Claude Code. herdr detects 22; A only runs Claude.
- Splitting the screen into several terminals side by side before parity. The floatterm shows one terminal at a time; split panes (any two or more tabs tiled on screen, arranged by dragging tabs into place or with a key and a tab picker, like a tiling window manager) are on the roadmap for after A switches over. Stage 1 shouldn't rule them out: the app works out how big each tab is shown and tells the server, rather than the server assuming one full-size tab per window.
- Windows or Linux in the first version. A is on macOS. Nothing should rule Linux out later.
- Sharing it with other people. It's A's own tool.

## Anti-goals

- Becoming a copy of herdr, Fleet or Claude Code's own `claude agents` screen. Whatever InOut can't do better than those, it shouldn't spend effort on.
- Another layer owning the keys or the screen. That's the reason for leaving nvim, so no tmux or Zellij in between.

## Decided

These were decided by A on 2 December 2026.

| Decision | What |
| --- | --- |
| Own app, not built on herdr | herdr doesn't accept pull requests from outside its approved list, its plugins can't add their own screen areas or a strip of next keys, and its layout (spaces, tabs, split panes) is a different shape from the floatterm's. Copying it would mean replacing most of its screen anyway. |
| Go, with Charm's libraries | Bubble Tea v2 for the app, Lip Gloss for styling, `charmbracelet/x/vt` to emulate each tab's terminal. A tried a test app built on these (see "What the test app showed") and preferred it. |
| Same parity, built in stages | A switches once InOut does everything the floatterm does (less what's dropped). |
| nvim runs inside InOut | No flipping between nvim and InOut. Editors run as tabs inside it. A setting names the command used to view a file and the one used to edit it (e.g. `nvim -R` and `nvim`), so "open this file" opens a tab running that command. |
| Name | InOut (command `inout`), chosen over "floaty" because the app no longer floats over anything. |
| A holder per tab | Each tab's program runs in its own small process, so a new build or a server crash never stops a running Claude or command. The server, the app and later Claude workers restart around them. |
| One set of tabs for everything | It's effectively its own terminal, so one tab bar holds every tab from every project, grouped by project. Each tab's notes live under its git root (the main checkout for a worktree), where the floatterm already keeps them. New tabs open in the folder of the tab you're in. |
| Direct keys and a prefix | The floatterm's direct keys stay for everyday actions (new, next, previous, palette, notes). A prefix key opens the strip of next keys for every action, including the less common ones (rename, mark, put under, close). The prefix key itself is left to the builder, as long as it's one Claude and nvim don't need. |
| UI additions (3 December) | Everything on the UI ideas page (https://claude.ai/artifact/ASRuixBpRhsEcvaWFGCbzo) is in, placed by stage in `docs/roadmap.md`. The key popup sits in a corner, not the middle. Popups that need an answer dim the screen behind them; the key popup and toasts don't. |
| Vim mode, built in | InOut has to be easy for vim and non-vim users alike. Every list and mode moves through one shared set of keys: arrows, Enter and Esc always work, and vim mode adds `hjkl`, `gg`/`G`, `Ctrl+u`/`Ctrl+d`, `/`, `n`/`N` and `:` for the palette as a command line. My calls: vim mode is a setting, on by default, and keys typed into a tab always go to its program, so vim mode never takes a key from Claude or nvim. |
| A floating terminal per tab | A asked (3 December) for a key, `Ctrl+\`, that opens a floating terminal over the current tab for quick commands. Each tab has its own, started in that tab's folder the first time it's opened and kept until the tab closes. The floating terminal has its own row of tabs, one per tab that has one, so you can switch between them inside it, and when you change tab underneath, it switches to that tab's own. My calls: `Ctrl+\` again hides it (its shell keeps running); it covers about 80% of the tab area, centred, with nothing dimmed behind it because you often want to read the tab while typing; a program that needs a real `Ctrl+\` (nvim's terminal mode) gets it with the prefix then `Ctrl+\`. Each floating terminal is an ordinary holder-backed tab that the tab bar doesn't list, so it survives restarts like any other. |
| Relative line numbers and vim selection | A asked (3 December) to keep the floatterm's relative line numbers and to select and copy with vim keys. In copy mode, and while scrolled back, a gutter of relative line numbers shows down the left of the terminal itself, numbering the shell's lines (the tab bar, the key strip and the rest of InOut's screen never get numbers), so `5k` or `12j` goes where you can see. A setting shows the gutter all the time. Copy mode takes the usual vim moves and selections with counts: `v`, `V`, `Ctrl+v` (a block), `o` to swap ends, `y`, `yy`, `y$`, `yiw`, `yip`, `w`/`b`/`e`, `f`/`t`, `{`/`}`, `H`/`M`/`L`. Without vim mode the same things work with Shift+arrows and the mouse. |
| Vim editing in InOut's own inputs | Every text box InOut draws (the palette, renaming, later Asks and notes) can be edited with vim keys when vim mode is on: it opens in insert mode, `Esc` goes to normal mode, with the usual moves, `x`, `dw`, `ciw`, `u`, and so on. What happens in Claude's own prompt box is A's call (see Open Questions). |
| Command palette in stage 1 | A asked for a command palette. My call: stage 1 gets the palette over open tabs and every action (with each action's key beside it), so anything in the key popup can also be found by name. Closed sessions, transcript search and decisions join it in stage 3 as planned. |
| nvim-to-Claude links dropped | Sending a selection, the quickfix list or a test run from nvim to Claude, Claude seeing nvim's open file, its edits opening as diffs in nvim, and `<leader>ar`. Can come back later if missed. |

## Approaches considered

| Approach | What it would take | Why not |
| --- | --- | --- |
| Our own copy of herdr | Copy herdr (Apache 2.0) and change it | herdr changes daily, and we'd be changing exactly the parts they change most (screen and keys), so keeping up would mean constant conflicts |
| herdr unchanged, plus a companion program | Our features as herdr plugins and a background process over its socket API | No strip of next keys, no notes pane, and someone else owns the screen again |
| Rust with Ratatui | Same design in Rust, where the terminal emulation libraries are older and more proven | Charm's libraries make the look and the key hints easier, Go is easier for A to read, and the test app showed Charm's emulator is good enough |
| Native Mac app | Swift app on Ghostty's engine | A few times the work, leaves Warp, and a terminal-drawn look is enough for A |
| Zellij plugins or a dashboard beside tmux | Let Zellij or tmux own the terminals | Someone else owns the keys and the screen |
| **Our own Go app (chosen)** | New app, borrowing ideas and the look from herdr | Most work up front: keeping sessions alive, scrollback, selection and restore all have to be built |

## How it fits together

One binary, `inout`, that runs in four ways. They're separate processes so each can be restarted on its own: A decided a new build must not interrupt a Claude that's mid-task.

- **A holder per tab** (`inout hold`, started by the server). A tiny process that runs the tab's program in a pseudo-terminal and keeps its last 8 MB of output. It listens on its own socket and takes one connection from the server at a time: on connect it sends the output it's kept, then streams new output, and it passes keys and size changes to the program. When the program exits it records the exit code and stops. Holders know nothing about tabs, screens or Claude, so they rarely change, and they keep running whatever happens to the server or the app.
- **The server** (`inout server`, started automatically). Owns everything else about the tabs: an `x/vt` emulator per tab holding its screen and scrollback (rebuilt from the holder's kept output whenever the server starts), the tab records (name, emoji, parent, mark, notes id, Claude's state, what it's offered you), saving them, and serving app windows. It can restart at any time, for a new build or after a crash, and reconnects to every holder.
- **The app** (`inout` with no arguments). The full-screen Bubble Tea program A looks at. It connects to the server, draws the tab bar, the active tab's terminal, the notes pane, the palette and the key strip, and sends keys, pastes and mouse events to the server for the active tab. Several can attach at once (two Warp windows, say).
- **The commands** (`inout look`, `inout offer`, `inout tab`, `inout goto`, `inout notes-path`, `inout hook`). What Claude and the Claude Code hooks run. Each talks to the server and exits. Each tab's processes get `INOUT_TAB_ID` and `INOUT_SOCKET` in their environment, the way floatterm tabs get `FLOATTERM_TAB_ID` and `NVIM`.

Claude features added in later stages that run on their own (the small Claude that writes each session's notes, Asks' bookkeeping) are separate worker processes the server starts and can restart, not part of the server.

The server and the app and commands talk over a Unix socket (`~/.config/inout/inout.sock`) with one JSON message per line. My call; a builder can pick a different format if it's simpler.

How the app gets each tab's screen from the server is left to the builder. The simplest thing that works is the server sending the active tab's rendered lines on each change, with only the lines that changed sent after the first. A large Claude answer streaming in has to stay smooth.

### After an upgrade or a crash

A new build replaces the server and the app. The holders keep running, so every program carries on, a Claude mid-task included. The new server reconnects to each holder and replays its kept output into a fresh emulator to rebuild the screen. The server also saves each tab's terminal modes (the kitty keyboard flags, mouse reporting, alternate screen) with its record and sets them before replaying, so a mode set long ago still holds. Scrollback older than the holder's 8 MB is lost when the server restarts. A holder started by an older build keeps running with its old code until its tab closes, so the holder's own protocol carries a version and changes rarely.

### After the Mac restarts

Holders stop too. The server saves the tab records as they change, and on start it reopens any tab whose holder is gone. Claude tabs resume their conversation (`claude --resume <session id>`) in their folder, and shell tabs come back as fresh shells in their folder, with nothing re-run. No locks between several nvims are needed, because there's one server. Restore is built in stage 1.

### Several windows

My calls:
- Each attached window has its own active tab.
- A tab is sized to whichever window last sent it a key or was resized. Another window showing the same tab at a different size sees it cropped or padded until it's used.
- "Opening InOut goes to the tab that needs you" applies to each window as it opens.

### When no window is open

My call: the server sends a macOS notification when a Claude tab starts needing you, finishes or fails, whether or not a window is open. Clicking it does nothing special for now.

## Carrying over from the floatterm

My calls, so A's notes and habits keep working on day one:

- **Same files.** InOut reads and writes the notes the floatterm keeps (`<folder>/.nvim/fterm/notes/`), the decisions mod's files (`~/.claude/decisions/`) and Claude Code's transcripts (`~/.claude/projects/`), in the same formats. Notes and closed sessions carry over, and the two can run side by side while InOut catches up.
- **Same Claude hooks.** One hook command (`inout hook`) for the same events the floatterm listens to (SessionStart, UserPromptSubmit, Notification, PostToolUse, Stop, SessionEnd). It does nothing outside an InOut tab, prints the same SessionStart note telling Claude it can flag its tab, and never holds Claude up. The floatterm's hook stays installed alongside it, and each ignores the other's tabs.
- **Same commands for Claude, new names.** `inout look`, `inout offer`, `inout tab new`, `inout goto` take the same arguments as `bin/floatterm-look`, `-offer`, `-tab` and `-goto`. The floatterm scripts forward to `inout` when they find themselves in an InOut tab, so the existing floatterm skill keeps working until it's copied into an InOut skill.
- **An MCP server for Claude, on top of the commands.** A asked (3 December) that Claude sessions get at least what the floatterm gives them today, and drive InOut well through MCP. `inout mcp` is a stdio MCP server, registered once in Claude Code's user config (`claude mcp add inout -- inout mcp`). It finds its tab from `INOUT_TAB_ID`, and outside an InOut tab every tool says so rather than failing. It gives Claude tools rather than shell commands it has to remember. My first list:

| Tool | What it does |
| --- | --- |
| `whoami` | This tab's id, name, project, parent tab and state |
| `list_tabs` | Every tab with its project, parent, state and how long since it last did anything |
| `flag` | Lights this tab up purple with a short line (what `inout look` does) |
| `offer_file` | Offers a file (and line) to A with view, edit, copy path, don't open |
| `new_tab` | Opens a Claude, shell or command tab in a folder, with a first prompt for Claude. Takes an optional `group`: a name Claude picks; InOut makes the group if it doesn't exist yet, or adds the tab to it if it does |
| `goto_tab` | Switches A's window to a tab |
| `update_tab` | Changes a tab's name, group or position (this tab, or one this session opened) |
| `close_tab` | Closes a tab this session opened (never one it didn't) |
| `read_tab` | The last lines of a tab's screen and scrollback as plain text |
| `send_to_tab` | Types text into another tab (for example, runs the tests in a shell tab and reads the result back with `read_tab`) |
| `notes_path` | Where this tab's notes file lives |

The commands stay for the hooks and scripts. Which tabs `read_tab` and `send_to_tab` may touch is A's call (see Open Questions). Which Go MCP library to use is left to the builder.
- **Claude keeps its own tabs tidy.** A asked (3 December) that agents organise themselves in InOut, in a way that feels natural and isn't hectic. The MCP server's instructions tell Claude how, so every session behaves the same without A setting it up:
  - Claude runs its own commands inside itself, as it does today. It opens a tab only for something that needs A, such as a command waiting for a password or a login, and then offers A the tab ("I've opened tab 7 for the login, want to go there?") rather than switching to it.
  - It puts related tabs in a group it names (`new_tab` with `group`, or `update_tab` to move one in later). Using an existing group's name joins it, so several sessions on the same piece of work end up together.
  - It names its tab from what it's working on in a few words, and renames it only when the work changes, not every turn.
  - It closes tabs it opened once they're done and nothing in them needs A.
  - It never changes or closes a tab it didn't open, never rearranges what A arranged, and never switches A's window unless A asked to be taken somewhere.
  - Project colours come from InOut, not from Claude.
- **Running alongside the floatterm.** InOut reads the floatterm's saved tab sets (`~/.local/share/nvim/floatterm-tabs/`) and shows any session listed there as "open in the floatterm" rather than offering to reopen it, so two Claudes don't end up in one conversation. It isn't watertight: a session the floatterm opened since its last save slips through. While both tools run, both will rewrite a shared session's summary file, which is accepted until A switches over. Asks history (`~/.local/share/nvim/floatterm-asks.json`) is read once on first start. Saved tab sets aren't carried over.
- **Same settings, new file.** `~/.config/inout/settings.json` with the floatterm's settings that still apply (marks, Asks' hours, Claude notes model, tab icons and so on) plus the view and edit commands.

## What the test app showed

A throwaway Go app (one tab bar down the left, Claude running inside `x/vt`) was tried in Warp on 2 December 2026.

| Worked | Broke |
| --- | --- |
| Pasting several lines | Shift+Enter arrived as Enter |
| Resizing the window | Ctrl+Shift+n arrived as Ctrl+n (Shift lost) |
| nvim in a tab, colours and cursor included | Scrolling back with the mouse wheel did nothing |
| Claude's spinner, prompts and redraws (no complaints) | |

Why Shift goes missing: programs can ask the terminal to send keys in a newer format that includes every modifier (the "kitty keyboard protocol"). Claude asks for it. `x/vt` only sends the older format, which has no way to say "Shift+Enter" (its source has a TODO for this). Stage 1 fixes this on our side: when the program in a tab has asked for the newer format, InOut encodes the key itself rather than letting `x/vt` do it.

Scrolling back hasn't been looked into. It's either Claude redrawing in place so its lines never reach the emulator's scrollback, or the wheel not reaching the app. Stage 1 owns it either way, because scrollback and selecting text are InOut's job.

## Stages

Each stage ends with something A can use. The parity list (below) says which stage each floatterm feature lands in, and `docs/roadmap.md` has the full list per stage, including what's been added since the floatterm.

1. **A terminal worth living in.** Holders, server, app and socket. Tabs that keep running through closing the app, a new build or a server crash, and come back after a Mac restart. Keys reach programs correctly (Shift+Enter, Ctrl+Shift combos). Scrollback with the wheel, and a copy mode for selecting and copying text (the floatterm's `Ctrl+x`). The vertical tab bar, the key popup after the prefix, new / next / previous / go to / move / close / rename tab. Vim mode, the command palette over tabs and actions, the floating terminal per tab (`Ctrl+\`), a colour per project, rail mode and zoom. Settings file. The real look, worked out with mockups first.
2. **Claude-aware.** `inout hook` and Claude's state per tab (needs you, working, done), the notification when one starts waiting, opening InOut goes to the tab that needs you. `inout look` (purple flag), `inout offer` (pop-up with view, edit, copy path, don't open) and Found, `inout tab new`, `inout goto`, and `inout mcp` with the tools above. Emoji per tab. Live Claude rows, going to what needs you, toasts, jumping between your own messages, motion, and dimming behind popups.
3. **Finding your way around.** Parent and child tabs, group headings and folding, the suggested parent from a `.superpowers/` folder. Marks. The palette over open tabs, actions, closed sessions (with search through transcripts) and decisions, plus decisions counts on tabs. Peek at a tab without switching.
4. **Notes and Asks.** The notes pane per tab, Claude's record of each session written by a small Claude after each turn, the Workstreams section, adding to notes from a selection, the notes picker. Asks with their answer cards, follow-ups and closing after a set time.
5. **Parity.** The overview of every Claude tab, the settings page, and anything from the parity list still missing. A switches over at the end of this stage.

## Parity list

| Floatterm feature | Stage |
| --- | --- |
| Tabs, new / next / previous / move / close / rename, numbers | 1 |
| Vertical tab bar, two lines per tab, scrolling when full | 1 (state line in 2) |
| Strip of next keys (replaces `<leader>o` in which-key and the bar's popup of keys) | 1 |
| Copy mode, scrollback, copy to clipboard with wrapped lines joined | 1 |
| Settings file | 1 (settings page in 5) |
| Claude state from hooks, needs-you notification, open to the tab that needs you | 2 |
| `floatterm-look`, `-offer`, `-tab`, `-goto`, Found | 2 |
| Emoji per tab, never two the same | 2 |
| Parent and child tabs, group headings, folding, suggested parents | 3 |
| Marks | 3 |
| Palette: tabs, actions, closed sessions, transcript search, decisions filter and preview | 3 |
| Decisions counts on tabs | 3 |
| Notes pane, Claude's record per session, notes picker, adding to notes | 4 |
| Asks | 4 |
| Restore after restart | 1 |
| Overview of every Claude tab (`<leader>aa`) | 5 |
| Settings page | 5 |

### Dropped

These exist because the floatterm sits inside nvim, and A decided there's no flipping between nvim and InOut. My call on the exact list:

- Docking to an edge, the 20% strip, the floating box on a 3×3 grid, the split beside the code, and `Ctrl+\` to show or hide the floatterm itself. (InOut's own floating terminal reuses `Ctrl+\`; see Decided.)
- Adding a selection from a code window to notes with its `path:12-30`. (Adding from a selection in a tab stays.)
- The one-line "Ctrl+x then `<leader>o`" hint around the float.
- The tab bar along the top (the bar is down the left only), and the bookmark in the top-right corner (`<leader>ab`).
- The "Claude's summary" placement setting: the summary always shows in its box under the tab bar, and in the notes pane once stage 4 lands.
- nvim keys that open things in floatterm tabs (lazygit on `<leader>gg`, test runs). In InOut, lazygit and tests just run in a tab.
- The links between nvim and Claude in `lua/agent` (see Decided).
- Saved tab sets per folder and the picker over them: there's one set of tabs.

## Left to the builder

- How the app and server send screens to each other, as long as streaming stays smooth.
- Package layout inside the repo.
- How copy mode selects (keyboard, mouse drag, or both), matching the floatterm's keys where they make sense.
- Testing approach, as long as each stage's behaviour is tested.

## Open Questions

- The look, worked out with mockups at the start of stage 1.
- Where the context window figure for live Claude rows comes from (stage 2).
- Vim editing in Claude's prompt box: use Claude Code's own vim mode, or have InOut draw its own editor over it.

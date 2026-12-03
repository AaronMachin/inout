# InOut roadmap

This document lists what InOut will do and in which stage, from the first usable terminal through to A switching over from the floatterm and what comes after. The design (`docs/superpowers/specs/2026-12-02-inout-design.md`) says why and how; this is the order. Each stage ends with something A can use day to day.

The look for every stage is mocked up on the canvas at https://claude.ai/artifact/UdhShd3SY9D2d6bo4HipVV.

Items marked *(new)* weren't in the floatterm. They were added on 3 December 2026, from the UI ideas page (https://claude.ai/artifact/ASRuixBpRhsEcvaWFGCbzo).

## Stage 1: A terminal worth living in

Plan: `docs/superpowers/plans/2026-12-02-stage-1-terminal.md`.

- Holder per tab, server, app and socket. Tabs keep running through closing the app, a new build or a server crash, and come back after a Mac restart.
- Keys reach programs correctly (Shift+Enter, Ctrl+Shift combos).
- Scrollback with the wheel, copy mode, copying with wrapped lines joined.
- The vertical tab bar. New, next, previous, go to, move, close and rename tab.
- Direct keys plus a prefix key. *(new)* After the prefix, a key popup appears in a corner if you pause, with nothing dimmed behind it.
- *(new)* Vim mode, on by default. Every list and mode (tab bar, palette, copy mode, popups) moves the same way: arrows, Enter and Esc always work, and with vim mode on `hjkl`, `gg`/`G`, `Ctrl+u`/`Ctrl+d`, `/` and `n`/`N` work too, with `:` opening the palette as a command line. Keys typed into a tab always go to its program, so vim mode never takes a key from Claude or nvim.
- Relative line numbers down the left of the terminal, numbering the shell's lines and nothing else on screen, in copy mode and while scrolled back (a setting shows them always), and copy mode with the usual vim selections and counts (`v`, `V`, `Ctrl+v`, `yy`, `yiw`, `5k`).
- *(new)* Vim editing in every text box InOut draws (the palette, renaming).
- *(new)* A command palette over open tabs and every action, with each action's key shown beside it. Closed sessions, transcript search and decisions join it in stage 3.
- *(new)* A colour per project. Tabs in the same git root share a colour, kept once picked, shown on the tab's edge in the bar and on the terminal's border.
- *(new)* A floating terminal per tab on `Ctrl+\` for quick commands. It opens in the tab's folder, has its own row of tabs to switch between the other tabs' floating terminals, and follows you when you change tab.
- *(new)* Rail mode (the tab bar shrinks to a column of state symbols) and zoom (only the terminal shows).
- Settings file. The real look, from the canvas.

## Stage 2: Claude-aware

- `inout hook` and Claude's state per tab (needs you, working, done). The notification when one starts waiting, and opening InOut on the tab that needs you.
- `inout look`, `inout offer` (pop-up with view, edit, copy path, don't open) and Found. `inout tab new`, `inout goto`. Emoji per tab.
- *(new)* `inout mcp`: an MCP server so Claude in a tab can see which tab it is, list tabs, flag itself, offer files, open and switch tabs, rename itself, read another tab's screen and type into it, and find its notes. Each tab's program already knows its tab from `INOUT_TAB_ID` from stage 1.
- *(new)* Claude keeps its own tabs tidy, through what `inout mcp` tells it. It runs its own commands inside itself and opens a tab only for something that needs you (a login, a password prompt), offering you the tab rather than switching. `new_tab` takes a group name (made if new, joined if it exists) and `update_tab` changes a tab's name, group or position. It names its tab from its work and renames only when that changes, closes what it opened when done, and never touches tabs it didn't open.
- *(new)* Live Claude rows in the tab bar: how long it's been working, the last thing it did, and how full its context window is. (Where the context figure comes from needs checking first.)
- *(new)* "Go to what needs me" (`Ctrl+Shift+g`, or the prefix then `g`): jumps to the tab that's been waiting longest. The strip shows how many are waiting.
- *(new)* Toasts: a tab you're not on that asks something or finishes shows a small card in the top right for a few seconds, with a key to go there. Nothing dims.
- *(new)* Jump between your own messages in a Claude tab's scrollback (`[` and `]`), with a mark at each one. Positions are recorded when Claude's "you sent a prompt" hook fires.
- *(new)* Motion, kept small: the tab bar slides into rail mode, popups ease in, a tab that just finished brightens once. Off when reduce motion is set.
- Dimming behind popups that need an answer (the palette, offer, confirmations, later Asks). Never behind the key popup or toasts.

## Stage 3: Finding your way around

- Parent and child tabs, group headings and folding, the suggested parent from a `.superpowers/` folder. Marks.
- *(new)* Groups named by Claude (from `new_tab` and `update_tab`) show as headings in the tab bar and fold like any group. Until then a group shows as a label on its tabs.
- The palette gains closed sessions (with search through transcripts) and decisions, plus decisions counts on tabs.
- *(new)* Peek: the highlighted tab's last lines in the palette's right-hand side, and on hovering a tab in the bar.

## Stage 4: Notes and Asks

- The notes pane per tab, Claude's record of each session written by a small Claude after each turn, the Workstreams section, adding to notes from a selection, the notes picker.
- Asks with their answer cards, follow-ups and closing after a set time.

## Stage 5: Parity

- The overview of every Claude tab, the settings page, and anything from the parity list still missing.
- A switches over at the end of this stage. The floatterm stays but gets no new features.

## After switching over

- *(new)* Split panes, like a tiling window manager. Any two or more existing tabs can share the screen. Drag a tab from the tab bar onto the screen and drop it on the half or edge you want (the drop area lights up), or press the prefix then `s`, pick a tab from a list like the palette, and choose a side with `h`/`j`/`k`/`l` or the arrows. Move between panes with the prefix then `h`/`j`/`k`/`l`. Resize is a mode, like Regolith's: the prefix then a key still to pick starts it (`r` is rename tab today), `h`/`j`/`k`/`l` (or the arrows) grow and shrink the focused pane a step at a time, the strip shows those keys while it's on, and `esc` or `enter` ends it. Also swap two panes, and zoom one to the full screen and back. Taking a tab out of the layout leaves it running as a normal tab. Each pane is just a tab, so the tab bar shows which tabs are in the layout on screen.
- *(new)* A home screen for a new window or after the last tab closes: recent sessions to resume, what's in Asks, open decisions per project, and the most used keys.
- *(new)* InOut Term is highly pluggable: plugins can add their own panes, tab-bar rows, palette entries, keys, popups and Claude tools (through `inout mcp`), and react to tab and Claude events, without changing InOut itself. Built-in features that could be plugins (Asks, notes, the message board) are written against the same plugin interface where it's ready.
- *(new)* The decisions mod moves into InOut Term as its first plugin, and gets redesigned as part of the move. Until then the palette and tab counts in stage 3 read the mod's files as they are today.
- *(new)* A message board per project for Claude sessions, mainly for sessions talking to each other: one posts "changing UserResource's fields, hold off on its tests", and every other session in the project is told about it at its next turn without having to ask (through `inout hook`). A team of sessions working on one piece of work uses it as their channel. Sessions post, read and reply through `inout mcp`, and A can read it in InOut too.

## Open Questions

- Which tabs Claude may read and type into through `inout mcp`.

- Where the context window figure for live Claude rows comes from. Claude Code's status line gets it; whether a hook or the transcript does too needs checking before stage 2 is planned.

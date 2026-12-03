# InOut

InOut is a terminal app for Warp that keeps a set of tabs (shells, Claude Code, nvim) running in the background, so closing the window, installing a new build or a server crash doesn't stop what's running in them.

## Install

`make install` builds `bin/inout`, copies it to `~/.local/bin/inout` and runs `inout restart`, which swaps a running server for the new build while the tabs carry on. Run `inout` to open the window. `make build`, `make test` (`go test -race ./...`) and `make lint` (`go vet ./...`) do what they say.

Two things to check by hand after installing, as Warp can't be tested from here: Shift+Enter should reach Claude Code as a new line, and running `make install` while Claude is mid-answer in a tab should leave that tab carrying on.

## Keys

Direct keys work on their own. Anything else you type goes to the tab's program, so InOut never takes a key from Claude or nvim.

| Key | Action |
| --- | --- |
| `ctrl+\` | Floating terminal |
| `ctrl+t` | New tab |
| `ctrl+shift+n` / `ctrl+shift+p` | Next / previous tab |
| `ctrl+shift+k` | Move tab up |
| `ctrl+shift+j` | Move tab down |
| `ctrl+x` | Copy mode |
| `ctrl+shift+b` | Tab bar |
| `ctrl+alt+p` | Command palette |
| `ctrl+shift+?` | Help: every key, then this README |

The prefix is `ctrl+b`. Press it, then one of these (pause and the key popup shows them):

| Key | Action |
| --- | --- |
| `t` | New tab |
| `c` | New Claude tab |
| `n` / `p` | Next / previous tab |
| `1`-`9` | Go to that tab |
| `<` / `>` | Move tab up / down |
| `x` | Close tab |
| `r` | Rename tab |
| `[` | Copy mode |
| `b` | Tab bar |
| `:` or `/` | Command palette |
| `\` | Floating terminal |
| `R` | Rail |
| `z` | Zoom |
| `d` | Detach (leave the window, tabs keep running) |
| `Q` | Quit InOut (closes every tab, asks first) |
| `?` | Help |
| the prefix, or any direct key | Send that key to the tab |

While the floating terminal is showing, the prefix then `x` closes the floating terminal, not the tab under it.

The popup waits `keyPopup.delayMs` (300 by default) before showing, in `keyPopup.corner` (`bottom-left`, which sits on the strip above the prefix, or `bottom-right`, `top-right` or `top-left` inside the tab). A delay of 0 shows it straight away.

## Moving around

Every list and mode (tab bar, palette, copy mode, popups) takes arrows, `pgup`, `pgdown`, `home`, `end`, Enter and Esc, as well as `ctrl+n` and `ctrl+p` for down and up. Vim mode is on by default and adds `hjkl`, `gg` and `G`, `ctrl+u` and `ctrl+d`, `w`, `b`, `0`, `$`, counts like `3j`, `/` with `n` and `N`, and `:` for the palette as a command line. Set `"vim": false` to turn it off and leave those letters for typing.

The palette lists open tabs and every action with its key beside it. In the tab bar, `1`-`9` go to a tab, `x` closes the selected tab, `r` renames it, and `K` and `J` move it up and down. The rail is the tab bar cut down to a symbol per tab (it also appears when the window is narrow), and zoom hides the bar so only the tab and the key strip show.

## Floating terminal

Each tab has its own floating shell, shown in a box over the tab with `ctrl+\`. It follows the tab you're on and the tab under it keeps updating. Next and previous tab move between tabs' floating terminals while it shows.

## Copy mode and scrolling back

The wheel scrolls back through a tab's history. Copy mode freezes the view and moves a cursor through it.

| Key (vim on) | Action |
| --- | --- |
| `hjkl`, `w`, `b`, `e`, `{`, `}`, `H`, `M`, `L` | Move |
| `f`, `F`, `t`, `T` then a character | Find on the line |
| `v`, `V`, `ctrl+v` | Select characters, lines, a block |
| `shift+arrows` | Select |
| `y` | Copy the selection (`yy` line, `y$` to line end, `yiw` word, `yip` paragraph) |
| `o` | Swap the cursor to the other end of the selection |
| `/`, `n`, `N` | Search |
| `q` | Leave |

With vim off, arrows move, `shift+arrows` select, Enter copies, `/` searches and Esc leaves. Copying joins wrapped lines.

Relative line numbers show beside the terminal only (numbering the shell's lines), in copy mode and when scrolled back. `"lineNumbers": "always"` shows them all the time, `"off"` never.

InOut turns on mouse reporting, so to select text with Warp's own drag-select hold a modifier key. A plain drag inside InOut selects in copy mode instead.

## Settings and state

Settings are in `~/.config/inout/settings.json` (or `$INOUT_CONFIG_DIR`). A missing file gives the defaults, and a broken one gives the defaults and a notice.

| Setting | Default |
| --- | --- |
| `prefix` | `ctrl+b` |
| `shell` | `$SHELL`, else `/bin/zsh` |
| `scrollback` | 10000 |
| `view` | `["nvim", "-R"]` |
| `edit` | `["nvim"]` |
| `vim` | `true` |
| `keyPopup` | `{"corner": "bottom-left", "delayMs": 300}` |
| `lineNumbers` | `"copy"` |
| `keys` | `{}` |

`keys` rebinds an action's direct key by its name, for example `{"new-tab": "ctrl+n"}`, and an empty string leaves it without one. The names are `new-tab`, `new-claude-tab`, `next-tab`, `prev-tab`, `move-tab-earlier`, `move-tab-later`, `go-to-tab-1` to `go-to-tab-9`, `close-tab`, `rename-tab`, `copy-mode`, `tab-bar`, `palette`, `float`, `rail`, `zoom`, `detach` and `quit-all`.

State is in `~/.local/share/inout/` (or `$INOUT_STATE_DIR`): `tabs.json`, `projects.json`, `server.log`, `app.log` and a `holders/` folder with one holder per tab. The server's socket is `inout.sock` in the config folder.

## Commands

`inout` opens the window, `inout restart` replaces a running server with the installed build, `inout version` prints the version, and `inout keys` shows what key names the terminal sends for each key you press (useful for settings).

## What's coming

The roadmap is at `docs/roadmap.md`. The floatterm stays the reference for what's coming.

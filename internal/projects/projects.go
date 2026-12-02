// Package projects works out which project a folder belongs to and gives
// each project a colour that stays the same.
package projects

import (
	"encoding/json"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/AaronMachin/inout/internal/theme"
)

// Root is the git root of dir, the main checkout's root for a worktree, or
// dir itself outside git (or when git isn't there to ask).
func Root(dir string) string {
	if dir == "" {
		return dir
	}
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--path-format=absolute", "--git-common-dir").Output()
	if err != nil {
		return dir
	}
	common := strings.TrimSpace(string(out))
	if filepath.Base(common) != ".git" {
		// A bare repository or a layout we don't know: no checkout to name.
		return dir
	}
	return filepath.Dir(common)
}

// Colours is each project's colour, saved at a path as {"<root>": "#7dcfff"}.
// It is safe for concurrent use, but only one process should write the file.
type Colours struct {
	path string
	mu   sync.Mutex
	by   map[string]string
}

// Load reads the colours at path. A missing or unreadable file gives none.
func Load(path string) *Colours {
	c := &Colours{path: path, by: map[string]string{}}
	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("projects: reading %s: %v", path, err)
		}
		return c
	}
	if err := json.Unmarshal(data, &c.by); err != nil || c.by == nil {
		log.Printf("projects: %s is not usable (%v); starting again", path, err)
		c.by = map[string]string{}
	}
	return c
}

// For is root's colour. A project without one takes the first of
// theme.ProjectColours no project has, and keeps it; once all are used the
// colours repeat in order.
func (c *Colours) For(root string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if col, ok := c.by[root]; ok {
		return col
	}
	used := map[string]bool{}
	for _, col := range c.by {
		used[col] = true
	}
	col := ""
	for _, p := range theme.ProjectColours {
		if !used[p] {
			col = p
			break
		}
	}
	if col == "" {
		col = theme.ProjectColours[len(c.by)%len(theme.ProjectColours)]
	}
	c.by[root] = col
	c.saveLocked()
	return col
}

func (c *Colours) saveLocked() {
	data, err := json.MarshalIndent(c.by, "", "  ")
	if err == nil {
		err = os.MkdirAll(filepath.Dir(c.path), 0o700)
	}
	if err == nil {
		tmp := c.path + ".tmp"
		if err = os.WriteFile(tmp, data, 0o600); err == nil {
			if err = os.Rename(tmp, c.path); err != nil {
				os.Remove(tmp)
			}
		}
	}
	if err != nil {
		log.Printf("projects: saving %s: %v", c.path, err)
	}
}

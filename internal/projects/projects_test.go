package projects

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/AaronMachin/inout/internal/theme"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func real(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRootPlainDir(t *testing.T) {
	dir := real(t, t.TempDir())
	if got, answered := Root(dir); got != "" || !answered {
		t.Errorf("Root(%q) = %q, want \"\": outside git is not a project", dir, got)
	}
}

func TestRootRepoSubfolder(t *testing.T) {
	repo := real(t, t.TempDir())
	git(t, repo, "init", "-q")
	sub := filepath.Join(repo, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, _ := Root(sub); got != repo {
		t.Errorf("Root(%q) = %q, want %q", sub, got, repo)
	}
}

func TestRootWorktree(t *testing.T) {
	repo := filepath.Join(real(t, t.TempDir()), "main-checkout")
	if err := os.Mkdir(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "init", "-q")
	git(t, repo, "commit", "-q", "--allow-empty", "-m", "first")
	tree := filepath.Join(real(t, t.TempDir()), "a-worktree")
	git(t, repo, "worktree", "add", "-q", tree)
	if got, _ := Root(tree); got != repo {
		t.Errorf("Root(worktree) = %q, want the main checkout %q", got, repo)
	}
}

func TestRootMissingDir(t *testing.T) {
	if got, _ := Root("/no/such/folder"); got != "" {
		t.Errorf("got %q", got)
	}
}

func TestColoursStableAndSaved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	c := Load(path)
	a := c.For("/work/a")
	if a == "" {
		t.Fatal("no colour")
	}
	if again := c.For("/work/a"); again != a {
		t.Errorf("colour changed: %q then %q", a, again)
	}
	b := c.For("/work/b")
	if b == a {
		t.Errorf("two projects share %q while others are unused", a)
	}
	reloaded := Load(path)
	if got := reloaded.For("/work/a"); got != a {
		t.Errorf("after reload /work/a = %q, want %q", got, a)
	}
	if got := reloaded.For("/work/b"); got != b {
		t.Errorf("after reload /work/b = %q, want %q", got, b)
	}
}

func TestColoursSkipUsed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	if err := os.WriteFile(path, []byte(`{"/old": "`+theme.ProjectColours[0]+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c := Load(path)
	if got := c.For("/new"); got != theme.ProjectColours[1] {
		t.Errorf("got %q, want the first unused, %q", got, theme.ProjectColours[1])
	}
}

func TestColoursRepeatWhenAllUsed(t *testing.T) {
	c := Load(filepath.Join(t.TempDir(), "projects.json"))
	n := len(theme.ProjectColours)
	if n != 8 {
		t.Fatalf("%d project colours, want 8", n)
	}
	for i := range n {
		c.For("/p" + string(rune('a'+i)))
	}
	if got := c.For("/ninth"); got != theme.ProjectColours[0] {
		t.Errorf("ninth = %q, want the first again", got)
	}
	if got := c.For("/tenth"); got != theme.ProjectColours[1] {
		t.Errorf("tenth = %q, want the second", got)
	}
}

func TestColoursBrokenFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	os.WriteFile(path, []byte("not json"), 0o600)
	if got := Load(path).For("/x"); got != theme.ProjectColours[0] {
		t.Errorf("got %q", got)
	}
}

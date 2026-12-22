package git

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestBinaryPatchSizes(t *testing.T) {
	dir := newRepo(t)
	before := make([]byte, 4096)
	source := rand.New(rand.NewPCG(11, 23))
	for i := range before {
		before[i] = byte(source.Uint32())
	}
	before[0] = 0
	writeFile(t, dir, "modified.bin", before)
	writeFile(t, dir, "deleted.bin", []byte("\x00old"))
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-qm", "base")
	writeFile(t, dir, "modified.bin", append(before, 0, 1, 2))
	writeFile(t, dir, "added.bin", []byte("\x00new data"))
	runGit(t, dir, "rm", "deleted.bin")
	runGit(t, dir, "add", ".")
	raw, err := gitCommand("diff", "--cached", "--binary")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(raw, "\ndelta ") {
		t.Fatal("test patch has no binary delta")
	}
	patch, err := ParsePatch(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]BinarySizes{"added.bin": {After: 9}, "deleted.bin": {Before: 4}, "modified.bin": {Before: 4096, After: 4099}}
	check := func(p *Patch) {
		t.Helper()
		for path, sizes := range want {
			file := p.File(path)
			if file == nil || file.Change.BinarySizes == nil || *file.Change.BinarySizes != sizes {
				t.Errorf("%s has the wrong binary sizes, want %+v", path, sizes)
			}
		}
	}
	check(patch)
	for i := range patch.Files {
		patch.Files[i].Change.BinarySizes = nil
	}
	data, err := json.Marshal(patch)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "patch.json", data)
	loaded, err := LoadPatch("patch.json")
	if err != nil {
		t.Fatal(err)
	}
	check(loaded)
}

func TestLoadPatchRecoversDisplayCoordinates(t *testing.T) {
	t.Chdir(t.TempDir())
	p, err := ParsePatch(strings.NewReader("diff --git a/missing b/missing\n--- a/missing\n+++ b/missing\n@@ -10,2 +20,2 @@\n context\n-old\n+new\n"))
	if err != nil {
		t.Fatal(err)
	}
	p.Files[0].Diff.CommonLines = nil
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("patch.json", data, 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadPatch("patch.json")
	if err != nil {
		t.Fatal(err)
	}
	if got := loaded.Files[0].Diff.CommonLines[20]; got != 10 {
		t.Fatalf("old coordinate = %d, want 10", got)
	}
	if loaded.Files[0].Content != p.Files[0].Content {
		t.Fatal("recovered coordinates changed saved source")
	}
}

func TestLoadPatchRecoversNoFinalNewline(t *testing.T) {
	t.Chdir(t.TempDir())
	const raw = "diff --git a/f.txt b/f.txt\n--- a/f.txt\n+++ b/f.txt\n@@ -2 +3 @@\n-old\n\\ No newline at end of file\n+new\n\\ No newline at end of file\n"
	patch, err := ParsePatch(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	diff := patch.Files[0].Diff
	if diff.OldNoFinalNewline != 2 || diff.NewNoFinalNewline != 3 {
		t.Fatalf("parsed EOF coordinates: old=%d new=%d", diff.OldNoFinalNewline, diff.NewNoFinalNewline)
	}
	diff.OldNoFinalNewline, diff.NewNoFinalNewline = 0, 0
	data, err := json.Marshal(patch)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("patch.json", data, 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadPatch("patch.json")
	if err != nil {
		t.Fatal(err)
	}
	got := loaded.Files[0].Diff
	if got.OldNoFinalNewline != 2 || got.NewNoFinalNewline != 3 || loaded.Files[0].Content != patch.Files[0].Content {
		t.Fatalf("recovered EOF coordinates: old=%d new=%d", got.OldNoFinalNewline, got.NewNoFinalNewline)
	}
}

func TestParsePatch(t *testing.T) {
	t.Chdir(t.TempDir())
	tests := []struct {
		name, raw, path, content string
		status                   ChangeStatus
		partial                  bool
	}{
		{"added", "diff --git a/a.txt b/a.txt\nnew file mode 100644\n--- /dev/null\n+++ b/a.txt\n@@ -0,0 +1,2 @@\n+one\n+two\n", "a.txt", "one\ntwo\n", StatusAdded, false},
		{"no newline", "diff --git a/a.txt b/a.txt\nnew file mode 100644\n--- /dev/null\n+++ b/a.txt\n@@ -0,0 +1 @@\n+one\n\\ No newline at end of file\n", "a.txt", "one", StatusAdded, false},
		{"partial", "diff --git a/a.txt b/a.txt\n--- a/a.txt\n+++ b/a.txt\n@@ -10,2 +10,2 @@\n context\n-old\n+new\n", "a.txt", strings.Repeat("\n", 9) + "context\nnew", StatusModified, true},
		{"deleted", "diff --git a/a.txt b/a.txt\ndeleted file mode 100644\n--- a/a.txt\n+++ /dev/null\n@@ -1 +0,0 @@\n-old\n", "a.txt", "", StatusDeleted, false},
		{"renamed", "diff --git a/old.txt b/new.txt\nsimilarity index 100%\nrename from old.txt\nrename to new.txt\n", "new.txt", "", StatusRenamed, true},
		{"spaces", "diff --git a/my file.txt b/my file.txt\nnew file mode 100644\n--- /dev/null\n+++ b/my file.txt\n@@ -0,0 +1 @@\n+text\n", "my file.txt", "text\n", StatusAdded, false},
		{"binary", "diff --git a/a.png b/a.png\nindex 1234567..abcdef0 100644\nBinary files a/a.png and b/a.png differ\n", "a.png", "", StatusModified, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := ParsePatch(strings.NewReader(tt.raw))
			if err != nil {
				t.Fatal(err)
			}
			if p.Raw != tt.raw || len(p.Files) != 1 {
				t.Fatalf("unexpected snapshot: %+v", p)
			}
			f := p.Files[0]
			if f.Change.IsBinary() != (tt.name == "binary") {
				t.Fatalf("binary flag = %v", f.Change.IsBinary())
			}
			if f.Change.Path != tt.path || f.Change.Status != tt.status || f.Content != tt.content || (f.Known != nil) != tt.partial {
				t.Fatalf("file = %+v", f)
			}
		})
	}
}

func TestParsePatchRejectsInvalidInput(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, raw := range []string{
		"not a diff\n", "diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -1,2 +1,2 @@\n-old\n+new\n",
		"diff --git a/../escape b/../escape\nnew file mode 100644\n",
		"diff --git a/a b/a\nnew file mode 100644\ndiff --git a/a b/a\nnew file mode 100644\n",
		"diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -1000001 +1000001 @@\n-old\n+new\n",
	} {
		if _, err := ParsePatch(strings.NewReader(raw)); err == nil {
			t.Errorf("accepted invalid diff %q", raw)
		}
	}
}

func TestPatchReconstructsOldBlobWithoutWorktree(t *testing.T) {
	t.Chdir(t.TempDir())
	if out, err := exec.Command("git", "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %s: %v", out, err)
	}
	cmd := exec.Command("git", "hash-object", "-w", "--stdin")
	cmd.Stdin = strings.NewReader("before\nold\nafter\n")
	oid, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	raw := fmt.Sprintf("diff --git a/missing.txt b/missing.txt\nindex %s..abcdef0 100644\n--- a/missing.txt\n+++ b/missing.txt\n@@ -2 +2 @@\n-old\n+new\n", strings.TrimSpace(string(oid)))
	p, err := ParsePatch(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if f := p.Files[0]; f.Known != nil || f.Content != "before\nnew\nafter\n" || !f.Diff.ChangedLines[2] {
		t.Fatalf("wrong reconstructed file: %+v", f)
	}
}

func TestPatchZeroContextDeletion(t *testing.T) {
	t.Chdir(t.TempDir())
	p, err := ParsePatch(strings.NewReader("diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -10,2 +9,0 @@\n-old\n-more\n"))
	if err != nil {
		t.Fatal(err)
	}
	f := p.Files[0]
	if len(f.Diff.DeletedAfter[9]) != 2 || f.Diff.DeletedAfter[9][0].OldLineNum != 10 {
		t.Fatalf("wrong deletion anchor: %+v", f.Diff.DeletedAfter)
	}
	if len(strings.Split(f.Content, "\n")) != 9 || len(f.Known) != 0 {
		t.Fatalf("fabricated context: %+v", f)
	}
}

package git

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestParseNameStatusZ(t *testing.T) {
	tests := []struct {
		name string
		out  string
		want []FileChange
	}{
		{
			name: "empty",
			out:  "",
			want: nil,
		},
		{
			name: "modified non-ASCII path with spaces",
			out:  "M\x00docs/界 guide.md\x00",
			want: []FileChange{
				{Path: "docs/界 guide.md", Status: StatusModified},
			},
		},
		{
			name: "added and deleted",
			out:  "A\x00new file.txt\x00D\x00old file.txt\x00",
			want: []FileChange{
				{Path: "new file.txt", Status: StatusAdded},
				{Path: "old file.txt", Status: StatusDeleted},
			},
		},
		{
			name: "rename with spaces",
			out:  "R100\x00old name.txt\x00new name.txt\x00M\x00other.txt\x00",
			want: []FileChange{
				{Path: "new name.txt", OldPath: "old name.txt", Status: StatusRenamed},
				{Path: "other.txt", Status: StatusModified},
			},
		},
		{
			name: "copy consumes both paths",
			out:  "C75\x00src file.txt\x00copy file.txt\x00A\x00added.txt\x00",
			want: []FileChange{
				{Path: "copy file.txt", OldPath: "src file.txt", Status: StatusRenamed},
				{Path: "added.txt", Status: StatusAdded},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseNameStatusZ(tt.out)
			if len(got) != len(tt.want) {
				t.Fatalf("got %d entries, want %d: %+v", len(got), len(tt.want), got)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("entry %d: got %+v, want %+v", i, got[i], tt.want[i])
				}
			}
		})
	}
}

func TestParseNumstatZ(t *testing.T) {
	out := "3\t1\ttext file.txt\x00" +
		"-\t-\tbin file.dat\x00" +
		"-\t-\t\x00old bin.dat\x00new bin.dat\x00" +
		"2\t2\t\x00old name.txt\x00new name.txt\x00"

	got := parseNumstatZ(out)
	want := map[string]lineCounts{
		"text file.txt": {Added: 3, Deleted: 1},
		"bin file.dat":  {Binary: true}, "new bin.dat": {Binary: true},
		"new name.txt": {Added: 2, Deleted: 2},
	}
	if !maps.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func writeFile(t *testing.T, dir, name string, data []byte) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// newRepo creates a repository with isolated Git configuration and makes it
// the working directory.
func newRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	configDir := t.TempDir()
	writeFile(t, configDir, "gitconfig", []byte("[user]\n\tname = Test\n\temail = test@example.com\n[commit]\n\tgpgsign = false\n"))
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(configDir, "gitconfig"))
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	t.Chdir(dir)
	runGit(t, dir, "init", "-q")
	return dir
}

func TestFilesWithSpecialPaths(t *testing.T) {
	dir := newRepo(t)

	writeFile(t, dir, "docs/user guide.md", []byte("# Guide\n"))
	writeFile(t, dir, "old name.txt", []byte("hello\nworld\n"))
	writeFile(t, dir, "\u30c6\u30b9\u30c8 \u30e1\u30e2.txt", []byte("hello\n"))
	writeFile(t, dir, "bin file.dat", []byte{0x00, 0x01, 0x02})
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-q", "-m", "initial")

	writeFile(t, dir, "docs/user guide.md", []byte("# User Guide\n"))
	writeFile(t, dir, "\u30c6\u30b9\u30c8 \u30e1\u30e2.txt", []byte("goodbye\n"))
	writeFile(t, dir, "bin file.dat", []byte{0x03, 0x04, 0x05, 0x00})
	runGit(t, dir, "mv", "old name.txt", "new name.txt")
	writeFile(t, dir, "untracked file.txt", []byte("new\n"))

	files, err := (ReviewSource{Scope: "all"}).Files()
	if err != nil {
		t.Fatalf("Files: %v", err)
	}

	byPath := make(map[string]FileChange, len(files))
	for _, fc := range files {
		byPath[fc.Path] = fc
	}

	assertStatus := func(path string, status ChangeStatus) {
		t.Helper()
		fc, ok := byPath[path]
		if !ok {
			t.Errorf("missing %q in %+v", path, files)
			return
		}
		if fc.Status != status {
			t.Errorf("%q: got status %v, want %v", path, fc.Status, status)
		}
	}

	assertStatus("docs/user guide.md", StatusModified)
	assertStatus("\u30c6\u30b9\u30c8 \u30e1\u30e2.txt", StatusModified)
	assertStatus("bin file.dat", StatusModified)
	if !byPath["bin file.dat"].IsBinary() {
		t.Error("binary file lost its binary flag")
	}
	assertStatus("untracked file.txt", StatusUntracked)

	fc, ok := byPath["new name.txt"]
	if !ok {
		t.Fatalf("missing rename target in %+v", files)
	}
	if fc.Status != StatusRenamed || fc.OldPath != "old name.txt" {
		t.Errorf("rename: got %+v, want Status=StatusRenamed OldPath=%q", fc, "old name.txt")
	}

	// Stage a change to the renamed file without staging the other changes.
	// The review must follow renames even with Git's default detection disabled.
	runGit(t, dir, "config", "diff.renames", "false")
	writeFile(t, dir, "new name.txt", []byte("hello\nworld\nthree\n"))
	runGit(t, dir, "add", "new name.txt")
	s := ReviewSource{Scope: "staged"}
	files, err = s.Files()
	if err != nil || len(files) != 1 || files[0].Status != StatusRenamed || files[0].OldPath != "old name.txt" || files[0].Path != "new name.txt" {
		t.Fatalf("files=%+v err=%v, want one rename", files, err)
	}
	for name, diff := range map[string]func() (*DiffInfo, error){
		"source": func() (*DiffInfo, error) { return s.Diff(files[0].Path, files[0].OldPath) },
		"staged": func() (*DiffInfo, error) { return DiffFileStaged(files[0].Path, files[0].OldPath) },
	} {
		info, err := diff()
		if err != nil || info == nil {
			t.Fatalf("%s: diff=%v err=%v", name, info, err)
		}
		if len(info.ChangedLines) != 1 || !info.ChangedLines[3] || len(info.DeletedAfter) != 0 {
			t.Fatalf("%s: changed=%v deleted=%v, want only line 3 added", name, info.ChangedLines, info.DeletedAfter)
		}
	}
	info, err := s.Diff(files[0].Path, "")
	if err != nil || info == nil || len(info.ChangedLines) != 3 {
		t.Fatalf("without the old path: changed=%v err=%v, want the whole file added", info, err)
	}
}

func TestStagedFilesBeforeInitialCommit(t *testing.T) {
	dir := newRepo(t)
	writeFile(t, dir, "first.txt", []byte("first\n"))
	runGit(t, dir, "add", "first.txt")

	files, err := (ReviewSource{Scope: "staged"}).Files()
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Path != "first.txt" {
		t.Fatalf("staged files = %+v, want only first.txt", files)
	}
	diff, err := DiffFileStaged("first.txt", "")
	if err != nil {
		t.Fatal(err)
	}
	if diff == nil || !diff.ChangedLines[1] {
		t.Fatalf("staged diff = %+v, want changed line 1", diff)
	}

	// A bounded staged preview also works before the first commit.
	const blob = "123456789"
	writeFile(t, dir, "image.png", []byte(blob))
	runGit(t, dir, "add", "image.png")
	source := ReviewSource{Scope: "staged"}
	data, size, err := source.PreviewPrefix("image.png", false, 4)
	if err != nil || string(data) != blob[:4] || size != int64(len(blob)) {
		t.Fatalf("preview prefix = %q, size = %d, err = %v", data, size, err)
	}
	if _, err := source.PreviewContent("image.png", false, 4); err == nil {
		t.Fatal("full preview ignored the size limit")
	}
}

func TestInlineDiff(t *testing.T) {
	for _, tc := range []struct {
		name, before, after string
		old, new            []InlineSegment
	}{
		{
			name:   "insertions around a replaced word",
			before: "start item keeps shared words.  End.", after: "start new item now retains shared words.  Added.  End.",
			old: []InlineSegment{{"start item ", false}, {"keeps", true}, {" shared words.  End.", false}},
			new: []InlineSegment{{"start ", false}, {"new ", true}, {"item ", false}, {"now retains", true}, {" shared words.", false}, {"  Added.", true}, {"  End.", false}},
		},
		{
			name:   "changed phrase",
			before: "foo bar quux", after: "foo baz quuz",
			old: []InlineSegment{{"foo ", false}, {"bar quux", true}},
			new: []InlineSegment{{"foo ", false}, {"baz quuz", true}},
		},
		{
			name:   "shared space after a replacement",
			before: "foo bar quux", after: "foo baz quux",
			old: []InlineSegment{{"foo ", false}, {"bar", true}, {" quux", false}},
			new: []InlineSegment{{"foo ", false}, {"baz", true}, {" quux", false}},
		},
		{
			name:   "phrases separated by a shared word",
			before: "a old words middle old phrase z", after: "a new text middle new wording z",
			old: []InlineSegment{{"a ", false}, {"old words", true}, {" middle ", false}, {"old phrase", true}, {" z", false}},
			new: []InlineSegment{{"a ", false}, {"new text", true}, {" middle ", false}, {"new wording", true}, {" z", false}},
		},
		{
			name:   "different word counts around shared words",
			before: "// splitInlineTokens preserves each whitespace run with the word before it, so",
			after:  "// splitInlineTokens separates words and whitespace runs so shared whitespace",
			old:    []InlineSegment{{"// splitInlineTokens ", false}, {"preserves each", true}, {" whitespace ", false}, {"run with the word before it, so", true}},
			new:    []InlineSegment{{"// splitInlineTokens ", false}, {"separates words and", true}, {" whitespace ", false}, {"runs so shared whitespace", true}},
		},
		{
			name:   "shared unicode whitespace",
			before: "前	古い\u3000末尾  ", after: "前	新しい\u3000末尾  ",
			old: []InlineSegment{{"前	", false}, {"古い", true}, {"\u3000末尾  ", false}},
			new: []InlineSegment{{"前	", false}, {"新しい", true}, {"\u3000末尾  ", false}},
		},
		{
			name:   "changed whitespace",
			before: "foo bar", after: "foo	bar",
			old: []InlineSegment{{"foo", false}, {" ", true}, {"bar", false}},
			new: []InlineSegment{{"foo", false}, {"	", true}, {"bar", false}},
		},
		{
			name:   "inserted word and space",
			before: "foo bar", after: "foo baz bar",
			old: []InlineSegment{{"foo bar", false}},
			new: []InlineSegment{{"foo", false}, {" baz", true}, {" bar", false}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old, new := inlineDiffTokens(splitInlineTokens(tc.before), splitInlineTokens(tc.after))
			if !slices.Equal(old, tc.old) || !slices.Equal(new, tc.new) {
				t.Fatalf("inlineDiff = %#v, %#v; want %#v, %#v", old, new, tc.old, tc.new)
			}
		})
	}
}

func TestDiffFileLineAnnotations(t *testing.T) {
	dir := newRepo(t)

	writeFile(t, dir, "README.md", []byte("prefix old suffix\n"))
	writeFile(t, dir, "gone.txt", []byte("one\ntwo\nthree\n"))
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-q", "-m", "initial")
	writeFile(t, dir, "README.md", []byte("prefix new suffix\n"))

	info, err := DiffFile("README.md", "", "HEAD")
	if err != nil {
		t.Fatalf("DiffFile: %v", err)
	}
	if len(info.InlineChanges[1]) == 0 {
		t.Fatal("expected inline changes for added replacement line")
	}
	deleted := info.DeletedAfter[0]
	if len(deleted) != 1 || len(deleted[0].Inline) == 0 {
		t.Fatalf("expected inline changes for deleted replacement line, got %+v", deleted)
	}

	runGit(t, dir, "rm", "-q", "gone.txt")

	info, err = DiffFile("gone.txt", "", "HEAD")
	if err != nil {
		t.Fatalf("DiffFile: %v", err)
	}
	if len(info.DeletedAfter) != 1 {
		t.Fatalf("DeletedAfter keys = %v, want only 0", info.DeletedAfter)
	}
	deleted = info.DeletedAfter[0]
	if len(deleted) != 3 {
		t.Fatalf("DeletedAfter[0] = %+v, want the three deleted lines", deleted)
	}
	for i, want := range []string{"one", "two", "three"} {
		if deleted[i].OldLineNum != i+1 || deleted[i].Content != want {
			t.Errorf("deleted[%d] = %+v, want line %d %q", i, deleted[i], i+1, want)
		}
	}
}

func TestRefinedWordDiff(t *testing.T) {
	for _, tc := range []struct{ old, new, oldChange, newChange string }{
		{"See [launcher requirements](https://example.org/SKILL.md#review-launchers).", "See [launcher requirements](https://example.org/references/terminals.md#review-launchers).", "SKILL", "references/terminals"},
		{"設定: café=old; 次へ。", "設定: café=new; 次へ。", "old", "new"},
		{"State: 👩🏽‍💻.", "State: 👨🏽‍💻.", "👩🏽‍💻", "👨🏽‍💻"},
		{"[old](guide.md)", "[new](guide.md)", "old", "new"},
	} {
		t.Run(tc.old, func(t *testing.T) {
			info := diffInfo(alignmentPatch(t, []string{tc.old}, []string{tc.new}))
			for _, side := range []struct {
				segments     []InlineSegment
				line, change string
			}{
				{info.DeletedAfter[0][0].Inline, tc.old, tc.oldChange},
				{info.InlineChanges[1], tc.new, tc.newChange},
			} {
				var original, changed strings.Builder
				for _, segment := range side.segments {
					original.WriteString(segment.Content)
					if segment.Changed {
						changed.WriteString(segment.Content)
					}
				}
				if original.String() != side.line || changed.String() != side.change {
					t.Fatalf("source=%q change=%q, want %q and %q", original.String(), changed.String(), side.line, side.change)
				}
			}
		})
	}
}

func TestCurrentBranch(t *testing.T) {
	dir := newRepo(t)
	runGit(t, dir, "symbolic-ref", "HEAD", "refs/heads/feature/sidebar")
	check := func(want string) {
		t.Helper()
		got, err := CurrentBranch()
		if err != nil || got != want {
			t.Fatalf("CurrentBranch() = %q, %v; want %q", got, err, want)
		}
	}
	check("feature/sidebar")
	runGit(t, dir, "commit", "--allow-empty", "-qm", "Initial")
	check("feature/sidebar")
	runGit(t, dir, "checkout", "--detach", "-q")
	check("HEAD")
	worktree := filepath.Join(t.TempDir(), "linked")
	runGit(t, dir, "worktree", "add", "-qb", "linked", worktree)
	t.Chdir(worktree)
	check("linked")
	t.Chdir(t.TempDir())
	if _, err := CurrentBranch(); err == nil {
		t.Fatal("CurrentBranch succeeded outside a repository")
	}
}

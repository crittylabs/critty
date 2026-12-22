package git

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestBatchDiffsKeepFileBoundaries(t *testing.T) {
	dir := newRepo(t)
	for _, path := range []string{"changed.txt", "deleted.txt", "old.txt", "mode.txt", "tab\tquote\"line\n.txt", "binary.bin"} {
		writeFile(t, dir, path, []byte("one\ntwo\nthree\n"))
	}
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-qm", "base")
	writeFile(t, dir, "changed.txt", []byte("one\nchanged\nthree\n"))
	writeFile(t, dir, "tab\tquote\"line\n.txt", []byte("different\n"))
	writeFile(t, dir, "added.txt", []byte("added\n"))
	writeFile(t, dir, "empty.txt", nil)
	writeFile(t, dir, "binary.bin", []byte("\x00binary"))
	if err := os.Chmod("mode.txt", 0755); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "rm", "deleted.txt")
	runGit(t, dir, "mv", "old.txt", "new.txt")
	writeFile(t, dir, "new.txt", []byte("one\ntwo\nthree\nfour\n"))
	runGit(t, dir, "add", ".")
	source := ReviewSource{Scope: "staged"}
	files, err := source.Files()
	if err != nil {
		t.Fatal(err)
	}
	diffs, err := source.Diffs(files)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if file.IsBinary() {
			if diffs[file.Path] != nil {
				t.Fatalf("binary file has a text diff: %s", file.Path)
			}
			continue
		}
		want, err := source.Diff(file.Path, file.OldPath)
		if err != nil || !reflect.DeepEqual(diffs[file.Path], want) {
			t.Fatalf("%q: batch diff=%+v err=%v, want %+v", file.Path, diffs[file.Path], err, want)
		}
	}
	for _, requested := range [][]FileChange{nil, {{Path: "changed.txt"}}} {
		subset, err := source.Diffs(requested)
		if err != nil || len(subset) != len(requested) {
			t.Fatalf("unrequested diffs: %v, err=%v", subset, err)
		}
	}
}

func TestSymlinkTypeChanges(t *testing.T) {
	dir := newRepo(t)
	link := func(path, target string) {
		t.Helper()
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, dir, "target", []byte("referent content\n"))
	link("retarget.md", "old")
	link("to-file.md", "old")
	link("to-binary", "old")
	writeFile(t, dir, "to-link.md", []byte("one\ntwo\n"))
	writeFile(t, dir, "binary-to-link", []byte("\x00binary"))
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-qm", "base")
	link("retarget.md", "target")
	link("to-link.md", "missing")
	link("binary-to-link", "target")
	link("untracked.md", "missing")
	for _, path := range []string{"to-file.md", "to-binary"} {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, dir, "to-file.md", []byte("one\ntwo\n"))
	writeFile(t, dir, "to-binary", []byte("\x00binary"))
	check := func(source ReviewSource) {
		t.Helper()
		files, err := source.Files()
		if err != nil {
			t.Fatal(err)
		}
		diffs, err := source.Diffs(files)
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			switch file.Path {
			case "retarget.md", "to-link.md", "binary-to-link", "untracked.md":
				if !file.Symlink {
					t.Fatalf("missing new link mode for %s", file.Path)
				}
				data, err := source.Content(file.Path)
				if err != nil || string(data) != map[string]string{"retarget.md": "target", "to-link.md": "missing", "binary-to-link": "target", "untracked.md": "missing"}[file.Path] {
					t.Fatalf("link %s content = %q, %v", file.Path, data, err)
				}
			case "to-file.md", "to-binary":
				if !file.OldSymlink || file.Symlink || diffs[file.Path].OldLinkTarget != "old" || len(diffs[file.Path].DeletedAfter[0]) != 1 {
					t.Fatalf("link-to-file change lost old side: %+v, %+v", file, diffs[file.Path])
				}
			}
		}
		if diff := diffs["to-link.md"]; len(diff.DeletedAfter[0]) != 2 || !diff.ChangedLines[1] {
			t.Fatalf("file-to-link change lost a side: %+v", diff)
		}
		if diff := diffs["to-binary"]; diff == nil || diff.OldLinkTarget != "old" {
			t.Fatalf("link-to-binary lost the link: %+v", diff)
		}
	}
	check(ReviewSource{Scope: "all", Base: "HEAD"})
	runGit(t, dir, "add", ".")
	check(ReviewSource{Scope: "staged"})
	raw, err := gitCommand("diff", "--cached", "--no-ext-diff", "--no-textconv", "--binary")
	if err != nil {
		t.Fatal(err)
	}
	patch, err := ParseRemotePatch(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if f := patch.File("to-link.md"); f == nil || !f.Change.Symlink || f.Content != "missing" || len(f.Diff.DeletedAfter[0]) != 2 {
		t.Fatalf("patch file-to-link change = %+v", f)
	}
	if f := patch.File("to-file.md"); f == nil || !f.Change.OldSymlink || f.Diff.OldLinkTarget != "old" || f.Content != "one\ntwo\n" {
		t.Fatalf("patch link-to-file change = %+v", f)
	}
	runGit(t, dir, "commit", "-qm", "change")
	source, err := ResolveCommit("HEAD")
	if err != nil {
		t.Fatal(err)
	}
	check(source)
}

func TestResolveCommit(t *testing.T) {
	dir := newRepo(t)
	writeFile(t, dir, "file.txt", []byte("root\n"))
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-qm", "root")
	runGit(t, dir, "tag", "root")
	runGit(t, dir, "checkout", "-qb", "side")
	writeFile(t, dir, "side.txt", []byte("side\n"))
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-qm", "side")
	runGit(t, dir, "checkout", "-qb", "mainline", "root")
	writeFile(t, dir, "file.txt", []byte("next\n"))
	runGit(t, dir, "commit", "-qam", "next")
	runGit(t, dir, "tag", "next")
	runGit(t, dir, "merge", "--no-ff", "-qm", "merge", "side")
	next, err := ResolveCommit("next")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "file.txt", []byte("working\n"))
	writeFile(t, dir, "untracked.txt", []byte("untracked\n"))
	for _, alias := range []string{next.Head, next.Head[:10], "HEAD~1"} {
		got, err := ResolveCommit(alias)
		want := next
		want.Range = alias
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("ResolveCommit(%q) = %+v, %v; want %+v", alias, got, err, want)
		}
	}
	cases := []struct {
		ref, path, before, after string
		status                   ChangeStatus
	}{
		{"root", "file.txt", "", "root\n", StatusAdded},
		{"next", "file.txt", "root\n", "next\n", StatusModified},
		{"HEAD", "side.txt", "", "side\n", StatusAdded},
	}
	sources := make([]ReviewSource, 0, len(cases))
	commits := make([]Commit, 0, len(cases))
	for _, tc := range cases {
		s := next
		if tc.ref != "next" {
			s, err = ResolveCommit(tc.ref)
			if err != nil {
				t.Fatalf("resolve %s: %v", tc.ref, err)
			}
		}
		sources = append(sources, s)
		commits = append(commits, Commit{ID: s.Head})
	}
	details, err := ReadCommitDetails(commits)
	if err != nil || len(details) != len(cases) {
		t.Fatalf("commit details: got %d, want %d, error %v", len(details), len(cases), err)
	}
	for i, tc := range cases {
		t.Run(tc.ref, func(t *testing.T) {
			s := sources[i]
			files, err := s.Files()
			if err != nil || len(files) != 1 || files[0].Path != tc.path || files[0].Status != tc.status {
				t.Fatalf("files=%+v err=%v", files, err)
			}
			stats := details[i].Files
			if len(stats) != 1 || stats[0].FileChange != files[0] || stats[0].Added != 1 || stats[0].Deleted != strings.Count(tc.before, "\n") {
				t.Fatalf("unexpected commit stats: %+v", stats)
			}
			content, err := s.Content(tc.path)
			if err != nil || string(content) != tc.after {
				t.Fatalf("content=%q err=%v", content, err)
			}
			preview, err := s.PreviewContent(tc.path, false, 1024)
			if err != nil || string(preview) != tc.after {
				t.Fatalf("preview=%q err=%v", preview, err)
			}
			if tc.before != "" {
				preview, err = s.PreviewContent(tc.path, true, 1024)
				if err != nil || string(preview) != tc.before {
					t.Fatalf("before=%q err=%v", preview, err)
				}
			}
			diff, err := s.Diff(tc.path, "")
			if err != nil || diff == nil || !diff.ChangedLines[1] {
				t.Fatalf("diff=%v err=%v", diff, err)
			}
			diffs, err := s.Diffs(files)
			if err != nil || !reflect.DeepEqual(diffs[tc.path], diff) {
				t.Fatalf("batch diff=%v err=%v, want %v", diffs[tc.path], err, diff)
			}
			snapshot, patch, err := s.Snapshot()
			if err != nil || !reflect.DeepEqual(snapshot, s) || !strings.Contains(patch, "+"+strings.TrimSpace(tc.after)) {
				t.Fatalf("snapshot=%+v patch=%q err=%v", snapshot, patch, err)
			}
		})
	}
	for _, ref := range []string{"missing", "--output=bad", "HEAD..HEAD", "HEAD: file.txt", ""} {
		if _, err := ResolveCommit(ref); err == nil {
			t.Errorf("accepted invalid commit %q", ref)
		}
	}
}

func TestReviewSources(t *testing.T) {
	dir := newRepo(t)
	writeFile(t, dir, "file 日本語.txt", []byte("base\n"))
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-qm", "base")
	runGit(t, dir, "tag", "base")
	writeFile(t, dir, "file 日本語.txt", []byte("committed\n"))
	runGit(t, dir, "commit", "-qam", "head")
	runGit(t, dir, "tag", "tip")
	writeFile(t, dir, "file 日本語.txt", []byte("staged\n"))
	runGit(t, dir, "add", ".")
	writeFile(t, dir, "file 日本語.txt", []byte("working\n"))
	writeFile(t, dir, "untracked.txt", []byte("new\n"))
	for _, tc := range []struct {
		scope, content string
		count          int
	}{
		{"all", "working\n", 2}, {"staged", "staged\n", 1}, {"unstaged", "working\n", 2},
	} {
		t.Run(tc.scope, func(t *testing.T) {
			s := ReviewSource{Scope: tc.scope}
			files, err := s.Files()
			if err != nil || len(files) != tc.count {
				t.Fatalf("files=%v err=%v", files, err)
			}
			content, err := s.Content("file 日本語.txt")
			if err != nil || string(content) != tc.content {
				t.Fatalf("content=%q err=%v", content, err)
			}
			diff, err := s.Diff("file 日本語.txt", "")
			if err != nil || diff == nil || !diff.ChangedLines[1] {
				t.Fatalf("diff=%v err=%v", diff, err)
			}
			diffs, err := s.Diffs(files)
			if err != nil || !reflect.DeepEqual(diffs["file 日本語.txt"], diff) {
				t.Fatalf("batch diff=%v err=%v, want %v", diffs, err, diff)
			}
			if tc.scope == "unstaged" && diff.DeletedAfter[0][0].Content != "staged" {
				t.Fatal("unstaged base is not the index")
			}
		})
	}
	for _, value := range []string{"base..tip", "base...tip", "base..", "base..."} {
		s, err := ResolveRange(value)
		if err != nil {
			t.Fatal(err)
		}
		content, err := s.Content("file 日本語.txt")
		if err != nil || string(content) != "committed\n" {
			t.Fatalf("range content=%q err=%v", content, err)
		}
		files, err := s.Files()
		if err != nil || len(files) != 1 {
			t.Fatalf("range files=%v err=%v", files, err)
		}
	}
	for _, value := range []string{"HEAD", "--output=bad", "missing..HEAD", "base..tip..HEAD", "base....tip"} {
		if _, err := ResolveRange(value); err == nil {
			t.Errorf("accepted invalid range %q", value)
		}
	}
	// A divergent left endpoint distinguishes two-dot and three-dot comparisons.
	runGit(t, dir, "reset", "--hard", "base")
	writeFile(t, dir, "left.txt", []byte("left\n"))
	runGit(t, dir, "add", "left.txt")
	runGit(t, dir, "commit", "-qm", "left")
	runGit(t, dir, "tag", "left")
	two, err := ResolveRange("left..tip")
	if err != nil {
		t.Fatal(err)
	}
	three, err := ResolveRange("left...tip")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		source ReviewSource
		count  int
	}{{two, 2}, {three, 1}} {
		source := tc.source
		out, err := gitCommand("diff", "--name-status", "-z", source.Range, "--")
		if err != nil {
			t.Fatal(err)
		}
		files, err := source.Files()
		if err != nil {
			t.Fatal(err)
		}
		if want := parseNameStatusZ(out); len(files) != tc.count || !reflect.DeepEqual(files, want) {
			t.Fatalf("%s: files=%v, git diff=%v", source.Range, files, want)
		}
	}
}

func TestPreviewPrefixPreservesBlobSize(t *testing.T) {
	dir := newRepo(t)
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

func TestBinaryChangeStatuses(t *testing.T) {
	dir := newRepo(t)
	added := "added.bin\r"
	modified := "modified \tline\n.bin"
	writeFile(t, dir, "deleted.bin", []byte("\x00deleted"))
	writeFile(t, dir, modified, []byte("\x00before"))
	writeFile(t, dir, "old.bin", []byte("\x00renamed"))
	writeFile(t, dir, "old.png", []byte("\x00image"))
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-qm", "base")
	runGit(t, dir, "tag", "base")
	runGit(t, dir, "rm", "deleted.bin")
	runGit(t, dir, "mv", "old.bin", "renamed.bin")
	runGit(t, dir, "mv", "old.png", "renamed.png")
	writeFile(t, dir, added, []byte("\x00added"))
	writeFile(t, dir, modified, []byte("\x00after"))
	runGit(t, dir, "add", ".")
	check := func(files []FileChange, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]ChangeStatus{added: StatusAdded, "deleted.bin": StatusDeleted, modified: StatusModified, "renamed.bin": StatusRenamed, "renamed.png": StatusRenamed}
		sizes := map[string]BinarySizes{added: {After: 6}, "deleted.bin": {Before: 8}, modified: {Before: 7, After: 6}, "renamed.png": {Before: 6, After: 6}}
		if len(files) != len(want) {
			t.Fatalf("files = %+v", files)
		}
		for _, f := range files {
			status, ok := want[f.Path]
			// A pure rename has no numstat content changes to mark as binary.
			if !ok || f.Status != status || (status != StatusRenamed && !f.IsBinary()) {
				t.Errorf("file = %+v", f)
			}
			if f.IsBinary() && f.ReviewStatus() != "binary" {
				t.Errorf("binary review status = %q", f.ReviewStatus())
			}
			if size, known := sizes[f.Path]; known && (f.BinarySizes == nil || *f.BinarySizes != size) {
				t.Errorf("%q has wrong binary sizes, want %+v", f.Path, size)
			}
		}
	}
	check((ReviewSource{Scope: "all"}).Files())
	check((ReviewSource{Scope: "staged"}).Files())
	runGit(t, dir, "commit", "-qm", "changes")
	s, err := ResolveRange("base..HEAD")
	if err != nil {
		t.Fatal(err)
	}
	check(s.Files())
	details, err := ReadCommitDetails([]Commit{{ID: s.Head}})
	if err != nil {
		t.Fatal(err)
	}
	var commitFiles []FileChange
	for _, f := range details[0].Files {
		commitFiles = append(commitFiles, f.FileChange)
	}
	check(commitFiles, nil)
	writeFile(t, dir, modified, []byte("\x00unstaged"))
	if err := os.Remove(added); err != nil {
		t.Fatal(err)
	}
	files, err := (ReviewSource{Scope: "unstaged"}).Files()
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || files[0].Status != StatusDeleted || files[1].Status != StatusModified || !files[0].IsBinary() || !files[1].IsBinary() {
		t.Fatalf("unstaged files = %+v", files)
	}
	if files[0].BinarySizes == nil || *files[0].BinarySizes != (BinarySizes{Before: 6}) ||
		files[1].BinarySizes == nil || *files[1].BinarySizes != (BinarySizes{Before: 6, After: 9}) {
		t.Fatal("unstaged sizes must use the index and worktree")
	}
}

func TestDiffFollowsRenames(t *testing.T) {
	dir := newRepo(t)
	runGit(t, dir, "config", "diff.renames", "false")
	writeFile(t, dir, "old name.txt", []byte("one\ntwo\n"))
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-qm", "base")
	runGit(t, dir, "mv", "old name.txt", "new name.txt")
	writeFile(t, dir, "new name.txt", []byte("one\ntwo\nthree\n"))
	runGit(t, dir, "add", ".")

	s := ReviewSource{Scope: "staged"}
	files, err := s.Files()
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

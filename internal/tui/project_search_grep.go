package tui

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/alecthomas/chroma/v3/lexers"
)

func grepTypes() projectTypes {
	return slices.Compact(lexers.Aliases(true))
}

// grep has no type database.  Use the same filename patterns as the highlighter.
func grepTypePatterns(labels []string) []string {
	var patterns []string
	for _, label := range labels {
		if lexer := lexers.Get(label); lexer != nil {
			cfg := lexer.Config()
			patterns = append(patterns, cfg.Filenames...)
			patterns = append(patterns, cfg.AliasFilenames...)
		}
	}
	return patterns
}

func (s *projectSearch) grep(ctx context.Context, cancel context.CancelFunc, query string, scope projectScope) tea.Cmd {
	id := s.request
	args := []string{"-EnIH", "--null", "--color=always"}
	if !s.caseSensitive(query) {
		args = append(args, "-i")
	}
	if s.mode == isearchWord {
		args = append(args, "-w")
	}
	if s.mode != isearchRegexp {
		query = regexp.QuoteMeta(query)
	}
	args = append(args, "-e", query, "--")
	return func() tea.Msg {
		defer cancel()
		result := projectResults{id: id}
		bin, err := exec.LookPath("grep")
		if err != nil {
			result.status = "Install ripgrep or grep"
			return result
		}
		result.setSearchError(scope.batches(ctx, false, func(files []string) error {
			return result.grepBatch(ctx, bin, scope, append(args, files...))
		}))
		return result
	}
}

// Request only match highlighting, with NUL-terminated filenames.  This keeps
// offsets in grep's own dialect, including locale-sensitive word boundaries.
func (r *projectResults) grepBatch(ctx context.Context, bin string, scope projectScope, args []string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = scope.root
	cmd.Env = append(cmd.Environ(), "GREP_OPTIONS=", "GREP_COLOR=01;31", "GREP_COLORS=ms=01;31:mc=01;31:fn=:ln=:se=:ne")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	reader := bufio.NewReader(pipe)
	viewable := make(projectViewableFiles)
	for {
		var path, line string
		path, err = reader.ReadString(0)
		if err == io.EOF {
			err = nil
			break
		}
		if err != nil {
			break
		}
		line, err = reader.ReadString('\n')
		if err != nil && err != io.EOF {
			break
		}
		number, body, ok := strings.Cut(line, ":")
		n, e := strconv.Atoi(number)
		if !ok || e != nil {
			err = fmt.Errorf("unexpected grep output")
			break
		}
		path = filepath.Clean(strings.TrimSuffix(path, "\x00"))
		if !viewable.allows(scope, path) || !utf8.ValidString(body) || strings.ContainsRune(body, '\x00') {
			continue
		}
		text, matches := grepMatches(strings.TrimRight(body, "\r\n"))
		r.hits = append(r.hits, projectHit{path, text, n, matches})
		if len(r.hits) >= 1000 {
			r.status = "First 1000 lines"
			err = fs.SkipAll
			break
		}
	}
	if err != nil {
		cancel()
	}
	waitErr := cmd.Wait()
	if err != nil {
		return err
	}
	if waitErr != nil && cmd.ProcessState.ExitCode() != 1 {
		if stderr.Len() > 0 {
			return errors.New(strings.TrimSpace(stderr.String()))
		}
		return waitErr
	}
	return nil
}

func grepMatches(line string) (string, []projectMatch) {
	var text strings.Builder
	var matches []projectMatch
	for {
		before, rest, ok := strings.Cut(line, "\x1b[01;31m")
		if !ok {
			break
		}
		// BSD grep also clears to the end of the line after each color change.
		match, tail, ok := strings.Cut(strings.TrimPrefix(rest, "\x1b[K"), "\x1b[m")
		if !ok {
			break
		}
		text.WriteString(before)
		start := text.Len()
		text.WriteString(match)
		matches = append(matches, projectMatch{start, text.Len()})
		line = strings.TrimPrefix(tail, "\x1b[K")
	}
	text.WriteString(line)
	return text.String(), matches
}

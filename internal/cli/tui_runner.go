package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/crittylabs/critty/v4/internal/config"
	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/github"
	"github.com/crittylabs/critty/v4/internal/ipc"
	"github.com/crittylabs/critty/v4/internal/nerdfont"
	"github.com/crittylabs/critty/v4/internal/prompt"
	"github.com/crittylabs/critty/v4/internal/review"
	"github.com/crittylabs/critty/v4/internal/tui"
)

// runTUISession runs the review TUI in this process.  When serving, it
// listens on the session socket so blocking agent clients receive finish
// payloads and can start new rounds; otherwise it returns the last finish
// payload for the caller to print (inline mode).
func runTUISession(cfg *config.Config, sess *review.Session, mode *reviewMode, serving bool) (*ipc.FinishPayload, error) {
	cfg, err := taskReviewConfig(cfg, sess)
	if err != nil {
		return nil, err
	}
	workingSession := sess
	retainPRDraft := false
	if sess.CJ.GitHub != nil {
		workingSession, err = sess.StartPRDraft()
		if err != nil {
			return nil, fmt.Errorf("opening PR draft: %w", err)
		}
		defer func() {
			if retainPRDraft {
				return
			}
			if err := workingSession.ClosePRDraft(); err != nil {
				fmt.Fprintf(os.Stderr, "critty: closing PR draft: %v\n", err)
			}
		}()
	}
	documents, err := workingSession.LoadDocuments()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	finishCh := make(chan tui.FinishEvent, 4)
	var rebootClient atomic.Bool
	branch, _ := gitpkg.CurrentBranchAt(cfg.ProjectRoot)
	project, gitProject := reviewProjectLabel(cfg.ProjectRoot, sess), reviewGitProject(cfg.ProjectRoot)
	if gitRoot, _ := config.ProjectMarker(cfg.ProjectRoot, nil); !gitRoot {
		gitProject, branch = "", ""
		if sess.Meta.Project == nil {
			project = filepath.Base(cfg.ProjectRoot)
		}
	}
	historySession := sess
	if !mode.code() || mode.patch != nil && len(mode.patch.Files) == 0 {
		historySession = nil
	}
	topic := reviewTopicLabel(sess, mode)
	if sess.Meta.Topic == nil && topic == branch {
		topic = ""
	}
	appCfg := tui.AppConfig{
		MaxFrontmatterLines: configuredFrontmatterLines(cfg),

		MaxWrapWidth:     configuredWrapWidth(cfg),
		LineNumbers:      cfg.LineNumbers,
		SmartCase:        cfg.SmartCase,
		RootMarkers:      cfg.RootMarkers,
		Applications:     cfg.ApplicationBindings,
		Syntax:           cfg.SyntaxRules,
		NerdFonts:        nerdfont.Detect(cfg.NerdFonts).Supported,
		MathRaTeX:        cfg.MathRaTeX,
		MermaidMerman:    cfg.MermaidMerman,
		MermaidMmdr:      cfg.MermaidMmdr,
		MermaidFonts:     cfg.MermaidFonts,
		RemoteImageHosts: cfg.RemoteImageHosts,
		Branch:           branch,
		HideBranch:       sess.Meta.Topic != nil && topic == "",
		Context:          ctx,
		Watch:            reviewWatch,
		Documents:        documents.Documents,
		DocumentSnapshot: mode.documentSnapshot,
		Answers:          documents.Answers,
		Project:          project,
		GitProject:       gitProject,
		Topic:            topic,
		Version:          versionString(),
		Session:          workingSession,
		SearchHistory:    searchHistoryStore(cfg.ProjectRoot, historySession),
		Author:           cfg.Author,
		Split:            cfg.Split,
		Staged:           mode.staged,
		Source:           mode.source,
		FinishCh:         finishCh,
		Patch:            mode.patch,
		FocusPath:        mode.focusPath,
		FocusLine:        mode.focusLine,
		FocusColumn:      mode.focusColumn,
		RebootDefault:    defaultRebootExecutable,
		Reboot: func(path string) (string, error) {
			if serving && !rebootClient.Load() {
				return "", fmt.Errorf("the waiting review client does not support reboot")
			}
			return resolveRebootExecutable(path)
		},

		RemoteImageCacheMaxBytes: cfg.RemoteImageCacheMaxBytes,

		RenderFinishPrompt: func(candidate *review.Session, approved bool) (string, error) {
			overrides, err := config.LoadPromptOverrides()
			if err != nil {
				return "", fmt.Errorf("checking finish prompts: %w", err)
			}
			return prompt.RenderFinish(overrides, cfg.TrustRoot, finishPromptContext(candidate, mode, approved))
		},
	}
	if problems := checkFinishPrompts(cfg.TrustRoot, sess, mode); len(problems) != 0 {
		appCfg.FinishPromptWarning = problems[0].Error()
	}
	if pr := workingSession.CJ.GitHub; pr != nil {
		appCfg.PRWatchInterval = time.Duration(cfg.PRWatchIntervalMinutes) * time.Minute
		if !reviewWatchExplicit {
			appCfg.Watch = cfg.PRWatch
		}
		snapshot := *pr
		appCfg.CheckPR = func(ctx context.Context, reload bool) (string, error) {
			client := github.NewClient()
			if !reload {
				return "", client.Check(ctx, snapshot)
			}
			pr, result, err := fetchPRWithProgress(ctx, client, []string{snapshot.Ref.URL()}, io.Discard)
			if err != nil {
				return "", err
			}
			if err := snapshot.Version.Check(pr.Snapshot.Version); !errors.Is(err, github.ErrRevisionChanged) {
				return "", err
			}
			return result.Snapshot, nil
		}
	}
	if pr := workingSession.CJ.GitHub; pr != nil && len(pr.Commits) != 0 {
		appCfg.Commits = pr.Commits
		store := prCommitStore(ctx, sess.Meta.WorkingDirectory(), pr.Ref)
		appCfg.RevisionFiles = &gitpkg.RevisionFiles{Directory: store.Dir, Base: pr.Version.BaseRefOID, Head: pr.Version.HeadRefOID}
		appCfg.LoadRemoteCommit = func(id string) (*gitpkg.Patch, gitpkg.CommitDetails, error) {
			return store.View(ctx, id)
		}
	}

	var model tui.AppModel
	if mode.tree {
		root := sess.Meta.WorkingDirectory()
		path := root
		if mode.focusDir != "" {
			path = mode.focusDir
		}
		appCfg.MarkdownFilters = cfg.MarkdownFilters
		model = tui.NewFileBrowser(path, root, true, appCfg)
	} else if mode.code() {
		model = tui.NewCodeReviewApp(mode.files, mode.ref, appCfg)
	} else {
		model = tui.NewApp(mode.docPath, appCfg)
	}
	if reviewWatch && !model.CanWatch() {
		return nil, fmt.Errorf("--watch requires a live document, Git scope, or file-backed attachment")
	}
	var options []tea.ProgramOption
	var output io.Writer = os.Stdout
	if (mode.patch != nil || mode.tree) && !serving {
		tty, err := openReviewTerminal()
		if err != nil {
			return nil, withCodexWrapperHint(fmt.Errorf("opening review terminal: %w", err))
		}
		defer func() {
			if err := tty.Close(); err != nil {
				fmt.Fprintf(os.Stderr, "critty: closing review terminal: %v\n", err)
			}
		}()
		options = append(options, tea.WithInput(tty), tea.WithOutput(tty))
		output = tty
	}
	options = append(options, tmuxColorOptions(output)...)
	p := tea.NewProgram(tui.WithReviewProjectTrust(model, cfg.TrustRoot, cfg.MarkdownFilters), options...)

	srv := &tuiServer{cfg: cfg, sess: sess, mode: mode, program: p, done: make(chan struct{}), connected: make(chan struct{}), delivered: make(chan struct{}), rebootClient: &rebootClient}

	var listener net.Listener
	{
		sock := review.SocketPathFor(sess.Key)
		if err := os.MkdirAll(filepath.Dir(sock), 0o700); err != nil {
			return nil, fmt.Errorf("creating sessions dir: %w", err)
		}
		ln, err := ipc.Listen(sock)
		if err != nil {
			return nil, err
		}
		listener = ln
		defer func() {
			if err := ln.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
				fmt.Fprintf(os.Stderr, "critty: closing review socket: %v\n", err)
			}
			if err := os.Remove(sock); err != nil && !os.IsNotExist(err) {
				fmt.Fprintf(os.Stderr, "critty: removing review socket: %v\n", err)
			}
		}()

		sess.Meta.PID = os.Getpid()
		sess.Meta.SocketPath = sock
		if err := sess.Save(); err != nil {
			fmt.Fprintf(os.Stderr, "critty: warning: could not register session: %v\n", err)
		}

		go srv.acceptLoop(ln)
		if serving {
			select {
			case <-srv.connected:
			case <-time.After(20 * time.Second):
				return nil, fmt.Errorf("review client did not connect")
			}
		}
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		for ev := range finishCh {
			srv.mode.files = ev.Files
			srv.handleFinish(ev)
		}
	}()

	finalModel, runErr := p.Run()
	_, _ = io.WriteString(output, tui.ReleaseImages(finalModel))
	// The TUI reported a waiting review; its record ends with the process.
	_, _ = io.WriteString(output, tui.ProgramStatusClear())
	switch app := finalModel.(type) {
	case tui.AppModel:
		if err := app.SaveUnsubmittedDraft(); err != nil {
			runErr = errors.Join(runErr, err)
		}
	case *tui.AppModel:
		if err := app.SaveUnsubmittedDraft(); err != nil {
			runErr = errors.Join(runErr, err)
		}
	}
	close(finishCh)
	<-done
	discarded := srv.lastPayload != nil && srv.lastPayload.Type == string(tui.DraftDiscarded)
	if !discarded && workingSession.HasPRDraft() {
		if runErr == nil {
			runErr = workingSession.SavePRDraft()
		}
		if runErr != nil {
			retainPRDraft = true
			runErr = fmt.Errorf("%w (local PR draft retained at %s)", runErr, workingSession.Dir)
		}
	}
	reboot := requestedReboot(finalModel)
	if runErr == nil && reboot.Executable != "" {
		// The original client keeps waiting for the same session's new socket.
		// On exec the old process's defers will not run.
		if workingSession != sess {
			runErr = workingSession.ClosePRDraft()
			retainPRDraft = runErr != nil
		}
		if runErr == nil && serving {
			srv.lastPayload = &ipc.FinishPayload{Type: "reboot"}
		}
	}
	if err := listener.Close(); err != nil {
		fmt.Fprintf(os.Stderr, "critty: closing review socket: %v\n", err)
	}
	close(srv.done)
	hasClient := serving
	select {
	case <-srv.connected:
		hasClient = true
	default:
	}
	if hasClient {
		select {
		case <-srv.delivered:
		case <-time.After(5 * time.Second):
		}
	}
	if runErr != nil {
		return nil, fmt.Errorf("TUI error: %w", runErr)
	}
	if reboot.Executable != "" {
		cancel()
		return nil, rebootReview(cfg, sess, reboot, serving)
	}
	return srv.lastPayload, nil
}

// tuiServer serves one round.  Results are delivered only after the TUI exits.
type tuiServer struct {
	cfg          *config.Config
	sess         *review.Session
	mode         *reviewMode
	program      *tea.Program
	mu           sync.Mutex
	lastPayload  *ipc.FinishPayload
	done         chan struct{}
	connected    chan struct{}
	delivered    chan struct{}
	connectOnce  sync.Once
	deliverOnce  sync.Once
	stopRequests sync.WaitGroup
	rebootClient *atomic.Bool
}

func (s *tuiServer) acceptLoop(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		go s.handleConn(conn)
	}
}

func (s *tuiServer) handleConn(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	req, err := ipc.ReadRequest(bufio.NewReader(conn))
	if err != nil {
		return
	}
	if req.Type == "stop" {
		s.stopRequests.Add(1)
		defer s.stopRequests.Done()
		s.connectOnce.Do(func() { close(s.connected) })
		s.program.Quit()
		<-s.done
		if err := ipc.WriteMessage(conn, ipc.FinishPayload{Type: "stopped"}); err != nil {
			fmt.Fprintf(os.Stderr, "critty: stopping review: %v\n", err)
		}
		s.deliverOnce.Do(func() { close(s.delivered) })
		return
	}
	if req.Type != "review-cycle" {
		return
	}
	if s.rebootClient != nil {
		s.rebootClient.Store(req.CanReboot)
	}
	s.connectOnce.Do(func() { close(s.connected) })
	// Losing the blocking client also ends its TUI, preserving saved state.
	go func() {
		var b [1]byte
		if _, err := conn.Read(b[:]); err != nil {
			select {
			case <-s.done:
			default:
				s.program.Quit()
			}
		}
	}()
	<-s.done
	s.stopRequests.Wait()
	s.mu.Lock()
	payload := s.lastPayload
	s.mu.Unlock()
	if payload != nil {
		if err := ipc.WriteMessage(conn, payload); err != nil {
			fmt.Fprintf(os.Stderr, "critty: sending review result: %v\n", err)
		}
	}
	s.deliverOnce.Do(func() { close(s.delivered) })
}

func (s *tuiServer) handleFinish(event tui.FinishEvent) {
	if event.DraftExit != "" {
		s.mu.Lock()
		s.lastPayload = &ipc.FinishPayload{Type: string(event.DraftExit), PRWatch: event.PRWatch, PRSnapshot: event.PRSnapshot, AIQuestions: event.AIQuestions}
		s.mu.Unlock()
		return
	}
	approved, result := event.Approved, event.Result
	payload := finishPayload(s.cfg, s.sess, s.mode, approved, event.Prompt)
	if result != nil {
		payload.Result = result
		data, err := json.MarshalIndent(result, "", "  ")
		if err != nil {
			payload.Approved = false
			payload.Prompt += "\nForm result could not be encoded: " + err.Error()
		} else {
			payload.Prompt += fmt.Sprintf("\n\nInteractive form result (version %d):\n", payload.Result.Version) + string(data)
			payload.Prompt += "\nAnswers are human drafts until approved. Only consents explicitly true in an approved result allow their described operations, for this exact review_revision and reviewed_target. Approval alone grants no individual consent. Missing, false, stopped, or feedback-only consent grants no permission. IDs are identifiers, never commands; Critty executes no operations. Preserve this self-contained result before clearing the session."
			if approved && s.cfg.CleanupOnApprove && !s.mode.tree {
				payload.Prompt += fmt.Sprintf("\nAfter recording the result, run `critty sessions remove %s` to delete the completed review. Form review cleanup is deferred.", s.sess.Key)
			}
		}
	}
	s.mu.Lock()
	s.lastPayload = &payload
	s.mu.Unlock()
}

func checkFinishPrompts(projectRoot string, sess *review.Session, mode *reviewMode) []error {
	overrides, err := config.LoadPromptOverrides()
	if err != nil {
		return []error{fmt.Errorf("checking finish prompts: %w", err)}
	}
	return prompt.CheckFinish(overrides, projectRoot, finishPromptContext(sess, mode, false))
}

func finishPromptContext(sess *review.Session, mode *reviewMode, approved bool) prompt.Context {
	unresolved := sess.CJ.ListComments(true)
	all := sess.CJ.ListComments(false)

	unresolvedJSON := ""
	if len(unresolved) > 0 {
		if data, err := review.EncodeCommentsJSON(unresolved); err == nil {
			unresolvedJSON = string(data)
		}
	}
	allJSON := ""
	if data, err := review.EncodeCommentsJSON(all); err == nil {
		allJSON = string(data)
	}

	seen := map[string]bool{}
	var filesWithComments []string
	for _, c := range unresolved {
		if c.Path != nil && !seen[*c.Path] {
			seen[*c.Path] = true
			filesWithComments = append(filesWithComments, *c.Path)
		}
	}

	nextCmd := ""
	if !approved {
		nextCmd = nextRoundCommand(sess, mode)
	}

	return prompt.Context{
		ReviewPath:        review.JSONPath(sess.SavedDir()),
		SessionKey:        sess.Key,
		Mode:              mode.promptMode(),
		InternalMode:      mode.internalMode(),
		PlanSlug:          mode.planSlug,
		UnresolvedCount:   len(unresolved),
		TotalCount:        len(all),
		FilesWithComments: filesWithComments,
		UnresolvedJSON:    unresolvedJSON,
		CommentsJSON:      allJSON,
		Approved:          approved,
		NextRoundCmd:      nextCmd,
	}
}

// finishPayload assembles the result with the prompt validated before submission.
func finishPayload(cfg *config.Config, sess *review.Session, mode *reviewMode, approved bool, finishPrompt string) ipc.FinishPayload {
	if mode.tree {
		if finishPrompt != "" {
			finishPrompt += "\n\n"
		}
		finishPrompt += treeContinuation(sess.Key)
	}
	verdict := sess.CJ.RoundState.Verdict
	if !verdict.Valid() {
		verdict = review.VerdictComment
		if approved {
			verdict = review.VerdictApprove
		}
	}
	comment := sess.SubmissionComment()
	finishPrompt += fmt.Sprintf("\n\nReview verdict: %s.", verdict)
	if verdict == review.VerdictReject {
		finishPrompt += " The reviewer requests changes. Address the feedback and return for another review."
	}
	if comment != nil {
		finishPrompt += "\n\nOverall review comment:\n" + comment.Body
	}
	if mode.code() && len(mode.files) == 0 {
		finishPrompt += "\n\nThe selected review scope contains no file changes."
	}
	if documents, err := sess.LoadDocuments(); err == nil && len(documents.Documents) > 0 {
		finishPrompt += "\n\nAttached documents (comment paths identify snapshots, not working files):"
		for _, d := range documents.Documents {
			state := ""
			if d.Removed {
				state = " (removed from the review)"
			}
			finishPrompt += fmt.Sprintf("\n- %q → %q (%s)%s\n%s", d.Path(), d.Source, d.Revision, state, d.Content)
			if d.Image != "" {
				finishPrompt += fmt.Sprintf("\nImage snapshot: %q (relative to %q)", d.Image, sess.Dir)
			}
		}
		finishPrompt += "\nTo revise attachments, pass the complete ordered list with repeated --attachment flags when resuming the session. Without these flags, saved snapshots are reused. Use --clear-attachments to remove the list."
	}
	if sess.HasAttachments() {
		finishPrompt += fmt.Sprintf("\n\nImage attachments: resolve Markdown attachments/ paths relative to %q. Read referenced images with your image-viewing tool, including images in resolved comments and replies.", sess.Dir)
		if approved && cfg.CleanupOnApprove {
			finishPrompt += fmt.Sprintf("\nAfter reading the images and recording any remaining instructions, run `critty sessions remove %s` from the original working directory to delete this completed review and its images. Approval cleanup is deferred until this command; do not leave the images behind.", sess.Key)
		}
	}
	nextCmd := ""
	if !approved {
		nextCmd = nextRoundCommand(sess, mode)
	}
	return ipc.FinishPayload{
		Round:            sess.CJ.ReviewRound,
		Type:             "finish",
		CleanupOnApprove: &cfg.CleanupOnApprove,
		Verdict:          verdict,
		ReviewComment:    comment,
		Approved:         approved,
		Prompt:           finishPrompt,
		Comments:         sess.CJ.ListComments(false),
		NextCommand:      nextCmd,
	}
}

// nextRoundCommand targets the saved review and, when needed, replacement input.
func nextRoundCommand(sess *review.Session, mode *reviewMode) string {
	if mode.patch != nil && len(mode.files) > 0 {
		return "critty sessions resume " + sess.Key + " --diff < updated.diff"
	}
	if mode.plan() && mode.planFile != "" {
		path := mode.planFile
		if !filepath.IsAbs(path) {
			path = filepath.Join(sess.Meta.WorkingDirectory(), path)
		}
		return "critty plan --session " + sess.Key + " " + shellEscape(path)
	}
	return "critty sessions resume " + sess.Key
}

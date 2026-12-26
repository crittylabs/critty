package tui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/crittylabs/critty/v4/internal/config"
	"github.com/crittylabs/critty/v4/internal/document"
	"github.com/crittylabs/critty/v4/internal/form"
	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/github"
	"github.com/crittylabs/critty/v4/internal/icons"
	"github.com/crittylabs/critty/v4/internal/imageinfo"
	"github.com/crittylabs/critty/v4/internal/mathrender"
	"github.com/crittylabs/critty/v4/internal/mermaidrender"
	"github.com/crittylabs/critty/v4/internal/remoteimage"
	"github.com/crittylabs/critty/v4/internal/review"
	"github.com/crittylabs/critty/v4/internal/searchhistory"
	"github.com/crittylabs/critty/v4/internal/svgrender"
	"github.com/crittylabs/critty/v4/internal/syntax"
)

type pane int

const (
	contentPane pane = iota
	commentPane
	commitPane
)

type modalType int

const (
	noModal modalType = iota
	commentModal
	fileCommentModal
	replyModal
	editModal
	discardChangesModal
	deleteConfirmModal
	finishModal
	finishResolveModal
	finishFormsModal
	finishAbortModal
	helpModal
	gotoLineModal
	openSourceModal
	openExternalModal
	openViewerModal
	fileSelectModal
	lightboxModal
	formTextModal
	formListModal
	referenceMenuModal
	diffScopeModal
	commitPickerModal
	exitMenuModal
	rebootModal
)

// FinishEvent is emitted on the finish channel when the reviewer finishes a
// round.  The runner turns it into a payload for blocked agent clients.
type FinishEvent struct {
	PRWatch     bool
	PRSnapshot  string
	AIQuestions []review.AIQuestionRef
	DraftExit   DraftExit
	Approved    bool
	Prompt      string
	Result      *review.FormResult
	Files       []gitpkg.FileChange
}

// AppConfig carries the cross-cutting dependencies of the TUI.
type AppConfig struct {
	MaxFrontmatterLines *int

	PRWatchInterval time.Duration
	CheckPR         func(context.Context, bool) (string, error)
	MaxWrapWidth    int
	LineNumbers     *bool
	// SmartCase sets the initial state of the SmartCase switch; nil keeps it.
	SmartCase        *bool
	RootMarkers      []string
	Applications     config.ApplicationBindings
	Syntax           *syntax.Rules
	NerdFonts        bool
	Context          context.Context
	ReadOnly         bool
	Documents        []review.AttachedDocument
	DocumentSnapshot *review.SnapshotFile
	Project          string
	GitProject       string
	Branch           string
	HideBranch       bool
	Topic            string
	Version          string
	Session          *review.Session
	// SearchHistory persists search queries for the project; nil keeps them in memory.
	SearchHistory *searchhistory.Store
	Author        string
	Split         bool
	Watch         bool
	// Staged reads code-review files and diffs from the Git index.
	Staged           bool
	Patch            *gitpkg.Patch
	Source           *gitpkg.ReviewSource
	Commits          []gitpkg.Commit
	RevisionFiles    *gitpkg.RevisionFiles
	LoadRemoteCommit func(string) (*gitpkg.Patch, gitpkg.CommitDetails, error)
	FinishCh         chan<- FinishEvent
	FocusPath        string
	FocusLine        int
	FocusColumn      int
	// Answers labels Comment as Confirm answers and selects it by default.
	Answers                    bool
	MathRaTeX                  string
	MermaidMerman, MermaidMmdr string
	MermaidFonts               []string
	RemoteImageHosts           []string
	RemoteImageCacheMaxBytes   int64
	MarkdownFilters            config.MarkdownFilters

	RenderFinishPrompt  func(*review.Session, bool) (string, error)
	FinishPromptWarning string
	// Reboot resolves the executable before the interactive session exits.
	RebootDefault func() string
	Reboot        func(string) (string, error)
}

// gutterWidth is the base left gutter: marker (1), line number (5) and space (1).
const gutterWidth = 7

const displayTabWidth = 4

type AppModel struct {
	access                *projectAccess
	trustDialog           *trustPrompt
	trustFilters          config.MarkdownFilters
	markdownFilters       config.MarkdownFilters
	markdownFilterTests   markdownFilterTests
	markdownFilterCache   *markdownFilterCache
	markdownFilterPending bool
	previewRefreshTimer   bool

	applications     config.ApplicationBindings
	applicationTests map[applicationTestKey]error

	prCheck             prCheckState
	hideLineNumbers     bool
	maxFrontmatterLines *int
	frontmatterCursor   int // source cursor in an embedded Story renderer

	maxWrapWidth    int
	rootMarkers     []string
	icons           icons.Set
	caretMode       bool
	caretWords      caretWordMotion
	textSelection   contentTextSelection
	commentQuote    quotedSelection
	linkChoices     referenceMenu
	sourceBacklinks sourceBacklinks
	readOnly        bool
	startTreeReview bool
	browsing        viewNavigation
	browser         *fileBrowser
	search          *projectSearch
	reload          reloadState
	images          imageDisplay
	remoteImages    *remoteimage.Client
	mathRaTeX       string
	math            *mathrender.Renderer
	mermaid         *mermaidrender.Renderer
	svg             svgRenderer
	commentImages   map[commentImageKey]*previewSide
	imageBodies     map[string][]markdownImageRef
	renderedBodies  map[commentBodyKey]*commentRenderedBody
	editorImages    editorImageState
	lightbox        lightboxState
	forms           *review.FormState
	formRows        map[string]map[int]formRow
	formViewed      map[string]map[int]bool
	// formTargets maps select-all IDs to item indices by document path.
	formTargets   map[string]map[string][]int
	formList      formListState
	answerMode    bool
	attachments   map[string]review.AttachedDocument
	project       string
	gitProject    string
	branch        string
	hideBranch    bool
	topic         string
	version       string
	width, height int
	paneSizes     paneSizes
	resizeStart   *paneSizes
	paneResize    paneResizeDrag
	tableResize   *tableResize
	linkNav       *linkFocus
	lineColumn    lineColumn
	linkRefs      documentRefCache
	tableClick    tableDividerClick
	tableHover    *tea.Mouse
	scrollDrag    *scrollbarDrag
	wheelFrame    *wheelFrame
	focused       pane
	modal         modalType

	// Multi-file tabs (code review mode)
	tabs       []FileTab
	activeTab  int
	multiFile  bool // true when in code review mode
	fileSelect fileSelectState
	paths      *pathDisplay
	syntax     *syntax.Rules

	// Single-file mode (legacy)
	filePath         string
	documentSnapshot *review.SnapshotFile

	// Review session backing all tabs, and the author stamped on new comments.
	session           *review.Session
	author            string
	authorColors      map[string]int
	threadScrolls     map[threadViewKey]threadScroll
	viewMode          bool
	embedded          bool // The parent viewer owns layout and sidebar state.
	openAll           bool
	comparison        commitComparison
	commitRequest     *commitLoad
	pickerCursor      int
	pickerRange       *commitSpan
	showRound         bool
	roundDepartures   string
	ignoreWhitespace  bool
	split             bool
	viewAttention     *diffAttention
	previousReplyIDs  []string // submission baseline pending initial window dimensions
	finishAIQuestions int
	resumeAIThread    string
	initialFocus      *sourceLocation

	// Includes removed documents that have no visible tab. Reloads keep the session's attachment identities.
	roundAttachmentPaths map[string]bool

	// Finish-flow state (see AppConfig).
	finishCh      chan<- FinishEvent
	baseRef       string
	staged        bool
	revisionFiles *gitpkg.RevisionFiles
	patch         *gitpkg.Patch
	source        *gitpkg.ReviewSource

	renderFinishPrompt  func(*review.Session, bool) (string, error)
	finishPromptWarning string

	host string // multiplexer hosting an agent-launched review, if any

	contentViewport   viewport.Model
	commentViewport   viewport.Model
	sidebarView       sidebarView
	story             storySidebar
	fileTree          fileTree
	folder            folderPreview
	viewedFocused     bool
	checkboxFollowup  *checkboxFollowup
	outline           documentOutline
	modalTextarea     textarea.Model
	clipboardID       uint64
	clipboardPending  bool
	clipboardStatus   string
	killRing          killRing
	completion        completionState
	pathInfo          formPathState
	lineDrag          mouseLineDrag
	rankDrag          rankDragState
	rankHistory       map[rankList]*rankHistory
	hoveredCommentAdd *tea.Mouse
	projectHover      *tea.Mouse
	contentLayout     renderedContentLayout
	sidebarTargets    []int
	sidebarActions    []commentHeaderRegion

	// Editing state
	editingID            string // ID of the parent comment being edited or replied to
	editingReplyID       string // ID of the reply being edited; empty when editing the parent
	pendingFormAnswer    *form.Answer
	editingFormLine      int    // line of the form item whose text is being edited
	modalInitial         string // textarea value when the current text modal opened
	askAI                *aiQuestion
	otherEditor          *editorDraft
	editorDraft          *editorDraft
	draftSaveAt          time.Time
	modalOpenedAt        time.Time
	modalOpeningClick    tea.Mouse
	editorMark           bool // extend the textarea selection with unshifted movement keys
	controlXPending      bool
	exitPrefix           bool
	exitMenu             *exitMenuState
	exitSubmitPending    bool
	reboot               RebootRequest
	defaultReboot        func() string
	resolveReboot        func(string) (string, error)
	metaSPending         bool
	editorDragging       bool // a mouse selection in the comment editor is in progress
	editorHistory        editHistory
	reviewUndo           []reviewEdit // resolves and deletes, oldest first
	reviewRedo           []reviewEdit
	redoing              bool // a redo is replaying an edit
	finishFromResolve    bool // `R` opened the finish dialog with no thread left
	modalReferenceOffset int
	helpOffset           int
	dialogHelp           *helpOverlay
	discardReturn        modalType
	deleteReturn         modalType
	pendingDelete        int
	modalFocus           int  // focus index within the active modal
	newFeedback          bool // true after adding or editing a comment in this round
	finishSaveFailed     bool
	finishDraft          string
	prDraftExit          DraftExit
	finishVerdict        review.Verdict
	lineInput            lineEditor
	pendingLocation      sourceLocation
	externalFilePrompt   *externalFilePrompt
	childViewer          childViewerRequest
	pendingImageLink     *linkedImageRequest
	linkRequest          uint64
	locationError        string
	notice               footerNotice
	sourceJump           sourceJumpHighlight
	sourceFlash          sourceJumpFlash
	actionFlash          *actionFlash
	actionInput          bool
	isearch              isearchState
	isearchInput         lineEditor // query editor opened with `M-e`
	searchHistory        *isearchHistory

	err error
}

type renderedRange struct {
	start int
	end   int
}

type mouseRect struct {
	left   int
	top    int
	right  int
	bottom int
}

type mouseLineDrag struct {
	origin  tea.Mouse
	ref     lineRef
	comment bool
	started bool
}

func (r mouseRect) shifted(dx, dy int) mouseRect {
	return mouseRect{left: r.left + dx, top: r.top + dy, right: r.right + dx, bottom: r.bottom + dy}
}

func (r mouseRect) contains(mouse tea.Mouse) bool {
	return mouse.X >= r.left && mouse.X < r.right && mouse.Y >= r.top && mouse.Y < r.bottom
}

func (r *mouseRect) translate(x, y int) {
	r.left += x
	r.right += x
	r.top += y
	r.bottom += y
}

type renderedContentLayout struct {
	selectionBase    string // content before selection and source decorations, during a text drag
	selectionWidth   int
	codeCursorBase   string
	codeCursorRef    lineRef
	codeCursorWidth  int
	frontmatter      *compactFrontmatterViewport
	contextButtons   []contextButton
	gutter           int
	horizontalBlocks []horizontalBlockViewport
	textSpans        []contentTextSpan
	columns          []diffMouseRow
	formControls     []formControl
	codeCopyButtons  []codeCopyButton
	rows             []contentMouseTarget
	lineRanges       map[int]renderedRange
	oldRanges        map[int]renderedRange
	actions          []commentHeaderRegion
	markers          []commentMarker
	quoteGutters     map[quoteGutterCell]struct{}
}

type commentHeaderRegion struct {
	scrollbar     mouseRect
	threadActions []threadActionRegion
	resolve       mouseRect
	up            mouseRect
	down          mouseRect
	delete        mouseRect
	id            string
}

func (r *commentHeaderRegion) translate(x, y int) {
	for _, rect := range []*mouseRect{&r.resolve, &r.up, &r.down, &r.delete, &r.scrollbar} {
		rect.translate(x, y)
	}
	for i := range r.threadActions {
		r.threadActions[i].rect.translate(x, y)
	}
}

type renderedHeaderLayout struct {
	screenButtons
	progressRegions []progressRegion
}

type renderedScreenLayout struct {
	renderedHeaderLayout
	modalRegions   []modalMouseRegion
	isearchCursor  *tea.Cursor
	isearchRegions []isearchMouseRegion
	footerKeys     []footerKeyRegion
	linkTip        mouseRect
}

func newRenderedContentLayout() renderedContentLayout {
	return renderedContentLayout{
		gutter:     gutterWidth,
		lineRanges: make(map[int]renderedRange),
		oldRanges:  make(map[int]renderedRange),
	}
}

func (l *renderedContentLayout) appendBlock(b *strings.Builder, block string, target contentMouseTarget) {
	block = strings.TrimSuffix(block, "\n")
	start := len(l.rows)
	for row := range strings.SplitSeq(block, "\n") {
		b.WriteString(row)
		b.WriteByte('\n')
		l.rows = append(l.rows, target)
	}
	if target.passive || contextSide(target.side) || target.line <= 0 && !target.annotation {
		return
	}
	ranges := l.lineRanges
	if target.side == "old" {
		ranges = l.oldRanges
	}
	r, ok := ranges[target.line]
	if !ok {
		r.start = start
	}
	r.end = len(l.rows)
	ranges[target.line] = r
}

// tab returns the active FileTab. Panics if no tabs exist.
func (m *AppModel) tab() *FileTab {
	return &m.tabs[m.activeTab]
}

// newModalTextarea creates the comment editor shared by the text dialogs.
func newModalTextarea() textarea.Model {
	ta := textarea.New()
	ta.KeyMap = modalTextareaKeyMap()
	ta.SetVirtualCursor(false)
	ta.SetStyles(modalTextareaStyles(terminalIsDark))
	ta.Placeholder = "Type your comment..."
	ta.ShowLineNumbers = false
	return ta
}

// modalTextareaStyles highlights selections like the rest of the TUI.
func modalTextareaStyles(isDark bool) textarea.Styles {
	styles := textarea.DefaultStyles(isDark)
	styles.Focused.Selection = textSelectionBg
	styles.Blurred.Selection = textSelectionBg
	return styles
}

func NewApp(filePath string, cfg AppConfig) AppModel {
	if cfg.SmartCase != nil {
		smartCase = *cfg.SmartCase
	}
	if cfg.ReadOnly {
		cfg.Session = nil
	}
	ta := newModalTextarea()

	tab := FileTab{
		syntax:     cfg.Syntax,
		symbols:    icons.Set(cfg.NerdFonts),
		path:       filePath,
		cursorLine: 1,
		isBinary:   !isSymlink(filePath) && (cfg.DocumentSnapshot == nil || !cfg.DocumentSnapshot.Symlink) && imagePath(filePath) && !imageinfo.SVGPath(filePath),
	}
	tab.languagePath, _ = filepath.Abs(filePath)

	m := AppModel{
		maxFrontmatterLines: cfg.MaxFrontmatterLines,

		hideLineNumbers:  cfg.ReadOnly && cfg.LineNumbers == nil || cfg.LineNumbers != nil && !*cfg.LineNumbers,
		maxWrapWidth:     cfg.MaxWrapWidth,
		rootMarkers:      cfg.RootMarkers,
		applications:     cfg.Applications,
		syntax:           cfg.Syntax,
		icons:            icons.Set(cfg.NerdFonts),
		readOnly:         cfg.ReadOnly,
		markdownFilters:  cfg.MarkdownFilters,
		isearch:          isearchState{isearchOptions: isearchOptions{allFiles: true}},
		searchHistory:    newISearchHistory(cfg),
		reload:           reloadState{watch: cfg.Watch, context: cfg.Context},
		images:           newImageDisplay(),
		remoteImages:     remoteimage.New(cfg.RemoteImageHosts, cfg.RemoteImageCacheMaxBytes),
		mathRaTeX:        cfg.MathRaTeX,
		mermaid:          mermaidrender.New(cfg.MermaidMerman, cfg.MermaidMmdr, cfg.MermaidFonts),
		svg:              svgrender.New(),
		project:          cfg.Project,
		gitProject:       cfg.GitProject,
		branch:           cfg.Branch,
		hideBranch:       cfg.HideBranch,
		topic:            cfg.Topic,
		version:          cfg.Version,
		filePath:         filePath,
		paths:            newPathDisplay(),
		documentSnapshot: cfg.DocumentSnapshot,
		tabs:             []FileTab{tab},
		activeTab:        0,
		session:          cfg.Session,
		author:           cfg.Author,
		answerMode:       cfg.Answers,
		authorColors:     make(map[string]int),
		finishCh:         cfg.FinishCh,
		host:             reviewHost(),
		initialFocus:     startupLocation(cfg),
		contentViewport:  viewport.New(),
		commentViewport:  viewport.New(),
		fileTree:         newFileTree(),
		outline:          newDocumentOutline(),
		modalTextarea:    ta,
		renderedBodies:   make(map[commentBodyKey]*commentRenderedBody),

		renderFinishPrompt:  cfg.RenderFinishPrompt,
		finishPromptWarning: cfg.FinishPromptWarning,
		resolveReboot:       cfg.Reboot,
		defaultReboot:       cfg.RebootDefault,
	}
	m.addDocuments(cfg.Documents)
	m.ensureOverallCommentsTab()
	m.orderTabsByTree()
	m.selectStoryStartFile()
	m.loadBinaryRevisions()
	return m
}

// NewCodeReviewApp creates a multi-file code review TUI.
func NewCodeReviewApp(files []gitpkg.FileChange, ref string, cfg AppConfig) AppModel {
	m := newCodeReviewApp(files, ref, cfg)
	m.prCheck.check = cfg.CheckPR
	m.prCheck.interval = cfg.PRWatchInterval
	if cfg.LoadRemoteCommit != nil {
		m.comparison.commits = cfg.Commits
		m.comparison.loadRemote = cfg.LoadRemoteCommit
	} else if cfg.Source != nil && cfg.Source.IsCommitRange() {
		m.comparison.commits, m.err = cfg.Source.Commits()
	}
	return m
}

func newCodeReviewApp(files []gitpkg.FileChange, ref string, cfg AppConfig) AppModel {
	if cfg.SmartCase != nil {
		smartCase = *cfg.SmartCase
	}
	if cfg.ReadOnly {
		cfg.Session = nil
	}
	if src := cfg.Source; src != nil && src.Scope == "range" && gitpkg.FullCommitID(src.Head) {
		cfg.RevisionFiles = &gitpkg.RevisionFiles{Directory: ".", Base: src.Base, Head: src.Head}
	}
	ta := newModalTextarea()

	tabs := make([]FileTab, 0, len(files))
	var diffs map[string]*gitpkg.DiffInfo
	var loadErr error
	if cfg.Patch == nil && cfg.Source != nil {
		diffs, loadErr = cfg.Source.Diffs(files)
	}
	for _, f := range files {
		var diff *gitpkg.DiffInfo
		var diffErr error
		if cfg.Patch != nil {
			if pf := cfg.Patch.File(f.Path); pf != nil {
				diff = pf.Diff
			}
		} else if !f.IsBinary() || f.IsMixedSymlink() {
			if cfg.Source != nil {
				diff, diffErr = diffs[f.Path], loadErr
			} else {
				diff, _ = codeDiff(f.Path, f.OldPath, ref, cfg.Staged)
			}
		}
		ft := newFileTab(f.Path, diff)
		if f.Status == gitpkg.StatusUntracked && cfg.Patch == nil {
			ft.languagePath, _ = filepath.Abs(f.Path)
		}
		ft.syntax = cfg.Syntax
		ft.symbols = icons.Set(cfg.NerdFonts)
		ft.oldPath = f.OldPath
		ft.oldSymlink, ft.symlink = f.OldSymlink, f.Symlink
		ft.binaryTransition = f.IsMixedSymlink()
		ft.textconv = f.Textconv
		ft.loadErr = diffErr
		ft.status = f.Status.String()
		ft.isBinary = f.IsBinary() && !ft.binaryTransition || cfg.Patch == nil && f.IsRasterImage()
		ft.binarySizes = f.BinarySizes
		if ft.isBinary && ft.binarySizes == nil && f.Status == gitpkg.StatusUntracked && cfg.Patch == nil {
			if info, err := os.Lstat(f.Path); err == nil && info.Mode().IsRegular() {
				ft.binarySizes = &gitpkg.BinarySizes{After: info.Size()}
			}
		}
		if f.Status == gitpkg.StatusBinary {
			ft.status = "modified"
		}
		if f.Status == gitpkg.StatusDeleted {
			ft.isDeleted = true
		}
		tabs = append(tabs, ft)
	}

	m := AppModel{
		maxFrontmatterLines: cfg.MaxFrontmatterLines,

		hideLineNumbers: cfg.ReadOnly && cfg.LineNumbers == nil || cfg.LineNumbers != nil && !*cfg.LineNumbers,
		maxWrapWidth:    cfg.MaxWrapWidth,
		rootMarkers:     cfg.RootMarkers,
		applications:    cfg.Applications,
		syntax:          cfg.Syntax,
		icons:           icons.Set(cfg.NerdFonts),
		readOnly:        cfg.ReadOnly,
		isearch:         isearchState{isearchOptions: isearchOptions{allFiles: true}},
		searchHistory:   newISearchHistory(cfg),
		reload:          reloadState{watch: cfg.Watch, context: cfg.Context},
		images:          newImageDisplay(),
		remoteImages:    remoteimage.New(cfg.RemoteImageHosts, cfg.RemoteImageCacheMaxBytes),
		mathRaTeX:       cfg.MathRaTeX,
		mermaid:         mermaidrender.New(cfg.MermaidMerman, cfg.MermaidMmdr, cfg.MermaidFonts),
		svg:             svgrender.New(),
		project:         cfg.Project,
		gitProject:      cfg.GitProject,
		branch:          cfg.Branch,
		hideBranch:      cfg.HideBranch,
		topic:           cfg.Topic,
		version:         cfg.Version,
		tabs:            tabs,
		activeTab:       0,
		multiFile:       true,
		paths:           newPathDisplay(),
		split:           cfg.Split,
		session:         cfg.Session,
		author:          cfg.Author,
		answerMode:      cfg.Answers,
		authorColors:    make(map[string]int),
		finishCh:        cfg.FinishCh,
		baseRef:         ref,
		staged:          cfg.Staged,
		patch:           cfg.Patch,
		source:          cfg.Source,
		revisionFiles:   cfg.RevisionFiles,
		host:            reviewHost(),
		initialFocus:    startupLocation(cfg),
		contentViewport: viewport.New(),
		commentViewport: viewport.New(),
		fileTree:        newFileTree(),
		outline:         newDocumentOutline(),
		modalTextarea:   ta,
		renderedBodies:  make(map[commentBodyKey]*commentRenderedBody),

		renderFinishPrompt:  cfg.RenderFinishPrompt,
		finishPromptWarning: cfg.FinishPromptWarning,
		resolveReboot:       cfg.Reboot,
		defaultReboot:       cfg.RebootDefault,
	}
	m.addDocuments(cfg.Documents)
	m.addHistoryTabs(len(files) == 0)
	m.ensureOverallCommentsTab()
	m.orderTabsByTree()
	m.selectStoryStartFile()
	m.loadBinaryRevisions()
	return m
}

func (m *AppModel) addDocuments(docs []review.AttachedDocument) {
	var active, removed []FileTab
	m.attachments = make(map[string]review.AttachedDocument, len(docs))
	m.roundAttachmentPaths = make(map[string]bool, len(docs))
	for _, d := range docs {
		m.roundAttachmentPaths[d.Path()] = true
		if d.Removed && (m.session == nil || len(m.session.FileComments(d.Path())) == 0) {
			continue
		}
		tab := newFileTab(d.Path(), nil)
		tab.syntax = m.syntax
		tab.symbols = m.icons
		m.attachments[d.Path()] = d
		tab.attachment = &d
		if d.Story && !d.Removed && m.story.document == nil {
			m.story = storySidebar{document: &d, viewport: viewport.New()}
			m.sidebarView = storyView
		}
		tab.isBinary = d.Image != ""
		tab.binaryRevision = d.Revision
		if d.Removed {
			removed = append(removed, tab)
		} else {
			active = append(active, tab)
		}
	}
	if len(active)+len(removed) == 0 {
		return
	}
	m.tabs = append(append(active, m.tabs...), removed...)
	m.multiFile = true
}

func (m AppModel) Init() tea.Cmd {
	var tick, bell tea.Cmd
	if m.reload.watch && m.CanWatch() && (m.browser == nil || len(m.tabs) > 0) {
		tick = m.startInputWatches()
	}
	if m.finishPromptWarning != "" {
		bell = tea.Raw("\a")
	}
	var documents tea.Cmd
	if m.browser == nil || len(m.tabs) > 0 || m.treeReview() {
		documents = m.loadDocuments()
	}
	return tea.Batch(documents, tea.RequestBackgroundColor, m.reportProgramStatus(), tick, bell)
}

func (m AppModel) loadDocuments() tea.Cmd {
	return func() tea.Msg {
		loaded := documentsLoadedMsg{documents: make(map[string]*document.Document, len(m.tabs))}
		var files []gitpkg.FileChange
		for i, tab := range m.tabs {
			if tab.loadErr != nil {
				return errMsg{tab.loadErr}
			}
			if tab.isBinary || tab.isDeleted || tab.outsideChanges {
				continue
			}
			if m.treeReview() && tab.viewDocument && i != m.activeTab && len(m.session.FileComments(tab.path)) == 0 {
				continue
			}
			if tab.viewDocument {
				focusLine := 0
				if m.initialFocus != nil && m.sourcePath(m.initialFocus.path) == m.sourcePath(tab.path) {
					focusLine = m.initialFocus.line
				}
				focusLine = max(focusLine, m.treeReviewLastLine(tab.path))
				doc, page, unsupported, err := readViewDocument(tab.path, focusLine)
				if err != nil {
					return errMsg{err}
				}
				if unsupported {
					loaded.unsupportedView = tab.path
				}
				if page != nil {
					if loaded.viewPages == nil {
						loaded.viewPages = make(map[string]*viewFilePage)
					}
					loaded.viewPages[tab.path] = page
				}
				loaded.documents[tab.path] = doc
				continue
			}
			if tab.binaryTransition && !tab.symlink {
				loaded.documents[tab.path] = &document.Document{Path: tab.path, Known: map[int]bool{}}
				continue
			}
			if m.source != nil && tab.attachment == nil && tab.path != overallCommentsPath {
				files = append(files, gitpkg.FileChange{Path: tab.path, Textconv: tab.textconv})
				continue
			}
			doc, err := m.loadDocument(tab.path)
			if err != nil {
				return errMsg{err}
			}
			loaded.documents[tab.path] = doc
		}
		if len(files) > 0 {
			contents, err := m.source.TextContents(files)
			if err != nil {
				return errMsg{err}
			}
			for path, content := range contents {
				loaded.documents[path] = document.FromContent(path, content)
			}
		}
		return loaded
	}
}

func (m AppModel) loadDocument(path string) (*document.Document, error) {
	for _, tab := range m.tabs {
		if tab.path == path && tab.binaryTransition && !tab.symlink {
			return &document.Document{Path: path, Known: map[int]bool{}}, nil
		}
	}
	if path == m.filePath && m.documentSnapshot != nil {
		doc := document.FromContent(path, []byte(m.documentSnapshot.Content))
		doc.Symlink = m.documentSnapshot.Symlink
		return doc, nil
	}
	if path == overallCommentsPath {
		return overallCommentsDocument(), nil
	}
	if d, ok := m.attachments[path]; ok {
		return document.FromContent(path, []byte(d.Content)), nil
	}
	if m.source != nil {
		var conversion gitpkg.Textconv
		for _, tab := range m.tabs {
			if tab.path == path {
				conversion = tab.textconv
				break
			}
		}
		content, err := m.source.TextContent(path, conversion)
		if err != nil {
			return nil, err
		}
		return document.FromContent(path, content), nil
	}
	if m.patch != nil {
		if f := m.patch.File(path); f != nil {
			doc := document.FromContent(path, []byte(f.Content))
			doc.Known = f.Known
			return doc, nil
		}
		return nil, fmt.Errorf("file absent from diff: %s", path)
	}
	if !m.staged {
		return document.LoadEntry(path)
	}
	content, err := gitpkg.FileContentFromIndex(path)
	if err != nil {
		return nil, err
	}
	return document.FromContent(path, content), nil
}

func codeDiff(path, oldPath, ref string, staged bool) (*gitpkg.DiffInfo, error) {
	if staged {
		return gitpkg.DiffFileStaged(path, oldPath)
	}
	return gitpkg.DiffFile(path, oldPath, ref)
}

func (m AppModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg.(type) {
	case tea.KeyPressMsg, tea.MouseClickMsg, tea.MouseReleaseMsg:
		m.actionInput = true
	}
	model, cmd := m.updateFrame(msg)
	var flash *actionFlash
	switch app := model.(type) {
	case AppModel:
		flash = app.actionFlash
		app.actionInput = false
		model = app
	case *AppModel:
		flash = app.actionFlash
		app.actionInput = false
	}
	if expire := flash.schedule(m.actionFlash); expire != nil {
		cmd = tea.Sequence(expire, cmd)
	}
	return model, cmd
}

func (m AppModel) updateFrame(msg tea.Msg) (tea.Model, tea.Cmd) {
	if press, ok := msg.(tea.KeyPressMsg); ok && key.Matches(press, keys.EditConfig) {
		m.actionFlash = nil
		return m, openConfigEditor()
	}
	if result, ok := msg.(configEditorFinishedMsg); ok {
		if m.trustDialog != nil {
			return m, m.trustDialog.finishConfigEdit(result, true)
		}
		if result.err != nil {
			return m, m.flashError(result.err.Error())
		}
		if !result.changed {
			return m, nil
		}
		cmd := m.setFooterNoticeFor(configEditorNotice, true, configEditorNoticeDuration)
		m.relayoutNotice()
		return m, cmd
	}
	if m.trustDialog != nil {
		m.trustDialog.dismissConfigNotice(msg)
	}
	if handled, cmd := m.handleExitMenu(msg); handled {
		return m, cmd
	}
	if handled, cmd := m.handleHelpOverlay(msg); handled {
		return m, cmd
	}
	switch msg := msg.(type) {
	case actionFlashExpiredMsg:
		if m.actionFlash == msg.flash {
			m.actionFlash = nil
		}
		return m, nil
	case tea.MouseClickMsg:
		if flash := m.actionFlash; flash != nil && (m.modal != noModal && flash.modal != m.modal || flash.path != m.actionFile()) {
			// The new screen has not been shown yet.
			m.actionFlash = nil
			return m, nil
		}
		m.actionFlash = nil
	case tea.KeyPressMsg, tea.MouseWheelMsg, tea.WindowSizeMsg:
		m.actionFlash = nil
	}
	if m.scrollDrag != nil {
		switch input := msg.(type) {
		case tea.MouseClickMsg, tea.KeyPressMsg, tea.WindowSizeMsg, tea.BlurMsg:
			m.scrollDrag = nil
			m.paneResize = paneResizeDrag{}
		case tea.MouseMotionMsg:
			m.chooseBorderDrag(input.Mouse())
		case tea.MouseReleaseMsg:
			m.chooseBorderDrag(input.Mouse())
		}
	}
	if motion, ok := msg.(tea.MouseMotionMsg); ok && m.paneResize.divider != noDivider && m.scrollDrag == nil {
		cmd := m.queuePaneResize(motion.Mouse())
		return m, cmd
	}
	if frame, ok := msg.(paneResizeFrameMsg); ok && frame.view != m.paneResize.view {
		return m, nil
	}
	if m.paneResize.view != nil {
		m.paneResize.view.ready = false
	}
	if tick, ok := msg.(editorDraftTick); ok {
		cmd := m.autosaveEditor(tick)
		return m, cmd
	}
	if frame, ok := msg.(wheelFrameMsg); ok {
		if m.wheelFrame != nil && m.wheelFrame == frame.frame {
			if m.wheelFrame.stoppedWheel.Button == tea.MouseNone {
				m.wheelFrame = nil
			} else {
				// Show the final position even if reaching the limit ended the burst.
				m.wheelFrame.ready = false
			}
		}
		return m, nil
	}
	var frameCmd tea.Cmd
	if wheel, ok := msg.(tea.MouseWheelMsg); ok && (m.modal == noModal || m.modal == helpModal) &&
		(wheel.Button == tea.MouseWheelUp || wheel.Button == tea.MouseWheelDown) {
		if frame := m.wheelFrame; frame != nil && frame.stoppedWheel.Button != tea.MouseNone {
			if wheel.Mouse() == frame.stoppedWheel && !m.images.input.confirmed {
				return m, nil
			}
			m.wheelFrame = nil
		}
		if m.wheelFrame == nil {
			frame := &wheelFrame{}
			if m.modal == helpModal {
				// Help refreshes this frame only when its offset changes.
				_, frame.helpScrollLimit = m.helpScrollBounds()
				frame.headerHeight = m.headerHeight()
			} else {
				// Scrolling a read-only document without threads only moves its viewport.
				if m.readOnly && len(m.tabs) == 1 && m.tab().state != nil && len(m.tab().state.Comments) == 0 {
					frame.headerHeight = m.headerHeight()
				}
				frameCmd = tea.Tick(time.Second/60, func(time.Time) tea.Msg { return wheelFrameMsg{frame} })
			}
			m.wheelFrame = frame
		}
	} else {
		m.wheelFrame = nil
	}
	emptyBefore := m.modal == finishModal && m.modalFocus == finishText && m.modalTextarea.Value() == ""
	selectionBefore := m.rangeSelecting()
	noticeBefore := m.notice.generation
	previousHeaderHeight := m.headerHeight()
	previousFolder := m.folder.pane
	previousFooterHeight := -1
	if (m.wheelFrame == nil || m.notice.text != "") && (len(m.tabs) > 0 || m.browser != nil) && m.width > 0 && m.height > 0 {
		previousFooterHeight = m.footerHeight()
	}
	model, cmd := m.update(msg)
	// settle runs what follows every update, comparing the updated model with
	// the state captured above.
	settle := func(app *AppModel) tea.Cmd {
		app.dismissFooterNoticeOnInput(msg, noticeBefore)
		selectionCmd := app.selectionNotice(msg, selectionBefore, noticeBefore)
		cmd := tea.Batch(cmd, app.syncFolderPreview(), app.prepareFolderSearch())
		app.syncTableMode()
		if p := app.story.viewer; p != nil && (app.storyFocused() || p.isearch.active || !app.storyViewerActive()) {
			app.syncStoryViewer()
		}
		if previousFolder != nil && previousFolder != app.folder.pane {
			previousFolder.isearch.cancelFolderScan()
			cmd = tea.Batch(cmd, app.releaseRetiredMarkdownImages(previousFolder.tabs))
		}
		app.updateFinishVerdictOnInput(emptyBefore)
		draftCmd := app.scheduleEditorDraft()
		app.refreshCompletion()
		app.refreshScreenLayout(previousHeaderHeight, previousFooterHeight)
		app.syncStoryFrontmatter()
		app.markVisibleForms()
		reloadCmd := app.resumeReload()
		return tea.Batch(frameCmd, cmd, selectionCmd, draftCmd, reloadCmd, app.checkboxFeedback(m.checkboxFollowup), app.syncViewWatch(), app.prepareFileBrowser(), app.prepareReviewSearchFile(), app.prepareImage(),
			app.prepareWikiEmbeds(), app.prepareMarkdownFilters(), app.schedulePreviewRefresh(), app.scheduleEditorImages(), app.prepareCommentImages(), app.checkCommentImageBudget(), app.prepareLightbox(), app.errorBell(m.err, msg),
			app.sourceFlash.schedule(m.sourceFlash))
	}
	switch app := model.(type) {
	case AppModel:
		cmd = settle(&app)
		return app, cmd
	case *AppModel:
		return app, settle(app)
	}
	return model, cmd
}

func (m AppModel) errorBell(previous error, msg tea.Msg) tea.Cmd {
	if m.err == nil {
		return nil
	}
	if previous == nil || previous.Error() != m.err.Error() {
		return tea.Raw("\a")
	}
	if key, ok := msg.(tea.KeyPressMsg); ok && m.finishSaveFailed && (key.String() == "enter" || key.String() == "y") {
		return tea.Raw("\a")
	}
	return nil
}

func (m *AppModel) refreshScreenLayout(previousHeaderHeight, previousFooterHeight int) {
	if (len(m.tabs) > 0 || m.browser != nil) && m.width > 0 && (m.headerHeight() != previousHeaderHeight ||
		previousFooterHeight >= 0 && m.footerHeight() != previousFooterHeight) {
		m.recalculateLayout()
		if p := m.folder.pane; p != nil {
			p.scrollToCursor()
		} else if len(m.tabs) > 0 {
			m.rebuildContent()
			m.scrollToCursor()
		}
	}
}

func (m AppModel) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	msg, cmd := m.images.decodeResponse(msg)
	if msg == nil {
		return m, cmd
	}
	if replay, ok := msg.(imageResponseReplayMsg); ok {
		var commands []tea.Cmd
		for _, key := range replay.keys {
			model, cmd := m.updateMessage(key)
			switch app := model.(type) {
			case AppModel:
				m = app
			case *AppModel:
				m = *app
			}
			commands = append(commands, cmd)
		}
		return m, tea.Batch(commands...)
	}
	return m.updateMessage(msg)
}

func (m AppModel) updateMessage(msg tea.Msg) (tea.Model, tea.Cmd) {
	if p := m.trustDialog; p != nil {
		switch input := msg.(type) {
		case tea.WindowSizeMsg:
			p.size = input
		case tea.KeyPressMsg, tea.MouseClickMsg, tea.MouseWheelMsg:
			cmd := m.updateTrustDialog(msg)
			return m, cmd
		case tea.PasteMsg, tea.MouseMotionMsg, tea.MouseReleaseMsg:
			return m, nil
		}
	}
	m.forgetMovedColumn()
	switch input := msg.(type) {
	case tea.MouseClickMsg:
		if m.activateTableHover(input.Mouse()) {
			return m, nil
		}
		m.tableHover = nil
		if input.Button != tea.MouseLeft || input.X != m.tableClick.x || input.Y != m.tableClick.y {
			m.tableClick = tableDividerClick{}
		}
	case tea.KeyPressMsg, tea.MouseWheelMsg, tea.WindowSizeMsg, tea.BlurMsg:
		m.tableClick = tableDividerClick{}
		m.tableHover = nil
	case tea.MouseMotionMsg:
		m.tableHover = nil
		if input.Button == tea.MouseNone {
			mouse := input.Mouse()
			m.tableHover = &mouse
		}
	}
	if click, ok := msg.(tea.MouseClickMsg); ok && click.Button == tea.MouseLeft &&
		(click.Y >= m.height-2 || m.linkNav != nil) && (!m.isearch.active || m.modal != noModal) {
		if m.modal == noModal || click.X != m.modalOpeningClick.X || click.Y != m.modalOpeningClick.Y ||
			time.Since(m.modalOpenedAt) >= modalClickGuard {
			screen, layout := m.renderReviewScreen()
			if region, ok := layout.footerKeyAt(click.Mouse()); ok && (!m.isearch.active || key.Matches(region.key, keys.Help)) {
				if handled, cmd := m.handleExitMenu(region.key); handled {
					return m, cmd
				}
				if handled, cmd := m.handleHelpOverlay(region.key); handled {
					return m, cmd
				}
				m.flashActionRegions(screen, []mouseRect{region.rect})
				// Keep the click feedback when the key also has a visible control.
				m.actionInput = false
				m.modalOpeningClick, m.modalOpenedAt = click.Mouse(), time.Now()
				msg = region.key
			}
		}
	}
	if m.resizeStart != nil {
		switch input := msg.(type) {
		case tea.KeyPressMsg:
			m.resizeKey(input)
			return m, nil
		case tea.MouseClickMsg, tea.MouseReleaseMsg, tea.MouseMotionMsg, tea.MouseWheelMsg, tea.PasteMsg:
			return m, nil
		}
	}
	if m.tableResize != nil {
		if handled, cmd := m.handleTableResizeInput(msg); handled {
			return m, cmd
		}
	}
	if m.linkNav != nil {
		if handled, cmd := m.handleLinkNavInput(msg); handled {
			return m, cmd
		}
	}
	if m.browser != nil {
		switch msg.(type) {
		case tea.KeyPressMsg, tea.MouseClickMsg:
			m.browser.pendingDir = ""
		}
	}
	if result, ok := msg.(prCheckedMsg); ok {
		return m.finishPRCheck(result)
	}
	if m.prCheck.cancel != nil {
		switch input := msg.(type) {
		case tea.KeyPressMsg:
			if input.String() == "esc" || input.String() == "ctrl+c" {
				m.cancelPRCheck()
			}
			return m, nil
		case tea.PasteMsg, tea.MouseClickMsg, tea.MouseReleaseMsg, tea.MouseMotionMsg, tea.MouseWheelMsg:
			return m, nil
		}
	}
	if m.commitRequest != nil {
		switch msg.(type) {
		case tea.KeyPressMsg, tea.MouseClickMsg, tea.PasteMsg:
			if m.commitRequest.draft != nil {
				return m, nil
			}
			m.commitRequest = nil
		}
	}
	if m.comparison.active() {
		switch msg.(type) {
		case reloadMsg:
			// Keep the range's session snapshot stable during commit edits.
			parent := m.comparison.review
			result := msg.(reloadMsg)
			if result.request == parent.reload.request {
				parent.reload.busy = false
				parent.reload.pending = parent.reload.pending || !result.automatic && !result.editor
				parent.reload.editorPending = parent.reload.editorPending || result.editor
				parent.reload.dirty = parent.reload.dirty || result.automatic
			}
			return m, nil
		case watchReadyMsg, watchChangedMsg, documentsLoadedMsg, prWatchTick, prWatchResult:
			updated, cmd := m.comparison.review.updateMessage(msg)
			parent := updated.(AppModel)
			m.comparison.review = &parent
			return m, cmd
		}
	}
	if result, ok := msg.(commitLoadedMsg); ok {
		cmd := m.finishCommitLoad(result)
		return m, cmd
	}
	if m.clipboardPending {
		switch input := msg.(type) {
		case tea.KeyPressMsg:
			if input.String() == "esc" || input.String() == "ctrl+c" {
				m.clipboardPending = false
				m.clipboardStatus = ""
			}
			return m, nil
		case tea.PasteMsg, tea.MouseClickMsg, tea.MouseMotionMsg, tea.MouseReleaseMsg, tea.MouseWheelMsg:
			return m, nil
		}
	}
	if handled, cmd := m.storyImageMessage(msg); handled {
		return m, cmd
	}
	if handled, cmd := m.folderImageMessage(msg); handled {
		return m, cmd
	}
	switch msg := msg.(type) {
	case prWatchTick:
		cmd := m.pollPR(msg)
		return m, cmd
	case prWatchResult:
		if m.reload.watch && msg.epoch == m.reload.epoch {
			m.prCheck.polling = false
			if msg.generation == m.prCheck.generation {
				m.prCheck.watchProblem = ""
				if msg.err == nil || errors.Is(msg.err, github.ErrRevisionChanged) {
					m.prCheck.changed = msg.err != nil
				} else {
					m.prCheck.watchProblem = msg.err.Error()
				}
			}
			return m, m.schedulePRWatch(msg.epoch)
		}
		return m, nil
	case markdownPlacementMsg:
		cmd := m.finishMarkdownPlacement(msg)
		return m, cmd
	case commentImageBudgetMsg:
		cmd := m.releaseUnusedCommentImages(msg)
		return m, cmd
	case uv.KittyGraphicsEvent:
		if m.images.enabled && msg.Options.ID == msg.Options.PlacementID && string(msg.Payload) == "OK" {
			cmd := m.finishMarkdownPlacement(markdownPlacementMsg{id: msg.Options.ID})
			return m, cmd
		}
		if m.images.enabled && msg.Options.ID != m.images.probeID && strings.HasPrefix(string(msg.Payload), "ENOENT") {
			cmd := m.forgetImage(msg.Options.ID)
			return m, cmd
		}
		return m.updateImageCapability(msg)
	case tea.CursorPositionMsg, imageProbeMsg, imageProbeTimeoutMsg, imageProbeFrameMsg:
		return m.updateImageCapability(msg)
	case imageProbeSkippedMsg:
		if msg.id == m.images.probeID && m.images.checking {
			// A launcher may select the pane moments later. Let the pending
			// timeout retry while the pane is waiting for focus.
			m.images.retryOnFocus = msg.retryOnFocus
			m.images.checking = msg.retryOnFocus
			return m.finishImageCapability(nil)
		}
		return m, nil
	case tea.FocusMsg:
		if m.images.retryOnFocus && !m.images.enabled && !m.images.checking && !m.images.hidden && (len(m.tabs) > 0 || m.folder.note != nil) {
			return m, m.images.restartProbe()
		}
		return m, nil
	case tea.BlurMsg:
		m.projectHover = nil
		m.paneResize = paneResizeDrag{}
		m.setFileTreeHover("")
		return m, nil
	case imageLoadedMsg:
		return m.finishImageLoad(msg)
	case markdownVideoProbeMsg:
		c := m.finishMarkdownVideoProbe(msg)
		return m, c
	case imageInfoMsg:
		return m.finishImageInfo(msg)
	case imageTransmittedMsg:
		return m.finishImageTransmission(msg)
	case imageReadyMsg:
		return m.finishImagePlacement(msg)
	case markdownImagesMsg:
		return m.finishMarkdownImages(msg)
	case commentImageBoundaryMsg:
		m.finishCommentImageBoundary(msg)
		return m, nil
	case wikiEmbedsLoadedMsg:
		m.finishWikiEmbeds(msg)
		return m, nil
	case lightboxReadyMsg:
		m.finishLightboxPlacement(msg)
		return m, nil
	case lightboxLoadedMsg:
		return m, m.finishLightboxLoad(msg)
	case editorImagesMsg:
		m.finishEditorImagesDelay(msg)
		return m, nil
	case sourceJumpFlashExpiredMsg:
		if m.sourceFlash.generation == uint64(msg) {
			m.sourceFlash.active = false
		}
		return m, nil
	case noticeExpiredMsg:
		m.expireNotice(msg)
		return m, nil
	case *checkboxFollowup:
		cmd := m.finishCheckboxFeedback(msg)
		return m, cmd
	case externalOpenMsg:
		m.locationError = msg.status
		return m, nil
	case remoteLinkProbeMsg:
		if !msg.current(&m) {
			return m, nil
		}
		if msg.image {
			cmd := m.openImageWithSiblings(msg.imageTarget, m.lineImages(msg.imageTarget))
			return m, cmd
		}
		return m, m.openImageExternally(msg.imageTarget)
	case linkOpenErrorMsg:
		return m, m.reportLocationError(string(msg))
	case watchReadyMsg:
		return m.finishWatchStart(msg)
	case watchChangedMsg:
		return m.finishWatchChange(msg)
	case reloadMsg:
		cmd := m.finishReload(msg)
		return m, cmd
	case tea.BackgroundColorMsg:
		return m.applyBackgroundColor(msg)
	case tea.WindowSizeMsg:
		oldWidth := m.width
		attention := m.captureDiffAttention()
		m.paneResize = paneResizeDrag{}
		m.width = msg.Width
		m.height = msg.Height
		m.images.cell = cellPixelSize()
		m.recalculateLayout()
		if m.browser != nil && len(m.tabs) == 0 {
			m.syncFileTree()
		}
		if len(m.tabs) > 0 && m.tab().state != nil {
			m.rebuildContent()
			m.updateCommentSidebar()
			m.restoreDiffAttention(attention)
			m.focusStartupLocation()
			m.focusNewReply()
			if m.isearch.active && m.isearch.found && m.isearch.target == searchFiles {
				m.revealTableMatch()
			}
		}
		if m.comparison.active() {
			m.clearCommitSelection()
			m.moveCommitCursor(0)
			if m.isearch.active && m.isearch.target == searchCommitLog {
				m.isearchFromOrigin()
			}
		}
		if m.isearch.active && m.isearch.target.sidebar() {
			m.isearchFromOrigin()
		}
		if m.isearch.target == searchEditor && m.width != oldWidth {
			m.indexEditorSearch()
		}
		if m.dialogHelp != nil {
			m.dialogHelp.resize(m)
		}
		if m.isearch.target == searchHelp {
			if m.width != oldWidth {
				m.resizeHelpSearch()
			} else if m.isearch.found {
				m.revealHelpMatch()
			}
		}
		return m, nil

	case documentsLoadedMsg:
		return m.finishDocumentsLoad(msg)
	case folderLoaded:
		m.showFolderPreview(msg)
		return m, nil
	case browserDirectoryLoaded:
		return m, m.finishBrowserDirectory(msg)
	case ignoredTabsLoaded:
		m.finishIgnoredTabs(msg)
		return m, nil
	case projectSearchDue:
		if m.search != nil && (m.sidebarView == projectSearchView || m.search.reviewOpen) && m.search.request == int(msg) {
			cmd := m.search.run(true)
			return m, cmd
		}
		return m, nil
	case projectResults:
		cmd := m.receiveProjectResults(msg)
		return m, cmd
	case projectTypes:
		if m.search == nil {
			return m, nil
		}
		m.search.types = msg
		m.search.refreshTypes()
		return m, nil
	case projectPreview:
		m.showProjectPreview(msg)
		return m, nil
	case reviewSearchFileLoaded:
		m.finishReviewSearchFile(msg)
		return m, nil
	case browserSearchResult:
		m.finishBrowserSearch(msg)
		return m, nil
	case previewRefreshTick:
		m.previewRefreshTimer = false
		if m.reload.watch {
			m.refreshGenerated(false)
		}
		return m, nil
	case markdownFiltersLoaded:
		m.finishMarkdownFilters(msg)
		return m, nil
	case viewLinkLoadedMsg:
		return m, m.finishViewLink(msg)
	case viewPageLoadedMsg:
		if p := m.folder.pane; p != nil && p.browsing.pendingPage == msg.source {
			return m, m.finishFolderPage(msg)
		}
		return m, m.finishViewPage(msg)
	case wikiLinkResolvedMsg:
		return m, m.finishWikiLink(msg)

	case expandedContextMsg:
		return m, m.finishContext(msg)

	case applicationTestResult:
		return m, m.finishApplicationTest(msg)
	case sourceEditorReadyMsg:
		if msg.err != nil {
			return m, m.reportLocationError(msg.err.Error())
		}
		return m, tea.ExecProcess(msg.cmd, func(err error) tea.Msg {
			if msg.cleanup != nil {
				msg.cleanup()
			}
			if err != nil {
				err = fmt.Errorf("%s: %w", filepath.Base(msg.cmd.Path), err)
			}
			return sourceEditorFinishedMsg{err: err, reloadPath: msg.reloadPath}
		})

	case sourceEditorFinishedMsg:
		return m, m.finishSourceEditor(msg)

	case clipboardImageMsg:
		cmd := m.finishClipboardImage(msg)
		return m, cmd

	case lineEditorPasteMsg:
		return m, m.finishLineEditorPaste(msg)

	case editorFinishedMsg:
		m.killRing.interrupt()
		m.finishExternalEdit(msg)
		return m, nil

	case errMsg:
		m.err = msg.err
		return m, nil

	case isearchHistorySaveFailedMsg:
		return m, m.flashWarning("Search history not saved: " + msg.err.Error())

	case tea.MouseClickMsg:
		m.controlXPending = false
		m.killRing.interrupt()
		handled, cmd := m.handleISearchMouse(msg.Mouse())
		if handled {
			return m, cmd
		}
		if m.isearch.active && m.modal == noModal && msg.Mouse().Button == tea.MouseLeft {
			cmd = tea.Batch(cmd, m.exitISearch(false))
		}
		if m.tableResize != nil && m.tableResize.searching && m.activePaneSearch() == nil {
			if m.focusTableCellAtMouse(msg.Mouse()) {
				return m, cmd
			}
			m.leaveTableMode()
		}
		model, clickCmd := m.handleMouseClick(msg)
		return model, tea.Batch(cmd, clickCmd)
	case tea.MouseMotionMsg:
		if m.scrollDrag != nil {
			cmd := m.dragScrollbar(msg.Mouse(), false)
			return m, cmd
		}
		m.updateProjectHover(msg.Mouse())
		m.killRing.interrupt()
		return m.handleMouseMotion(msg)
	case paneResizeFrameMsg:
		m.paneResize.pending = false
		m.resizePane(m.paneResize.mouse)
		return m, nil
	case tea.MouseReleaseMsg:
		m.killRing.interrupt()
		if m.scrollDrag != nil {
			cmd := m.dragScrollbar(msg.Mouse(), true)
			return m, cmd
		}
		return m.handleMouseRelease(msg)
	case tea.MouseWheelMsg:
		m.killRing.interrupt()
		return m.handleMouseWheel(msg)

	case tea.KeyPressMsg:
		kill, _ := killDirection(msg, m.modalTextarea.KeyMap)
		editing := m.isTextModal() && m.modalFocus == 0
		if editor := m.focusedLineEditor(); editor != nil {
			kill, _ = lineEditorKill(msg, editor.input.KeyMap)
			editing = true
		}
		if !editing || (!kill && msg.String() != "ctrl+y" && msg.String() != "alt+y" && msg.String() != "alt+w") {
			m.killRing.interrupt()
		}
		return m.handleKeyPress(msg)
	case tea.PasteMsg:
		m.controlXPending = false
		if p := m.activePaneSearch(); p != nil && p != &m && m.modal == noModal {
			if p.isearch.editing {
				p.isearchInput.paste(msg.Content)
			} else {
				p.isearchPaste(msg.Content)
			}
			return m, nil
		}
		if m.projectSearchFocused() {
			if editor := m.focusedLineEditor(); editor != nil {
				editor.paste(msg.Content)
				return m, m.search.edited()
			}
			return m, nil
		}
		if m.isearch.active && (m.modal == noModal || m.isearch.target.modalSearch()) {
			m.killRing.interrupt()
			if m.isearchPagePrompt() {
				return m, nil
			}
			if m.isearch.editing {
				m.isearchInput.paste(msg.Content)
				return m, nil
			}
			m.isearchPaste(msg.Content)
			return m, nil
		}
	}

	var cmd tea.Cmd
	if m.modal == gotoLineModal || m.modal == fileSelectModal {
		if paste, ok := msg.(tea.PasteMsg); ok {
			m.focusedLineEditor().paste(paste.Content)
			if m.modal == fileSelectModal {
				m.refreshFileSelect()
			}
		}
		return m, nil
	}
	if m.isTextModal() && m.modalFocus == 0 {
		before := m.modalTextarea.Value()
		cmd = m.updateModalTextarea(msg)
		if _, pasted := msg.(tea.PasteMsg); pasted || m.modalTextarea.Value() != before {
			m.killRing.interrupt()
		}
		return m, cmd
	}

	switch m.focused {
	case contentPane:
		m.contentViewport, cmd = m.contentViewport.Update(msg)
	case commentPane:
		if m.singleFileView() {
			m.outline.viewport, cmd = m.outline.viewport.Update(msg)
		} else if m.sidebarView == filesView {
			m.fileTree.viewport, cmd = m.fileTree.viewport.Update(msg)
		} else {
			m.commentViewport, cmd = m.commentViewport.Update(msg)
		}
	}

	return m, cmd
}

func (m *AppModel) handleKeyPress(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	m.projectHover = nil
	m.checkboxFollowup = nil
	if m.err != nil {
		if m.finishSaveFailed && (msg.String() == "enter" || msg.String() == "y") {
			return m.doFinish()
		}
		if msg.String() == "q" || msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		if m.finishSaveFailed && msg.String() == "esc" {
			m.err, m.finishSaveFailed, m.modal = nil, false, noModal
		}
		return m, nil
	}
	if handled, cmd := m.handleControlX(msg); handled {
		return m, cmd
	}
	if handled, cmd := m.handleMetaS(msg); handled {
		return m, cmd
	}
	if m.startTableModeKey(msg) {
		return m, nil
	}
	if handled, cmd := m.startLinkNavKey(msg); handled {
		return m, cmd
	}
	switch msg.String() {
	case "alt+#", "alt+shift+3", "alt+shift+#":
		if m.modal == noModal && m.canProjectSearch() {
			if search := m.activePaneSearch(); search != nil {
				return m, m.openProjectSearchFromISearch(search)
			}
			return m, m.openProjectSearch()
		}
	}
	if p := m.folder.pane; p != nil && p.isearch.active && m.modal == noModal {
		handled, cmd := p.handleISearchKey(msg)
		if handled {
			return m, cmd
		}
		if handled, next := m.tableKeyAfterSearch(msg); handled {
			return m, tea.Batch(cmd, next)
		}
		model, next := m.handleKeyPress(msg)
		return model, tea.Batch(cmd, next)
	}
	if p := m.story.viewer; p != nil && p.isearch.active && m.modal == noModal {
		p.killRing = m.killRing
		handled, cmd := p.handleISearchKey(msg)
		m.killRing = p.killRing
		m.syncStoryViewer()
		if handled {
			return m, cmd
		}
		if handled, next := m.tableKeyAfterSearch(msg); handled {
			return m, tea.Batch(cmd, next)
		}
		model, next := m.handleKeyPress(msg)
		return model, tea.Batch(cmd, next)
	}
	if handled, cmd := m.handleStoryNavigationKey(msg); handled {
		return m, cmd
	}
	if m.isearchPagePrompt() {
		return m, m.answerISearchPageKey(msg)
	}
	if key.Matches(msg, keys.ResizePane) && m.modal == noModal && !m.isearch.active && m.focusedLineEditor() == nil {
		return m, m.startKeyboardResize()
	}
	if m.modal == noModal && !m.isearch.active && m.canProjectSearch() {
		switch msg.String() {
		case "f3":
			cmd := m.openProjectSearch()
			return m, cmd
		}
		if m.sidebarView == projectSearchView && m.sidebarVisible() {
			s := m.search
			if s.prefix {
				s.prefix = false
				if msg.String() == "s" {
					return m, m.toggleSmartCase()
				}
				if msg.String() == "h" {
					m.flashActionRect(m.ignoredButtonRect())
					return m, m.toggleIgnoredFiles()
				}
				return m, s.toggleMode(msg.String())
			}
			switch msg.String() {
			case "alt+s":
				s.prefix = true
				return m, nil
			case "alt+A", "alt+shift+a", "alt+shift+A":
				cmd := m.toggleProjectPins()
				return m, cmd
			case "alt+L", "alt+shift+l", "alt+shift+L":
				s.nextLayout()
				return m, nil
			}
		}
		editing := m.projectSearchFocused() && m.search.field != hitsField
		if !editing && (len(m.tabs) == 0 || !m.tab().selecting) {
			if isPinKey(msg) && m.folder.pane == nil && (m.browser != nil || m.projectSearchFocused() || m.focusedReviewSearchFile()) {
				cmd := m.toggleFocusedPin()
				return m, cmd
			}
			if m.browser != nil && m.cyclePinnedTab(msg) {
				return m, nil
			}
			if m.browser != nil && m.readOnly && m.focused == commentPane && m.sidebarView == filesView {
				switch {
				case key.Matches(msg, keys.NextChange):
					m.stepPinnedTab(1, false)
					return m, nil
				case key.Matches(msg, keys.PrevChange):
					m.stepPinnedTab(-1, false)
					return m, nil
				}
			}
		}
	}
	if m.modal == noModal && !m.isearch.active {
		search := m.projectSearchFocused()
		switch msg.String() {
		case "a":
			if !search || m.search.field == hitsField {
				return m, m.openFocusedSource(false)
			}
		case "alt+a":
			if m.canAskAI() {
				return m, m.beginAskAI()
			}
			return m, m.openFocusedSource(false)
		case "alt+e":
			return m, m.openFocusedSource(true)
		case "alt+T", "alt+shift+t", "alt+shift+T":
			m.openTrustDialog()
			return m, nil
		}
		if search {
			cmd := m.projectKey(msg)
			return m, cmd
		}
		if m.search != nil && m.search.reviewOpen && msg.String() == "esc" && !m.rangeSelecting() {
			return m, m.closeProjectSearch()
		}
	}
	if m.folder.pane != nil && m.modal == noModal && !m.isearch.active {
		if handled, cmd := m.folderPreviewKey(msg); handled {
			return m, cmd
		}
	}
	if key.Matches(msg, keys.CancelSelection) {
		if m.rangeSelecting() {
			m.cancelRangeSelection()
			m.locationError, m.clipboardStatus = "", ""
			return m, m.setFooterNotice("Selection cleared", false)
		}
		if m.modal != noModal && !m.isearch.active {
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		}
	}
	if m.modal != noModal && !m.isearch.active {
		m.flashModalKeyButton(msg)
	}
	if m.modal == diffScopeModal || m.modal == commitPickerModal {
		return m, m.pickerKey(msg)
	}
	if m.modal == gotoLineModal || m.modal == openSourceModal || m.modal == openExternalModal || m.modal == openViewerModal {
		return m.handleLocationModal(msg)
	}
	if m.modal == fileSelectModal {
		return m.handleFileSelectModal(msg)
	}
	if m.modal == formListModal {
		return m.handleFormListKey(msg)
	}
	if m.modal == referenceMenuModal {
		return m.handleReferenceMenuKey(msg)
	}
	m.locationError = ""
	if m.modal == lightboxModal {
		return m.handleLightboxKey(msg)
	}
	if m.hoveredCommentAdd != nil {
		m.hoveredCommentAdd = nil
		m.rebuildContent()
	}
	m.setFileTreeHover("")
	if m.modal == helpModal {
		close, cmd := m.helpKey(msg)
		if close {
			m.modal = noModal
		}
		return m, cmd
	}
	if m.isearch.target == searchEditor && m.isearch.active {
		handled, cmd := m.handleISearchKey(msg)
		if handled {
			return m, cmd
		}
		model, next := m.handleKeyPress(msg)
		return model, tea.Batch(cmd, next)
	}
	if m.modal == discardChangesModal {
		return m.handleDiscardChangesModal(msg)
	}
	if m.modal == deleteConfirmModal {
		return m.handleDeleteConfirmModal(msg)
	}
	if m.modal == commentModal || m.modal == fileCommentModal || m.modal == replyModal || m.modal == editModal || m.modal == formTextModal {
		return m.handleTextModal(msg)
	}
	if m.modal == finishModal {
		return m.handleFinishModal(msg)
	}
	if m.modal == finishResolveModal || m.modal == finishAbortModal {
		return m.handleFinishConfirmationKey(msg)
	}
	if m.modal == finishFormsModal {
		return m.handleFinishFormsKey(msg)
	}

	if m.isearch.active && (m.isearch.target == searchCommitLog || m.isearch.target.sidebar() || m.isearch.browser != nil) {
		handled, cmd := m.handleISearchKey(msg)
		if handled {
			return m, cmd
		}
		if handled, next := m.tableKeyAfterSearch(msg); handled {
			return m, tea.Batch(cmd, next)
		}
		model, next := m.handleKeyPress(msg)
		return model, tea.Batch(cmd, next)
	}
	if m.modal == noModal && !m.isearch.active {
		m.flashReviewKeyButton(msg)
		if key.Matches(msg, keys.CommitPicker) {
			return m, m.openCommitPicker()
		}
		if key.Matches(msg, keys.RoundScope) {
			return m, m.openDiffScope()
		}
		if handled, cmd := m.commitPanelKey(msg); handled {
			return m, cmd
		}
		if m.browser != nil && (len(m.tabs) == 0 || !m.tab().selecting) {
			if key.Matches(msg, keys.PrevTab, keys.NextTab) {
				step := 1
				if key.Matches(msg, keys.PrevTab) {
					step = -1
				}
				if m.focused == contentPane && m.sidebarView == projectSearchView {
					s := m.search
					if len(s.hits) > 0 {
						cmd := m.previewProjectHit(s.movedHit(step))
						return m, cmd
					}
					return m, nil
				}
				m.browser.step = step
				return m, nil
			}
		}
		switch {
		case key.Matches(msg, keys.Reload):
			if m.prCheck.check != nil && !m.comparison.active() {
				return m.beginPRCheck(prCheckReload, "")
			}
			return m, m.requestReload(true)
		case key.Matches(msg, keys.Watch):
			return m, m.toggleWatch()
		}
	}
	if len(m.tabs) == 0 {
		if m.browser != nil {
			if key.Matches(msg, keys.Help) {
				m.modal = helpModal
				return m, nil
			}
			switch msg.String() {
			case "#":
				m.toggleLineNumbers()
				return m, nil
			case "I":
				return m, m.toggleImages()
			case "alt+left", "alt+b", "alt+shift+b", "alt+shift+B", "alt+B":
				return m, m.stepViewHistory(false)
			case "alt+right", "alt+f", "alt+shift+f", "alt+shift+F", "alt+F":
				return m, m.stepViewHistory(true)
			case "ctrl+s", "ctrl+r":
				m.startBrowserISearch(msg.String() == "ctrl+s")
				return m, nil
			case "/", "?":
				m.startISearch(msg.String() == "/")
				return m, nil
			}
			if m.handleFileTreeKey(msg) {
				return m, nil
			}
		}
		if key.Matches(msg, keys.VisualMode) {
			return m, m.flashError("Line selection requires a source line")
		}
		if key.Matches(msg, keys.Quit) {
			m.leaveCommit()
			if m.readOnly {
				return m, tea.Quit
			}
			m.openFinishModal()
		}
		return m, nil
	}

	// Scrolling a block must also preserve a selection when it reaches an edge.
	if m.modal == noModal && !m.isearch.active && m.focused == contentPane && key.Matches(msg, keys.ScrollLeft, keys.ScrollRight) {
		m.handleHorizontalScrollKey(msg)
		return m, nil
	}
	if m.stepFocusedMarkdownPanel(msg.String()) {
		return m, nil
	}
	if m.handleCaretKey(msg) {
		return m, nil
	}
	if m.story.selection.hasText() {
		switch {
		case !m.readOnly && (key.Matches(msg, keys.Confirm) || msg.String() == "c"):
			m.openStoryQuotedComment()
			return m, nil
		case key.Matches(msg, keys.Copy):
			return m, m.copySelectedText()
		case key.Matches(msg, keys.Cancel):
			m.clearStoryTextSelection()
			return m, nil
		default:
			m.clearStoryTextSelection()
		}
	}
	if m.hasTextSelection() && !m.readOnly && key.Matches(msg, keys.Confirm) && m.focused == contentPane {
		cmd := m.openLineComment()
		return m, cmd
	}
	if m.textSelection.active && !key.Matches(msg, keys.Copy, keys.Cancel) {
		m.rememberCaretColumn()
		m.clearTextSelection()
	}
	if m.isearch.active {
		handled, cmd := m.handleISearchKey(msg)
		if handled {
			return m, cmd
		}
		if handled, next := m.tableKeyAfterSearch(msg); handled {
			return m, tea.Batch(cmd, next)
		}
		if cmd != nil {
			// The key left the search; keep its save notice while handling the key.
			model, next := m.handleReviewKey(msg)
			return model, tea.Batch(cmd, next)
		}
	}
	return m.handleReviewKey(msg)
}

// handleReviewKey handles a key outside dialogs and search mode.
func (m *AppModel) handleReviewKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	t := m.tab()
	if cmd, handled := m.handleViewedFocusKey(msg); handled {
		return m, cmd
	}
	if msg.String() == "alt+h" && m.selectSourceBlock() {
		return m, nil
	}
	switch msg.String() {
	case "alt+up", "alt+down", "alt+left", "alt+b", "alt+right", "alt+f":
		if m.focused == contentPane && !t.selecting && !t.cursorOnAnnotation && t.cursorSide == "" && m.moveRank(t.cursorLine, msg.String()) {
			return m, nil
		}
	}
	switch msg.String() {
	case "alt+left", "alt+b", "alt+shift+b", "alt+shift+B", "alt+B":
		return m, m.stepViewHistory(false)
	case "alt+right", "alt+f", "alt+shift+f", "alt+shift+F", "alt+F":
		return m, m.stepViewHistory(true)
	}
	if redo, matched := editHistoryKey(msg); matched {
		m.restoreAtCursor(redo)
		return m, nil
	}
	if msg.String() == "ctrl+y" {
		m.restoreAtCursor(true)
		return m, nil
	}
	switch msg.String() {
	case "ctrl+s", "/", "ctrl+r", "?":
		if t.doc != nil || t.searchFile || m.sidebarSearchTarget().sidebar() {
			m.startISearch(msg.String() == "ctrl+s" || msg.String() == "/")
			return m, nil
		}
	}
	if (msg.String() == "space" || msg.String() == " ") && m.focused == contentPane {
		if t.selecting && m.toggleFormSelection() {
			return m, nil
		}
		if !t.selecting && !t.cursorOnAnnotation && t.cursorSide == "" && m.toggleForm(t.cursorLine) {
			return m, nil
		}
	}
	if msg.String() == "enter" && m.focused == contentPane && !t.selecting && !t.cursorOnAnnotation &&
		m.toggleMarkdownFold(lineRef{line: t.cursorLine, side: t.cursorSide}) {
		return m, nil
	}
	if contextSide(t.cursorSide) && m.focused == contentPane {
		switch msg.String() {
		case "left", "right":
			actions := m.contextActions(t, t.cursorLine)
			if len(actions) == 2 {
				t.cursorSide = actions[0].side
				if msg.String() == "right" {
					t.cursorSide = actions[1].side
				}
				m.rebuildContent()
			}
			return m, nil
		case "enter":
			return m, m.expandContext(lineRef{line: t.cursorLine, side: t.cursorSide})
		}
	}
	if msg.String() == "alt+g" {
		return m, m.openGotoLine()
	}
	if msg.String() == "u" && m.focused == contentPane && !m.viewedFocused {
		return m, m.toggleMarkdownLine()
	}
	if key.Matches(msg, keys.MarkdownSource) {
		return m, m.toggleMarkdownSource()
	}
	if msg.String() == "alt+G" || msg.String() == "alt+shift+g" || msg.String() == "alt+shift+G" {
		m.focusOutline()
		return m, nil
	}
	if msg.String() == "@" {
		return m, m.copyReference()
	}
	if key.Matches(msg, keys.Copy) {
		return m, m.copyFocusedContent()
	}
	if !t.selecting {
		if cmd, handled := m.handleStoryKey(msg); handled {
			return m, cmd
		}
	}
	if (msg.String() == "o" || msg.String() == "alt+o") && !t.selecting {
		return m, m.openReferenceAtCursor()
	}
	if msg.String() == "alt+p" && m.multiFile {
		return m, m.openFileSelect()
	}
	if key.Matches(msg, keys.FileTree) && !t.selecting {
		m.toggleSidebarView()
		return m, nil
	}
	if m.focused == commentPane && m.sidebarView == filesView && !t.selecting {
		if m.browser == nil && m.session != nil && !m.readOnly && !m.outline.focused && len(m.fileTree.rows) > 0 &&
			(msg.String() == "space" || msg.String() == " ") {
			row := m.fileTree.rows[m.fileTree.cursor]
			if !row.isDir {
				return m, m.toggleViewed(&m.tabs[row.tabIndex])
			}
			return m, nil
		}
		if m.handleFilesSidebarKey(msg) {
			return m, nil
		}
	}
	if m.handleCommentKey(msg) {
		return m, nil
	}
	if m.handleHorizontalScrollKey(msg) {
		return m, nil
	}

	if msg.String() == "ctrl+pgup" || msg.String() == "ctrl+pgdown" {
		direction := 1
		if msg.String() == "ctrl+pgup" {
			direction = -1
		}
		if id := m.selectedCommentID(); id != "" {
			m.scrollThread(threadViewKey{id: id, sidebar: m.focused == commentPane}, direction, true)
		}
		return m, nil
	}

	switch {
	case key.Matches(msg, keys.Quit):
		m.leaveCommit()
		if m.readOnly {
			return m, tea.Quit
		}
		// Finishing is an explicit act: q opens the Approve/Finish modal.
		m.openFinishModal()
		return m, nil

	case key.Matches(msg, keys.Cancel):
		// Esc cancels selection
		if m.textSelection.active {
			m.clearTextSelection()
			return m, nil
		}
		if t.selecting {
			t.selecting = false
			m.rebuildContent()
			return m, nil
		}
		return m, nil

	case key.Matches(msg, keys.Help):
		m.helpOffset = 0
		m.modal = helpModal
		return m, nil

	case msg.String() == "#":
		m.toggleLineNumbers()
		return m, nil
	case (msg.String() == "left" || msg.String() == "right") && m.focused == contentPane && m.splitPatchDocument(t):
		m.movePatchDocumentSide(msg.String() == "left")
		return m, nil
	case (msg.String() == "left" || msg.String() == "right") && m.focused == contentPane && m.alternateDiff(t):
		return m, m.moveDiffSide(msg.String() == "left")
	case key.Matches(msg, keys.Images):
		cmd := m.toggleImages()
		return m, cmd

	case key.Matches(msg, keys.CommentDisplay):
		m.toggleCommentView()
		return m, nil
	case key.Matches(msg, keys.OpenAll):
		m.toggleOpenAll()
		return m, nil

	case key.Matches(msg, keys.Tab):
		if !t.selecting {
			if m.singleFileView() && len(m.outline.rows) == 0 {
				return m, nil
			}
			if m.viewMode {
				m.viewMode = false
				m.recalculateLayout()
			}
			if m.focused == contentPane {
				m.focused = commentPane
			} else {
				m.focused = contentPane
			}
			m.updateCommentSidebar()
			m.rebuildContent()
		}
		return m, nil

	case key.Matches(msg, keys.VisualMode):
		return m, m.toggleLineSelection()

	case key.Matches(msg, keys.FormList):
		m.openFormList()
		return m, nil

	case key.Matches(msg, keys.FileComment):
		if !t.selecting && t.state != nil {
			m.openFileComment()
		}
		return m, nil

	case key.Matches(msg, keys.Delete):
		if !t.selecting {
			m.openSelectedCommentDelete()
		}
		return m, nil
	}

	// Tab switching (multi-file mode)
	if m.multiFile && !t.selecting {
		switch {
		case key.Matches(msg, keys.PrevTab):
			m.selectTab(m.activeTab - 1)
			return m, nil
		case key.Matches(msg, keys.NextTab):
			m.selectTab(m.activeTab + 1)
			return m, nil
		}
	}

	if m.multiFile && m.focused == contentPane && !t.selecting {
		// Number keys 1-9 for direct tab access
		if s := msg.String(); len(s) == 1 && s[0] >= '1' && s[0] <= '9' {
			idx := int(s[0]-'0') - 1
			m.selectTab(idx)
			return m, nil
		}
	}

	if !t.selecting && m.handleReviewNavigationKey(msg) {
		return m, nil
	}

	// Content pane cursor movement (annotation-aware)
	if m.focused == contentPane && (t.doc != nil || t.cursorOnAnnotation) {
		if key.Matches(msg, keys.SelectVertical) {
			if !t.selecting {
				if cmd := m.toggleLineSelection(); !t.selecting {
					return m, cmd
				}
			}
			msg.Mod &^= tea.ModShift
		}
		moved := false
		switch {
		case key.Matches(msg, keys.PageDown):
			return m, m.scrollFilePage(1, false)
		case key.Matches(msg, keys.PageUp):
			return m, m.scrollFilePage(-1, false)
		case key.Matches(msg, keys.HalfPageDown):
			return m, m.scrollFilePage(1, true)
		case key.Matches(msg, keys.HalfPageUp):
			return m, m.scrollFilePage(-1, true)
		case key.Matches(msg, keys.Down):
			next, hasNext := m.adjacentLine(t, 1)
			if hasNext && t.selecting {
				if warning := t.extendingLineSelection(next); warning != "" {
					return m, m.flashWarning(warning)
				}
			}
			if t.cursorOnAnnotation {
				anns := m.annotationsAfterLine(t.cursorLine, t.cursorSide)
				if t.cursorAnnoIdx < len(anns)-1 {
					t.cursorAnnoIdx++
				} else {
					t.cursorOnAnnotation = false
					t.cursorAnnoIdx = 0
					if hasNext {
						t.cursorLine, t.cursorSide = next.line, next.side
					} else if m.focusViewedButton() {
						return m, nil
					}
				}
			} else {
				anns := m.annotationsAfterLine(t.cursorLine, t.cursorSide)
				if len(anns) > 0 && !t.selecting {
					t.cursorOnAnnotation = true
					t.cursorAnnoIdx = 0
				} else if hasNext {
					t.cursorLine, t.cursorSide = next.line, next.side
				} else if !t.selecting && m.focusViewedButton() {
					return m, nil
				}
			}
			moved = true
		case key.Matches(msg, keys.Up):
			if t.cursorOnAnnotation {
				if t.cursorAnnoIdx > 0 {
					t.cursorAnnoIdx--
				} else if t.cursorLine != 0 {
					t.cursorOnAnnotation = false
					t.cursorAnnoIdx = 0
				}
			} else {
				if prev, ok := m.adjacentLine(t, -1); ok {
					if t.selecting {
						if warning := t.extendingLineSelection(prev); warning != "" {
							return m, m.flashWarning(warning)
						}
					}
					anns := m.annotationsAfterLine(prev.line, prev.side)
					if len(anns) > 0 && !t.selecting {
						t.cursorLine, t.cursorSide = prev.line, prev.side
						t.cursorOnAnnotation = true
						t.cursorAnnoIdx = len(anns) - 1
					} else {
						t.cursorLine, t.cursorSide = prev.line, prev.side
					}
				} else if !t.selecting {
					if anns := m.annotationsAfterLine(0, ""); len(anns) > 0 {
						t.cursorLine, t.cursorSide = 0, ""
						t.cursorOnAnnotation, t.cursorAnnoIdx = true, len(anns)-1
					}
				}
			}
			moved = true
		case key.Matches(msg, keys.Top, keys.Bottom):
			if lines := m.visualLines(t); len(lines) > 0 {
				target := lines[0]
				if key.Matches(msg, keys.Bottom) {
					target = lines[len(lines)-1]
				}
				if !t.selecting {
					target = m.previewFocusRef(target)
				}
				if t.selecting {
					if warning := t.extendingLineSelection(target); warning != "" {
						return m, m.flashWarning(warning)
					}
				}
				t.cursorLine, t.cursorSide = target.line, target.side
			}
			t.cursorOnAnnotation = false
			t.cursorAnnoIdx = 0
			moved = true
		case key.Matches(msg, keys.Resolve, keys.ResolveNext):
			if t.cursorOnAnnotation {
				anns := m.annotationsAfterLine(t.cursorLine, t.cursorSide)
				if t.cursorAnnoIdx < len(anns) {
					if key.Matches(msg, keys.ResolveNext) {
						m.resolveNext(anns[t.cursorAnnoIdx].id)
					} else {
						m.toggleResolve(anns[t.cursorAnnoIdx].id)
					}
				}
				return m, nil
			}
		case key.Matches(msg, keys.Confirm):
			if t.cursorOnAnnotation {
				anns := m.annotationsAfterLine(t.cursorLine, t.cursorSide)
				if t.cursorAnnoIdx < len(anns) {
					m.openCommentThread(anns[t.cursorAnnoIdx].id)
					return m, nil
				}
			} else if t.state != nil {
				cmd := m.openLineComment()
				return m, cmd
			}
		}

		if moved {
			t.cursorOnForm = false
			if t.cursorLine == 0 && !t.cursorOnAnnotation {
				m.moveCursorBy(t, 1, 1)
			}
			if !m.repaintCodeCursor() {
				m.rebuildContent()
			}
			m.scrollToCursor()
			return m, nil
		}
	}

	if m.focused == commentPane {
		switch {
		case key.Matches(msg, keys.NextUnresolved):
			m.jumpToCommentOrFinish(1, false)
			return m, nil
		case key.Matches(msg, keys.PrevUnresolved):
			m.jumpToCommentOrFinish(-1, false)
			return m, nil
		case key.Matches(msg, keys.NextComment):
			m.jumpToCommentOrFinish(1, true)
			return m, nil
		case key.Matches(msg, keys.PrevComment):
			m.jumpToCommentOrFinish(-1, true)
			return m, nil
		}
	}

	// Comment pane navigation
	if m.focused == commentPane && m.sidebarView == commentsView && len(t.sidebarItems) > 0 {
		sidebarMoved := false
		switch {
		case key.Matches(msg, keys.Down):
			if t.sidebarCursor < len(t.sidebarItems)-1 {
				t.sidebarCursor++
				sidebarMoved = true
			}
		case key.Matches(msg, keys.Up):
			if t.sidebarCursor > 0 {
				t.sidebarCursor--
				sidebarMoved = true
			}
		case key.Matches(msg, keys.Top):
			t.sidebarCursor = 0
			sidebarMoved = true
		case key.Matches(msg, keys.Bottom):
			t.sidebarCursor = len(t.sidebarItems) - 1
			sidebarMoved = true
		}
		if sidebarMoved {
			m.updateCommentSidebar()
			m.scrollToSidebarCursor()
			m.rebuildContent()
			sel := t.sidebarItems[t.sidebarCursor]
			if !isGeneralCommentScope(sel.scope) {
				t.cursorLine, t.cursorSide = sel.line, sel.side
				m.scrollToAnnotation(sel.side, sel.line, sel.endLine)
			}
			return m, nil
		}

		// Toggle resolution on the selected annotation
		if key.Matches(msg, keys.ResolveNext) {
			m.resolveNext(t.sidebarItems[t.sidebarCursor].id)
			return m, nil
		}
		if key.Matches(msg, keys.Resolve) {
			m.toggleResolve(t.sidebarItems[t.sidebarCursor].id)
			return m, nil
		}

		// Enter to edit selected annotation
		if key.Matches(msg, keys.Confirm) {
			sel := t.sidebarItems[t.sidebarCursor]
			m.openCommentThread(sel.id)
			return m, nil
		}
	}

	return m, nil
}

func (m *AppModel) openCommentThread(id string) {
	t := m.tab()
	if t.state == nil {
		return
	}
	for i := range t.state.Comments {
		c := &t.state.Comments[i]
		if c.ID != id {
			continue
		}
		reply := m.latestOwnReply(c)
		edit := reply != nil || (len(c.Replies) == 0 || c.GitHubPending) && m.canEditMessage(*c, nil)
		m.openThreadEditor(c, reply, edit)
		return
	}
}

func (m *AppModel) openPendingMessage(threadID, replyID string) {
	if m.readOnly || m.tab().state == nil {
		return
	}
	for i := range m.tab().state.Comments {
		c := &m.tab().state.Comments[i]
		if c.ID != threadID {
			continue
		}
		if replyID == "" && c.GitHubPending {
			m.openThreadEditor(c, nil, true)
			return
		}
		for j := range c.Replies {
			r := &c.Replies[j]
			if r.ID == replyID && r.GitHubPending {
				m.openThreadEditor(c, r, true)
				return
			}
		}
	}
}

func (m *AppModel) openThreadEditor(c *review.Comment, reply *review.Reply, edit bool) {
	m.editingID, m.editingReplyID = c.ID, ""
	m.modalReferenceOffset, m.modalFocus = -1, 0
	m.resetTextarea()
	m.modal, m.modalTextarea.Placeholder = replyModal, "Write a reply..."
	if edit {
		m.modal = editModal
		if reply != nil {
			m.editingReplyID = reply.ID
			m.modalTextarea.SetValue(reply.Body)
			m.modalTextarea.Placeholder = "Edit reply..."
		} else {
			m.modalTextarea.SetValue(c.Body)
			m.modalTextarea.Placeholder = "Edit comment..."
		}
	}
	m.modalInitial = m.modalTextarea.Value()
	m.modalTextarea.Focus()
}

func (m *AppModel) selectedCommentID() string {
	t := m.tab()
	switch m.focused {
	case contentPane:
		if !t.cursorOnAnnotation {
			return ""
		}
		annotations := m.annotationsAfterLine(t.cursorLine, t.cursorSide)
		if t.cursorAnnoIdx < len(annotations) {
			return annotations[t.cursorAnnoIdx].id
		}
	case commentPane:
		if m.sidebarView == commentsView && t.sidebarCursor < len(t.sidebarItems) {
			return t.sidebarItems[t.sidebarCursor].id
		}
	}
	return ""
}

func (m *AppModel) openSelectedCommentDelete() {
	m.openCommentDelete(m.selectedCommentID())
}

func (m *AppModel) canDeleteComment(id string) bool {
	if m.tab().state == nil {
		return false
	}
	for _, c := range m.tab().state.Comments {
		if c.ID == id {
			return !c.GitHubPending && len(c.Replies) == 0 && m.authoredThisRound(c.Author, c.ReviewRound)
		}
	}
	return false
}

func (m *AppModel) openCommentDelete(id string) {
	m.openThreadDelete(id, "")
}

func (m *AppModel) openThreadDelete(id, replyID string) {
	if id == "" || m.readOnly {
		return
	}
	m.editingID = id
	m.editingReplyID = replyID
	if len(m.modalDeleteTargets()) == 0 {
		m.editingID, m.editingReplyID = "", ""
		return
	}
	m.openDeleteConfirmation(0)
}

func (m *AppModel) openFileComment() {
	if m.readOnly || m.tab().state == nil || m.tab().searchFile && m.tab().doc == nil || !m.canCommentOnTreeFile(m.tab()) {
		return
	}
	// The file has one thread.  Once it exists, the key continues it as RET
	// on the thread does: it edits our latest message while that can still
	// change, and replies otherwise.
	for _, c := range m.tab().state.Comments {
		if isGeneralCommentScope(c.Scope) && (!m.isPRReview() || m.tab().attachment != nil || !c.AIOnly) {
			m.openCommentThread(c.ID)
			return
		}
	}
	m.editingID, m.editingReplyID = "", ""
	m.modal = fileCommentModal
	m.modalFocus = 0
	m.modalTextarea.Placeholder = "Type your file comment..."
	m.resetTextarea()
	m.modalInitial = ""
	m.modalTextarea.Focus()
}

func (m *AppModel) openLineComment() tea.Cmd {
	return m.beginLineComment(false)
}

func (m *AppModel) beginLineComment(private bool) tea.Cmd {
	if m.readOnly || len(m.tabs) == 0 || m.tab().searchFile && m.tab().doc == nil || !m.canCommentOnTreeFile(m.tab()) {
		return nil
	}
	if m.tab().path == overallCommentsPath {
		return nil
	}
	if m.tab().cursorLine == 0 {
		m.moveCursorBy(m.tab(), 1, 1)
		if m.tab().cursorLine == 0 {
			return nil
		}
	}
	if m.patch != nil && len(m.visualLines(m.tab())) == 0 {
		return nil
	}
	if contextSide(m.tab().cursorSide) {
		return m.flashWarning("Expand this context to select a source line.")
	}
	if !private && m.patch != nil && m.revisionFiles != nil && m.selectionSide() != "old" {
		if file := m.patch.File(m.tab().path); file != nil && file.Known != nil {
			start, end := m.selectionRange()
			for line := start; line <= end; line++ {
				if !file.Known[line] {
					return m.flashWarning("GitHub line comments require a line in the PR diff.")
				}
			}
		}
	}
	if m.tab().state == nil {
		return nil
	}
	quote := m.quoteSelection()
	if m.tab().roundDiff != nil && (m.selectionSide() == "old" || quote.side == "old") {
		return m.flashWarning("Choose a line in the current version to comment.")
	}
	m.commentQuote = quote
	if m.textSelection.active {
		m.clearTextSelection()
	}
	m.editingID, m.editingReplyID = "", ""
	m.modal = commentModal
	m.modalReferenceOffset = -1
	m.modalFocus = 0
	m.modalTextarea.Placeholder = "Type your comment..."
	m.resetTextarea()
	m.modalInitial = ""
	m.modalTextarea.Focus()
	return nil
}

func (m *AppModel) latestOwnReply(c *review.Comment) *review.Reply {
	if len(c.Replies) == 0 {
		return nil
	}
	reply := &c.Replies[len(c.Replies)-1]
	if !m.canEditMessage(*c, reply) {
		return nil
	}
	return reply
}

func (m *AppModel) modalSubmit() (savedID string) {
	if m.modal == formTextModal {
		m.saveFormText()
		return
	}
	t := m.tab()
	body := strings.TrimSpace(m.modalTextarea.Value())
	if m.modalTextarea.Value() == m.modalInitial || body == m.modalInitial {
		m.discardTextModal()
		return
	}
	if body == "" {
		m.modalDelete(0)
		return
	}
	if t.state == nil {
		return
	}
	savedID, addedLineComment, addedFileCommentID := m.applyTextComment(body)
	m.newFeedback = true
	m.editingID = ""
	m.editingReplyID = ""
	m.modalInitial = ""
	m.commentQuote = quotedSelection{}
	m.discardReturn = noModal
	m.deleteReturn = noModal

	if m.persist() {
		m.clearEditorDraft()
	}
	m.modal = noModal
	m.modalTextarea.Blur()
	t.selecting = false
	if addedLineComment != nil {
		m.focused = contentPane
		m.selectComment(m.activeTab, *addedLineComment)
		return
	}
	m.rebuildContent()
	m.updateCommentSidebar()
	if addedFileCommentID != "" {
		for _, target := range m.commentTargets(m.activeTab) {
			if target.id == addedFileCommentID {
				m.selectComment(m.activeTab, target)
				break
			}
		}
	}
	return
}

func (m *AppModel) applyTextComment(body string) (savedID string, addedLineComment *commentTarget, addedFileCommentID string) {
	t := m.tab()

	attachmentQuestion := m.isPRReview() && t.attachment != nil
	savedID = m.editingID
	switch m.modal {
	case editModal:
		now := review.Now()
		for i := range t.state.Comments {
			c := &t.state.Comments[i]
			if c.ID != m.editingID {
				continue
			}
			if m.editingReplyID == "" {
				c.SetBody(body)
				if !c.GitHubPending {
					c.CreatedAt = now
				}
			} else {
				for j := range c.Replies {
					if c.Replies[j].ID == m.editingReplyID {
						r := &c.Replies[j]
						r.SetBody(body)
						if !r.GitHubPending {
							r.CreatedAt = now
						}
						break
					}
				}
			}
			c.UpdatedAt = now
			m.noteFinishFeedback(t.path, c.ID)
			break
		}
	case replyModal:
		now := review.Now()
		for i := range t.state.Comments {
			c := &t.state.Comments[i]
			if c.ID != m.editingID {
				continue
			}
			c.Replies = append(c.Replies, review.Reply{
				ID:          m.newEditorItemID(replyModal),
				AskAI:       m.treeReview() || attachmentQuestion || m.isPRReview() && c.AIOnly,
				Body:        body,
				Author:      m.author,
				CreatedAt:   now,
				ReviewRound: m.reviewRound(),
			})
			if c.Replies[len(c.Replies)-1].AskAI {
				c.Resolved, c.ResolvedRound = false, 0
			}
			c.UpdatedAt = now
			m.noteFinishFeedback(t.path, c.ID)
			break
		}
	case commentModal:
		startLine, endLine, side := m.lineCommentRange()
		quote := m.commentQuote
		now := review.Now()
		c := review.Comment{
			ID:        m.newEditorItemID(commentModal),
			StartLine: startLine,
			EndLine:   endLine,
			Side:      side,
			Anchor:    anchorText(t, side, startLine, endLine),
			Body:      body,
			Author:    m.author,
			Scope:     "line",
			CreatedAt: now,
			UpdatedAt: now,
		}
		if t.commitSHA != "" {
			c.CommitSHA, c.CommitBase, c.Textconv = t.commitSHA, t.commitBase, t.textconv
		}
		if quote.quote != "" {
			c.Quote, c.QuoteOffset = quote.quote, &quote.offset
		}
		if c.Anchor != "" {
			c.AnchorStartLine = startLine
		}
		if m.session != nil {
			c.ReviewRound = m.session.CJ.ReviewRound
		}
		addedLineComment = &commentTarget{
			line: endLine, side: side, annoIdx: len(m.annotationsAfterLine(endLine, side)),
		}
		savedID = c.ID
		if m.editorDraft != nil {
			c.ContextID = m.editorDraft.ContextID
		}
		c.AIOnly, c.AskAI = attachmentQuestion, m.treeReview() || attachmentQuestion
		t.state.Comments = append(t.state.Comments, c)
		m.noteFinishFeedback(t.path, c.ID)
	case fileCommentModal:
		now := review.Now()
		c := review.Comment{
			ID:        m.newEditorItemID(fileCommentModal),
			Body:      body,
			Author:    m.author,
			Scope:     "file",
			CreatedAt: now,
			UpdatedAt: now,
		}
		if m.session != nil {
			c.ReviewRound = m.session.CJ.ReviewRound
		}
		if t.commitSHA != "" {
			c.CommitSHA, c.CommitBase, c.Textconv = t.commitSHA, t.commitBase, t.textconv
		}
		if t.path == overallCommentsPath {
			c.Scope = "review"
		}
		addedFileCommentID = c.ID
		savedID = c.ID
		if m.editorDraft != nil {
			c.ContextID = m.editorDraft.ContextID
		}
		c.AIOnly, c.AskAI = attachmentQuestion, m.treeReview() || attachmentQuestion
		t.state.Comments = append(t.state.Comments, c)
		m.noteFinishFeedback(t.path, c.ID)
	}
	return
}

type modalDeleteTarget struct {
	replyID string
	label   string
}

func (m *AppModel) reviewRound() int {
	if m.session == nil {
		return 0
	}
	return m.session.CJ.ReviewRound
}

func (m *AppModel) authoredThisRound(author string, round int) bool {
	return author == m.author && round == m.reviewRound()
}

func (m *AppModel) modalDeleteTargets() []modalDeleteTarget {
	t := m.tab()
	if t.state == nil || m.editingID == "" {
		return nil
	}
	for _, c := range t.state.Comments {
		if c.ID != m.editingID {
			continue
		}
		if m.editingReplyID == "" {
			if m.canDeleteComment(c.ID) {
				return []modalDeleteTarget{{label: "Delete comment"}}
			}
			return nil
		}
		for _, reply := range c.Replies {
			if reply.ID == m.editingReplyID && !reply.GitHubPending && m.authoredThisRound(reply.Author, reply.ReviewRound) {
				return []modalDeleteTarget{{
					replyID: reply.ID,
					label:   "Delete this reply",
				}}
			}
		}
		return nil
	}
	return nil
}

func (m *AppModel) modalDelete(targetIndex int) {
	t := m.tab()
	if t.state == nil || m.editingID == "" {
		return
	}
	targets := m.modalDeleteTargets()
	if targetIndex < 0 || targetIndex >= len(targets) {
		return
	}
	target := targets[targetIndex]
	id := m.editingID
	m.editingID = ""
	m.editingReplyID = ""
	m.modalInitial = ""
	m.discardReturn = noModal
	m.deleteReturn = noModal
	m.modal = noModal
	m.modalTextarea.Blur()
	m.deleteFromThread(m.activeTab, id, target.replyID)
	if m.err == nil {
		m.clearEditorDraft()
	}
}

// toggleResolve flips the resolution of thread id in place.
func (m *AppModel) toggleResolve(id string) {
	m.resolveThread(id, false)
}

// resolveNext resolves thread id if it is open, keeps it resolved otherwise,
// and moves on to the next unresolved item or Submit.
func (m *AppModel) resolveNext(id string) {
	m.resolveThread(id, true)
}

func (m *AppModel) resolveThread(id string, advance bool) bool {
	t := m.tab()
	if t.state == nil {
		return false
	}
	round := 0
	if m.session != nil {
		round = m.session.CJ.ReviewRound
	}
	for i := range t.state.Comments {
		if t.state.Comments[i].ID != id {
			continue
		}
		c := &t.state.Comments[i]
		if c.Resolved && advance {
			m.advanceResolvedThread()
			return false
		}
		before := *c
		if c.Resolved {
			c.Resolved = false
			c.ResolvedRound = 0
		} else {
			c.Resolved = true
			c.ResolvedRound = round
			delete(t.expandedDrifted, id)
			delete(t.foldedComments, id)
		}
		c.UpdatedAt = review.Now()
		m.recordReviewEdit(reviewEdit{kind: resolveEdit, path: t.path, comment: before, advance: advance})
		m.persist()
		if m.err != nil {
			return false
		}
		m.rebuildContent()
		m.updateCommentSidebar()
		if m.focused == commentPane && m.sidebarView == commentsView {
			for j, item := range m.tab().sidebarItems {
				if item.id == id {
					m.tab().sidebarCursor = j
					m.updateCommentSidebar()
					m.scrollToSidebarCursor()
					break
				}
			}
		} else if !m.tab().cursorOnAnnotation {
			m.scrollToCursor()
		}
		if advance {
			m.afterCheckbox(func(app *AppModel) tea.Cmd {
				if app.threadResolved(id) {
					app.advanceResolvedThread()
				}
				return nil
			})
		}
		return !before.Resolved
	}
	return false
}

func (m *AppModel) threadResolved(id string) bool {
	if t := m.tab(); t.state != nil {
		for _, c := range t.state.Comments {
			if c.ID == id {
				return c.Resolved
			}
		}
	}
	return false
}

func (m *AppModel) advanceResolvedThread() {
	nextTab, next, hasNext := m.adjacentComment(1, false)
	m.releaseThreadFocus()
	if hasNext {
		m.selectCommentTarget(nextTab, next, 1)
		return
	}
	m.rebuildContent()
	m.updateCommentSidebar()
	m.scrollToCursor()
	m.openFinishModal()
	m.finishFromResolve = true
}

// releaseThreadFocus returns focus to the source line under the cursor.
func (m *AppModel) releaseThreadFocus() {
	t := m.tab()
	m.focused = contentPane
	t.cursorOnAnnotation = false
	t.cursorAnnoIdx = 0
	if t.cursorLine == 0 {
		m.moveCursorBy(t, 1, 1)
	}
}

// clickResolve leaves a newly resolved header visible before returning focus
// to the source.  Reopening the thread keeps focus on its history.
func (m *AppModel) clickResolve(id string) {
	if m.resolveThread(id, false) {
		m.afterCheckbox(func(app *AppModel) tea.Cmd {
			if app.threadResolved(id) {
				app.releaseThreadFocus()
				app.rebuildContent()
				app.updateCommentSidebar()
				app.scrollToCursor()
			}
			return nil
		})
	}
}

// sessionComments returns the session's stored comments for a file path.
func (m *AppModel) sessionComments(path string) []review.Comment {
	if m.session == nil {
		return []review.Comment{}
	}
	comments := m.session.FileComments(path)
	if path == overallCommentsPath {
		comments = m.session.CJ.ReviewComments
	}
	if m.isPRReview() {
		comments = slices.Clone(comments)
		sort.SliceStable(comments, func(i, j int) bool { return comments[i].AIOnly && !comments[j].AIOnly })
	}
	if m.comparison.active() {
		sha, base := m.source.Head, m.comparisonBase()
		var selected []review.Comment
		for _, c := range comments {
			if c.CommitSHA == sha && c.CommitBase == base {
				selected = append(selected, c)
			}
		}
		return selected
	}
	if comments == nil {
		comments = []review.Comment{}
	}
	return comments
}

// anchorText joins the full text of lines start..end as the comment's
// drift-correction anchor.
func anchorText(t *FileTab, side string, start, end int) string {
	if t.doc == nil {
		return ""
	}
	lines := make([]string, 0, end-start+1)
	if side == "old" {
		byLine := deletedSourceLines(t, start, end)
		for line := start; line <= end; line++ {
			if content, ok := byLine[line]; ok {
				lines = append(lines, content)
			}
		}
		return strings.Join(lines, "\n")
	}
	for l := start; l <= end && l <= t.doc.LineCount(); l++ {
		if !t.doc.HasLine(l) {
			return ""
		}
		lines = append(lines, t.doc.LineAt(l))
	}
	return strings.Join(lines, "\n")
}

func deletedSourceLines(t *FileTab, start, end int) map[int]string {
	lines := make(map[int]string)
	for _, deleted := range t.deletedAfter {
		for _, line := range deleted {
			if line.OldLineNum >= start && line.OldLineNum <= end {
				lines[line.OldLineNum] = line.Content
			}
		}
	}
	return lines
}

func (m *AppModel) insertSuggestion() {
	start, end, ok := m.suggestionRange()
	if !ok {
		return
	}
	code := anchorText(m.tab(), "", start, end)
	if code == "" {
		return
	}
	body := strings.TrimRight(m.modalTextarea.Value(), "\n")
	if body != "" {
		body += "\n\n"
	}
	fenceLength := 3
	for line := range strings.SplitSeq(code, "\n") {
		line = strings.TrimLeft(line, " \t")
		fenceLength = max(fenceLength, len(line)-len(strings.TrimLeft(line, "`"))+1)
	}
	fence := strings.Repeat("`", fenceLength)
	m.replaceTextareaValue(body + fence + "suggestion\n" + code + "\n" + fence)
	m.modalFocus = 0
	m.modalTextarea.Focus()
	m.modalTextarea.CursorStart()
	m.modalTextarea.CursorUp()
	firstLine := strings.Count(body, "\n") + 1
	for m.modalTextarea.Line() > firstLine {
		m.modalTextarea.CursorUp()
	}
	m.modalTextarea.CursorStart()
	// Anchor the selection at the code start, then extend it back from the
	// closing fence to the code end without selecting either fence.
	m.modalTextarea, _ = m.modalTextarea.Update(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModShift})
	m.modalTextarea.MoveToEnd()
	m.modalTextarea.CursorStart()
	m.modalTextarea, _ = m.modalTextarea.Update(tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModShift})
	// Populate the internal viewport before repositioning it around the cursor.
	_ = m.modalTextarea.View()
	m.modalTextarea.SetHeight(m.modalTextarea.Height())
}

func (m *AppModel) suggestionRange() (int, int, bool) {
	if m.modal == commentModal {
		if m.selectionSide() == "old" {
			return 0, 0, false
		}
		start, end := m.selectionRange()
		return start, end, true
	}
	if m.modal != replyModal && m.modal != editModal {
		return 0, 0, false
	}
	t := m.tab()
	if t.state == nil {
		return 0, 0, false
	}
	for _, c := range t.state.Comments {
		if c.ID == m.editingID && t.matchesCommit(c) && !isGeneralCommentScope(c.Scope) && c.Side != "old" && c.StartLine > 0 {
			return c.StartLine, c.EndAt(), true
		}
	}
	return 0, 0, false
}

func (m *AppModel) canSuggest() bool {
	start, end, ok := m.suggestionRange()
	if !ok {
		return false
	}
	if doc := m.tab().doc; doc != nil && doc.Known != nil {
		for line := start; line <= end; line++ {
			if !doc.HasLine(line) {
				return false
			}
		}
	}
	return true
}

func (m *AppModel) modalDeleteStartFocus() int {
	if m.canSuggest() {
		return 4
	}
	return 3
}

// persist writes every tab's comments back into the session and saves it.
func (m *AppModel) persist() bool {
	if m.story.document != nil {
		defer m.layoutStory()
	}
	if m.readOnly || m.session == nil {
		return true
	}
	var pinReferences []int
	for i := range m.tabs {
		if m.tabs[i].state == nil {
			continue
		}
		if m.tabs[i].path == overallCommentsPath {
			m.session.CJ.ReviewComments = m.tabs[i].state.Comments
		} else {
			tab := &m.tabs[i]
			comments := tab.state.Comments
			if tab.searchFile || m.treeReview() && tab.attachment == nil {
				savedCount := len(m.sessionComments(tab.path))
				if len(comments) == 0 && savedCount == 0 {
					continue
				}
				if len(comments) > savedCount && !tab.pinned {
					pinReferences = append(pinReferences, i)
				}
				if tab.searchFile {
					m.saveReferenceSnapshot(tab)
				} else if len(comments) > 0 && !tab.outsideChanges {
					round := &m.session.CJ.RoundState
					if round.Files == nil {
						round.Files = make(map[string]review.SnapshotFile)
					}
					round.Files[review.NormalizePath(tab.path)] = tab.treeReviewSnapshot()
				}
			}
			if tab.commitSHA != "" {
				stored := m.session.FileComments(tab.path)
				if len(stored) == 0 && len(comments) == 0 {
					continue
				}
				comments = mergeCommitThreads(stored, comments, tab)
			}
			m.session.SetFileComments(tab.path, "", comments)
		}
	}
	m.session.CJ.RoundState.NewFeedback = m.newFeedback
	if m.treeReview() {
		var pins []string
		for i, tab := range m.tabs {
			if tab.viewDocument && (tab.pinned || slices.Contains(pinReferences, i)) {
				pins = append(pins, review.NormalizePath(tab.path))
			}
		}
		m.session.CJ.RoundState.TreePins = pins
	}
	if err := m.session.Save(); err != nil {
		m.err = err
		return false
	}
	for _, i := range pinReferences {
		m.tabs[i].pinned = true
		m.fileTree.syncedTab = -1
	}
	m.refreshSavedComments()
	if parent := m.comparison.review; parent != nil {
		parent.newFeedback = m.newFeedback
		parent.addHistoryTabs(false)
		parent.refreshSavedComments()
	}
	return true
}

func (m *AppModel) refreshSavedComments() {
	m.ensureOverallCommentsTab()
	for i := range m.tabs {
		if m.tabs[i].state != nil {
			m.tabs[i].state.Comments = m.sessionComments(m.tabs[i].path)
		}
	}
}

// unresolvedTotal counts unresolved comments across tabs and the session's
// review-level comments.
func (m *AppModel) unresolvedTotal() int {
	n := 0
	for i := range m.tabs {
		if m.tabs[i].state == nil || m.tabs[i].path == overallCommentsPath {
			continue
		}
		for _, c := range m.tabs[i].state.Comments {
			if !c.Resolved {
				n++
			}
		}
	}
	if m.session != nil {
		for _, c := range m.session.CJ.ReviewComments {
			if !c.Resolved {
				n++
			}
		}
	}
	return n
}

// doFinish saves the completed round before closing the TUI.
func (m *AppModel) doFinish() (tea.Model, tea.Cmd) {
	if m.finishSaveFailed {
		m.err, m.finishSaveFailed = nil, false
	}
	verdict := m.finishVerdict
	if verdict == pendingVerdict && m.isPRReview() {
		return m.choosePRDraftExit(prSavePending)
	}
	if !verdict.Valid() {
		verdict = m.defaultFinishVerdict()
	}
	if verdict == review.VerdictApprove {
		if m.modal == finishModal {
			m.saveFinishDraft()
		} else {
			m.persist()
		}
		if m.err != nil {
			m.finishSaveFailed = true
			return m, nil
		}
		if len(m.missingForms()) > 0 {
			m.finishVerdict = verdict
			m.modal, m.modalFocus = finishFormsModal, finishReviewForms
			m.modalTextarea.Blur()
			return m, nil
		}
	}
	m.finishVerdict = verdict
	if verdict == review.VerdictApprove && len(m.unviewedForms()) > 0 {
		m.modal, m.modalFocus = finishFormsModal, finishReviewForms
		m.modalTextarea.Blur()
		return m, nil
	}
	return m.continueFinish()
}

// continueFinish submits the selected verdict after form checks.
func (m *AppModel) continueFinish() (tea.Model, tea.Cmd) {
	if m.finishVerdict == review.VerdictApprove {
		return m.confirmFormApproval()
	}
	if m.modal == finishFormsModal {
		m.modal = finishModal
	}
	return m.submitReview(m.finishVerdict)
}

func (m *AppModel) submitReview(verdict review.Verdict) (tea.Model, tea.Cmd) {
	if m.prCheck.check != nil {
		return m.beginPRCheck(prCheckSubmit, verdict)
	}
	return m.submitCheckedReview(verdict)
}

func (m *AppModel) submitCheckedReview(verdict review.Verdict) (tea.Model, tea.Cmd) {
	if !verdict.Valid() {
		m.err = fmt.Errorf("invalid review verdict: %q", verdict)
		return m, nil
	}
	if verdict == review.VerdictApprove && len(m.missingForms()) > 0 {
		m.clipboardStatus = "Complete required confirmations before approving."
		return m, nil
	}
	m.finishVerdict = verdict
	if m.modal == finishModal {
		m.finishDraft = m.modalTextarea.Value()
	}
	approved := verdict == review.VerdictApprove
	var finishPrompt string
	if m.session != nil {
		m.session.CJ.RoundState.ReviewCommentDraft = m.finishDraft
		m.persist()
		if m.err != nil {
			m.finishSaveFailed = true
			return m, nil
		}
		var render func(*review.Session) error
		if m.renderFinishPrompt != nil {
			render = func(candidate *review.Session) error {
				var err error
				finishPrompt, err = m.renderFinishPrompt(candidate, approved)
				if err != nil {
					m.finishPromptWarning = err.Error()
				}
				return err
			}
		}
		if err := m.session.Submit(verdict, m.finishDraft, m.author, render); err != nil {
			m.err, m.finishSaveFailed = err, true
			return m, nil
		}
		m.clearEditorDraft()
		m.refreshSavedComments()
	}
	var result *review.FormResult
	if m.forms != nil && m.forms.HasForms() {
		value := m.forms.Result(approved, m.session.CJ.ReviewRound)
		value.Session, value.ImageBase = m.session.Key, m.session.SavedDir()
		value.Verdict = verdict
		value.ReviewComment = m.session.SubmissionComment()
		if err := m.session.SaveFormResult(value); err != nil {
			m.failSubmission(err)
			return m, nil
		}
		result = &value
	}
	if m.session != nil {
		if err := m.session.SavePRDraft(); err != nil {
			m.failSubmission(err)
			return m, nil
		}
	}
	if m.finishCh != nil {
		files := make([]gitpkg.FileChange, 0, len(m.tabs))
		for _, tab := range m.tabs {
			if !m.treeReview() && tab.attachment == nil && tab.path != overallCommentsPath && !tab.outsideChanges {
				files = append(files, gitpkg.FileChange{Path: tab.path})
			}
		}
		m.finishCh <- FinishEvent{Approved: approved, Prompt: finishPrompt, Result: result, Files: files}
	}
	m.modal = noModal
	return m, tea.Quit
}

func (m *AppModel) handleTextModal(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "ctrl+r" && m.commentSearchAvailable() {
		m.startEditorSearch()
		return m, nil
	}
	if msg.String() == "alt+a" && m.canAskAI() {
		return m, m.beginAskAI()
	}
	if msg.String() == "alt+i" && m.editorModal() != noModal {
		return m, m.toggleImages()
	}
	m.clipboardStatus = ""
	if handled, cmd := m.handleTextareaSelectionKey(msg); handled {
		return m, cmd
	}
	if redo, matched := editHistoryKey(msg); matched && m.modalFocus == 0 {
		m.restoreTextarea(redo)
		return m, nil
	}
	if msg.String() == "alt+o" && m.modalFocus == 0 {
		return m, m.openReferenceAtCursor()
	}
	if msg.String() == "alt+r" && m.hasModalResolution() {
		m.toggleResolve(m.editingID)
		return m, nil
	}
	if m.handleCompletionKey(msg) {
		return m, nil
	}
	switch msg.Keystroke() {
	case "ctrl+o", "alt+E", "alt+shift+e", "alt+shift+E":
		if m.modalFocus == 0 {
			return m, m.openExternalEditor()
		}
		return m, nil
	}
	focusOrder := []int{0, 2}
	if m.canAskAI() {
		focusOrder = append(focusOrder, askAIFocus)
	}
	if m.canSuggest() {
		focusOrder = append(focusOrder, 3)
	}
	focusOrder = append(focusOrder, 1)
	if m.modal == editModal {
		for i := range m.modalDeleteTargets() {
			focusOrder = append(focusOrder, m.modalDeleteStartFocus()+i)
		}
	}

	switch msg.String() {
	case "esc":
		m.closeTextModal()
		return m, nil
	case "ctrl+pgup":
		m.scrollModalReference(-1)
		return m, nil
	case "ctrl+pgdown":
		m.scrollModalReference(1)
		return m, nil
	case "tab", "shift+tab":
		m.cycleModalFocus(focusOrder, msg.String() == "shift+tab")
		if m.modalFocus == 0 {
			m.modalTextarea.Focus()
		} else {
			m.modalTextarea.Blur()
		}
		return m, nil
	case "enter":
		if m.modalFocus == askAIFocus {
			return m, m.beginAskAI()
		}
		if m.modalFocus == 1 {
			return m.submitTextEditor()
		} else if m.modalFocus == 2 {
			m.closeTextModal()
			return m, nil
		} else if m.canSuggest() && m.modalFocus == 3 {
			m.insertSuggestion()
			return m, nil
		} else if m.modal == editModal && m.modalFocus >= m.modalDeleteStartFocus() {
			m.openDeleteConfirmation(m.modalFocus - m.modalDeleteStartFocus())
			return m, nil
		}
		if m.modalFocus == 0 && m.pathInputType() != "" {
			m.modalSubmit()
			return m, nil
		}
	case "ctrl+s":
		return m.submitTextEditor()
	case "ctrl+v", "alt+v":
		if m.modalFocus == 0 {
			return m, m.pasteClipboardImage()
		}
		return m, nil
	case "alt+.":
		if m.canSuggest() {
			m.insertSuggestion()
		}
		return m, nil
	case "alt+w":
		// Experimental: copy the current kill ring entry to the system
		// clipboard through OSC 52 without disturbing a yank sequence.
		if text := m.killRing.current(); m.modalFocus == 0 && text != "" {
			m.clipboardStatus = "Copied to system clipboard: " + ansi.Truncate(strings.ReplaceAll(text, "\n", "⏎"), 40, "…")
			return m, tea.SetClipboard(text)
		}
		return m, nil
	}

	if m.modalFocus == 0 {
		if handled, cmd := m.updateKillRing(msg); handled {
			return m, cmd
		}
		var cmd tea.Cmd
		cmd = m.updateModalTextarea(msg)
		return m, cmd
	}
	return m, nil
}

func (m *AppModel) scrollModalReference(direction int) {
	for _, region := range m.modalMouseRegions() {
		if !region.action.scrollable {
			continue
		}
		pageSize := max(1, region.rect.bottom-region.rect.top-2)
		offset := region.action.scrollOffset + direction*pageSize
		m.modalReferenceOffset = max(0, min(region.action.scrollMaxOffset, offset))
		return
	}
}

func (m *AppModel) closeTextModal() {
	if m.modalTextarea.Value() != m.modalInitial || m.otherEditor != nil && m.otherEditor.Body != m.otherEditor.Initial {
		m.discardReturn = m.modal
		m.modal = discardChangesModal
		m.modalFocus = 1
		m.modalTextarea.Blur()
		return
	}
	m.discardTextModal()
}

func (m *AppModel) discardTextModal() {
	m.exitSubmitPending = false
	m.otherEditor = nil
	m.askAI = nil
	m.clearEditorDraft()
	m.modal = noModal
	m.discardReturn = noModal
	m.deleteReturn = noModal
	m.editingID = ""
	m.editingReplyID = ""
	m.modalInitial = ""
	m.modalTextarea.Blur()
	m.resetTextarea()
	m.modalTextarea.SetHeight(6)
	m.completion = completionState{}
	m.pathInfo = formPathState{}
	m.pendingFormAnswer = nil
}

func (m *AppModel) resumeTextModal() {
	m.exitSubmitPending = false
	m.modal = m.discardReturn
	m.discardReturn = noModal
	m.modalFocus = 0
	m.modalTextarea.Focus()
}

func (m *AppModel) handleDiscardChangesModal(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "y", "Y":
		m.discardForExit()
	case "n", "N", "esc":
		m.resumeTextModal()
	case "left", "right", "h", "l", "tab", "shift+tab":
		m.modalFocus = 1 - m.modalFocus
	case "enter":
		if m.modalFocus == 0 {
			m.discardForExit()
		} else {
			m.resumeTextModal()
		}
	}
	return m, nil
}

func (m *AppModel) openDeleteConfirmation(targetIndex int) {
	if targetIndex < 0 || targetIndex >= len(m.modalDeleteTargets()) {
		return
	}
	m.deleteReturn = m.modal
	m.pendingDelete = targetIndex
	m.modal = deleteConfirmModal
	m.modalFocus = 1
	m.modalTextarea.Blur()
}

func (m *AppModel) cancelDeleteConfirmation() {
	if m.deleteReturn == noModal {
		m.modal = noModal
		m.editingID = ""
		m.editingReplyID = ""
		m.pendingDelete = 0
		m.modalFocus = 0
		return
	}
	m.modal = m.deleteReturn
	m.deleteReturn = noModal
	m.modalFocus = m.modalDeleteStartFocus() + m.pendingDelete
}

func (m *AppModel) confirmDelete() {
	target := m.pendingDelete
	m.deleteReturn = noModal
	m.modalDelete(target)
}

func (m *AppModel) handleDeleteConfirmModal(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "y", "Y":
		m.confirmDelete()
	case "n", "N", "esc":
		m.cancelDeleteConfirmation()
	case "left", "right", "h", "l", "tab", "shift+tab":
		m.modalFocus = 1 - m.modalFocus
	case "enter":
		if m.modalFocus == 0 {
			m.confirmDelete()
		} else {
			m.cancelDeleteConfirmation()
		}
	}
	return m, nil
}

func (m *AppModel) mainPaneHeight() int {
	headerHeight := m.headerHeight()
	tabBarHeight := m.tabBarHeight()
	footerHeight := 0
	if m.browser != nil || m.sidebarView == projectSearchView || len(m.tabs) > 0 && m.tab().state != nil {
		footerHeight = m.footerHeight()
	}
	// The tab bar serves as the top border of the content pane; one row
	// remains for the bottom border.
	return max(0, m.height-headerHeight-tabBarHeight-footerHeight-1)
}

func (m *AppModel) recalculateLayout() {
	if m.embedded {
		return
	}
	mainHeight := m.mainPaneHeight()

	m.contentViewport.SetWidth(max(0, m.contentPaneWidth()-2))
	m.contentViewport.SetHeight(mainHeight)
	m.layoutFolderPreview()
	m.commentViewport.SetWidth(max(0, m.commentPanelWidth()-2-paneHorizontalPadding*2))
	m.commentViewport.SetHeight(mainHeight)
	m.layoutStory()
	m.layoutFilesSidebar()

	m.modalTextarea.SetWidth(m.modalInnerWidth() - 4)
	m.modalTextarea.SetHeight(6)
	if m.pathInputType() != "" {
		m.resizePathInput()
	}
	if m.modal == finishModal {
		m.modalTextarea.SetHeight(m.finishTextareaHeight())
	}
}

// annotationsAfterLine returns annotations that render after the given line
// (keyed by their endLine).
func (m *AppModel) annotationsAfterLine(lineNum int, side string) []annotation {
	t := m.tab()
	if t.state == nil {
		return nil
	}
	var anns []annotation
	for _, c := range m.visibleThreads(t) {
		if commentLocation(t, c) == (lineRef{line: lineNum, side: side}) {
			anns = append(anns, tabAnnotation(t, c))
		}
	}
	return anns
}

type commentTarget struct {
	messageID string // Individual message to reveal within a grouped PR discussion.
	id        string
	scope     string
	resolved  bool
	line      int
	side      string
	annoIdx   int
	formID    string
	first     bool
}

// sidebarItem represents a comment in the sidebar list.
type sidebarItem struct {
	hasQuote bool
	round    int
	drifted  bool
	id       string
	scope    string
	line     int
	endLine  int
	side     string
	body     string
	author   string
	replies  []review.Reply
	resolved bool
}

// annotation represents an inline comment to render.
type annotation struct {
	hasQuote bool
	round    int
	drifted  bool
	id       string
	scope    string
	body     string
	line     int
	endLine  int
	side     string
	author   string
	resolved bool
	replies  []review.Reply
}

func newAnnotation(c review.Comment) annotation {
	return annotation{
		id: c.ID, body: c.Body, scope: c.Scope, hasQuote: c.Quote != "",
		round: c.ReviewRound,
		line:  c.StartLine, endLine: c.EndLine, side: c.Side,
		author: c.Author, resolved: c.Resolved, replies: c.Replies,
	}
}

func (m *AppModel) updateCommentSidebar() {
	m.syncFileTree()
	m.syncOutline()
	m.renderFileTree()
	if len(m.tabs) == 0 {
		m.commentViewport.SetContent("")
		return
	}
	t := m.tab()
	if t.state == nil {
		return
	}
	m.sidebarTargets = nil
	m.sidebarActions = nil

	t.sidebarItems = nil
	for _, c := range m.visibleThreads(t) {
		t.sidebarItems = append(t.sidebarItems, sidebarItem{
			id: c.ID, scope: c.Scope, line: c.StartLine, endLine: c.EndLine, drifted: commentDrifted(t, c),
			hasQuote: c.Quote != "", round: c.ReviewRound,
			side: c.Side, body: c.Body, author: c.Author, replies: c.Replies,
			resolved: c.Resolved,
		})
	}
	sort.SliceStable(t.sidebarItems, func(i, j int) bool {
		if isGeneralCommentScope(t.sidebarItems[i].scope) {
			if !isGeneralCommentScope(t.sidebarItems[j].scope) {
				return true
			}
			return !t.sidebarItems[i].resolved && t.sidebarItems[j].resolved
		}
		if isGeneralCommentScope(t.sidebarItems[j].scope) {
			return false
		}
		return t.sidebarItems[i].line < t.sidebarItems[j].line
	})

	if t.sidebarCursor >= len(t.sidebarItems) {
		t.sidebarCursor = len(t.sidebarItems) - 1
	}
	if t.sidebarCursor < 0 {
		t.sidebarCursor = 0
	}
	if m.viewMode || m.singleFileView() {
		m.commentViewport.SetContent("")
		return
	}

	var b strings.Builder

	if len(t.sidebarItems) == 0 {
		message := "No comments yet.\n\nPress RET for a line comment,\nor 'f' for a file comment."
		if len(t.state.Comments) > 0 {
			message = "All comments resolved."
		}
		b.WriteString(commentStyle.Render(message))
		m.commentViewport.SetContent(b.String())
		return
	}

	for idx, it := range t.sidebarItems {
		isSelected := m.focused == commentPane && idx == t.sidebarCursor
		collapsed := !(m.isearch.active && m.isearch.target == searchComments) && m.threadCollapsed(it.id, it.resolved, it.drifted, isSelected)
		var item strings.Builder

		var lineInfo string
		if isGeneralCommentScope(it.scope) {
			lineInfo = "File"
			if it.scope == "review" {
				lineInfo = "Review"
			}
		} else if it.endLine > it.line {
			lineInfo = fmt.Sprintf("L%d-%d", it.line, it.endLine)
		} else {
			lineInfo = fmt.Sprintf("L%d", it.line)
		}
		if it.side == "old" {
			lineInfo += " (deleted)"
		}
		if it.drifted {
			lineInfo += " (" + m.icons.Label(icons.Warning, "drifted") + ")"
		}
		lineInfo = quoteLineLabel(lineInfo, it.id, it.hasQuote && !it.drifted)
		lineInfo += commentRoundLabel(it.round)
		if collapsed && m.isPRReview() {
			if c, _ := m.driftedComment(it.id); m.session.CJ.LocalPRThread(t.path, c) {
				lineInfo += m.localCommentBadge(lipgloss.NewStyle())
			}
		}
		if len(it.replies) > 0 {
			lineInfo += commentLineStyle.Render(" · ") + inlineLabelComment.Bold(false).Render(countNoun(len(it.replies), "reply", "replies"))
		}
		cursor := " "
		if isSelected {
			cursor = cursorMarker.Render(">")
		}
		status := " "
		if !it.resolved {
			status = unreadGutterDot()
		}
		prefix := cursor + status + " "
		header, button := renderCommentHeader(prefix+lineInfo, it.resolved, m.canDeleteComment(it.id), isSelected && !m.readOnly, max(1, m.commentViewport.Width()), m.icons)
		row := len(m.sidebarTargets)
		button.translate(0, row)
		button.id = it.id

		if collapsed {
			m.sidebarActions = append(m.sidebarActions, button)
			item.WriteString(header)
			wrapped := lipgloss.Wrap(expandDisplayTabs(item.String()), max(m.commentViewport.Width(), 1), "")
			for _, row := range strings.Split(wrapped, "\n") {
				b.WriteString(row)
				b.WriteByte('\n')
				m.sidebarTargets = append(m.sidebarTargets, idx)
			}
			b.WriteByte('\n')
			m.sidebarTargets = append(m.sidebarTargets, idx)
			continue
		}

		fmt.Fprintf(&item, "%s\n", header)

		thread := m.renderThread(threadViewKey{id: it.id, sidebar: true}, it.author, it.body, it.replies,
			max(1, m.commentViewport.Width()-1), isSelected)
		for i := range thread.actions {
			thread.actions[i].rect.translate(1, row+lipgloss.Height(header))
		}
		button.threadActions = thread.actions
		m.sidebarActions = append(m.sidebarActions, button)
		item.WriteString(" " + strings.ReplaceAll(thread.text, "\n", "\n "))

		wrapped := lipgloss.Wrap(expandDisplayTabs(item.String()), max(m.commentViewport.Width(), 1), "")
		for _, row := range strings.Split(wrapped, "\n") {
			b.WriteString(row)
			b.WriteByte('\n')
			m.sidebarTargets = append(m.sidebarTargets, idx)
		}
		b.WriteByte('\n')
		m.sidebarTargets = append(m.sidebarTargets, idx)
	}

	m.commentViewport.SetContent(b.String())
}

func unresolvedCommentCount(comments []review.Comment) int {
	count := 0
	for _, c := range comments {
		if !c.Resolved {
			count++
		}
	}
	return count
}

func truncateLeftToWidth(s string, width int) string {
	if width <= 0 {
		return ""
	}
	stringWidth := ansi.StringWidth(s)
	if stringWidth <= width {
		return s
	}
	const prefix = "…"
	prefixWidth := ansi.StringWidth(prefix)
	if width <= prefixWidth {
		return ansi.Truncate(prefix, width, "")
	}
	return prefix + ansi.Cut(s, stringWidth-width+prefixWidth, stringWidth)
}

func (m AppModel) renderHeader() string {
	header, _ := m.renderHeaderLayout()
	return header
}

func (m AppModel) renderHeaderLayout() (string, renderedHeaderLayout) {
	header, layout := m.renderFileHeader()
	if panel := m.commitPanel(); panel != "" {
		header += "\n" + panel
	}
	return header, layout
}

func (m AppModel) renderFileHeader() (string, renderedHeaderLayout) {
	if p := m.folder.pane; p != nil {
		return m.documentHeader(p.tab().path), renderedHeaderLayout{}
	}
	if len(m.tabs) == 0 {
		if m.browser != nil {
			return m.emptyBrowserHeader(), renderedHeaderLayout{}
		}
		return m.renderReviewBar(), renderedHeaderLayout{}
	}
	t := m.tab()
	displayPath := t.displayPath()
	pathNote := ""
	if t.attachment != nil {
		displayPath = t.attachment.Name
		if t.attachment.Source != "" {
			displayPath = t.attachment.Source
		}
		if t.attachment.Removed {
			pathNote = " (history, read-only)"
		}
	} else if m.filePath != "" && t.path != overallCommentsPath && !m.readOnly {
		displayPath = m.filePath
	}

	if m.gitProject != "" && t.path != overallCommentsPath {
		displayPath = m.paths.treePath(displayPath)
	}
	if m.browser != nil {
		displayPath = browserLabel(displayPath)
	}
	rawPath := displayPath
	if t.path != overallCommentsPath {
		displayPath = m.paths.render(displayPath, headerPathStyle, false, true)
	}

	ld := lipgloss.LightDark(terminalIsDark)
	gapStyle := lipgloss.NewStyle().Background(ld(lipgloss.Color("#E9E7EB"), lipgloss.Color("#303030")))
	pathEdge := headerPathStyle.Render(" ") + m.edge(icons.TabRight, headerBackground, gapStyle)
	minPathWidth := 4
	if m.width > 0 && m.width < 24 {
		pathEdge, minPathWidth = "", 1
	}
	percentStyle := headerPercentStyle()
	position, percent := m.headerPosition(percentStyle)
	positionEdge := ""
	if position != "" {
		positionEdge = m.edge(icons.TabLeft, headerPositionStyle.GetBackground(), gapStyle)
	}
	if percent != "" {
		percent = m.edge(icons.TabLeft, percentStyle.GetBackground(), gapStyle) + percent
	}

	headerWidth := max(0, m.width)
	progress, regions := m.layoutProgressCounts(0, 0, -1)
	progress = inlineBackground(gapStyle, progress)
	counts := t.changeCounts(false, m.icons)
	if counts != "" {
		countStyle := lipgloss.NewStyle().Background(percentStyle.GetBackground())
		countSegment := m.headerRightDivider(headerPathStyle, countStyle) +
			inlineBackground(countStyle, " "+counts+" ") +
			m.headerRightDivider(countStyle, gapStyle)
		if m.icons {
			countSegment = headerPathStyle.Render(" ") + countSegment
		}
		if m.width <= 0 || 1+minPathWidth+ansi.StringWidth(pathNote+countSegment+positionEdge+position) <= headerWidth {
			pathEdge = countSegment
		}
	}
	inlineProgress := progress
	if m.icons && position != "" && progress != "" {
		inlineProgress = gapStyle.Render(" ") + progress
	}
	pathFrame := 1 + ansi.StringWidth(pathNote+pathEdge)
	wrapProgress := progress != "" && m.width > 0 &&
		pathFrame+ansi.StringWidth(positionEdge+position+inlineProgress)+minPathWidth > headerWidth
	right := position
	if !wrapProgress {
		right += inlineProgress
	}
	if percent != "" && (m.width <= 0 || pathFrame+ansi.StringWidth(percent+positionEdge+right)+8 <= headerWidth) {
		positionEdge = percent + m.edge(icons.TabLeft, headerPositionStyle.GetBackground(), percentStyle)
	}
	right = positionEdge + right
	metadataStyle := gapStyle.Foreground(ld(lipgloss.Color("#49484B"), lipgloss.Color("#D6D5D8")))
	lineEnding := ""
	if t.doc != nil && !t.isBinary && t.textconv.Command == "" && t.doc.LineEnding != "" {
		segment := metadataStyle.Render(" " + t.doc.LineEnding + " ")
		if m.width <= 0 || pathFrame+ansi.StringWidth(segment+right)+minPathWidth <= headerWidth {
			lineEnding = segment
		}
	}
	syntax := m.headerSyntax(metadataStyle)
	if m.width > 0 && pathFrame+ansi.StringWidth(lineEnding+syntax+right)+8 > headerWidth {
		syntax = ""
	}
	right = lineEnding + syntax + right

	prefix := headerPathStyle.Render(" ")
	breadcrumb := m.headerBreadcrumb()
	if m.width <= 0 {
		if breadcrumb != "" {
			prefix = breadcrumb
		}
	} else {
		pathWidth := max(0, headerWidth-pathFrame-ansi.StringWidth(right))
		breadcrumbWidth := ansi.StringWidth(breadcrumb) - 1 // The frame already reserves the leading space.
		name := filepath.Base(rawPath)
		if breadcrumb != "" && breadcrumbWidth+min(ansi.StringWidth(name)+1, ansi.StringWidth(displayPath)) <= pathWidth {
			prefix = breadcrumb
			pathWidth -= breadcrumbWidth
		}
		displayPath = truncateLeftToWidth(displayPath, pathWidth)
	}
	headerContent := inlineBackground(headerPathStyle, prefix+headerPathStyle.Render(displayPath+pathNote)) + pathEdge
	spare := max(0, headerWidth-ansi.StringWidth(headerContent+right))
	syntaxLeft := ansi.StringWidth(headerContent) + spare + ansi.StringWidth(lineEnding)
	headerContent += gapStyle.Render(strings.Repeat(" ", spare)) + right

	progressLeft, progressTop := ansi.StringWidth(headerContent)-ansi.StringWidth(progress), 0
	if wrapProgress {
		progress, regions = m.layoutProgressCounts(max(1, headerWidth), 0, -1)
		for y, line := range strings.Split(progress, "\n") {
			padding := max(0, headerWidth-ansi.StringWidth(line))
			headerContent += "\n" + gapStyle.Render(strings.Repeat(" ", padding)) + inlineBackground(gapStyle, line)
			for i := range regions {
				if regions[i].rect.top == y {
					regions[i].rect.left += padding
					regions[i].rect.right += padding
				}
			}
		}
		progressLeft, progressTop = 0, 1
	}
	bar := m.renderReviewBar()
	fileHeaderTop := lipgloss.Height(bar)
	for i := range regions {
		regions[i].rect.left += progressLeft
		regions[i].rect.right += progressLeft
		regions[i].rect.top += fileHeaderTop + progressTop
		regions[i].rect.bottom += fileHeaderTop + progressTop
	}
	if m.width > 0 {
		lines := strings.Split(headerContent, "\n")
		for i, line := range lines {
			lines[i] = ansi.Truncate(line, headerWidth, "")
		}
		headerContent = strings.Join(lines, "\n")
	}
	layout := renderedHeaderLayout{progressRegions: regions}
	if syntax != "" && t.isMarkdown {
		layout.place(buttonMarkdownView, mouseRect{left: syntaxLeft, right: syntaxLeft + ansi.StringWidth(syntax), top: fileHeaderTop, bottom: fileHeaderTop + 1}, true)
	}
	return bar + "\n" + inlineBackground(gapStyle, headerStyle.Background(gapStyle.GetBackground()).Width(m.width).Render(headerContent)), layout
}

func (m AppModel) headerPosition(percentStyle lipgloss.Style) (position, percent string) {
	t := m.tab()
	if t.doc == nil && !t.selecting {
		return "", ""
	}
	side := m.selectionSide()
	total := 0
	if t.doc != nil {
		total = t.originalMarkdownDocument().SourceLineCount()
	}
	start, end := t.cursorLine, t.cursorLine
	style := headerPositionStyle
	numberStyle := style
	if t.selecting {
		start, end = m.selectionRange()
		numberStyle = style.Background(headerSelection)
	}
	if t.markdownProjection != nil {
		start, end = t.markdownOrigin(start).source, t.markdownOrigin(end).source
	}
	number := fmt.Sprint(start)
	isSource := side != "old" && t.doc != nil
	switch {
	case t.viewPage != nil && t.cursorSide == expandDown:
		number = "…"
	case isSource && start > total:
		number = "EOF"
	case t.selecting:
		if isSource {
			end = min(end, total)
		}
		number = fmt.Sprintf("%d-%d", start, end)
	}
	marker := strings.TrimSuffix(m.icons.Glyph(icons.Line, "L"), " ")
	offset := max(1, 4-ansi.StringWidth(number))
	padding := " "
	if m.width > 0 && m.width < 30 {
		offset = 1
		padding = ""
	}
	position = style.Render(padding+marker+strings.Repeat(" ", offset)) + numberStyle.Render(number)
	if side == "old" {
		return position + style.Render(" (deleted) "), ""
	}
	if t.doc != nil {
		position += style.Render(fmt.Sprintf(":%d", total))
		if t.viewPage != nil {
			position += style.Render("+")
		} else if total > 0 {
			pct := 100 * min(max(t.markdownOrigin(t.cursorLine).source, 0), total) / total
			percent = percentStyle.Render(fmt.Sprintf(" %3d%% ", pct))
		}
	}
	return position + style.Render(padding), percent
}

func (m AppModel) headerBreadcrumb() string {
	project := m.gitProject
	if m.browser != nil {
		project = m.project
	}
	branch := m.displayBranch()
	projectStyle := headerPathStyle.Background(headerProjectBackground)
	branchStyle := headerPathStyle.Background(headerBranchBackground)
	edge := func(from, to lipgloss.Style) string {
		return from.Render(" ") + m.headerRightDivider(from, to)
	}
	var breadcrumb string
	if project != "" {
		next := headerPathStyle
		if branch != "" {
			next = branchStyle
		}
		breadcrumb = projectStyle.Render(" "+m.icons.Join(m.icons.Glyph(icons.Project, "▱"), headerLabel(project))) +
			edge(projectStyle, next)
	}
	if branch != "" {
		breadcrumb += branchStyle.Render(" "+m.icons.Join(m.icons.Glyph(icons.Branch, "⎇"), headerLabel(branch))) +
			edge(branchStyle, headerPathStyle)
	}
	if breadcrumb != "" {
		breadcrumb += headerPathStyle.Render(" ")
	}
	return breadcrumb
}

// renderReviewBar groups project identity on the left and review context and
// controls on the right.  Narrow terminals wrap between items.
func (m AppModel) renderReviewBar() string {
	left, right := m.reviewBarItems()
	space := reviewBarStyle.Render(" ")
	buttonEdge := m.edge(icons.TabLeft, modalBtnFocusedLabel.GetBackground(), reviewBarStyle)
	buttons := []string{m.viewHistoryButton(false), m.viewHistoryButton(true), m.watchIndicator(), m.submitButton()}
	buttonPrefix := space + buttonEdge
	for _, button := range buttons {
		if button != "" {
			right = append(right, headerItem{text: button, separator: buttonPrefix, leading: buttonEdge})
			buttonPrefix = space
		}
	}

	leftRows := wrapHeaderItems(left, m.width, m.width)
	firstRightWidth := m.width
	var sharedRow string
	if m.width > 0 && len(left) > 0 {
		last := len(leftRows) - 1
		available := m.width - lipgloss.Width(leftRows[last]) - 1
		if available >= lipgloss.Width(right[0].leading+right[0].text) {
			firstRightWidth = available
			sharedRow = leftRows[last]
			leftRows = leftRows[:last]
		}
	}
	rightRows := wrapHeaderItems(right, m.width, firstRightWidth)
	if m.width <= 0 {
		return leftRows[0] + space + rightRows[0]
	}
	if len(left) == 0 {
		leftRows = nil
	}
	if sharedRow != "" {
		gap := m.width - lipgloss.Width(sharedRow) - lipgloss.Width(rightRows[0])
		rightRows[0] = sharedRow + reviewBarStyle.Render(strings.Repeat(" ", gap)) + rightRows[0]
	}
	for _, row := range rightRows {
		if spare := m.width - lipgloss.Width(row); spare > 0 {
			row = reviewBarStyle.Render(strings.Repeat(" ", spare)) + row
		}
		leftRows = append(leftRows, row)
	}
	for i, row := range leftRows {
		leftRows[i] = reviewBarStyle.Width(m.width).Render(ansi.Truncate(row, m.width, "…"))
	}
	return strings.Join(leftRows, "\n")
}

type headerItem struct {
	text, separator, leading, trailing string
	optional                           bool
}

func wrapHeaderItems(items []headerItem, width, firstWidth int) []string {
	var rows []string
	var row, trailing string
	limit := firstWidth
	columns := 0
	for _, item := range items {
		prefix := item.separator
		itemWidth := lipgloss.Width(item.text)
		if row != "" && limit > 0 && columns+lipgloss.Width(prefix+item.trailing)+itemWidth > limit {
			if item.optional {
				continue
			}
			rows = append(rows, row+trailing)
			row, columns = "", 0
			limit = width
		}
		end := item.trailing
		if row == "" {
			prefix = item.leading
			if limit > 0 && lipgloss.Width(prefix+end)+itemWidth > limit {
				prefix, end = "", ""
			}
		}
		row += prefix + item.text
		columns += lipgloss.Width(prefix) + itemWidth
		trailing = end
	}
	return append(rows, row+trailing)
}

func (m AppModel) headerRightDivider(from, to lipgloss.Style) string {
	return m.edge(icons.TabRight, from.GetBackground(), to)
}

func (m AppModel) projectLabel() string {
	if m.project == "" {
		return ""
	}
	return m.icons.Join(m.icons.Glyph(icons.Project, "▱"), headerLabel(m.project))
}

func (m AppModel) restrictedLabel() string {
	if m.access == nil || m.access.trusted {
		return ""
	}
	style := modalBtnFocusedLabel.Padding(0).Foreground(reviewBarStyle.GetBackground())
	return m.edge(icons.RestrictedLeft, style.GetBackground(), reviewBarStyle) + style.Render(" Restricted")
}

func (m AppModel) reviewBarItems() (left, right []headerItem) {
	compact := m.width > 0 && m.width < 24
	ld := lipgloss.LightDark(terminalIsDark)
	identity := lipgloss.NewStyle().Foreground(ld(lipgloss.Black, lipgloss.BrightWhite))
	brand := identity.Background(ld(lipgloss.Color("#F3F3F3"), lipgloss.Color("#171717")))
	topic := identity.Background(headerPercentStyle().GetBackground())
	divider := func(from, to lipgloss.Style) string {
		if m.topic == "" && from.GetBackground() == to.GetBackground() {
			return to.Render(m.icons.Glyph(icons.DividerRight, "›"))
		}
		return m.headerRightDivider(from, to)
	}
	var previous lipgloss.Style
	var previousSpace string
	if !compact {
		left = append(left, headerItem{
			text:     renderBrandFor(terminalIsDark, brand.GetBackground()),
			trailing: m.edge(icons.TabRight, brand.GetBackground(), reviewBarStyle),
		})
		previous = brand
	}
	addIdentity := func(value string, style lipgloss.Style) {
		if value == "" {
			return
		}
		space := style.Render(" ")
		separator := space
		if len(left) > 0 {
			separator = previousSpace + divider(previous, style) + space
		}
		left = append(left, headerItem{
			text:      style.Render(value),
			separator: separator,
			leading:   space,
			trailing:  space + divider(style, reviewBarStyle),
		})
		previous = style
		previousSpace = space
	}
	addIdentity(m.projectLabel(), reviewBarStyle)
	if badge := m.restrictedLabel(); badge != "" {
		previous = modalBtnFocusedLabel.Padding(0)
		left = append(left, headerItem{
			text: badge, separator: previousSpace,
			trailing: previous.Render(" ") + divider(previous, reviewBarStyle),
		})
		previousSpace = previous.Render(" ")
	}
	if m.topic != "" {
		addIdentity(m.icons.Join(m.icons.Glyph(icons.Topic, "◇"), headerLabel(m.topic)), topic)
	}
	if scope := m.reviewScopeLabel(); scope != "" {
		kind, symbol := icons.Diff, "±"
		switch scope {
		case "staged":
			kind, symbol = icons.Staged, "▣"
		case "unstaged":
			kind, symbol = icons.Unstaged, "▢"
		case "Tree review":
			kind, symbol = icons.FolderOpen, "▱"
		}
		label := m.icons.Join(m.icons.Glyph(kind, symbol), scope)
		if m.icons {
			label += " " + m.icons.Glyph(icons.DividerRight, "")
		}
		addIdentity(label, reviewBarStyle)
		left[len(left)-1].trailing = ""
	}

	var rightLead string
	if m.icons {
		rightLead = reviewBarStyle.Render(m.icons.Glyph(icons.DividerLeft, "") + " ")
	}
	rightGap := reviewBarStyle.Render(" ") + rightLead
	if diff := m.diffControls().text(); diff != "" {
		right = append(right, headerItem{text: diff, leading: rightLead})
	}
	if round := m.reviewRound(); round > 0 {
		label := fmt.Sprintf("Round %d", round)
		if m.width > 0 && m.width <= 60 {
			label = fmt.Sprintf("R%d", round)
		}
		right = append(right, headerItem{text: reviewBarStyle.Render(label), separator: rightGap, leading: rightLead})
	}
	if m.host != "" {
		host := m.icons.Join(m.icons.Glyph(icons.Host, "◫"), headerLabel(m.host))
		right = append(right, headerItem{text: reviewBarStyle.Render(host), separator: rightGap, leading: rightLead, optional: true})
	}
	return left, right
}

func (m AppModel) branchLabel(style lipgloss.Style) string {
	branch := m.displayBranch()
	if branch == "" {
		return ""
	}
	return style.Bold(false).Render(" (" + m.icons.Label(icons.Branch, headerLabel(branch)) + ")")
}

func (m AppModel) displayBranch() string {
	if m.hideBranch || m.branch == "HEAD" {
		return ""
	}
	return m.branch
}

func headerLabel(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, ansi.Strip(value))
}

// submitButton renders the button that opens the finish dialog.
func (m AppModel) submitButton() string {
	if m.reviewModel().readOnly {
		return renderBarButton(m.icons.Label(icons.Exit, "Close"), "")
	}
	return renderBarButton(m.icons.Label(icons.Send, "Submit"), "")
}

// reviewScopeLabel describes the changes even when an attachment tab is active.
func (m AppModel) reviewScopeLabel() string {
	if m.treeReview() {
		return "Tree review"
	}
	if m.source != nil {
		switch m.source.Scope {
		case "staged", "unstaged":
			return m.source.Scope
		}
		return "diff"
	} else if m.staged {
		return "staged"
	}
	if m.multiFile && m.filePath == "" {
		for _, tab := range m.tabs {
			if tab.attachment == nil && !tab.outsideChanges && tab.path != overallCommentsPath {
				return "diff"
			}
		}
	}
	return ""
}

// Bubble Tea requests a view for each input, even between terminal frames.
type wheelFrame struct {
	cachedView
	headerHeight    int
	helpScrollLimit int
	stoppedWheel    tea.Mouse
}

type wheelFrameMsg struct{ frame *wheelFrame }

type cachedView struct {
	view  tea.View
	ready bool
}

func (c *cachedView) render(m *AppModel) tea.View {
	if !c.ready {
		c.view = m.renderView()
		c.ready = true
	}
	return c.view
}

func (m AppModel) View() tea.View {
	if m.dialogHelp != nil {
		return m.dialogHelp.view(m, m.helpBackground())
	}
	if m.exitMenu != nil {
		return m.exitMenuView()
	}
	if m.trustDialog != nil {
		return m.trustDialog.View()
	}
	if m.actionFlash != nil && m.err == nil {
		v := tea.NewView(m.actionFlash.frame)
		v.AltScreen, v.ReportFocus, v.MouseMode = true, true, tea.MouseModeAllMotion
		return v
	}
	if view := m.paneResize.view; view != nil {
		return view.render(&m)
	}
	if m.wheelFrame != nil {
		return m.wheelFrame.render(&m)
	}
	return m.renderView()
}

func (m AppModel) renderView() tea.View {
	if m.err != nil {
		hint := "Press q to quit."
		if m.finishSaveFailed {
			hint = "RET: retry saving · ESC: return to review · q: quit without finishing"
		}
		if m.err.Error() == m.finishPromptWarning {
			hint = "Fix the prompt, then press RET to retry · ESC: return to review · q: quit without finishing"
		}
		v := tea.NewView(lipgloss.Wrap(fmt.Sprintf("Error: %v\n\n%s", m.err, hint), max(1, m.width), ""))
		v.AltScreen = true
		v.ReportFocus = true
		return v
	}

	if m.width == 0 || (len(m.tabs) == 0 && !m.multiFile && m.browser == nil) || (len(m.tabs) > 0 && m.tab().state == nil) {
		v := tea.NewView("Loading...")
		v.AltScreen = true
		v.ReportFocus = true
		return v
	}
	full, layout := m.renderReviewScreen()

	v := tea.NewView(full)
	v.AltScreen = true
	v.ReportFocus = true
	v.MouseMode = tea.MouseModeAllMotion
	v.Cursor = m.contentCaret()
	if m.projectSearchFocused() {
		panel := m.projectLayout()
		v.Cursor = panel.cursor
		if panel.menu != "" {
			v.Content = lipgloss.NewCompositor(lipgloss.NewLayer(v.Content),
				lipgloss.NewLayer(panel.menu).X(panel.menuRect.left).Y(panel.menuRect.top).Z(1)).Render()
		}
	}
	if c := layout.isearchCursor; c != nil && c.X >= 0 && c.X < m.width && c.Y >= 0 && c.Y < m.height {
		v.Cursor = c
	}
	m.placeModalCursor(&v, layout.modalRegions)
	return v
}

func (m AppModel) placeModalCursor(v *tea.View, regions []modalMouseRegion) {
	for _, region := range regions {
		if m.isearch.target == searchEditor && region.action.search != isearchInput {
			continue
		}
		if !region.action.textarea && !region.action.lineInput && region.action.search != isearchInput {
			continue
		}
		c := m.editorCursor()
		switch {
		case region.action.search == isearchInput:
			_, x := m.isearchPrompt()
			c = tea.NewCursor(x, 0)
		case m.modal == gotoLineModal:
			c = lineEditorCursor(m.lineInput, gotoLinePrompt, region.rect)
		case m.modal == fileSelectModal:
			c = lineEditorCursor(m.fileSelect.input, fileSelectPrompt, region.rect)
		}
		if c != nil {
			c.X += region.rect.left
			c.Y += region.rect.top
			if c.X >= max(0, region.rect.left) && c.X < min(m.width, region.rect.right) &&
				c.Y >= max(0, region.rect.top) && c.Y < min(m.height, region.rect.bottom) {
				v.Cursor = c
			}
			break
		}
	}
}

func (m AppModel) renderReviewScreen() (string, renderedScreenLayout) {
	if p := m.folder.pane; p != nil {
		full, layout := m.renderDocumentPane(p.contentViewport.View(), viewportScrollThumb(0, p.contentViewport))
		return m.renderTableHover(full), layout
	}
	if len(m.tabs) == 0 {
		if m.browser != nil || m.sidebarView == projectSearchView {
			return m.renderEmptyBrowser()
		}
		return m.renderEmptyReview()
	}
	t := m.tab()

	header, headerLayout := m.renderHeaderLayout()

	paneWidth := max(0, m.contentPaneWidth()-2)
	content := m.contentViewport.View()
	content = m.renderSourceJumpFlash(content, paneWidth)
	content = m.renderViewedButton(content)
	contentBox := lipgloss.NewStyle().
		Width(paneWidth).
		Height(m.contentViewport.Height()).
		Render(content)
	contentPane := renderPane(m.renderTabBar(), contentBox, m.paneBorder(contentPane), m.paneRail(contentPane),
		viewportScrollThumb(0, m.contentViewport))

	mainRow := contentPane
	if m.sidebarVisible() {
		mainRow = lipgloss.JoinHorizontal(lipgloss.Top, contentPane, m.renderSidebarPane())
	}

	sections := []string{header, mainRow}
	footerTop := lipgloss.Height(lipgloss.JoinVertical(lipgloss.Left, sections...))
	footer, regions := m.renderFooterLayout(footerTop)
	if footer != "" {
		sections = append(sections, footer)
	}
	layout := renderedScreenLayout{renderedHeaderLayout: headerLayout, footerKeys: regions.keys}
	layout.placeAll(regions.buttons)
	m.locateBarButtons(&layout, header, !t.selecting)

	full := m.renderISearchFrame(lipgloss.JoinVertical(lipgloss.Left, sections...), footerTop, &layout)
	full = m.renderLinkNavFrame(full, footerTop, &layout)
	full = m.renderLinkNavTip(full, &layout)

	if m.modal != noModal {
		underlyingModal := noModal
		switch m.modal {
		case discardChangesModal:
			underlyingModal = m.discardReturn
		case deleteConfirmModal:
			underlyingModal = m.deleteReturn
		case lightboxModal:
			underlyingModal = m.lightbox.returnTo
		}
		if underlyingModal != noModal {
			underlying := m
			underlying.modal = underlyingModal
			underlying.modalFocus = 0
			full, _ = underlying.renderWithModalLayout(full, footerTop)
		}
		full, layout.modalRegions = m.renderWithModalLayout(full, footerTop)
	}

	return m.renderTableHover(full), layout
}

type tabLabel struct {
	tab        *FileTab
	preview    bool
	text       string
	rendered   string
	width      int
	name       mouseRect
	indicators fileIndicators
	path       string
	roots      []string
}

func (m *AppModel) tabLabels() []tabLabel {
	labels := make([]tabLabel, len(m.tabs))
	indicators := m.tabIndicators()
	var roots []string
	for _, tab := range m.tabs {
		if tab.attachment != nil || tab.path == overallCommentsPath {
			continue
		}
		if root := m.paths.fileRoot(tab.path); root != "" && !slices.Contains(roots, root) {
			roots = append(roots, root)
		}
	}
	for i, t := range m.tabs {
		label := t.displayPath()
		if m.browser != nil {
			label = browserLabel(label)
		}
		path := ""
		if t.attachment != nil {
			label = t.attachment.Name
		} else if t.path != overallCommentsPath {
			path = label
		}
		if m.folder.pane == nil && i == m.activeTab && (t.attachment != nil || t.path == overallCommentsPath) {
			label = ansi.NewStyle().Bold().String() + label + ansi.NewStyle().Normal().Underline(false).String()
		}
		labels[i] = tabLabel{tab: &m.tabs[i], text: label, indicators: indicators[i], path: path, roots: roots}
	}
	if p := m.folder.pane; p != nil {
		label := tabLabel{tab: p.tab(), preview: true, text: m.folder.indexTitle}
		labels = slices.Insert(labels, m.folderTabIndex(), label)
	}
	return labels
}

func (m *AppModel) tabStyle(i int, label tabLabel) lipgloss.Style {
	style := inactiveTabStyle
	if i == m.activeTab {
		style = activeTabStyle
	}
	if label.preview {
		return style.Foreground(textColors.brightCyan)
	}
	ignored := m.ignoredFilePath(label.tab.path)
	if label.tab.hasSymlink() {
		return style.Foreground(symlinkColor(ignored))
	}
	if ignored {
		return style.Foreground(ignoredFileColor())
	}
	if label.tab.attachment != nil {
		style = style.Foreground(warning)
		if i == m.activeTab {
			style = style.Foreground(activeAttachmentColor)
		}
	}
	return style
}

func (m *AppModel) renderTabWidth(labels []tabLabel, i, width int) string {
	return m.renderTabWithin(labels, i, width, true)
}

func (m *AppModel) renderTabWithin(labels []tabLabel, i, width int, fill bool) string {
	text, _ := m.renderTabWithName(labels, i, width, fill)
	return text
}

func (m *AppModel) renderTabWithName(labels []tabLabel, i, width int, fill bool) (string, mouseRect) {
	file := labels[i].tab
	style := m.tabStyle(i, labels[i])
	available := -1
	if width > 0 {
		if width < 3 {
			style = style.Padding(0)
		}
		available = width - style.GetHorizontalFrameSize()
	}
	tab := labels[i]
	marks := tab.indicators.fit(available)
	nameWidth := available
	if available >= 0 && marks != "" {
		nameWidth = max(0, available-lipgloss.Width(marks)-1)
	}
	label := tab.text
	if tab.path != "" {
		budget := 0
		if width > 0 {
			budget = nameWidth
			if file.unread {
				budget -= lipgloss.Width(file.unreadMarker())
			}
			budget = max(1, budget)
		}
		label = m.paths.renderTab(tab.path, style, i == m.activeTab, tab.roots, budget)
	}
	if !tab.preview && m.isViewed(file.path) {
		style = style.Foreground(viewedForeground()).Background(viewedBackground(i == m.activeTab)).Bold(false)
		ignored := m.ignoredFilePath(file.path)
		if file.hasSymlink() {
			style = style.Foreground(symlinkColor(ignored))
		} else if ignored {
			style = style.Foreground(ignoredFileColor())
		}
		label = ansi.Strip(label)
	}
	if file.unread {
		label = file.unreadMarker() + lipgloss.NewStyle().Foreground(style.GetForeground()).Render(label)
	}
	if width > 0 && lipgloss.Width(label) > nameWidth {
		label = ansi.Truncate(label, nameWidth, "…")
		if nameWidth == 0 {
			label = ""
		}
	}
	nameStart := 0
	if file.unread {
		nameStart = lipgloss.Width(file.unreadMarker())
	}
	nameEnd := lipgloss.Width(label)
	if marks != "" {
		if label != "" {
			label += " "
		}
		label += marks
	}
	if width > 0 {
		if !fill {
			width = min(width, lipgloss.Width(label)+style.GetHorizontalFrameSize())
		}
		style = style.Width(width)
	}
	if style.GetWidth() == 0 || style.GetWidth() >= 3 {
		nameStart++
		nameEnd++
	}
	return m.renderTabLabel(style, label), mouseRect{left: nameStart, right: nameEnd, bottom: 1}
}

// modalClickGuard is how long a click that opened a dialog blocks another
// click at the same cell.
const modalClickGuard = 500 * time.Millisecond

func (m *AppModel) handleMouseClick(msg tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	mouse := msg.Mouse()
	m.updateProjectHover(mouse)
	if mouse.Button != tea.MouseLeft {
		return m, nil
	}
	m.checkboxFollowup = nil
	// Terminal mouse reports carry no click count, so a double-click that
	// opens a dialog would let its second click activate the control newly
	// placed beneath the pointer.  Ignore a click at the opening click's
	// cell within modalClickGuard instead.  The guard checks only that cell
	// and time, so it also applies after the dialog has been closed or
	// replaced, for example by a dialog opened from the keyboard.
	if m.modal != noModal && mouse.X == m.modalOpeningClick.X && mouse.Y == m.modalOpeningClick.Y &&
		time.Since(m.modalOpenedAt) < modalClickGuard {
		return m, nil
	}
	previousModal := m.modal
	defer func() {
		if previousModal != m.modal && m.modal != noModal {
			m.modalOpenedAt = time.Now()
			m.modalOpeningClick = mouse
		}
	}()
	m.flashClickedButton(mouse)
	m.scrollDrag = m.scrollbarAt(mouse)
	resizing := m.modal == noModal && m.startPaneResize(mouse)
	if d := m.scrollDrag; d != nil && !resizing && !d.thumb.contains(mouse.Y) {
		cmd := m.dragScrollbar(mouse, false)
		return m, cmd
	}
	if resizing || m.scrollDrag != nil {
		return m, nil
	}
	if m.modal == diffScopeModal || m.modal == commitPickerModal {
		return m, m.pickerClick(mouse)
	}
	if m.ignoredButtonRect().contains(mouse) {
		if handled, cmd := m.projectMouse(mouse); handled {
			return m, cmd
		}
	}
	if m.modal == noModal && m.folder.pane != nil {
		if handled, cmd := m.folderPreviewClick(mouse); handled {
			return m, cmd
		}
	}
	if m.modal == noModal && m.comparison.active() {
		if m.comparison.selection.hasText() {
			_, layout := m.renderReviewScreen()
			if layout.hit(buttonCopyText, mouse) {
				return m, m.copyCommitText()
			}
		}
		if hit, cmd := m.clickCommitPanel(mouse); hit {
			return m, cmd
		}
		if m.focused == commitPane {
			var controls renderedScreenLayout
			m.layoutDiffControls(m.renderReviewBar(), &controls)
			if !controls.rect(buttonScope).contains(mouse) && !controls.rect(buttonCommit).contains(mouse) {
				m.leaveCommitPanel()
			}
		}
	}
	if m.modal == helpModal || m.isearch.target == searchEditor {
		return m.handleHelpClick(mouse)
	}
	if handled, cmd := m.projectMouse(mouse); handled {
		return m, cmd
	}
	if len(m.tabs) == 0 && m.modal != referenceMenuModal {
		if m.browser != nil && m.modal == noModal {
			_, layout := m.renderReviewScreen()
			if id, ok := layout.at(mouse); ok {
				cmd, _ := m.pressScreenButton(id)
				return m, cmd
			}
			return m, m.handleEmptyBrowserMouse(mouse)
		}
		if m.browser != nil && (m.modal == openExternalModal || m.modal == openViewerModal) {
			return m.handleLocationModalMouse(mouse)
		}
		return m.handleEmptyReviewClick(msg)
	}
	m.hoveredCommentAdd = nil
	m.updateFileTreeHover(mouse)
	m.lineDrag = mouseLineDrag{}
	if m.modal == noModal && m.hasSelectedSourceText() {
		_, layout := m.renderReviewScreen()
		if layout.hit(buttonCopyText, mouse) {
			return m, m.copySelectedText()
		}
		if layout.hit(buttonAskAI, mouse) {
			return m, m.beginAskAI()
		}
		if layout.hit(buttonQuoteComment, mouse) {
			if m.story.selection.hasText() {
				m.openStoryQuotedComment()
			} else {
				cmd := m.openLineComment()
				return m, cmd
			}
			return m, nil
		}
	}
	if m.modal == noModal && (m.hasTextSelection() || m.story.selection.hasText()) {
		if uri := m.referenceAt(mouse.X, mouse.Y); strings.HasPrefix(uri, panelTabPrefix) {
			left, top, right, bottom := m.commentBounds()
			m.flashClickedLink(uri, mouse)
			if m.sidebarVisible() && m.sidebarView == storyView && mouse.X >= left && mouse.X < right && mouse.Y >= top && mouse.Y < bottom {
				m.story.setCursor(mouse.Y - top + m.story.viewport.YOffset())
				return m, m.focusStoryReference(uri)
			}
			if cmd, ok := m.activateReference(uri); ok {
				return m, cmd
			}
		}
	}
	if m.modal == noModal {
		if m.showPRReload() {
			_, layout := m.renderReviewScreen()
			if layout.hit(buttonReloadPR, mouse) {
				return m.beginPRCheck(prCheckReload, "")
			}
		}
		if cmd := m.clickCodeCopyButton(mouse); cmd != nil {
			return m, cmd
		}
	}
	if m.modal == noModal && m.textSelection.active {
		m.clearTextSelection()
	}
	if m.modal == noModal && m.story.selection.active {
		m.clearStoryTextSelection()
	}
	if m.modal != noModal && m.modalSelectedText() != "" {
		_, layout := m.renderReviewScreen()
		if layout.hit(buttonCopyText, mouse) {
			return m, m.copyModalSelection()
		}
	}
	if m.modal != noModal && m.clickedModalDismiss(mouse) {
		return m.handleKeyPress(tea.KeyPressMsg{Code: tea.KeyEscape})
	}
	if m.modal == gotoLineModal || m.modal == openSourceModal || m.modal == openExternalModal || m.modal == openViewerModal {
		return m.handleLocationModalMouse(mouse)
	}
	if m.modal == fileSelectModal {
		return m.handleFileSelectMouse(mouse)
	}
	if m.modal == formListModal {
		return m.handleFormListMouse(mouse)
	}
	if m.modal == referenceMenuModal {
		return m.handleReferenceMenuMouse(mouse)
	}

	if m.modal == finishResolveModal || m.modal == finishAbortModal {
		return m.handleFinishConfirmationMouse(mouse)
	}
	if m.modal == finishFormsModal {
		return m.handleFinishFormsMouse(mouse)
	}
	if m.modal == finishModal {
		return m.handleFinishModalMouse(mouse)
	}
	if m.modal == lightboxModal {
		return m.handleLightboxMouse(mouse)
	}
	if m.isTextModal() {
		uri := m.referenceAt(mouse.X, mouse.Y)
		if _, ok := imageLink(uri); ok {
			m.flashClickedLink(uri, mouse)
		}
		if cmd, ok := m.openImageLink(uri); ok {
			return m, cmd
		}
		return m.handleTextModalMouse(mouse)
	}
	if m.modal == discardChangesModal {
		return m.handleDiscardChangesModalMouse(mouse)
	}
	if m.modal == deleteConfirmModal {
		return m.handleDeleteConfirmModalMouse(mouse)
	}
	if m.modal != noModal {
		return m, nil
	}
	if rect, button := m.viewedButton(); button != "" && rect.contains(mouse) {
		m.flashActionRect(rect)
		m.focused, m.viewedFocused = contentPane, true
		m.clearTextSelection()
		cmd := m.toggleFileButton()
		return m, cmd
	}
	m.viewedFocused = false
	if m.hasViewHistory(false) || m.hasViewHistory(true) {
		_, layout := m.renderReviewScreen()
		if id, ok := layout.at(mouse); ok && (id == buttonBack || id == buttonForward) {
			cmd, _ := m.pressScreenButton(id)
			return m, cmd
		}
	}
	if m.handleHorizontalScrollClick(mouse) {
		return m, nil
	}
	if m.startTableResizeDrag(mouse) {
		return m, nil
	}
	if m.sidebarView == storyView && m.sidebarVisible() {
		left, top, right, bottom := m.commentBounds()
		if mouse.X >= left && mouse.X < right && mouse.Y >= top && mouse.Y < bottom {
			if m.tab().selecting {
				if uri := m.referenceAt(mouse.X, mouse.Y); strings.HasPrefix(uri, panelTabPrefix) {
					m.story.setCursor(mouse.Y - top + m.story.viewport.YOffset())
					m.flashClickedLink(uri, mouse)
					return m, m.focusStoryReference(uri)
				}
				return m, nil
			}
			story := &m.story
			point := mouse
			point.X -= left + paneHorizontalPadding
			point.Y += story.viewport.YOffset() - top
			if line := story.sourceLine(point.Y); line > 0 {
				if cmd := m.copyMarkdownCodeAt(story.layout.codeCopyButtons, point, mouse.X-point.X, mouse.Y-point.Y, true); cmd != nil {
					return m, cmd
				}
				if m.scrollStoryTable(line, 0, true, point.X) {
					return m, nil
				}
				story.setCursor(point.Y)
				x := point.X
				if x >= 0 && x < storyGutterWidth {
					m.openStoryComment(false)
					if m.modal != noModal {
						return m, nil
					}
				}
			}
			if selection := story.layout.textSelectionAt(0, point.X, point.Y, story.viewport.Width()); selection.active {
				selection.link = m.referenceAt(mouse.X, mouse.Y)
				story.selection = selection
				m.focused = commentPane
				m.syncStoryMouseSelection()
				m.rebuildContent()
				return m, nil
			}
			if uri := m.referenceAt(mouse.X, mouse.Y); uri != "" {
				m.flashClickedLink(uri, mouse)
				return m, m.focusStoryReference(uri)
			}
			m.focused = commentPane
			m.rebuildContent()
			return m, nil
		}
	}
	pendingTextLink := ""
	uri := m.referenceAt(mouse.X, mouse.Y)
	if strings.HasPrefix(uri, panelTabPrefix) {
		m.flashClickedLink(uri, mouse)
		if cmd, ok := m.activateReference(uri); ok {
			return m, cmd
		}
	}
	if !m.tab().selecting {
		if uri != "" {
			if !strings.HasPrefix(uri, "critty://image?") {
				m.startTextSelection(mouse)
			}
			if m.textSelection.dragging {
				pendingTextLink = uri
			} else {
				m.flashClickedLink(uri, mouse)
				if cmd, ok := m.activateReference(uri); ok {
					return m, cmd
				}
			}
		}
	}
	_, imageLayout := m.renderReviewScreen()
	if id, ok := imageLayout.at(mouse); ok && (id != buttonFinish || m.tab().state != nil) {
		if cmd, handled := m.pressScreenButton(id); handled {
			return m, cmd
		}
	}
	for _, region := range imageLayout.progressRegions {
		if region.rect.contains(mouse) {
			m.jumpToProgress(region.kind)
			return m, nil
		}
	}

	headerHeight := m.headerHeight()
	if mouse.Y >= headerHeight && mouse.Y < headerHeight+m.tabBarHeight() {
		if view, ok := m.sidebarTabAt(mouse.X); ok {
			m.sidebarView = view
			m.focused = commentPane
			m.updateCommentSidebar()
			m.rebuildContent()
			return m, nil
		}
		for _, item := range m.tabBarItems() {
			if mouse.X >= item.left && mouse.X < item.left+item.width {
				if item.target != m.activeTab {
					m.flashActionRect(mouseRect{left: item.left, right: item.left + item.width, top: mouse.Y, bottom: mouse.Y + 1})
				}
				if m.browser != nil {
					m.selectBrowserTab(item.target)
				} else {
					m.selectTab(item.target)
				}
				return m, nil
			}
		}
		return m, nil
	}

	left, top, right, bottom := m.contentBounds()
	if mouse.X >= left && mouse.X < right && mouse.Y >= top && mouse.Y < bottom {
		x, y := mouse.X-left, mouse.Y-top+m.contentViewport.YOffset()
		if target, ok := m.contentMouseTargetAt(x, y); ok && contextSide(target.side) {
			m.focused = contentPane
			for _, button := range m.contentLayout.contextButtons {
				if button.contains(tea.Mouse{X: x, Y: y}) {
					rect := button.mouseRect
					rect.translate(left, top-m.contentViewport.YOffset())
					m.flashActionRect(rect)
					return m, m.expandContext(button.action)
				}
			}
			t := m.tab()
			t.cursorLine, t.cursorSide = target.line, target.side
			t.cursorOnAnnotation, t.cursorOnForm = false, false
			m.rebuildContent()
			return m, nil
		}
		column := m.contentColumnOffset(x, y)
		if column < m.sourceGutterWidth() {
			t := m.tab()
			ref, ok := m.commentAddAt(x, y)
			current := ref.line == t.cursorLine && ref.side == t.cursorSide && !t.cursorOnAnnotation
			if ok && (column == m.sourceGutterWidth()-1 || t.selecting || current) {
				m.lineDrag = mouseLineDrag{origin: mouse, ref: ref, comment: true}
				return m, nil
			}
		}
		if !m.tab().selecting {
			point := tea.Mouse{X: mouse.X - left, Y: mouse.Y - top + m.contentViewport.YOffset()}
			for _, control := range m.contentLayout.formControls {
				if control.rect.contains(point) {
					m.focused = contentPane
					m.tab().cursorLine, m.tab().cursorSide, m.tab().cursorOnAnnotation = control.line, "", false
					m.tab().cursorOnForm = true
					if !m.startRankDrag(control.line, mouse) {
						m.toggleForm(control.line)
					}
					return m, nil
				}
			}
			for _, marker := range m.contentLayout.markers {
				if marker.rect.contains(point) {
					m.selectMarker(marker.ids)
					return m, nil
				}
			}
		}
		previousFocus := m.focused
		wasFocused := m.focused == contentPane
		m.focused = contentPane
		if target, ok := m.contentMouseTargetAt(x, y); ok {
			t := m.tab()
			if !target.annotation && column >= m.sourceGutterWidth() {
				m.startTextSelection(mouse)
				if m.textSelection.dragging {
					m.textSelection.target = target
					m.textSelection.link = pendingTextLink
					m.focused = previousFocus
					return m, nil
				}
			}
			openThread := wasFocused && target.annotation && t.cursorOnAnnotation &&
				t.cursorLine == target.line && t.cursorSide == target.side && t.cursorAnnoIdx == target.annotationIndex
			if !target.annotation && !t.selecting {
				target.line = m.previewFocusRef(lineRef{line: target.line, side: target.side}).line
			}
			t.cursorLine, t.cursorSide = target.line, target.side
			t.cursorOnAnnotation = target.annotation
			t.cursorOnForm = false
			t.cursorAnnoIdx = target.annotationIndex
			if !t.selecting && target.annotation {
				point := tea.Mouse{X: mouse.X - left, Y: mouse.Y - top + m.contentViewport.YOffset()}
				for _, region := range m.contentLayout.actions {
					if m.handleCommentHeaderClick(region, point, mouse) {
						return m, nil
					}
				}
			}
			if openThread {
				annotations := m.annotationsAfterLine(target.line, target.side)
				if target.annotationIndex < len(annotations) {
					m.openCommentThread(annotations[target.annotationIndex].id)
					return m, nil
				}
			}
			if column < m.sourceGutterWidth() && target.line > 0 && !target.annotation {
				m.lineDrag = mouseLineDrag{origin: mouse, ref: lineRef{line: target.line, side: target.side}}
			}
		}
		m.updateCommentSidebar()
		m.rebuildContent()
		return m, nil
	}

	left, top, right, bottom = m.commentBounds()
	if mouse.X >= left && mouse.X < right && mouse.Y >= top && mouse.Y < bottom {
		if m.sidebarView == filesView {
			cmd := m.handleFilesSidebarClick(mouse.X-left-paneHorizontalPadding, mouse.Y-top)
			m.rebuildContent()
			return m, cmd
		}
		wasFocused := m.focused == commentPane
		m.focused = commentPane
		row := mouse.Y - top + m.commentViewport.YOffset()
		if i, ok := m.sidebarMouseTarget(row); ok {
			t := m.tab()
			point := tea.Mouse{X: mouse.X - left - paneHorizontalPadding, Y: row}
			openThread := wasFocused && t.sidebarCursor == i
			m.selectSidebarItem(i)
			if !t.selecting {
				for _, region := range m.sidebarActions {
					if m.handleCommentHeaderClick(region, point, mouse) {
						return m, nil
					}
				}
			}
			if openThread {
				m.openCommentThread(t.sidebarItems[i].id)
				return m, nil
			}
		}
		m.updateCommentSidebar()
		m.rebuildContent()
		m.scrollToSidebarCursor()
	}
	return m, nil
}

func (m *AppModel) handleCommentHeaderClick(region commentHeaderRegion, point, screen tea.Mouse) bool {
	if region.scrollbar.contains(point) {
		key := threadViewKey{path: m.tab().path, id: region.id}
		scroll := m.threadScrolls[key]
		top := region.scrollbar.top + screen.Y - point.Y
		thumb := newScrollThumb(top, scroll.height+scroll.maxOffset, scroll.height, scroll.offset)
		if thumb.page >= 2 {
			m.scrollDrag = &scrollbarDrag{target: scrollThreadBody, origin: screen, thumb: thumb, thread: key}
			return true
		}
	}
	flash := func(rect mouseRect) {
		rect.translate(screen.X-point.X, screen.Y-point.Y)
		m.flashActionRect(rect)
	}
	switch {
	case region.resolve.contains(point):
		flash(region.resolve)
		m.clickResolve(region.id)
	case region.up.contains(point):
		flash(region.up)
		m.jumpToComment(-1, true)
	case region.down.contains(point):
		flash(region.down)
		m.jumpToCommentOrFinish(1, true)
	case region.delete.contains(point):
		flash(region.delete)
		m.openCommentDelete(region.id)
	default:
		for _, button := range region.threadActions {
			if button.rect.contains(point) {
				flash(button.rect)
				if button.edit {
					m.openPendingMessage(button.threadID, button.replyID)
				} else {
					m.openThreadDelete(button.threadID, button.replyID)
				}
				return true
			}
		}
		return false
	}
	return true
}

func (m *AppModel) selectTab(index int) {
	if !m.activateTab(index) {
		return
	}
	m.rebuildContent()
	m.updateCommentSidebar()
	m.positionTabViewport(0)
}

func (m *AppModel) isTextModal() bool {
	return m.modal == commentModal || m.modal == fileCommentModal ||
		m.modal == replyModal || m.modal == editModal || m.modal == finishModal || m.modal == formTextModal
}

func (m *AppModel) hasModalResolution() bool {
	return m.modal == replyModal || (m.modal == editModal && m.editingReplyID != "")
}

func (m *AppModel) handleTextModalMouse(mouse tea.Mouse) (tea.Model, tea.Cmd) {
	if m.handleCompletionClick(mouse) {
		return m, nil
	}
	for _, region := range m.modalMouseRegions() {
		if !region.rect.contains(mouse) {
			continue
		}
		action := region.action
		if action.search == isearchStart {
			m.startEditorSearch()
			return m, nil
		}
		if action.toggleImages {
			return m, m.toggleImages()
		}
		if action.resolve {
			m.toggleResolve(m.editingID)
			return m, nil
		}
		if action.textarea {
			m.focusTextareaAt(mouse, region.rect)
			return m, nil
		}
		if action.scrollable {
			return m, nil
		}
		m.modalFocus = action.focus
		switch {
		case action.focus == askAIFocus:
			return m, m.beginAskAI()
		case action.focus == 1:
			return m.submitTextEditor()
		case action.focus == 2:
			m.closeTextModal()
		case m.canSuggest() && action.focus == 3:
			m.insertSuggestion()
		case m.modal == editModal && action.focus >= m.modalDeleteStartFocus():
			m.openDeleteConfirmation(action.deleteIndex)
		}
		return m, nil
	}
	return m, nil
}

// focusTextareaAt places the editor cursor under the mouse and starts a
// selection that a drag extends.
func (m *AppModel) focusTextareaAt(mouse tea.Mouse, rect mouseRect) {
	x, y, ok := m.textareaPoint(mouse, rect)
	if !ok {
		return
	}
	m.editorMark = false
	m.modalTextarea.BeginSelection(x, y)
	m.editorDragging = true
	m.modalFocus = 0
	m.modalTextarea.Focus()
}

// textareaPoint maps a mouse position to editor coordinates, clamping to
// the visible rows and skipping image preview rows.
func (m *AppModel) textareaPoint(mouse tea.Mouse, rect mouseRect) (x, y int, ok bool) {
	viewRow := min(max(mouse.Y-rect.top, 0), max(0, rect.bottom-rect.top-1))
	row := m.editorTextRow(viewRow)
	if row < 0 {
		return 0, 0, false
	}
	return mouse.X - rect.left, row, true
}

// textareaRegion returns the comment editor's mouse region in the dialog.
func (m *AppModel) textareaRegion() (mouseRect, bool) {
	for _, region := range m.modalMouseRegions() {
		if region.action.textarea {
			return region.rect, true
		}
	}
	return mouseRect{}, false
}

// dragTextarea extends the editor's mouse selection to the pointer.
func (m *AppModel) dragTextarea(mouse tea.Mouse) {
	if rect, ok := m.textareaRegion(); ok {
		if x, y, ok := m.textareaPoint(mouse, rect); ok {
			m.modalTextarea.ExtendSelection(x, y)
		}
	}
}

func (m *AppModel) handleControlX(msg tea.KeyPressMsg) (bool, tea.Cmd) {
	pending := m.controlXPending
	m.controlXPending = false
	key := msg.String()
	searching := m.activePaneSearch() != nil
	if m.modal == noModal {
		switch {
		case pending && (key == "up" || key == "down" || key == "left" || key == "right"):
			return true, m.movePaneFocus(key)
		case key == "ctrl+x" && !pending:
			m.controlXPending = true
			return true, nil
		case key == "ctrl+g" && pending:
			return true, nil
		case searching:
			return pending, nil
		}
	}
	editor := m.isTextModal() && m.modalTextarea.Focused()
	source := m.modal == noModal && m.folder.pane == nil && m.focused == contentPane && len(m.tabs) > 0 &&
		m.tab().doc != nil && !m.tab().isBinary
	if m.isearch.active || !editor && m.modal != noModal {
		return false, nil
	}
	if !pending {
		m.controlXPending = msg.String() == "ctrl+x"
		return m.controlXPending, nil
	}
	switch {
	case m.modal == noModal && msg.String() == "ctrl+q" && m.canStartTreeReview():
		m.startTreeReview = true
		return true, tea.Quit
	case m.modal == noModal && msg.String() == "w":
		return true, m.startKeyboardResize()
	case m.modal == noModal && m.canProjectSearch() && msg.String() == "/":
		return true, m.openProjectSearch()
	case (source || editor) && msg.String() == "h":
		m.locationError, m.clipboardStatus = "", ""
		if editor {
			m.editorMark = false
			m.modalTextarea.SelectAll()
		} else {
			m.selectAllSource()
		}
		return true, nil
	case msg.String() == "ctrl+g":
		return true, nil
	default:
		m.locationError, m.clipboardStatus = "", ""
		return true, m.setFooterNotice("Undefined key: C-x "+keyHintNames.Replace(msg.Keystroke()), true)
	}
}

// startTableModeKey enters table mode when `T` is pressed on a Markdown
// table.  Away from a table, `T` is left to its other meanings.
func (m *AppModel) startTableModeKey(msg tea.KeyPressMsg) bool {
	if msg.String() != "T" || m.modal != noModal || m.isearch.active || m.activePaneSearch() != nil {
		return false
	}
	if _, _, _, ok := m.keyboardTable(); !ok {
		return false
	}
	m.locationError, m.clipboardStatus = "", ""
	m.startTableMode()
	return true
}

// Mark mode uses the textarea's existing Shift selections, including their
// grapheme movement, highlighting and replacement behavior.
func (m *AppModel) handleTextareaSelectionKey(msg tea.KeyPressMsg) (bool, tea.Cmd) {
	if !m.modalTextarea.Focused() {
		return false, nil
	}
	if msg.Mod&tea.ModCtrl != 0 && key.Matches(msg, keys.VisualMode) {
		m.editorMark = !m.editorMark
		if m.editorMark {
			m.modalTextarea.ClearSelection()
		}
		return true, nil
	}
	if m.editorMark {
		k := m.modalTextarea.KeyMap
		movement := tea.KeyPressMsg{Mod: tea.ModShift}
		switch {
		case key.Matches(msg, k.CharacterBackward, k.SelectCharacterBackward):
			movement.Code = tea.KeyLeft
		case key.Matches(msg, k.CharacterForward, k.SelectCharacterForward):
			movement.Code = tea.KeyRight
		case key.Matches(msg, k.LinePrevious, k.SelectLineUp):
			movement.Code = tea.KeyUp
		case key.Matches(msg, k.LineNext, k.SelectLineDown):
			movement.Code = tea.KeyDown
		case key.Matches(msg, k.WordBackward, k.SelectWordBackward):
			movement.Code, movement.Mod = tea.KeyLeft, tea.ModCtrl|tea.ModShift
		case key.Matches(msg, k.WordForward, k.SelectWordForward):
			movement.Code, movement.Mod = tea.KeyRight, tea.ModCtrl|tea.ModShift
		}
		if movement.Code != 0 {
			return true, m.updateModalTextarea(movement)
		}
		m.editorMark = false
		if key.Matches(msg, keys.Cancel) {
			m.modalTextarea.ClearSelection()
			return true, nil
		}
	}
	if m.modalTextarea.HasSelection() {
		switch msg.String() {
		case "alt+w":
			return true, m.copyModalSelection()
		case "esc":
			m.modalTextarea.ClearSelection()
			return true, nil
		}
	}
	return false, nil
}

func (m *AppModel) handleDiscardChangesModalMouse(mouse tea.Mouse) (tea.Model, tea.Cmd) {
	for _, region := range m.modalMouseRegions() {
		if !region.rect.contains(mouse) {
			continue
		}
		m.modalFocus = region.action.focus
		if region.action.focus == 0 && !region.action.close {
			m.discardForExit()
		} else {
			m.resumeTextModal()
		}
		return m, nil
	}
	return m, nil
}

func (m *AppModel) handleDeleteConfirmModalMouse(mouse tea.Mouse) (tea.Model, tea.Cmd) {
	for _, region := range m.modalMouseRegions() {
		if !region.rect.contains(mouse) {
			continue
		}
		m.modalFocus = region.action.focus
		if region.action.focus == 0 {
			m.confirmDelete()
		} else {
			m.cancelDeleteConfirmation()
		}
		return m, nil
	}
	return m, nil
}

func (m *AppModel) handleMouseMotion(msg tea.MouseMotionMsg) (tea.Model, tea.Cmd) {
	if m.modal == noModal && m.dragCommitSelection(msg.Mouse(), false) {
		return m, nil
	}
	if m.editorDragging {
		if m.isTextModal() {
			m.dragTextarea(msg.Mouse())
		}
		return m, nil
	}
	if editor := m.focusedLineEditor(); editor != nil && editor.dragging {
		if left, width, ok := m.lineEditorColumns(); ok {
			editor.drag(msg.Mouse().X-left, width)
		}
		return m, nil
	}
	if m.modal == noModal && m.story.selection.dragging && msg.Mouse().Button == tea.MouseLeft {
		m.updateStoryTextSelection(msg.Mouse(), true)
		return m, nil
	}
	if m.outline.dragging {
		if m.modal == noModal && msg.Mouse().Button == tea.MouseLeft && !m.viewMode && m.sidebarView == filesView {
			m.resizeOutlineAt(msg.Mouse().Y)
		}
		return m, nil
	}
	if m.modal == noModal && m.textSelection.dragging && msg.Mouse().Button == tea.MouseLeft {
		m.updateTextSelection(msg.Mouse(), true)
		return m, nil
	}
	if len(m.tabs) == 0 {
		return m, nil
	}
	if m.rankDrag.active {
		m.dragRank(msg.Mouse())
		return m, nil
	}
	if m.lineDrag.ref.line == 0 {
		m.updateFileTreeHover(msg.Mouse())
		m.updateCommentAddHover(msg.Mouse())
		return m, nil
	}
	if msg.Mouse().Button != tea.MouseLeft {
		return m, nil
	}
	return m, m.updateMouseSelection(msg.Mouse(), true)
}

func (m *AppModel) updateCommentAddHover(mouse tea.Mouse) {
	var button *tea.Mouse
	if m.modal == noModal && len(m.tabs) > 0 {
		left, top, right, bottom := m.contentBounds()
		x, y := mouse.X-left, mouse.Y-top+m.contentViewport.YOffset()
		if mouse.X >= left && mouse.X < right && mouse.Y >= top && mouse.Y < bottom {
			if _, ok := m.commentAddAt(x, y); ok {
				button = &tea.Mouse{X: x - m.contentColumnOffset(x, y) + m.sourceGutterWidth() - 1, Y: y}
			}
		}
	}
	old := m.hoveredCommentAdd
	if old == button || (old != nil && button != nil && old.X == button.X && old.Y == button.Y) {
		return
	}
	m.hoveredCommentAdd = button
	m.rebuildContent()
}

func (m *AppModel) commentAddAt(x, y int) (lineRef, bool) {
	t := m.tab()
	column := m.contentColumnOffset(x, y)
	if m.readOnly || t.state == nil || t.path == overallCommentsPath || column < 0 || column >= m.sourceGutterWidth() {
		return lineRef{}, false
	}
	target, ok := m.contentMouseTargetAt(x, y)
	if !ok || target.line == 0 || target.annotation || target.passive || target.endOfFile {
		return lineRef{}, false
	}
	if t.selecting && !m.selectedLineAt()(target.line, target.side) {
		return lineRef{}, false
	}
	return m.previewFocusRef(lineRef{line: target.line, side: target.side}), true
}

func (m *AppModel) openCommentFromGutter(ref lineRef) tea.Cmd {
	t := m.tab()
	if !t.selecting {
		t.cursorLine, t.cursorSide, t.cursorAnnoIdx = ref.line, ref.side, 0
		t.cursorOnAnnotation, t.cursorOnForm = false, false
	} else if t.blockSelection.mark != nil {
		t.cursorLine = ref.line
		t.blockSelection.line = ref.line
	}
	m.focused = contentPane
	cmd := m.openLineComment()
	m.updateCommentSidebar()
	m.rebuildContent()
	return cmd
}

func (m *AppModel) handleMouseRelease(msg tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	if m.paneResize.divider != noDivider && msg.Button == tea.MouseLeft {
		m.resizePane(msg.Mouse())
		m.paneResize = paneResizeDrag{}
		return m, nil
	}
	pressedFile := m.comparison.pressedFile
	if m.modal == noModal && m.dragCommitSelection(msg.Mouse(), true) {
		m.comparison.pressedFile = ""
		if pressedFile != "" && !m.comparison.selection.hasText() {
			link := m.comparison.log.files[m.comparison.cursor]
			x := msg.X - 1
			if pressedFile == link.path && x >= link.left && x < link.right {
				m.flashActionRect(mouseRect{left: link.left + 1, right: link.right + 1, top: msg.Y, bottom: msg.Y + 1})
				cmd := m.openCommitFile(link)
				return m, cmd
			}
		}
		return m, nil
	}
	if m.editorDragging {
		m.editorDragging = false
		if m.isTextModal() {
			m.dragTextarea(msg.Mouse())
			m.modalTextarea.EndSelection()
		}
		return m, nil
	}
	if editor := m.focusedLineEditor(); editor != nil && editor.dragging {
		if left, width, ok := m.lineEditorColumns(); ok {
			editor.drag(msg.Mouse().X-left, width)
		}
		editor.release()
		m.recalculateLayout()
		return m, nil
	}
	if m.outline.dragging {
		m.outline.dragging = false
		return m, nil
	}
	if m.modal == noModal && m.story.selection.dragging && msg.Mouse().Button == tea.MouseLeft {
		m.updateStoryTextSelection(msg.Mouse(), false)
		m.story.selection.dragging = false
		m.syncStoryMouseSelection()
		if !m.story.selection.hasText() {
			uri := m.story.selection.link
			m.clearStoryTextSelection()
			m.flashClickedLink(uri, msg.Mouse())
			if uri != "" {
				return m, m.focusStoryReference(uri)
			}
		}
		return m, nil
	}
	if m.modal == noModal && m.textSelection.dragging && msg.Mouse().Button == tea.MouseLeft {
		m.updateTextSelection(msg.Mouse(), false)
		m.textSelection.dragging = false
		if !m.textSelection.active {
			return m, nil
		}
		target := m.textSelection.target
		if !m.hasTextSelection() && m.textSelection.link == "" {
			left, top, _, _ := m.contentBounds()
			if m.sortTableAt(msg.X-left, msg.Y-top+m.contentViewport.YOffset()) {
				return m, nil
			}
		}
		t := m.tab()
		ref := m.previewFocusRef(lineRef{line: target.line, side: target.side})
		t.cursorLine, t.cursorSide, t.cursorAnnoIdx = ref.line, ref.side, 0
		t.cursorOnAnnotation, t.cursorOnForm = false, false
		m.focused = contentPane
		m.updateCommentSidebar()
		m.rebuildContent()
		if !m.hasTextSelection() && m.textSelection.link != "" {
			uri := m.textSelection.link
			m.clearTextSelection()
			m.flashClickedLink(uri, msg.Mouse())
			cmd, _ := m.activateReference(uri)
			return m, cmd
		}
		return m, nil
	}
	if len(m.tabs) == 0 {
		return m, nil
	}
	if m.rankDrag.active {
		m.finishRankDrag()
		return m, nil
	}
	mouse := msg.Mouse()
	drag := &m.lineDrag
	if mouse.Button != tea.MouseLeft || drag.ref.line == 0 {
		return m, nil
	}
	defer func() { m.lineDrag = mouseLineDrag{} }()
	if !drag.started && mouse.X == drag.origin.X && mouse.Y == drag.origin.Y {
		if drag.comment && m.modal == noModal {
			cmd := m.openCommentFromGutter(drag.ref)
			return m, cmd
		}
		return m, nil
	}
	cmd := m.updateMouseSelection(mouse, false)
	if !drag.started {
		return m, cmd
	}
	t := m.tab()
	t.selecting = t.cursorLine != t.selectAnchor || t.cursorSide != t.selectSide
	m.rebuildContent()
	m.updateCommentAddHover(mouse)
	return m, cmd
}

func (m *AppModel) updateMouseSelection(mouse tea.Mouse, autoScroll bool) tea.Cmd {
	left, top, _, bottom := m.contentBounds()
	viewportY := mouse.Y - top + m.contentViewport.YOffset()
	if autoScroll && mouse.Y <= top {
		m.contentViewport.ScrollUp(1)
		viewportY = m.contentViewport.YOffset()
	} else if autoScroll && mouse.Y >= bottom-1 {
		m.contentViewport.ScrollDown(1)
		viewportY = m.contentViewport.YOffset() + m.contentViewport.Height() - 1
	} else if mouse.Y < top || mouse.Y >= bottom {
		return nil
	}

	if target, ok := m.contentMouseTargetAt(mouse.X-left, viewportY); ok && target.line > 0 && !target.annotation {
		drag := &m.lineDrag
		t := m.tab()
		if warning := t.lineSelectionBoundary(drag.ref, lineRef{line: target.line, side: target.side}); warning != "" {
			return m.setFooterNotice(warning, true)
		}
		if !drag.started {
			if target.line == drag.ref.line {
				return nil
			}
			t.selectAnchor, t.selectSide = drag.ref.line, drag.ref.side
			t.blockSelection = blockLineSelection{}
			drag.started = true
		}
		m.focused = contentPane
		t.cursorLine, t.cursorSide = target.line, target.side
		t.panelSelectionEnd.line = 0
		t.cursorOnAnnotation = false
		t.cursorOnForm = false
		t.cursorAnnoIdx = 0
		t.selecting = true
		m.rebuildContent()
	}
	return nil
}

type contentMouseTarget struct {
	panelInset      int
	passive         bool // repeated context maps to a source line without extending its scroll range
	tableRule       bool // generated separator between table body rows
	endOfFile       bool
	line            int
	side            string
	annotation      bool
	annotationIndex int
	drifted         bool
}

func (m *AppModel) contentMouseTarget(y int) (contentMouseTarget, bool) {
	if y < 0 || y >= len(m.contentLayout.rows) {
		return contentMouseTarget{}, false
	}
	return m.contentLayout.rows[y], true
}

func (m *AppModel) highlightedCommentLines() (int, int, string) {
	t := m.tab()
	if m.focused == commentPane && m.sidebarView != storyView && len(t.sidebarItems) > 0 && t.sidebarCursor < len(t.sidebarItems) {
		item := t.sidebarItems[t.sidebarCursor]
		if item.drifted {
			return 0, 0, ""
		}
		return item.line, max(item.line, item.endLine), item.side
	}
	if m.focused == contentPane && t.cursorOnAnnotation {
		annotations := m.annotationsAfterLine(t.cursorLine, t.cursorSide)
		if t.cursorAnnoIdx < len(annotations) {
			ann := annotations[t.cursorAnnoIdx]
			if ann.drifted {
				return 0, 0, ""
			}
			return ann.line, max(ann.line, ann.endLine), ann.side
		}
	}
	return 0, 0, ""
}

func (m AppModel) singleFileView() bool {
	return m.browser == nil && m.readOnly && len(m.tabs) == 1
}

func (m AppModel) sidebarVisible() bool {
	return !m.viewMode && (m.width <= 0 || m.width >= m.sidebarMinimumWidth()+12) &&
		(!m.singleFileView() || len(m.outline.rows) > 0)
}

func (m AppModel) commentPanelWidth() int {
	if !m.sidebarVisible() {
		return 0
	}
	minimum := m.sidebarMinimumWidth()
	if limit := m.width - minFilePaneWidth; m.paneSizes.sidebarWidth > 0 && limit >= minimum {
		return max(minimum, min(limit, m.paneSizes.sidebarWidth))
	}
	if m.story.document != nil {
		return min(max(m.width/3, minimum), max(m.width/2, 24))
	}
	return max(m.width/4, minimum)
}

func (m AppModel) sidebarMinimumWidth() int {
	if m.browser != nil && !m.treeReview() {
		return min(18, m.width/3)
	}
	if m.story.document != nil {
		if m.treeReview() {
			return 35
		}
		return 33 // room for the compact Story, Files, and Comments tabs
	}
	minimum := 26 // room for the Comments and Files tabs
	if m.icons {
		minimum += ansi.StringWidth(m.icons.Glyph(icons.FolderOpen, "")) + ansi.StringWidth(m.icons.Glyph(icons.Comment, ""))
	}
	return minimum
}

// paneHorizontalPadding is the space between a pane's side borders and its body.
const paneHorizontalPadding = 1

// contentPaneWidth returns the total width of the tabbed content pane,
// including its borders.  View mode uses the full terminal width.
func (m AppModel) contentPaneWidth() int {
	if m.viewMode {
		return m.width
	}
	return m.width - m.commentPanelWidth()
}

// renderPane frames body under a single tab row with side and bottom borders.
func renderPane(tabRow, body string, border lipgloss.Border, style lipgloss.Style, thumbs ...scrollThumb) string {
	return renderPaneWithFooter(tabRow, body, "", border, style, thumbs...)
}

func renderPaneWithFooter(tabRow, body, footer string, border lipgloss.Border, style lipgloss.Style, thumbs ...scrollThumb) string {
	width := lipgloss.Width(tabRow)
	if footer != "" {
		footer = " " + ansi.Truncate(footer, max(0, width-6), "…") + " "
	}
	fill := max(0, width-2-ansi.StringWidth(footer))
	bottom := style.Render(border.BottomLeft + strings.Repeat(border.Bottom, fill/2) + footer + strings.Repeat(border.Bottom, fill-fill/2) + border.BottomRight)
	return renderPaneWithBottom(tabRow, body, bottom, border, style, thumbs...)
}

func renderPaneWithBottom(tabRow, body, bottom string, border lipgloss.Border, style lipgloss.Style, thumbs ...scrollThumb) string {
	left, right, thumb := style.Render(border.Left), style.Render(border.Right), style.Render(scrollThumbGlyph)
	var b strings.Builder
	b.WriteString(tabRow)
	b.WriteByte('\n')
	for row, line := range strings.Split(body, "\n") {
		edge := right
		for _, span := range thumbs {
			if span.contains(row) {
				edge = thumb
				break
			}
		}
		b.WriteString(left + line + edge + "\n")
	}
	b.WriteString(bottom)
	return b.String()
}

// renderBox frames body, whose rows are inner cells wide, on all four sides.
func renderBox(body string, inner int, border lipgloss.Border, style lipgloss.Style, thumbs ...scrollThumb) string {
	return renderPane(fillTabRow("", inner+2, 0, border, style), body, border, style, thumbs...)
}

// paneRail is the style of a pane's border.  Focus brightens it: the file
// pane takes the accent color, and the sidebar and commit panes the color of
// focused comment boxes.
func (m AppModel) paneRail(target pane) lipgloss.Style {
	rail := lipgloss.NewStyle().Foreground(commentBorderColor)
	switch {
	case m.focused != target:
	case target == contentPane:
		rail = rail.Foreground(accent)
	default:
		rail = rail.Foreground(commentFocusedBorderColor)
	}
	return rail
}

func (m AppModel) sidebarViews() []sidebarView {
	if m.browser != nil {
		if m.treeReview() {
			if m.story.document != nil {
				return []sidebarView{storyView, filesView, projectSearchView, commentsView}
			}
			return []sidebarView{filesView, projectSearchView, commentsView}
		}
		return []sidebarView{filesView, projectSearchView}
	}
	if m.singleFileView() {
		return []sidebarView{filesView}
	}
	if m.story.document != nil {
		if m.canProjectSearch() {
			return []sidebarView{storyView, filesView, projectSearchView, commentsView}
		}
		return []sidebarView{storyView, filesView, commentsView}
	}
	if m.canProjectSearch() {
		return []sidebarView{filesView, projectSearchView, commentsView}
	}
	return []sidebarView{filesView, commentsView}
}

// sidebarTabs renders the sidebar's tabs in order, marking the active view.
func (m AppModel) sidebarTabs() []string {
	openThreads := 0
	if len(m.tabs) > 0 {
		for _, item := range m.tab().sidebarItems {
			if !item.resolved {
				openThreads++
			}
		}
	}
	labels := []string{
		m.icons.Label(icons.FolderOpen, "Files"),
		m.icons.Label(icons.Comment, fmt.Sprintf("Comments (%d)", openThreads)),
		m.icons.Join(m.icons.Glyph(icons.Story, "📖"), "Story"),
		m.icons.Label(icons.Search, "Search"),
	}
	if m.browser != nil && m.commentPanelWidth() < 22 {
		labels[filesView] = "Files"
	}
	if m.singleFileView() {
		if len(m.outline.rows) == 0 {
			return nil
		}
		labels = []string{m.icons.Label(icons.Outline, "Outline")}
	}
	views := m.sidebarViews()
	labelWidth := 2
	for _, view := range views {
		labelWidth += 2 + ansi.StringWidth(labels[view])
	}
	if m.story.document != nil && m.commentPanelWidth() < 44 {
		labels[filesView], labels[commentsView] = "Files", "Comments"
	}
	if (m.browser == nil || m.treeReview()) && m.canProjectSearch() && labelWidth > m.commentPanelWidth() {
		labels[filesView], labels[commentsView] = "Files", "Comments"
		labels[projectSearchView], labels[storyView] = "Search", "Story"
	}
	tabs := make([]string, len(views))
	for i, view := range views {
		style := inactiveTabStyle
		if view == m.sidebarView {
			style = activeTabStyle
		}
		tabs[i] = m.renderTabLabel(style, labels[view])
	}
	return tabs
}

// sidebarTabAt returns the sidebar view whose tab spans screen column x.
func (m AppModel) sidebarTabAt(x int) (sidebarView, bool) {
	if !m.sidebarVisible() {
		return 0, false
	}
	left := m.contentPaneWidth() + 1
	views := m.sidebarViews()
	for i, tab := range m.sidebarTabs() {
		right := left + lipgloss.Width(tab)
		if x >= left && x < min(right, m.width-1) {
			return views[i], true
		}
		left = right
	}
	return 0, false
}

// renderSidebarPane frames the available sidebar tabs and their current view.
// Focus brightens the border color, as with inline comment boxes.
func (m AppModel) renderSidebarPane() string {
	width := m.commentPanelWidth()
	border := m.paneBorder(commentPane)
	line := m.paneRail(commentPane)
	tabRow := fillTabRow(strings.Join(m.sidebarTabs(), ""), width, 0, border, line)
	var view string
	var footer string
	var thumbs []scrollThumb
	rightPadding := paneHorizontalPadding
	switch m.sidebarView {
	case projectSearchView:
		rightPadding = 0
		panel := m.projectLayout()
		view, footer = panel.body, panel.footer
		thumbs = append(thumbs, panel.thumb)
	case storyView:
		if m.storyViewerActive() {
			view = m.renderStoryJumpFlash(m.story.viewport.View())
		} else {
			view = m.renderStoryJumpFlash(m.story.view(m.focused == commentPane, !m.readOnly))
		}
		thumbs = append(thumbs, viewportScrollThumb(0, m.story.viewport))
	case filesView:
		view = m.renderFilesSidebar()
		if m.singleFileView() {
			thumbs = append(thumbs, viewportScrollThumb(0, m.outline.viewport))
		} else {
			rightPadding = 0
			thumbs = append(thumbs, viewportScrollThumb(0, m.fileTree.viewport),
				viewportScrollThumb(m.fileTree.viewport.Height()+1, m.outline.viewport))
		}
	default:
		view = m.commentSidebarView()
		thumbs = append(thumbs, viewportScrollThumb(0, m.commentViewport))
	}
	body := lipgloss.NewStyle().
		Width(width-2).
		Height(m.commentViewport.Height()).
		Padding(0, rightPadding, 0, paneHorizontalPadding).
		Render(view)
	if bottom := m.sidebarBottom(footer, border, line); bottom != "" {
		return renderPaneWithBottom(tabRow, body, bottom, border, line, thumbs...)
	}
	return renderPaneWithFooter(tabRow, body, footer, border, line, thumbs...)
}

// fillTabRow embeds a single tab row in the pane's top border.
func fillTabRow(row string, width, padding int, border lipgloss.Border, style lipgloss.Style) string {
	if width <= 0 {
		return ""
	}
	if width == 1 {
		return style.Render(border.TopLeft)
	}
	framedWidth := width - 2 - 2*padding
	if framedWidth < 0 {
		return style.Render(border.TopLeft + strings.Repeat(border.Top, width-2) + border.TopRight)
	}
	row = ansi.Truncate(row, framedWidth, "")
	gap := strings.Repeat(" ", padding)
	return style.Render(border.TopLeft) + gap + row + gap + style.Render(strings.Repeat(border.Top, max(0, framedWidth-lipgloss.Width(row)))+border.TopRight)
}

func (m *AppModel) commentBounds() (left, top, right, bottom int) {
	_, top, left, bottom = m.contentBounds()
	if !m.sidebarVisible() {
		return left, top, left, bottom
	}
	left = m.contentPaneWidth() + 1
	return left, top, m.width - 1, bottom
}

func (m *AppModel) sidebarMouseTarget(y int) (int, bool) {
	if y < 0 || y >= len(m.sidebarTargets) {
		return 0, false
	}
	i := m.sidebarTargets[y]
	if i < 0 || i >= len(m.tab().sidebarItems) {
		return 0, false
	}
	return i, true
}

func (m *AppModel) selectSidebarItem(i int) {
	t := m.tab()
	item := t.sidebarItems[i]
	t.sidebarCursor = i
	if !isGeneralCommentScope(item.scope) && !item.drifted {
		t.cursorLine, t.cursorSide = item.line, item.side
		t.cursorOnAnnotation = false
		t.cursorOnForm = false
		t.cursorAnnoIdx = 0
		m.scrollToAnnotation(item.side, item.line, item.endLine)
	}
}

func (m *AppModel) headerHeight() int {
	if m.wheelFrame != nil && m.wheelFrame.headerHeight > 0 {
		return m.wheelFrame.headerHeight
	}
	if m.width > 0 && (len(m.tabs) > 0 || m.browser != nil || m.comparison.active()) {
		return lipgloss.Height(m.renderHeader())
	}
	return 1
}

func (m *AppModel) tabBarHeight() int {
	return 1
}

func (m *AppModel) contentBounds() (left, top, right, bottom int) {
	left = 1 // inside the pane's left border
	top = m.headerHeight() + m.tabBarHeight()
	right = left + m.contentViewport.Width()
	bottom = top + m.contentViewport.Height()
	return left, top, right, bottom
}

func (m *AppModel) handleMouseWheel(msg tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	if p := m.folder.pane; p != nil && m.modal == noModal {
		left, top, right, bottom := m.contentBounds()
		if msg.X >= left && msg.X < right && msg.Y >= top && msg.Y < bottom {
			switch msg.Button {
			case tea.MouseWheelUp:
				p.contentViewport.ScrollUp(3)
			case tea.MouseWheelDown:
				p.contentViewport.ScrollDown(3)
			case tea.MouseWheelLeft, tea.MouseWheelRight:
				if table := p.horizontalBlockAtPosition(msg.X-left, msg.Y-top+p.contentViewport.YOffset()); table != nil {
					direction := 1
					if msg.Button == tea.MouseWheelLeft {
						direction = -1
					}
					p.scrollHorizontalBlock(*table, direction*max(1, table.window.width/2))
				}
			}
			return m, nil
		}
	}
	if handled, cmd := m.projectMouse(msg.Mouse()); handled {
		return m, cmd
	}
	if m.isearch.target == searchEditor {
		return m, nil
	}
	m.checkboxFollowup = nil
	if m.modal == helpModal {
		switch msg.Mouse().Button {
		case tea.MouseWheelUp:
			m.scrollHelp(-3)
		case tea.MouseWheelDown:
			m.scrollHelp(3)
		}
		return m, nil
	}
	if m.scrollCommitControl(msg.Mouse()) {
		return m, nil
	}
	if len(m.tabs) == 0 && m.modal != referenceMenuModal {
		if m.browser != nil && m.modal == noModal {
			return m, m.handleEmptyBrowserMouse(msg.Mouse())
		}
		return m, nil
	}
	if m.isTextModal() {
		return m.handleTextModalWheel(msg.Mouse())
	}
	if m.modal == lightboxModal {
		m.handleLightboxWheel(msg.Mouse())
		return m, nil
	}

	if m.modal == referenceMenuModal {
		switch msg.Mouse().Button {
		case tea.MouseWheelUp:
			m.linkChoices.move(-1)
		case tea.MouseWheelDown:
			m.linkChoices.move(1)
		}
		return m, nil
	}
	if m.modal != noModal {
		return m, nil
	}
	mouse := msg.Mouse()
	if mouse.Button == tea.MouseWheelLeft || mouse.Button == tea.MouseWheelRight {
		direction := 1
		if mouse.Button == tea.MouseWheelLeft {
			direction = -1
		}
		left, top, right, bottom := m.commentBounds()
		if m.sidebarView == storyView && mouse.X >= left && mouse.X < right && mouse.Y >= top && mouse.Y < bottom {
			row := m.story.viewport.YOffset() + mouse.Y - top
			m.scrollStoryTable(m.story.sourceLine(row), direction, false, 0)
			return m, nil
		}
		tree := &m.fileTree
		row := mouse.Y - top
		if m.sidebarView == filesView && mouse.X >= left && mouse.X < right && row >= 0 && mouse.Y < bottom {
			if row < tree.viewport.Height() {
				if i := row + tree.viewport.YOffset(); i < len(tree.rows) {
					m.scrollTreeRow(i, direction*m.treeScrollStep())
				}
			} else {
				if !m.singleFileView() {
					row -= tree.viewport.Height() + 1
				}
				if row >= 0 && row < m.outline.viewport.Height() {
					m.scrollOutlineRow(row+m.outline.viewport.YOffset(), direction)
				}
			}
			return m, nil
		}
		if table := m.horizontalBlockAtMouse(mouse); table != nil {
			m.scrollHorizontalBlock(*table, direction*max(1, table.window.width/2))
		}
		return m, nil
	}
	direction := 1
	if mouse.Button == tea.MouseWheelUp {
		direction = -1
	} else if mouse.Button != tea.MouseWheelDown {
		return m, nil
	}
	left, top, right, bottom := m.commentBounds()
	if m.sidebarVisible() && mouse.X >= left && mouse.X < right && mouse.Y >= top && mouse.Y < bottom {
		if m.sidebarView == storyView {
			m.story.scroll(direction * 3)
			return m, nil
		}
		if m.sidebarView == filesView {
			m.scrollFilesSidebar(mouse.Y-top, direction*3)
			m.updateFileTreeHover(mouse)
			return m, nil
		}
		if i, ok := m.sidebarMouseTarget(mouse.Y - top + m.commentViewport.YOffset()); ok {
			m.focused = commentPane
			m.tab().sidebarCursor = i
			m.updateCommentSidebar()
			m.rebuildContent()
			if m.scrollThread(threadViewKey{id: m.tab().sidebarItems[i].id, sidebar: true}, direction, false) {
				return m, nil
			}
		}
		if direction < 0 {
			m.commentViewport.ScrollUp(3)
		} else {
			m.commentViewport.ScrollDown(3)
		}
		return m, nil
	}
	left, top, right, bottom = m.contentBounds()
	if mouse.X < left || (m.sidebarVisible() && mouse.X >= right) || mouse.Y < top || mouse.Y >= bottom {
		return m, nil
	}
	before := m.contentViewport.YOffset()
	target, ok := m.contentMouseTargetAt(mouse.X-left, mouse.Y-top+before)
	overAnnotation := ok && target.annotation && mouse.X >= left+m.sourceGutterWidth()
	if overAnnotation {
		annotations := m.annotationsAfterLine(target.line, target.side)
		if target.annotationIndex < len(annotations) {
			m.focused = contentPane
			t := m.tab()
			t.cursorLine, t.cursorSide = target.line, target.side
			t.cursorOnAnnotation, t.cursorAnnoIdx = true, target.annotationIndex
			m.rebuildContent()
			m.updateCommentSidebar()
			if m.scrollThread(threadViewKey{id: annotations[target.annotationIndex].id}, direction, false) {
				return m, nil
			}
		}
	}

	switch mouse.Button {
	case tea.MouseWheelUp:
		m.contentViewport.ScrollUp(m.contentViewport.MouseWheelDelta)
	case tea.MouseWheelDown:
		m.contentViewport.ScrollDown(m.contentViewport.MouseWheelDelta)
	}
	hover := m.hoveredCommentAdd
	m.updateCommentAddHover(mouse)
	if !overAnnotation && before == m.contentViewport.YOffset() && hover == m.hoveredCommentAdd && m.wheelFrame != nil {
		// A repeated wheel event here cannot move the viewport or affect its hover target.
		m.wheelFrame.stoppedWheel = mouse
	}
	return m, nil
}

func (m *AppModel) handleTextModalWheel(mouse tea.Mouse) (tea.Model, tea.Cmd) {
	for _, region := range m.modalMouseRegions() {
		if !region.rect.contains(mouse) {
			continue
		}
		if region.action.scrollable {
			switch mouse.Button {
			case tea.MouseWheelUp:
				m.modalReferenceOffset = max(0, region.action.scrollOffset-3)
			case tea.MouseWheelDown:
				m.modalReferenceOffset = min(region.action.scrollMaxOffset, region.action.scrollOffset+3)
			}
			return m, nil
		}
		if !region.action.textarea {
			continue
		}
		m.modalFocus = 0
		m.modalTextarea.Focus()
		for range 3 {
			switch mouse.Button {
			case tea.MouseWheelUp:
				m.modalTextarea.CursorUp()
			case tea.MouseWheelDown:
				m.modalTextarea.CursorDown()
			}
		}
		return m, nil
	}
	return m, nil
}

// renderTabBar renders the tab bar for multi-file mode.
func (m *AppModel) renderTabBar() string {
	items := m.tabBarItems()
	parts := make([]string, len(items))
	for i, item := range items {
		parts[i] = item.text
	}
	return fillTabRow(strings.Join(parts, ""), m.contentPaneWidth(), 0, lipgloss.RoundedBorder(), m.paneRail(contentPane))
}

// locateBarButtons records the review bar's controls.
// A line selection in progress turns off finish.
func (m AppModel) locateBarButtons(layout *renderedScreenLayout, bar string, finish bool) {
	if m.access != nil {
		if badge := m.restrictedLabel(); badge != "" {
			layout.locate(buttonTrust, bar, 0, badge)
		} else if m.project != "" {
			layout.locate(buttonTrust, bar, 0, m.projectLabel())
		}
	}
	m.locateBarButton(&layout.screenButtons, buttonBack, bar, m.viewHistoryButton(false))
	m.locateBarButton(&layout.screenButtons, buttonForward, bar, m.viewHistoryButton(true))
	m.locateBarButton(&layout.screenButtons, buttonWatch, bar, m.watchIndicator())
	m.layoutDiffControls(bar, layout)
	if finish {
		m.locateBarButton(&layout.screenButtons, buttonFinish, bar, m.submitButton())
	}
}

// locateBarButton finds a review bar button, including its leading cap.
func (m AppModel) locateBarButton(buttons *screenButtons, id screenButton, header, button string) {
	if button == "" {
		return
	}
	buttons.locate(id, header, 0, m.icons.Edge(icons.TabLeft)+button)
	if !buttons.has(id) {
		buttons.locate(id, header, 0, button)
	}
}

// buttonRect locates a rendered button in a block that starts at screen row
// top and may span several rows, and returns its screen rectangle.
func buttonRect(block string, top int, button string) (mouseRect, bool) {
	plain := ansi.Strip(button)
	for y, line := range strings.Split(block, "\n") {
		stripped := ansi.Strip(line)
		i := strings.Index(stripped, plain)
		if i < 0 {
			continue
		}
		left := lipgloss.Width(stripped[:i])
		return mouseRect{left: left, right: left + lipgloss.Width(plain), top: top + y, bottom: top + y + 1}, true
	}
	return mouseRect{}, false
}

type helpItem struct {
	keys string
	desc string
}

const tabCycleKeys = "tab/shift+tab"

var (
	switchFileHint        = helpItem{tabCycleKeys, "⇵ file"}
	jumpCommitMessageHint = helpItem{"n/N", "jump to commit message"}
	viewCommitHint        = helpItem{"enter", "view commit"}
	editCommitRangeHint   = helpItem{"space", "edit range"}
	saveCommitRangeHint   = helpItem{"enter/C-s", "save range"}
	sidebarFocusHint      = helpItem{"s", "file/sidebar"}
	sidebarViewHint       = helpItem{"t", "sidebar view"}
	outlineFocusHint      = helpItem{"s/t", "focus file/outline"}
)

func (m AppModel) helpGroups(innerWidth int) [][]helpGroup {
	basics := helpGroup{"Basics", []helpItem{
		{keys: "↑/↓ · k/j · C-p/C-n", desc: "move up/down"},
		{keys: "←/→ · h/l · C-b/C-f", desc: "move by character in caret mode or scroll table/formula horizontally"},
		{keys: "(/)", desc: "scroll left/right in a tree row, table, or formula without moving the caret"},
		{keys: "C-u/C-d", desc: "move by half a page"},
		{keys: "S-↑/S-↓ · S-←/S-→", desc: "extend line selection or select text in Caret browsing; S-←/S-→ starts Caret browsing"},
		{keys: "PgUp/PgDn · M-v/C-v", desc: "move by a page in the file or Help"},
		{keys: "Home/End · g/G · </> · M-</M->", desc: "go to top/bottom"},
		{keys: "C-a/C-e · ^/$", desc: "go to left/right edge"},
	}, innerWidth}
	if !m.readOnly {
		basics.items = append(basics.items, helpItem{keys: "C-//M-_ · M-z/M-Z · C-z/C-y", desc: "Undo / Redo"})
	}
	basics.items = append(basics.items, helpItem{keys: "M-?", desc: "open Help from a pane or dialog · press again to return"})
	basics.items = append(basics.items, helpItem{keys: "M-,", desc: "edit global config.toml in $EDITOR · reboot to apply changes"})
	basics.items = append(basics.items, helpItem{keys: "Q · C-x C-c", desc: "Exit menu: submit, reboot, or abort"})

	jumps := helpGroup{"Search and jumps", []helpItem{
		{keys: "//? · C-s/C-r", desc: "search forward/backward in the focused pane or Help"},
		{keys: "M-g", desc: "go to a line"},
	}, innerWidth}
	if !m.singleFileView() || len(m.outline.rows) > 0 {
		jumps.items = append(jumps.items, helpItem{keys: "M-G", desc: "focus the outline"})
	}
	jumps.items = append(jumps.items,
		helpItem{keys: "o/M-o · RET · click", desc: "open links and images, copy code, toggle folds"},
		helpItem{keys: "M-b/M-f", desc: "move by word in caret mode"},
		helpItem{keys: "M-B/M-F · M-←/M-→", desc: "go back/forward in navigation history (also M-b/M-f outside caret mode)"},
	)
	if m.browser != nil || len(m.tabs) > 0 && m.tab().viewPage != nil {
		jumps.items = append(jumps.items, helpItem{keys: "RET or click Load more", desc: "read the next page of a large file"})
	}

	navigation := helpGroup{"Navigation", nil, innerWidth}
	navigation.items = append(navigation.items,
		helpItem{keys: "C-x ↑/↓/←/→", desc: "focus the pane in that direction"},
		helpItem{keys: "C-x arrows · click a pane", desc: "switch panes during incremental search and keep the query"},
	)
	if !m.readOnly {
		navigation.items = append(navigation.items,
			helpItem{keys: "n/N", desc: "⇵ all hunks & items"},
			helpItem{keys: "[/]", desc: "⇅ all items (threads and form items)"},
			helpItem{keys: "{/}", desc: "⇅ pending items (unresolved threads and required forms)"},
		)
	}
	if m.browser != nil {
		navigation.items = append(navigation.items,
			helpItem{keys: tabCycleKeys + " · M-{/M-}", desc: "cycle pinned tabs, or browse the file tree if none are pinned"},
		)
		if m.readOnly {
			navigation.items = append(navigation.items,
				helpItem{keys: "↑/↓ · k/j · C-p/C-n (Files)", desc: "preview the selected file"},
				helpItem{keys: "RET (Files)", desc: "focus the file or offer to open it externally"},
				helpItem{keys: "n/N (Files)", desc: "next/previous pinned tab"},
			)
		}
	} else if m.multiFile {
		navigation.items = append(navigation.items,
			helpItem{keys: tabCycleKeys + " · M-{/M-}", desc: switchFileHint.desc},
			helpItem{keys: "1-9", desc: "switch file by number"},
			helpItem{keys: "M-p", desc: "open the file picker"},
		)
	}
	if !m.singleFileView() {
		navigation.items = append(navigation.items, sidebarFocusHint, sidebarViewHint)
	} else if len(m.outline.rows) > 0 {
		navigation.items = append(navigation.items, outlineFocusHint)
	}
	if len(m.comparison.commits) > 0 {
		navigation.items = append(navigation.items,
			helpItem{keys: "c", desc: "focus the commit log"},
			helpItem{keys: "C", desc: "open the commit picker"},
		)
	}
	if !m.singleFileView() || len(m.outline.rows) > 0 {
		navigation.items = append(navigation.items, helpItem{
			keys: "↑/↓ · RET (Outline)", desc: "jump to entry · return to source",
		})
	}
	if !m.singleFileView() {
		navigation.items = append(navigation.items,
			helpItem{keys: "C-↑/C-↓ (Files)", desc: "focus tree/outline"},
			helpItem{keys: "C-S-↑/C-S-↓ (Files)", desc: "grow/shrink outline"},
		)
	}

	reviewForms := helpGroup{"Review and forms", []helpItem{
		{keys: "q/C-c", desc: "open the review submission dialog"},
		{keys: "RET · click line number or +", desc: "comment on a line or selection, or unfold/open a thread"},
		{keys: "f", desc: "comment on the whole file, or continue its thread"},
		{keys: "v/C-SPC/C-@ · drag gutter · C-x h", desc: "select lines or the whole file; C-c/C-g cancels"},
		{keys: "drag text", desc: "select text"},
		{keys: "M-h", desc: "select a paragraph/block"},
		{keys: "r/space · R", desc: "resolve/unresolve · resolve and go to next"},
		{keys: "d", desc: "delete a comment"},
		{keys: "space (forms)", desc: "toggle a control or range; toggle a selected choice to clear its group"},
		{keys: "drag ↑/↓ · M-↑/M-↓", desc: "move a ranked branch"},
		{keys: "drag ←/→ · M-←/M-→ · M-b/M-f", desc: "outdent/indent a ranked branch"},
		{keys: "F", desc: "list form answers and comment locations; edit pending PR feedback"},
		{keys: "←/→ · h/l (thread)", desc: "fold/unfold the focused thread"},
		{keys: "C-PgUp/C-PgDn", desc: "scroll the focused thread or editor reference"},
		{keys: "]/} · [/{ (submit dialog)", desc: "jump to the first/last item; braces skip completed items"},
		{keys: "tab · RET (dialog counts)", desc: "focus a count · jump to its first item"},
	}, innerWidth}
	if m.session != nil && m.session.HasPRDraft() {
		reviewForms.items = slices.Insert(reviewForms.items, 1,
			helpItem{keys: "M-a", desc: "ask about a line or thread; switch PR comment / Ask AI editor tabs"},
			helpItem{keys: "i (submit dialog)", desc: "send unanswered questions together; Enter sends the focused action"},
			helpItem{keys: "d (PR submit dialog)", desc: "save feedback as a pending GitHub review"},
			helpItem{keys: "q (submit dialog)", desc: "open the PR exit dialog"},
			helpItem{keys: "s/d (PR exit dialog)", desc: "save a draft for later or discard this round's changes"},
		)
	}

	editing := helpGroup{"Editing", []helpItem{
		{keys: "C-s", desc: "save the edit"},
		{keys: "C-r (comments)", desc: "search the draft and thread; C-r/C-s step, RET keeps, Esc cancels"},
		{keys: "C-o · M-E", desc: "edit a comment in the external editor"},
		{keys: "M-.", desc: "insert a suggestion when available"},
		{keys: "tab/shift+tab · RET", desc: "move focus · activate a button"},
		{keys: "C-SPC/C-@ · drag/S-arrows · C-x h", desc: "select text or all text in editors; C-c/C-g clears"},
		{keys: "M-w/Y", desc: "copy selected text, lines, or thread"},
		{keys: "@", desc: "copy a source line/range reference or comment ID"},
		{keys: "C-v/M-v (inputs)", desc: "paste from the clipboard; comment editors also accept images"},
		{keys: "C-k/C-u/C-w · M-d", desc: "kill text"},
		{keys: "C-y/M-y", desc: "yank or cycle through the kill ring"},
		{keys: "@path · tab · ↑/↓ · RET", desc: "complete paths · choose a result · accept or save a path answer"},
		{keys: "Backspace (paths)", desc: "after a trailing /, remove one path component in fields and @references"},
	}, innerWidth}
	if m.readOnly {
		selectHelp := "select a range or the whole file; C-c/C-g cancels"
		if len(m.tabs) > 0 && m.tab().markdownProjection != nil {
			selectHelp = "select lines within one filter result or one source region; C-c/C-g cancels"
		}
		editing.items = []helpItem{
			{keys: "v/C-SPC/C-@ · C-x h", desc: selectHelp},
			{keys: "M-h", desc: "select a paragraph/block"},
			{keys: "M-w/Y", desc: "copy selected text or lines"},
			{keys: "@", desc: "copy a file/line reference"},
		}
	}

	// The mark brings its own trailing space with a Nerd Font.
	caseMark := func(mode caseMode) string {
		mark := renderCaseMark(m.icons, lipgloss.NewStyle(), mode)
		if m.icons {
			return mark
		}
		return mark + " "
	}
	search := helpGroup{"Incremental Search", []helpItem{
		{keys: "C-s/C-r", desc: "find the next/previous match; repeat to wrap"},
		{keys: "RET · ESC/C-g/C-c", desc: "keep the match or return to where the search started"},
		{keys: "backspace/C-h · C-y", desc: "undo the last input piece · paste from the kill ring"},
		{keys: "C-d/C-w", desc: "add the following character/word"},
		{keys: "M-s i/c/w/r/m", desc: "toggle case folding, whole words, regexp, or multi-file search"},
		{keys: "M-s s", desc: "turn SmartCase on or off for every search.  Works outside a search too"},
		{keys: strings.TrimRight(caseMark(caseExact), " "), desc: "case mark: " + caseMark(caseExact) + "matches case, " + caseMark(caseSmart) + "is smart case, " + caseMark(caseIgnore) + "ignores case"},
		{keys: "M-p/M-n", desc: "recall an older/newer query"},
		{keys: "M-e", desc: "edit the query; RET/C-s/C-r resume, ESC restores the previous query"},
		{keys: "terminal paste · C-v/M-v (M-e)", desc: "paste into the query or read the clipboard while editing"},
	}, innerWidth}

	if m.folder.pane != nil {
		if m.isearch.allFiles {
			search.items[0].desc = "search the directory index, then file contents; repeat to wrap through files"
		} else {
			search.items[0].desc = "search the directory index; use M-s m to continue through files"
		}
	} else if m.browser != nil {
		if m.isearch.allFiles {
			search.items[0].desc = "search file contents in tree order; repeat to wrap"
		} else {
			search.items[0].desc = "search the current file; use M-s m to search in tree order"
		}
	}
	projectSearch := helpGroup{"Project Search", nil, innerWidth}
	if m.canProjectSearch() {
		if m.canStartTreeReview() {
			projectSearch.items = append(projectSearch.items, helpItem{keys: "C-x C-q", desc: "switch this directory to a saved tree review at the current file and line"})
		}
		if m.browser == nil && !m.readOnly {
			projectSearch.items = append(projectSearch.items,
				helpItem{keys: "Enter · f", desc: "comment on a reference line or file from Contents.  Saving the comment pins the file in this review"})
		}
		projectSearch.items = append(projectSearch.items,
			helpItem{keys: "P", desc: "pin or unpin a reference file.  Click the bottom right of the file or the right edge of its name in Files or Search"},
			helpItem{keys: "C-x / · M-# · F3", desc: "focus the project search pattern"},
			helpItem{keys: "M-# (during C-s/C-r)", desc: "search the project with the current incremental search pattern"},
			helpItem{keys: "M-p/M-n (Find)", desc: "recall an older/newer pattern from the shared incremental search history"},
			helpItem{keys: "Esc", desc: "return from Search to Files"},
			helpItem{keys: "M-A", desc: "pin all files in Search, or unpin them if all are pinned.  A also works in results"},
			helpItem{keys: "M-L", desc: "switch between Tree and List.  L also works in results"},
			helpItem{keys: "Tab · Shift+Tab", desc: "move between fields or complete a file type with Tab"},
			helpItem{keys: "↑/↓ · C-p/C-n", desc: "move between Find, Glob and Type, or through type suggestions.  Move down from Type to the results"},
			helpItem{keys: "←/→ · BS/Del/C-d", desc: "move between type labels and remove the selected one.  Backspace at the start removes the last type"},
			helpItem{keys: "M-s i/c", desc: "ignore case in this Search, or follow SmartCase again"},
			helpItem{keys: "M-s w/r", desc: "toggle word or regexp (default) in Search.  Toggle again for fixed text"},
			helpItem{keys: "Enter", desc: "search now, or type 3 characters for live search.  A slash in Glob matches the project-relative path"},
			helpItem{keys: "h/←/C-b · l/→/C-f", desc: "fold the current folder or expand all in Search.  Click a folder to toggle it"},
			helpItem{keys: "↑/k/C-p · ↓/j/C-n", desc: "preview a match.  Move up from the first match to edit the pattern"},
			helpItem{keys: "< / > · Home/End", desc: "jump to the first or last Search result"},
			helpItem{keys: "M-v/C-u · C-v/C-d", desc: "move up or down half a screen in Search, as in Files"},
			helpItem{keys: "Enter", desc: "focus the file from the search results"})
		if m.browser != nil {
			projectSearch.items = append(projectSearch.items, helpItem{keys: "M-s h", desc: "show or hide ignored files in Files and Search.  Dotfiles and tracked files remain visible"})
			projectSearch.items = append(projectSearch.items, helpItem{keys: "Tab/S-Tab · M-}/M-{", desc: "next/previous Search result from the content pane when no tabs are pinned"})
		} else {
			if scope := m.reviewSearchScope(); scope != nil && !scope.index && scope.revision == "" {
				projectSearch.items = append(projectSearch.items, helpItem{keys: "M-s h", desc: "show or hide ignored files in worktree Search.  Tracked files remain visible"})
			}
			projectSearch.items = append(projectSearch.items, helpItem{keys: "Files", desc: "show matching reference files alongside the diff; pinned references stay after Search closes"})
		}
	}

	watchHelp, reloadHelp := "toggle watching for updates", "reload sources or review the updated PR diff"
	if m.readOnly {
		watchHelp = "watch source changes and refresh filters and local previews periodically"
		reloadHelp = "reload sources and refresh filters and previews"
	}
	view := helpGroup{"View", []helpItem{
		{keys: keys.ResizePane.Help().Key, desc: "resize the focused pane with arrows, hjkl or C-b/n/p/f.  RET applies, C-c/C-g cancels"},
		{keys: "DS · ←/→", desc: "toggle split diff · switch sides"},
		{keys: "DW · click Diff", desc: "toggle whitespace filtering"},
		{keys: keys.Images.Help().Key, desc: "toggle image, math, and Mermaid previews (M-i also works in editors)"},
		{keys: "SPC/BS · M-o · RET (image)", desc: "zoom in/out · next image · open externally"},
		{keys: keys.Watch.Help().Key, desc: watchHelp},
		{keys: keys.Reload.Help().Key, desc: reloadHelp},
		{keys: "a · M-a", desc: "open with an app from Files, content or Outline (M-a also serves Ask AI)"},
		{keys: "M-e", desc: "open in the external editor.  Snapshots use a temporary file"},
		{keys: "M-T", desc: "change project trust (click Restricted or the trusted project name)"},
		{keys: "u · M-u", desc: "toggle Markdown source for the current line · whole file"},
		{keys: "← → · click a tab", desc: "switch panels on a Markdown tab bar"},
		{keys: keys.CaretMode.Help().Key, desc: "toggle caret browsing"},
		{keys: "#", desc: "toggle line numbers"},
	}, innerWidth}
	if m.revisionFiles != nil && m.patch != nil {
		view.items = append(view.items, helpItem{keys: "←/→ · RET · click", desc: "choose a gap arrow and reveal up to 20 lines"})
	}
	if m.singleFileView() {
		if len(m.outline.rows) > 0 {
			view.items = append(view.items, helpItem{keys: "V", desc: "hide/show outline"})
		}
	} else {
		view.items = append(view.items,
			helpItem{keys: "V", desc: "toggle reading view and reduce comments to markers"},
			helpItem{keys: "O", desc: "open all comments or return to default folding"},
		)
	}
	view.items = append(view.items, helpItem{keys: "click/drag scrollbar", desc: "jump to the clicked percentage or drag vertically to scroll"},
		helpItem{keys: "enter YAML body · drag its scrollbar", desc: "expand with the line cursor or scroll the compact block without moving it"})
	if !m.singleFileView() || len(m.outline.rows) > 0 {
		view.items = append(view.items, helpItem{keys: "drag File/Sidebar border", desc: "drag horizontally to adjust the file and sidebar widths"})
	}
	if m.readOnly {
		view.items = append(view.items,
			helpItem{keys: "@path#L30:20-21", desc: "highlight columns 20 through 21 in line 30 until you leave it"},
			helpItem{keys: "q/C-c", desc: "close the viewer"},
		)
	} else {
		view.items = append(view.items, helpItem{keys: "D · a/r/c", desc: "choose the full, round, or commit diff"})
	}
	view.items = append(view.items, helpItem{keys: "horizontal wheel · ◀/▶", desc: "scroll the table, formula, compact frontmatter or tree row under the pointer"})

	groups := [][]helpGroup{{basics}, {jumps}}
	if len(navigation.items) > 0 {
		groups = append(groups, []helpGroup{navigation})
	}
	if innerWidth >= 144 {
		columns := make([]helpGroup, 0, len(groups))
		columnWidth := (innerWidth - 2*(len(groups)-1)) / len(groups)
		for _, group := range groups {
			group[0].width = columnWidth
			columns = append(columns, group[0])
		}
		groups = [][]helpGroup{columns}
	}
	if !m.readOnly {
		groups = append([][]helpGroup{{reviewForms}}, groups...)
	}
	groups = append(groups, []helpGroup{{"Tables", []helpItem{
		{keys: "T · click ▸ · q", desc: "enter table mode at the cursor or hovered cell · click ▸ again or press q to return"},
		{keys: "←/↓/↑/→ · h/j/k/l · C-b/C-n/C-p/C-f", desc: "move between cells in displayed row order"},
		{keys: "M-h · M-w", desc: "select the current cell's text · copy it"},
		{keys: "S-arrows · v/C-SPC/C-@", desc: "select a rectangle of cells, or characters in Caret browsing"},
		{keys: "M-w/Y · ESC", desc: "copy the rectangle as a Markdown table with column headers or cancel the selection"},
		{keys: "F7/S-RET · C-s/C-r · / / ?", desc: "toggle Caret browsing or search in the document. Leave table mode on moving or accepting a match outside the table"},
		{keys: "s", desc: "sort by the current cell's column: ascending, descending, then source order"},
		{keys: "w", desc: "set the column's width.  The column keys adjust it, g restores the default, = fits the longest cell, Tab moves on, q returns"},
		{keys: "-/_ · click horizontal rule", desc: "show or hide lines between the table's rows; click the permanent header rule to show them again"},
		{keys: "g", desc: "reset the table: automatic widths, source order, no row lines"},
		{keys: "click · drag", desc: "drag from text to select characters or from cell padding to select cells.  Drag a divider to resize, or double-click it to fit.  Outside table mode, click a header to sort"},
	}, innerWidth}}, []helpGroup{{"Links", []helpItem{
		{keys: "L · q/ESC", desc: "move to the next link and step through links from there · return.  L continues from where a search, the caret, or the last link stopped in the line; C-s/C-r search from the focused link"},
		{keys: "↑/↓ · ←/→ · k/j · h/l · N/n · C-p/C-n · C-b/C-f", desc: "focus the previous or next link in the file"},
		{keys: "RET · o", desc: "open the focused link and return"},
		{keys: "M-w · M-W", desc: "copy the link's URL, path, or reference · copy its text"},
		{keys: "click", desc: "the buttons on the pane's lower border do the same.  Any mouse action elsewhere returns first"},
	}, innerWidth}}, []helpGroup{editing})
	if !m.singleFileView() || len(m.outline.rows) > 0 {
		treeControls := helpGroup{"Tree controls", []helpItem{{keys: "↑/↓ · k/j · C-p/C-n", desc: "move up or down one visible row"}}, innerWidth}
		for _, binding := range []key.Binding{
			keys.TreeLeft, keys.TreeRight, keys.TreeParent, keys.TreeDescendLevel, keys.TreeAscendLevel, keys.TreeLimitLevel,
			keys.TreeExpandBranch, keys.TreeCollapseBranch, keys.TreeExpandAll, keys.TreeCollapseSiblings,
		} {
			help := binding.Help()
			treeControls.items = append(treeControls.items, helpItem{keys: help.Key, desc: help.Desc})
		}
		treeControls.items = append(treeControls.items, helpItem{keys: "click ▸ or ▾ (Outline)", desc: "toggle a branch"})
		if !m.singleFileView() {
			treeControls.items = append(treeControls.items,
				helpItem{keys: "click folder icon or indent", desc: "toggle without moving focus"},
				helpItem{keys: "click folder name or beyond", desc: "toggle and focus the folder"},
				helpItem{keys: "focus a folder", desc: "show its README or <folder>.md above the index of entries in Files"},
				helpItem{keys: "RET on a folder", desc: "move to its preview, or toggle the folder when no preview is shown"},
				helpItem{keys: "click / o / Enter", desc: "open an entry or directory link in the folder preview"},
			)
		}
		if m.browser != nil {
			treeControls.items = append(treeControls.items,
				helpItem{keys: "RET · click", desc: "open a file"},
				helpItem{keys: "…", desc: "scroll to the ellipsis to show more entries"},
				helpItem{keys: "Backspace/C-h at root · enter on ..", desc: "select .. / browse the parent directory"},
			)
		}
		if !m.readOnly && m.session != nil && m.sidebarView == filesView {
			treeControls.items = append(treeControls.items,
				helpItem{keys: "space / click ☐ or ☑", desc: "toggle Viewed in Files without switching files"},
				helpItem{keys: "↓ at end · enter", desc: "focus / toggle Viewed and advance when checked"},
			)
		}
		groups = append(groups, []helpGroup{treeControls})
	}
	groups = append(groups, []helpGroup{search})
	if len(projectSearch.items) > 0 {
		groups = append(groups, []helpGroup{projectSearch})
	}
	groups = append(groups, []helpGroup{view})
	if len(m.comparison.commits) > 0 {
		items := []helpItem{viewCommitHint}
		if m.reviewModel().comparison.loadRemote == nil {
			items = append(items, editCommitRangeHint, saveCommitRangeHint)
		} else {
			items = append(items, helpItem{keys: "D · a", desc: "return to the full PR diff to add feedback"})
		}
		items = append(items, []helpItem{
			{keys: tabCycleKeys + " · M-n/M-p · M-→/M-←", desc: "⇵ commit in focused log (older/newer, outside selected range)"},
			jumpCommitMessageHint,
			{keys: "M-↑/M-↓", desc: "scroll commit log"},
			{keys: "drag bottom border", desc: "adjust the Commit panel height"},
			{keys: "v · drag gutter", desc: "select lines in the commit log"},
			{keys: "o/M-o · click", desc: "open a file from commit statistics"},
			{keys: "↑/↓ · PgUp/PgDn · M-w/Y", desc: "move in log · copy selection or SHA"},
		}...)
		groups = append(groups, []helpGroup{{"Commits", items, innerWidth}})
	}
	if m.story.document != nil {
		items := []helpItem{
			{keys: "s/t · click Story", desc: "focus the sidebar / switch views"},
			{keys: "↑/↓ · PgUp/PgDn", desc: "move by row / scroll the walkthrough"},
			{keys: "F7/S-RET · C-s/C-r · / / ?", desc: "toggle Caret browsing or search the Story"},
			{keys: "←/→ · horizontal wheel · ◀/▶", desc: "scroll a table or compact frontmatter"},
			{keys: "n/N", desc: "select the next or previous reference"},
			{keys: "enter · o/M-o · click", desc: "follow a reference within Story or switch to its file"},
			{keys: "M-b/M-f · M-←/M-→", desc: "go back or forward within Story"},
		}
		if !m.readOnly {
			items = append(items, helpItem{keys: "c / click + · f", desc: "comment on a Story line / the whole walkthrough"})
		}
		groups = append(groups, []helpGroup{{"Story", items, innerWidth}})
	}
	return append(groups, []helpGroup{hostHelpGroup(reviewHost(), innerWidth)})
}

func hostHelpGroup(host string, width int) helpGroup {
	var title string
	var items []helpItem
	switch host {
	case "tmux":
		title = "tmux controls (default bindings, 3.8+)"
		items = []helpItem{
			{keys: "prefix @", desc: "toggle floating / tiled pane"},
			{keys: "prefix ;", desc: "return to previous pane"},
		}
	case "Herdr TUI":
		title = "Herdr TUI controls (default bindings; prefix: C-b)"
		items = []helpItem{
			{keys: "prefix z", desc: "toggle pane zoom"},
			{keys: "prefix h/j/k/l", desc: "focus pane left/down/up/right"},
			{keys: "prefix tab/shift+tab", desc: "⇵ pane"},
			{keys: "prefix ?", desc: "show Herdr TUI keybindings"},
		}
	case "Herdr":
		if runtime.GOOS == "darwin" {
			title = "Herdr controls (default macOS keys)"
			items = []helpItem{
				{keys: "cmd+shift+enter", desc: "toggle pane zoom"},
				{keys: "cmd+alt+←/cmd+alt+↓/cmd+alt+↑/cmd+alt+→", desc: "focus pane left/down/up/right"},
				{keys: "cmd+shift+[/cmd+shift+]", desc: "⇅ tab"},
				{keys: "cmd+[/cmd+]", desc: "⇅ agent"},
				{keys: "cmd+/", desc: "show Herdr keys"},
			}
			break
		}
		title = "Herdr controls (default keys)"
		items = []helpItem{
			{keys: "ctrl+shift+z", desc: "toggle pane zoom"},
			{keys: "alt+h/alt+j/alt+k/alt+l", desc: "focus pane left/down/up/right"},
			{keys: "alt+[/alt+]", desc: "⇅ tab"},
			{keys: "alt+↑/alt+↓", desc: "⇅ agent"},
			{keys: "ctrl+shift+/", desc: "show Herdr keys"},
		}
	case "Zellij":
		title = "Zellij controls (default bindings)"
		items = []helpItem{
			{keys: "C-g", desc: "lock / unlock Zellij controls"},
			{keys: "C-p e", desc: "toggle floating / tiled pane"},
			{keys: "C-p f", desc: "toggle pane fullscreen"},
			{keys: "C-p ; esc", desc: "return to previous pane"},
			{keys: "M-f", desc: "show / hide floating panes"},
			{keys: "M-←/M-↓/M-↑/M-→", desc: "move focus (left/right can switch tabs)"},
			{keys: "C-g p", desc: "Unlock First preset: then e/f/; as above; esc locks"},
		}
	case "cmux":
		title = "cmux controls (default bindings)"
		items = []helpItem{
			{keys: "cmd+shift+enter", desc: "toggle pane zoom"},
			{keys: "cmd+alt+←/cmd+alt+↓/cmd+alt+↑/cmd+alt+→", desc: "focus pane left/down/up/right"},
			{keys: "cmd+[ / cmd+]", desc: "focus back / forward"},
			{keys: "cmd+shift+[/cmd+shift+]", desc: "⇅ tab in pane"},
		}
	default:
		return helpGroup{}
	}
	return helpGroup{title, items, width}
}

func (m AppModel) helpRows() []string {
	if m.isearch.target == searchHelp {
		return m.isearch.layout.rows
	}
	return m.layoutHelp(m.modalInnerWidth(), false).rows
}

func (m *AppModel) resizeHelpSearch() {
	s := &m.isearch
	s.layout = m.layoutHelp(m.modalInnerWidth(), true)
	s.origin.line = min(s.origin.line, len(s.layout.rows))
	if s.found {
		for _, match := range m.isearchMatches() {
			if match.ref == s.match.ref && match.start == s.match.start {
				m.isearchLand(match, true)
				return
			}
		}
	}
	m.isearchFromOrigin()
}

func (m *AppModel) revealHelpMatch() {
	row := m.isearch.match.index
	page := m.helpPageSize(m.modalInnerWidth(), m.height, len(m.isearch.layout.rows))
	m.helpOffset = max(row-page+1, min(row, m.helpOffset))
}

func (m *AppModel) handleHelpClick(mouse tea.Mouse) (tea.Model, tea.Cmd) {
	_, layout := m.renderReviewScreen()
	if dismissesModal(layout.modalRegions, mouse) && m.isearch.target == searchEditor {
		return m, m.exitISearch(true)
	}
	close, cmd := m.clickHelpRegions(layout.modalRegions, mouse)
	if close {
		m.modal = noModal
	}
	return m, cmd
}

func (m *AppModel) clickHelpRegions(regions []modalMouseRegion, mouse tea.Mouse) (bool, tea.Cmd) {
	if dismissesModal(regions, mouse) {
		var cmd tea.Cmd
		if m.isearch.active {
			cmd = m.exitISearch(false)
		}
		return true, cmd
	}
	for _, region := range regions {
		if region.rect.contains(mouse) {
			if region.action.search != 0 {
				return false, m.applyISearchMouse(region.action.search, mouse.X-region.rect.left)
			}
			if region.action.scrollable {
				m.scrollHelp(region.action.scrollOffset)
			}
		}
	}
	return false, nil
}

func (m AppModel) helpScrollBounds() (page, last int) {
	rows := len(m.helpRows())
	page = m.helpPageSize(m.modalInnerWidth(), m.height, rows)
	return page, max(0, rows-page)
}

func (m *AppModel) navigateHelp(msg tea.KeyPressMsg) {
	page, last := m.helpScrollBounds()
	offset := min(m.helpOffset, last)
	switch {
	case key.Matches(msg, keys.Up):
		offset--
	case key.Matches(msg, keys.Down):
		offset++
	case key.Matches(msg, keys.PageUp):
		offset -= pageScrollRows(page, false)
	case key.Matches(msg, keys.PageDown):
		offset += pageScrollRows(page, false)
	case key.Matches(msg, keys.HalfPageUp):
		offset -= pageScrollRows(page, true)
	case key.Matches(msg, keys.HalfPageDown):
		offset += pageScrollRows(page, true)
	case key.Matches(msg, keys.Top):
		offset = 0
	case key.Matches(msg, keys.Bottom):
		offset = last
	}
	m.helpOffset = max(0, min(offset, last))
}

func (m *AppModel) scrollHelp(delta int) {
	var last int
	if m.wheelFrame != nil {
		last = m.wheelFrame.helpScrollLimit
	} else {
		_, last = m.helpScrollBounds()
	}
	offset := max(0, min(min(m.helpOffset, last)+delta, last))
	if offset != m.helpOffset {
		m.helpOffset = offset
		if m.wheelFrame != nil {
			m.wheelFrame.ready = false
		}
	}
}

func (m AppModel) helpPageSize(width, height, lineCount int) int {
	header, _ := m.helpHeader(width)
	footer, _ := m.helpFooter(width, 0, 0)
	available := max(1, height-modalStyle.GetVerticalFrameSize()-lipgloss.Height(header)-lipgloss.Height(footer))
	if lineCount > available {
		footer, _ = m.helpFooter(width, 1, 0)
		available = max(1, height-modalStyle.GetVerticalFrameSize()-lipgloss.Height(header)-lipgloss.Height(footer))
	}
	return available
}

func (m AppModel) modalSearchFooter(width, top int) (string, []modalMouseRegion) {
	color := modalStyle.GetBorderTopForeground()
	if m.isearch.target == searchEditor {
		color = commentFocusedBorderColor
	}
	rail := lipgloss.NewStyle().Foreground(color)
	controls, hits := m.isearchBorder(width, top, modalStyle.GetBorderStyle().Bottom, rail)
	regions := []modalMouseRegion{{rect: mouseRect{left: 0, right: width, top: top + 1, bottom: top + 2}, action: modalMouseAction{search: isearchInput}}}
	for _, hit := range hits {
		regions = append(regions, modalMouseRegion{rect: hit.rect, action: modalMouseAction{search: hit.action}})
	}
	return controls + "\n" + m.renderISearchPrompt(), regions
}

func (m AppModel) helpFooter(width, pageSize, top int) (string, []modalMouseRegion) {
	if m.isearch.target == searchHelp {
		return m.modalSearchFooter(width, top)
	}
	brand := BrandVersion(m.version, terminalIsDark)
	if !m.readOnly && m.session != nil && m.session.InMemory() {
		brand = m.helpDemoBrand(brand, width)
	}
	brand = ansi.Truncate(brand, width, "…")
	if pageSize == 0 {
		return "\n" + lipgloss.NewStyle().Width(width).Align(lipgloss.Right).Render(brand), nil
	}
	buttons, regions := layoutModalButtonRow([]modalButtonSpec{
		{rendered: m.renderModalButton("Up", "↑/PgUp", false), action: modalMouseAction{scrollable: true, scrollOffset: -pageSize}},
		{rendered: m.renderModalButton("Down", "↓/PgDn", false), action: modalMouseAction{scrollable: true, scrollOffset: pageSize}},
	}, width, top+1)
	if lipgloss.Height(buttons) == 1 && lipgloss.Width(buttons)+2+lipgloss.Width(brand) <= width {
		return "\n" + buttons + strings.Repeat(" ", width-lipgloss.Width(buttons)-lipgloss.Width(brand)) + brand, regions
	}
	return lipgloss.NewStyle().Width(width).Align(lipgloss.Right).Render(brand) + "\n" + buttons, regions
}

func (m AppModel) helpDemoBrand(brand string, width int) string {
	ld := lipgloss.LightDark(terminalIsDark)
	background := ld(lipgloss.Color("#EEDC9A"), lipgloss.Color("#5E5220"))
	style := lipgloss.NewStyle().Foreground(textPrimary).Background(background).Bold(true)
	icon := m.icons.Join(m.icons.Glyph(icons.Warning, "⚠\ufe0e"), "")
	label := func(text string) string { return m.pillLabel(style, icon+text) }
	demo := label("Demo · not saved")
	if lipgloss.Width(brand)+1+lipgloss.Width(demo) > width {
		demo = label("Demo")
	}
	return brand + " " + demo
}

func (m AppModel) helpHeader(innerWidth int) (string, []modalMouseRegion) {
	title, closeRegion := m.modalTitle("Keyboard Help", innerWidth)
	legend := helpLegendStyle.Render("C-: ctrl+, M-: meta/alt+, S-: shift+, RET: enter, DEL: backspace")
	regions := []modalMouseRegion{closeRegion}
	if m.isearch.target != searchHelp {
		search := m.renderModalButton("Search", "/", false)
		y := lipgloss.Height(title)
		regions = append(regions, modalMouseRegion{rect: mouseRect{left: 0, right: lipgloss.Width(search), top: y, bottom: y + 1}, action: modalMouseAction{search: isearchStart}})
		legend = search + "  " + legend
	}
	return title + "\n" + lipgloss.Wrap(legend, innerWidth, ""), regions
}

// modalMouseRegions returns the clickable regions inside the open dialog,
// excluding the dialog frame itself.
func (m AppModel) modalMouseRegions() []modalMouseRegion {
	_, layout := m.renderReviewScreen()
	return slices.DeleteFunc(slices.Clone(layout.modalRegions), func(r modalMouseRegion) bool { return r.action.dialog })
}

// clickedModalDismiss reports whether mouse hit the dialog's close button or
// landed outside the dialog, either of which dismisses it like esc.
func (m AppModel) clickedModalDismiss(mouse tea.Mouse) bool {
	_, layout := m.renderReviewScreen()
	return dismissesModal(layout.modalRegions, mouse)
}

func dismissesModal(regions []modalMouseRegion, mouse tea.Mouse) bool {
	inside := false
	for _, region := range regions {
		if !region.rect.contains(mouse) {
			continue
		}
		if region.action.close {
			return true
		}
		if region.action.dialog {
			inside = true
		}
	}
	return !inside
}

func (m AppModel) renderContextPreview(side string, start, end, maxWidth, maxLines int) string {
	t := m.tabs[m.activeTab]
	if t.doc == nil {
		return ""
	}
	t.markdownSourceView = t.isMarkdown
	t.markdownLineOverride = lineRef{}
	var deleted map[int]string
	if side == "old" {
		deleted = deletedSourceLines(&t, start, end)
	} else {
		end = min(end, t.doc.SourceLineCount())
	}
	var lines []string
	maxLineText := maxWidth - 7
	if maxLineText < 10 {
		maxLineText = 10
	}
	for i := start; i <= end; i++ {
		var source string
		if side == "old" {
			var ok bool
			source, ok = deleted[i]
			if !ok {
				continue
			}
		} else if t.doc.HasLine(i) {
			source = t.doc.LineAt(i)
		} else {
			continue
		}
		var rows []string
		if t.markdownSourceView {
			before := side == "old"
			line := t.markdownDisplayLine(i, before, source, nil, nil)
			rows = t.markdownWrapRows(i, before, line, maxLineText, nil)
		} else {
			rows = strings.Split(lipgloss.Wrap(displaySourceText(source), maxLineText, ""), "\n")
		}
		num := lineNumStyle.Render(fmt.Sprintf("%d", i))
		for wi, wl := range rows {
			if wi == 0 {
				lines = append(lines, num+" "+wl)
			} else {
				lines = append(lines, lipgloss.NewStyle().Width(6).Render("")+wl)
			}
		}
	}
	if maxLines > 0 && len(lines) > maxLines {
		lines = append(lines[:maxLines-1], footerStyle.Render("  ... +"+countNoun(len(lines)-maxLines+1, "more line", "more lines")))
	}
	return strings.Join(lines, "\n")
}

func (m AppModel) renderWithModalLayout(background string, footerTop ...int) (string, []modalMouseRegion) {
	if m.modal == diffScopeModal || m.modal == commitPickerModal {
		return m.renderPicker(background), nil
	}
	frameStyle := modalStyle
	switch m.modal {
	case commentModal, fileCommentModal, replyModal, editModal:
		frameStyle = frameStyle.BorderForeground(commentFocusedBorderColor).PaddingBottom(0)
	case formTextModal:
		frameStyle = frameStyle.BorderForeground(commentFocusedBorderColor)
	case helpModal:
		// A search prompt is the dialog's echo and takes its last row.
		if m.isearch.target == searchHelp {
			frameStyle = frameStyle.PaddingBottom(0)
		}
	}
	var modalContent string
	var modalNoticeHeight int
	var regions []modalMouseRegion
	var thumbs []scrollThumb
	var rangeLabel string
	bgW := lipgloss.Width(background)
	bgH := lipgloss.Height(background)
	modalWidth := m.modalWidth()
	innerWidth := m.modalInnerWidth()

	layoutKind := m.modal
	if m.modal == fileCommentModal && m.askAI != nil && m.askAI.Anchor.StartLine > 0 {
		layoutKind = commentModal
	}
	if m.askAI != nil && m.editorThreadID() != "" && m.commentSearchAvailable() && (m.isearch.target == searchEditor || m.modalReferenceOffset >= 0) {
		layoutKind = replyModal
	}
	if m.isearch.target == searchEditor && m.isearch.found {
		if m.isearch.match.ref.line > m.isearch.editor.draftStart {
			m.modalTextarea = *m.isearch.editor.preview
		} else {
			m.modalReferenceOffset = m.isearch.match.index
		}
	}
	switch layoutKind {
	case exitMenuModal:
		content, exitRegions := m.exitMenuContent(innerWidth)
		regions = append(regions, exitRegions...)
		modalContent = frameStyle.Width(modalWidth).Render(content)
	case rebootModal:
		content, rebootRegions := m.rebootModalContent(innerWidth)
		regions = append(regions, rebootRegions...)
		modalContent = frameStyle.Width(modalWidth).Render(content)

	case gotoLineModal, openSourceModal, openExternalModal, openViewerModal:
		if layoutKind == openViewerModal {
			frameStyle = frameStyle.BorderForeground(warning)
		}
		content, locationRegions := m.locationModalContent(innerWidth)
		regions = append(regions, locationRegions...)
		modalContent = frameStyle.Width(modalWidth).Render(content)

	case referenceMenuModal:
		content, listRegions, thumb := m.referenceMenuContent(innerWidth, max(1, bgH-8))
		regions = append(regions, listRegions...)
		thumbs = append(thumbs, thumb)
		modalContent = frameStyle.Width(modalWidth).Render(content)

	case formListModal:
		content, listRegions, thumb := m.formListModalContent(innerWidth, max(3, bgH-13))
		rangeLabel = thumb.rangeLabel()
		regions = append(regions, listRegions...)
		thumbs = append(thumbs, thumb)
		modalContent = frameStyle.Width(modalWidth).Render(content)

	case fileSelectModal:
		// Size the list for the whole tab set, which is fixed while it is open.
		content, fileRegions, thumb := m.fileSelectModalContent(innerWidth, min(len(m.tabs), 20, max(3, bgH-11)))
		rangeLabel = thumb.rangeLabel()
		regions = append(regions, fileRegions...)
		thumbs = append(thumbs, thumb)
		modalContent = frameStyle.Width(modalWidth).Render(content)

	case helpModal:
		header, headerRegions := m.helpHeader(innerWidth)
		regions = append(regions, headerRegions...)
		lines := m.helpRows()
		available := m.helpPageSize(innerWidth, bgH, len(lines))
		offset := max(0, min(m.helpOffset, len(lines)-available))
		visible := lines[offset:min(len(lines), offset+available)]
		if m.isearch.target == searchHelp && m.isearch.re != nil {
			visible = m.isearch.highlightLayoutRows(visible, offset)
		}
		body := strings.Join(visible, "\n")
		pageSize := 0
		if len(lines) > available {
			pageSize = pageScrollRows(available, false)
			thumbs = append(thumbs, newScrollThumb(lipgloss.Height(header), len(lines), available, offset))
		}
		prefix := header + "\n" + body + "\n"
		footer, scrollRegions := m.helpFooter(innerWidth, pageSize, strings.Count(prefix, "\n"))
		regions = append(regions, scrollRegions...)
		content := prefix + footer
		modalContent = frameStyle.Width(modalWidth).Render(content)

	case commentModal:
		start, end, side := m.lineCommentRange()
		titleText := fmt.Sprintf("Add Comment (line %d)", start)
		if start != end {
			titleText = fmt.Sprintf("Add Comment (lines %d-%d)", start, end)
		}
		saveLabel := m.icons.Label(icons.Save, "Save")
		if m.askAI != nil {
			c := m.askAI.Anchor
			start, end, side = c.StartLine, c.EndAt(), c.Side
		}
		titleText = m.commentEditorTitle(titleText)
		title, closeRegion := m.modalTitle(titleText, innerWidth)
		contextContent := m.renderContextPreview(side, start, end, innerWidth-4, 0)
		if m.askAI != nil && m.askAI.Anchor.Drifted {
			contextContent = driftedContext(m.askAI.Anchor)
		}
		buttonSpecs := []modalButtonSpec{
			{rendered: m.renderPrimaryModalButton(saveLabel, "C-s", m.modalFocus == 1), action: modalMouseAction{focus: 1}},
			{rendered: m.renderModalButton(m.icons.Label(icons.Close, "Close"), "esc", m.modalFocus == 2), action: modalMouseAction{focus: 2}},
		}
		if m.canSuggest() {
			buttonSpecs = append(buttonSpecs, modalButtonSpec{
				rendered: m.renderModalButton(m.icons.Label(icons.Suggest, "Suggest"), "M-.", m.modalFocus == 3),
				action:   modalMouseAction{focus: 3},
			})
		}

		buildContent := func(contextSection string, scrollOffset, scrollMaxOffset int) (string, []modalMouseRegion) {
			content := title + "\n"
			var contentRegions []modalMouseRegion
			if contextSection != "" {
				contextTop := strings.Count(content, "\n")
				content += contextSection + "\n\n"
				contentRegions = append(contentRegions, modalMouseRegion{
					rect: mouseRect{
						left: 0, top: contextTop,
						right: lipgloss.Width(contextSection), bottom: contextTop + lipgloss.Height(contextSection),
					},
					action: modalMouseAction{
						scrollable: true, scrollOffset: scrollOffset, scrollMaxOffset: scrollMaxOffset,
					},
				})
			}
			content, textareaRegion := m.layoutCommentTextarea(content, m.clipboardTextareaView(), innerWidth, &contentRegions)
			contentRegions = append(contentRegions, textareaRegion)
			content = m.editorSearchSeparatorPrefix(content)
			buttons, buttonRegions := m.layoutEditorActions(buttonSpecs, innerWidth, strings.Count(content, "\n"))
			content += buttons
			contentRegions = append(contentRegions, buttonRegions...)
			return content, contentRegions
		}

		fixedContent, _ := buildContent("", 0, 0)
		fixedHeight := lipgloss.Height(frameStyle.Width(modalWidth).Render(fixedContent))
		contextHeight := max(3, bgH-fixedHeight-3)
		contextSection, scrollOffset, scrollMaxOffset := renderScrollableModalBox(
			contextContent, innerWidth-2, contextHeight, m.modalReferenceOffset)
		content, contentRegions := buildContent(contextSection, scrollOffset, scrollMaxOffset)
		modalContent = frameStyle.Width(modalWidth).Render(content)
		regions = append(regions, contentRegions...)
		regions = append(regions, closeRegion)

	case fileCommentModal, formTextModal:
		titleText, context := "Add File Comment", m.tab().displayPath()
		saveLabel := m.icons.Label(icons.Save, "Save")
		if m.askAI != nil {
			context = m.aiQuestionContext()
		}
		if m.modal == formTextModal {
			titleText, context = "Answer", m.formTextLabel()
			if kind := m.pathInputType(); kind != "" {
				switch kind {
				case form.InputFile:
					titleText = "File"
				case form.InputDirectory:
					titleText = "Directory"
				default:
					titleText = "Path"
				}
			}
		}
		titleText = m.commentEditorTitle(titleText)
		title, closeRegion := m.modalTitle(titleText, innerWidth)
		path := contextBoxStyle.Width(innerWidth - 2).Render(context)
		textareaView := m.clipboardTextareaView()
		pathInput := m.pathInputType() != ""
		if pathInput {
			textareaView, _ = m.editorView()
		}
		before := title + "\n" + path + "\n\n"
		if pathInput {
			before = title + "\n" + path + "\n"
		} else if m.modal == formTextModal {
			before = title + "\n\n" + path + "\n\n"
		}
		prefix, textareaRegion := m.layoutCommentTextarea(before, textareaView, innerWidth, &regions)
		regions = append(regions, textareaRegion)
		prefix = m.editorSearchSeparatorPrefix(prefix)
		buttons, buttonRegions := m.layoutEditorActions([]modalButtonSpec{
			{rendered: m.renderPrimaryModalButton(saveLabel, "C-s", m.modalFocus == 1), action: modalMouseAction{focus: 1}},
			{rendered: m.renderModalButton(m.icons.Label(icons.Close, "Close"), "esc", m.modalFocus == 2), action: modalMouseAction{focus: 2}},
		}, innerWidth, strings.Count(prefix, "\n"))
		regions = append(regions, buttonRegions...)
		regions = append(regions, closeRegion)
		modalContent = frameStyle.Width(modalWidth).Render(prefix + buttons)
		if notice, tint := m.pathNotice(); pathInput && notice != "" {
			status := lipgloss.NewStyle().Foreground(tint).Bold(true).
				Width(innerWidth).Align(lipgloss.Right).Render(notice)
			withNotice := frameStyle.Width(modalWidth).Render(prefix + buttons + "\n" + status)
			modalNoticeHeight = lipgloss.Height(withNotice) - lipgloss.Height(modalContent)
			modalContent = withNotice
		}

	case replyModal, editModal:
		titleText := "Edit Comment"
		if m.modal == replyModal {
			titleText = "Add Reply"
		} else if m.editingReplyID != "" {
			titleText = "Edit Reply"
		}
		titleText = m.commentEditorTitle(titleText)
		title, closeRegion := m.modalTitle(titleText, innerWidth)
		if m.hasModalResolution() {
			comment, _ := m.driftedComment(m.editingID)
			checkbox := renderResolution(comment.Resolved, "Resolved", false, false, m.icons) + " " + modalBtnNormalKey.Render("M-r")
			checkboxWidth := lipgloss.Width(checkbox)
			left, top := closeRegion.rect.left-checkboxWidth-2, 0
			if left < 0 {
				left, top = 0, 1
				checkbox = ansi.Truncate(checkbox, innerWidth, "…")
				checkboxWidth = lipgloss.Width(checkbox)
				title += "\n" + checkbox
			} else {
				title = ansi.Truncate(modalTitleStyle.Render(titleText), max(0, left-1), "…")
				title = lipgloss.NewStyle().Width(left).Render(title) + checkbox + "  " + m.modalCloseButton()
			}
			regions = append(regions, modalMouseRegion{
				rect:   mouseRect{left: left, right: left + checkboxWidth, top: top, bottom: top + 1},
				action: modalMouseAction{resolve: true},
			})
		}
		referenceContent, thread, threadStart := m.editorReference(innerWidth)
		buttonSpecs := []modalButtonSpec{
			{rendered: m.renderPrimaryModalButton(m.icons.Label(icons.Save, "Save"), "C-s", m.modalFocus == 1), action: modalMouseAction{focus: 1}},
			{rendered: m.renderModalButton(m.icons.Label(icons.Close, "Close"), "esc", m.modalFocus == 2), action: modalMouseAction{focus: 2}},
		}
		if m.canSuggest() {
			buttonSpecs = append(buttonSpecs, modalButtonSpec{
				rendered: m.renderModalButton(m.icons.Label(icons.Suggest, "Suggest"), "M-.", m.modalFocus == 3),
				action:   modalMouseAction{focus: 3},
			})
		}

		buildContent := func(referenceSection string, scrollOffset, scrollMaxOffset int) (string, []modalMouseRegion) {
			content := title + "\n"
			var contentRegions []modalMouseRegion
			if referenceSection != "" {
				referenceTop := strings.Count(content, "\n")
				content += referenceSection + "\n\n"
				contentRegions = append(contentRegions, modalMouseRegion{
					rect: mouseRect{
						left: 0, top: referenceTop,
						right: lipgloss.Width(referenceSection), bottom: referenceTop + lipgloss.Height(referenceSection),
					},
					action: modalMouseAction{
						scrollable: true, scrollOffset: scrollOffset, scrollMaxOffset: scrollMaxOffset,
					},
				})
			}
			content, textareaRegion := m.layoutCommentTextarea(content, m.clipboardTextareaView(), innerWidth, &contentRegions)
			contentRegions = append(contentRegions, textareaRegion)
			content = m.editorSearchSeparatorPrefix(content)
			buttonY := strings.Count(content, "\n")
			buttonRow, buttonRegions := m.layoutEditorActions(buttonSpecs, innerWidth, buttonY)
			content += buttonRow
			contentRegions = append(contentRegions, buttonRegions...)
			if m.isearch.target == searchEditor {
				return content, contentRegions
			}
			buttonY += lipgloss.Height(buttonRow)
			deleteStart := m.modalDeleteStartFocus()
			for i, target := range m.modalDeleteTargets() {
				content += "\n"
				deleteRow, deleteRegions := layoutModalActions([]modalButtonSpec{{
					rendered: m.renderDangerModalButton(m.icons.Join(m.icons.Trash(), target.label), "", m.modalFocus == i+deleteStart),
					action:   modalMouseAction{focus: i + deleteStart, deleteIndex: i},
				}}, innerWidth, buttonY)
				content += deleteRow
				contentRegions = append(contentRegions, deleteRegions...)
				buttonY += lipgloss.Height(deleteRow)
			}
			return content, contentRegions
		}

		fixedContent, _ := buildContent("", 0, 0)
		fixedHeight := lipgloss.Height(frameStyle.Width(modalWidth).Render(fixedContent))
		referenceHeight := max(3, min(18, bgH-fixedHeight-3))
		initialOffset := -1
		if len(thread.starts) > 0 {
			initialOffset = threadStart + thread.initialOffset(referenceHeight-2)
		}
		if _, drifted := m.driftedComment(m.editingID); drifted && len(thread.starts) == 0 {
			initialOffset = 0
		}
		referenceSection, scrollOffset, scrollMaxOffset := renderModalBoxAt(
			referenceContent, innerWidth-2, referenceHeight, m.modalReferenceOffset, initialOffset)
		content, contentRegions := buildContent(referenceSection, scrollOffset, scrollMaxOffset)
		modalContent = frameStyle.Width(modalWidth).Render(content)
		regions = append(regions, contentRegions...)
		regions = append(regions, closeRegion)

	case discardChangesModal:
		title, closeRegion := m.modalTitle("Discard changes?", innerWidth)
		info := "Your unsaved comment changes will be lost."
		prefix := lipgloss.Wrap(title+"\n"+info+"\n\n", innerWidth, "")
		buttons, buttonRegions := layoutModalActions([]modalButtonSpec{
			{rendered: m.renderDangerModalButton("Discard", "y", m.modalFocus == 0), action: modalMouseAction{focus: 0}},
			{rendered: m.renderModalButton("Keep Editing", "n / esc", m.modalFocus == 1), action: modalMouseAction{focus: 1}},
		}, innerWidth, strings.Count(prefix, "\n"))
		regions = append(regions, buttonRegions...)
		regions = append(regions, closeRegion)
		modalContent = frameStyle.Width(modalWidth).Render(prefix + buttons)

	case deleteConfirmModal:
		titleText := "Delete comment?"
		if targets := m.modalDeleteTargets(); m.pendingDelete >= 0 && m.pendingDelete < len(targets) && targets[m.pendingDelete].replyID != "" {
			titleText = "Delete reply?"
		}
		title, closeRegion := m.modalTitle(titleText, innerWidth)
		info := "You can undo the deletion with M-z."
		prefix := lipgloss.Wrap(title+"\n"+info+"\n\n", innerWidth, "")
		buttons, buttonRegions := layoutModalActions([]modalButtonSpec{
			{rendered: m.renderDangerModalButton(m.icons.Join(m.icons.Trash(), "Delete"), "y", m.modalFocus == 0), action: modalMouseAction{focus: 0}},
			{rendered: m.renderModalButton("Keep", "n / esc", m.modalFocus == 1), action: modalMouseAction{focus: 1}},
		}, innerWidth, strings.Count(prefix, "\n"))
		regions = append(regions, buttonRegions...)
		regions = append(regions, closeRegion)
		modalContent = frameStyle.Width(modalWidth).Render(prefix + buttons)

	case finishAbortModal:
		if m.session == nil || !m.session.HasPRDraft() {
			frameStyle = frameStyle.BorderForeground(finishColor(review.VerdictReject))
		}
		content, abortRegions := m.finishAbortContent(innerWidth)
		regions = append(regions, abortRegions...)
		modalContent = frameStyle.Width(modalWidth).Render(content)
	case finishResolveModal:
		frameStyle = frameStyle.BorderForeground(success)
		content, resolveRegions := m.finishResolveContent(innerWidth)
		regions = append(regions, resolveRegions...)
		modalContent = frameStyle.Width(modalWidth).Render(content)
	case finishFormsModal:
		frameStyle = frameStyle.BorderForeground(lipgloss.Yellow)
		content, formRegions := m.finishFormsContent(innerWidth)
		regions = append(regions, formRegions...)
		modalContent = frameStyle.Width(modalWidth).Render(content)
	case finishModal:
		frameStyle = frameStyle.BorderForeground(m.finishAttentionColor())
		content, finishRegions := m.finishModalContent(innerWidth)
		regions = append(regions, finishRegions...)
		modalContent = frameStyle.Width(modalWidth).Render(content)
	case lightboxModal:
		content, width, lightboxRegions := m.lightboxContent()
		regions = append(regions, lightboxRegions...)
		modalContent = frameStyle.Width(width).Render(content)
	}

	for _, region := range regions {
		if region.action.textarea {
			ends := textareaLineEnds(m.modalTextarea)
			thumbs = append(thumbs, newScrollThumb(region.rect.top, ends[len(ends)-1]+1,
				m.modalTextarea.Height(), m.modalTextarea.ScrollYOffset()))
			break
		}
	}
	modalContent = paintScrollThumbs(modalContent, frameStyle, thumbs...)
	if rangeLabel != "" {
		border, _, _, hasBottom, _ := frameStyle.GetBorder()
		if hasBottom {
			rows := strings.Split(modalContent, "\n")
			rail := lipgloss.NewStyle().Foreground(frameStyle.GetBorderBottomForeground())
			rows[len(rows)-1] = renderScrollRangeBottom(lipgloss.Width(modalContent), border, rail, rangeLabel)
			modalContent = strings.Join(rows, "\n")
		}
	}
	modalContent = trimModalButtonPadding(modalContent, frameStyle, regions)
	if m.noticeInDialog() {
		style := footerNoticeStyle
		if m.notice.warning {
			style = footerErrorStyle
		}
		var grown int
		modalContent, grown = embedModalEcho(modalContent, frameStyle, headerLabel(m.notice.text), style)
		modalNoticeHeight += grown
	}
	modalContent, headerRows := m.embedModalHeader(modalContent, frameStyle, regions)
	modalW := lipgloss.Width(modalContent)
	modalH := lipgloss.Height(modalContent)

	mx := (bgW - modalW) / 2
	my := (bgH - modalH) / 2
	if modalNoticeHeight > 0 {
		// Grow a notice below the actions without recentering the controls.
		my = min((bgH-(modalH-modalNoticeHeight))/2, bgH-modalH)
	}
	if mx < 0 {
		mx = 0
	}
	if modalH > bgH && (m.modal == commentModal || m.modal == replyModal || m.modal == editModal) {
		my = bgH - modalH
	} else if my < 0 {
		my = 0
	}
	contentX := mx + frameStyle.GetBorderLeftSize() + frameStyle.GetPaddingLeft()
	contentY := my + frameStyle.GetBorderTopSize() + frameStyle.GetPaddingTop() - headerRows
	var bar *scrollThumb
	for _, thumb := range thumbs {
		if thumb.limit > 0 {
			translated := thumb.translated(contentY)
			bar = &translated
		}
	}
	for i := range regions {
		regions[i].rect.left += contentX
		regions[i].rect.right += contentX
		regions[i].rect.top += contentY
		regions[i].rect.bottom += contentY
	}
	regions = append(regions, modalMouseRegion{
		rect:   mouseRect{left: mx, top: my, right: mx + modalW, bottom: my + modalH},
		action: modalMouseAction{dialog: true, scrollbar: bar},
	})

	dialog := image.Rect(mx, my, mx+modalW, my+modalH)
	menu, menuRect := m.completionLayout(regions, bgW, bgH)
	popup := image.Rect(menuRect.left, menuRect.top, menuRect.right, menuRect.bottom)
	var activeFooter image.Rectangle
	if len(footerTop) > 0 {
		if echo, _, warning, _ := m.footerEcho(); warning || echo == footerHelpPrompt || m.modal == helpModal {
			activeFooter = image.Rect(0, footerTop[0], m.footerEchoWidth(), bgH)
		}
	}
	background = dimRendered(background, bgW, bgH, activeFooter)
	background = maskBackgroundImages(background, m.icons, dialog, popup)
	if menu != "" {
		modalContent = maskBackgroundImages(modalContent, m.icons, popup.Sub(dialog.Min))
	}
	layers := []*lipgloss.Layer{
		lipgloss.NewLayer(background),
		lipgloss.NewLayer(modalContent).X(mx).Y(my).Z(1),
	}
	if menu != "" {
		layers = append(layers, lipgloss.NewLayer(menu).X(popup.Min.X).Y(popup.Min.Y).Z(2))
	}
	return lipgloss.NewCompositor(layers...).Render(), regions
}

func (m AppModel) modalWidth() int {
	width := m.width * 2 / 3
	if m.modal == helpModal || m.modal == rebootModal {
		width = m.width - 4
	}
	return max(10, min(max(50, width), m.width-4))
}

func (m AppModel) modalInnerWidth() int {
	return m.modalWidth() - modalStyle.GetHorizontalFrameSize()
}

func dimRendered(s string, w, h int, keep ...image.Rectangle) string {
	canvas := lipgloss.NewCanvas(w, h)
	canvas.Compose(lipgloss.NewLayer(s))

	ld := lipgloss.LightDark(terminalIsDark)
	dim := ld(lipgloss.Color("#aaaaaa"), lipgloss.Color("#555555"))
	reverseBg := ld(lipgloss.Color("#dddddd"), lipgloss.Color("#2a2a2a"))
	surfaces := make(map[color.Color]color.Color)
	dimSurface := func(original color.Color) color.Color {
		if original == nil {
			return nil
		}
		if shaded, ok := surfaces[original]; ok {
			return shaded
		}
		shaded := dimSurfaceColor(original, terminalBackground)
		surfaces[original] = shaded
		return shaded
	}
	var preserved image.Rectangle
	if len(keep) > 0 {
		preserved = keep[0]
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if image.Pt(x, y).In(preserved) {
				continue
			}
			cell := canvas.CellAt(x, y)
			if cell == nil {
				continue
			}
			if len(cell.Content) > 1 {
				r, _ := utf8.DecodeRuneInString(cell.Content)
				if r >= '─' && r <= '▟' || icons.IsTabEdge(cell.Content) {
					// A graphic's ink can be the continuation of a neighboring
					// background. Fade both through the same palette and retain
					// reverse video so complementary blocks keep their shape.
					if cell.Style.Fg == nil {
						cell.Style.Fg = dim
					} else {
						cell.Style.Fg = dimSurface(cell.Style.Fg)
					}
					cell.Style.Bg = dimSurface(cell.Style.Bg)
					continue
				}
			}
			if cell.Style.Attrs&uv.AttrReverse != 0 {
				cell.Style.Attrs &^= uv.AttrReverse
				cell.Style.Bg = dimSurface(cell.Style.Fg)
				if cell.Style.Bg == nil {
					cell.Style.Bg = reverseBg
				}
			} else {
				cell.Style.Bg = dimSurface(cell.Style.Bg)
			}
			cell.Style.Fg = dim
		}
	}
	return canvas.Render()
}

func dimSurfaceColor(original, backdrop color.Color) color.Color {
	// Retain one fifth of the original brightness difference, without its hue.
	brightness := func(c color.Color) int {
		r, g, b, _ := c.RGBA()
		return (299*int(r>>8) + 587*int(g>>8) + 114*int(b>>8)) / 1000
	}
	delta := (brightness(original) - brightness(backdrop)) / 5
	r, g, b, _ := backdrop.RGBA()
	channel := func(v uint32) uint8 { return uint8(min(255, max(0, int(v>>8)+delta))) }
	return color.RGBA{R: channel(r), G: channel(g), B: channel(b), A: 255}
}

// countNoun formats n with the noun in the matching number.
func countNoun(n int, singular, plural string) string {
	if n == 1 {
		return "1 " + singular
	}
	return fmt.Sprintf("%d %s", n, plural)
}

func reviewHost() string {
	return os.Getenv("CRITTY_HOST")
}

func (m AppModel) editorReference(innerWidth int) (referenceContent string, thread threadLayout, threadStart int) {
	for _, c := range m.tabs[m.activeTab].state.Comments {
		if c.ID == m.editorThreadID() {
			original := m.originalSourceQuote(c, threadBodyWidth(innerWidth-4))
			if commentDrifted(m.tab(), c) {
				if len(original) > 0 {
					c.Anchor, c.Quote = "", ""
				}
				referenceContent = driftedContext(c)
			} else if isGeneralCommentScope(c.Scope) {
				referenceContent = m.tab().displayPath()
			} else {
				start := c.StartLine
				end := c.EndAt()
				referenceContent = m.renderContextPreview(c.Side, start, end, innerWidth-4, 0)
			}
			if m.hasModalResolution() || m.askAI != nil {
				thread = m.layoutThreadWithImages(c, m.editingReplyID, innerWidth-4, !m.images.hidden, false, original)
				if referenceContent != "" {
					referenceContent = lipgloss.Wrap(referenceContent, max(1, innerWidth-4), "")
					threadStart = strings.Count(referenceContent, "\n") + 2
					referenceContent += "\n\n"
				}
				rows := thread.lines
				if m.isearch.target == searchEditor && m.isearch.re != nil && m.isearch.layout != nil {
					rows = m.isearch.highlightLayoutRows(rows, threadStart)
				}
				referenceContent += strings.Join(rows, "\n")
			}
			break
		}
	}
	return
}

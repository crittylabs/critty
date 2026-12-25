package tui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	tea "charm.land/bubbletea/v2"
	gitpkg "github.com/crittylabs/critty/v4/internal/git"
	"github.com/crittylabs/critty/v4/internal/terminalbinding"
	"github.com/crittylabs/critty/v4/internal/toolexec"
)

type externalOpenMsg struct{ status string }

// externalOpener names the command that opens files and URLs with the
// desktop's default application.
func externalOpener() string {
	switch runtime.GOOS {
	case "darwin":
		return "open"
	case "linux", "freebsd", "openbsd", "netbsd":
		return "xdg-open"
	}
	return ""
}

// remoteSession reports whether this review is known to run over SSH, where
// a desktop opener would act on the wrong machine.
var remoteSession = func() bool {
	target, err := terminalbinding.FromEnvironment()
	if err != nil {
		target = terminalbinding.Target{}
	}
	return terminalbinding.Remote(target, terminalbinding.CaptureOrigin(os.Getpid()))
}

var startOpener = func(name, arg string) error {
	return toolexec.Run(context.Background(), exec.Command(name, arg))
}

// openImageExternally opens local media with the default application and
// remote media with the browser.
func (m *AppModel) openImageExternally(target imageTarget) tea.Cmd {
	if target.url != "" {
		if web, ok := webImageURL(target.url); ok {
			return openExternalLink(web, web)
		}
		return m.reportLocationError("Cannot open link: unsupported or invalid destination.")
	}
	doc, attached := m.attachments[target.path]
	view := m.imageProjectView(target.project)
	if !view.access.allows("") {
		if target.project != nil {
			return m.flashWarning("The attachment's project is restricted.")
		}
		return m.flashWarning(restrictedMessage)
	}
	if problem := m.imageTargetProblem(target); problem != "" {
		return m.flashWarning(problem)
	}
	source := m.imageSource()
	if attached && doc.Image != "" && m.session != nil {
		path, err := doc.ImagePath(m.session.Dir)
		if err != nil {
			return m.flashWarning(err.Error())
		}
		target.path = path
		source = gitpkg.ReviewSource{}
	}
	return func() tea.Msg {
		return externalOpenMsg{openImageTarget(source, target)}
	}
}

func openImageTarget(source gitpkg.ReviewSource, target imageTarget) string {
	opener := externalOpener()
	if opener == "" {
		return "Opening images is not supported on this platform"
	}
	if remoteSession() {
		return "Not opened: this session runs over SSH"
	}
	arg, err := externalOpenArgument(source, target)
	if err != nil {
		return fmt.Sprintf("Cannot open %s: %v", target.label(), err)
	}
	if err := startOpener(opener, arg); err != nil {
		return fmt.Sprintf("Cannot open %s: %v", target.label(), err)
	}
	return "Opened " + target.label()
}

// externalOpenArgument validates the target and returns an argument the
// opener cannot mistake for an option: an absolute path to a media file.
// Before-side images are extracted from the review source.
func externalOpenArgument(source gitpkg.ReviewSource, target imageTarget) (string, error) {
	if !imagePath(target.path) && !target.isVideo() {
		return "", fmt.Errorf("not an image file")
	}
	if target.before {
		data, err := source.PreviewContent(target.path, true, maxPreviewBytes)
		if err != nil {
			return "", err
		}
		f, err := os.CreateTemp("", "critty-*"+filepath.Ext(target.path))
		if err != nil {
			return "", err
		}
		if _, err := f.Write(data); err != nil {
			f.Close()
			return "", err
		}
		if err := f.Close(); err != nil {
			return "", err
		}
		return f.Name(), nil
	}
	abs, err := filepath.Abs(target.path)
	if err != nil {
		return "", err
	}
	if !regularFile(abs) {
		return "", fmt.Errorf("no such file")
	}
	return abs, nil
}

func (target imageTarget) isVideo() bool {
	if target.url != "" {
		return target.video
	}
	if target.before || target.line == 0 {
		return false
	}
	switch strings.ToLower(filepath.Ext(target.path)) {
	case ".avi", ".m4v", ".mkv", ".mov", ".mp4", ".mpeg", ".mpg", ".ogv", ".webm":
		return true
	}
	return false
}

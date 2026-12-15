package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/crittylabs/critty/v3/internal/imageinfo"
	"github.com/crittylabs/critty/v3/internal/rendercache"
)

type svgRenderer interface {
	Render(context.Context, []byte) (rendercache.Image, error)
}

func (m AppModel) encodeImage(data []byte, path string, msg imageLoadedMsg) imageLoadedMsg {
	return m.encodePreview(data, imageinfo.SVGPath(path), msg)
}

func (m AppModel) encodePreview(data []byte, svg bool, msg imageLoadedMsg) imageLoadedMsg {
	if msg.err == nil && svg {
		size := int64(len(data))
		ctx := m.reload.context
		if ctx == nil {
			ctx = context.Background()
		}
		image, err := m.svg.Render(ctx, data)
		msg.err = err
		msg = m.images.encodeGenerated(image, msg)
		msg.info.Bytes = size
		if msg.err == nil {
			msg.info.Format = "SVG"
		}
		return msg
	}
	return m.images.encode(data, msg)
}

func mermaidFilePath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mmd", ".mermaid":
		return true
	default:
		return false
	}
}

func (m AppModel) textFilePreview() bool {
	t := m.tab()
	return !t.isBinary && !t.outsideChanges && t.textconv.Command == "" &&
		(imageinfo.SVGPath(t.path) || mermaidFilePath(t.path) && m.mermaid.Available())
}

// Patch previews use only the saved source and diff, never worktree files.
func (m AppModel) previewPatchContent(path string, before bool, limit int64) ([]byte, error) {
	file := m.patch.File(path)
	if before {
		for i := range m.patch.Files {
			if m.patch.Files[i].Change.OldPath == path {
				file = &m.patch.Files[i]
				break
			}
		}
	}
	if file == nil || file.Known != nil {
		return nil, fmt.Errorf("complete diagram source unavailable in patch")
	}
	content := file.Content
	if before {
		if file.Diff == nil {
			return nil, fmt.Errorf("diagram diff unavailable in patch")
		}
		var b strings.Builder
		appendDeleted := func(line int) {
			for _, deleted := range file.Diff.DeletedAfter[line] {
				b.WriteString(deleted.Content)
				b.WriteByte('\n')
			}
		}
		appendDeleted(0)
		if content != "" {
			for i, line := range strings.SplitAfter(content, "\n") {
				if !file.Diff.ChangedLines[i+1] {
					b.WriteString(line)
				}
				appendDeleted(i + 1)
			}
		}
		content = b.String()
	}
	if int64(len(content)) > limit {
		return nil, fmt.Errorf("diagram exceeds the size limit")
	}
	return []byte(content), nil
}

// Diagram previews leave the source and its comment anchors in place.
func (m AppModel) appendTextFilePreview(b *strings.Builder, layout *renderedContentLayout) {
	if !m.textFilePreview() {
		return
	}
	t := m.tab()
	preview := m.renderImagePreview()
	if imageinfo.SVGPath(t.path) && !t.compareImages() && !(m.alternateDiff(t) && preview != "") {
		if caption := t.imageCaption("Image", t.isDeleted); caption != "Image" {
			layout.appendBlock(b, "  "+caption, contentMouseTarget{})
			if preview == "" {
				layout.appendBlock(b, "", contentMouseTarget{})
			}
		}
	}
	if preview != "" {
		layout.appendBlock(b, preview, contentMouseTarget{})
		layout.appendBlock(b, "", contentMouseTarget{})
	}
}

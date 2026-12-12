package tui

import "github.com/crittylabs/critty/v3/internal/document"

type documentsLoadedMsg struct {
	documents       map[string]*document.Document
	viewPages       map[string]*viewFilePage
	unsupportedView string
}

type errMsg struct {
	err error
}

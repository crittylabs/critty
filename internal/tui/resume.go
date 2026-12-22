package tui

import "github.com/crittylabs/critty/v4/internal/review"

func (m *AppModel) restoreRound() error {
	if m.session == nil {
		return nil
	}
	if m.session.CJ.RoundState.Finished {
		m.previousReplyIDs = m.session.CJ.RoundState.SubmittedReplies
	}
	m.resumeAIThread = m.session.CJ.RoundState.AIThread
	files := make(map[string]review.SnapshotFile, len(m.tabs))
	for i := range m.tabs {
		tab := &m.tabs[i]
		if tab.searchFile {
			if len(tab.state.Comments) == 0 {
				continue
			}
			fresh := tab.searchScope.read(tab.path)
			tab.loadErr = fresh.err
			if fresh.err == nil {
				if tab.doc == nil || tab.doc.Content != fresh.doc.Content {
					tab.resetHighlightCache()
					tab.markdown = nil
					tab.doc, tab.viewPage = fresh.doc, nil
				}
				files[review.NormalizePath(tab.path)] = tab.referenceSnapshot()
			}
			continue
		}
		if tab.loadErr != nil {
			return tab.loadErr
		}
		if tab.outsideChanges || tab.path == overallCommentsPath {
			continue
		}
		if m.treeReview() && tab.attachment == nil {
			if len(m.session.FileComments(tab.path)) != 0 {
				files[review.NormalizePath(tab.path)] = tab.treeReviewSnapshot()
			}
			continue
		}
		if tab.isBinary {
			files[tab.path] = review.SnapshotFile{Partial: true}
			continue
		}
		if tab.isDeleted {
			files[tab.path] = review.SnapshotFile{Textconv: tab.textconv}
			continue
		}
		doc := tab.doc
		if doc == nil {
			var err error
			doc, err = m.loadDocument(tab.path)
			if err != nil {
				return err
			}
		}
		files[tab.path] = review.SnapshotFile{Content: doc.Content, Partial: doc.Known != nil || tab.binaryTransition && !tab.symlink, Textconv: tab.textconv, Symlink: tab.symlinkSide(false)}
	}
	rawDiff := ""
	if m.patch != nil {
		rawDiff = m.patch.Raw
	}
	if err := m.session.BeginRound(files, rawDiff); err != nil {
		return err
	}
	if err := m.beginForms(files, rawDiff); err != nil {
		return err
	}
	if err := m.pruneViewed(); err != nil {
		return err
	}
	m.roundDepartures = m.departedRoundPaths()
	if m.showRound {
		for i := range m.tabs {
			if m.canCompareRound(&m.tabs[i]) {
				m.applyRoundDiff(&m.tabs[i])
			}
		}
	}
	m.newFeedback = m.session.CJ.RoundState.NewFeedback
	return nil
}

func (m *AppModel) focusNewReply() {
	if m.initialFocus != nil || (m.previousReplyIDs == nil && m.resumeAIThread == "") || m.width <= 0 || m.height <= 0 {
		return
	}
	seen := make(map[string]bool, len(m.previousReplyIDs))
	for _, id := range m.previousReplyIDs {
		seen[id] = true
	}
	m.previousReplyIDs = nil
	aiThread := m.resumeAIThread
	m.resumeAIThread = ""
	for i := range m.tabs {
		tab := &m.tabs[i]
		comments := make(map[string]review.Comment)
		if tab.state != nil {
			for _, comment := range tab.state.Comments {
				comments[comment.ID] = comment
			}
		}
		groupID := m.discussions(tab).visibleID(aiThread)
		for _, target := range m.commentTargets(i) {
			if aiThread != "" && target.id != groupID {
				continue
			}
			comment := comments[target.id]
			if aiThread != "" {
				comment = comments[aiThread]
			}
			replies := comment.Replies
			for j := len(replies) - 1; j >= 0; j-- {
				reply := replies[j]
				if aiThread == "" && (seen[reply.ID] || reply.Author == m.author) {
					continue
				}
				if !isGeneralCommentScope(target.scope) && m.visualLineIndex(tab, lineRef{line: target.line, side: target.side}) < 0 {
					break
				}
				if m.threadScrolls == nil {
					m.threadScrolls = make(map[threadViewKey]threadScroll)
				}
				if !comment.Resolved && commentDrifted(tab, comment) {
					if tab.expandedDrifted == nil {
						tab.expandedDrifted = make(map[string]bool)
					}
					tab.expandedDrifted[comment.ID] = true
				}
				m.threadScrolls[threadViewKey{path: tab.path, id: target.id}] = threadScroll{revealReply: reply.ID}
				m.viewMode = false
				m.recalculateLayout()
				m.selectComment(i, target)
				return
			}
		}
	}
}

package review

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
)

// Keep PR edits in a separate session until the reviewer saves or submits.
// The existing draft, comment and image save paths then share one boundary.
type prRoundDraft struct {
	target *Session
	base   []byte
	saved  bool
}

func (s *Session) StartPRDraft() (*Session, error) {
	dir, err := os.MkdirTemp("", "critty-pr-draft-*")
	if err != nil {
		return nil, err
	}
	staged := &Session{Key: s.Key, Dir: dir, Meta: s.Meta}
	staged.Meta.Key = "" // Keep the registry pointed at the saved review.
	err = s.withLock(func() error {
		baseline, err := openSessionAt(s.Key, s.Dir)
		if err != nil {
			return err
		}
		for _, name := range []string{"documents.json", "forms.json"} {
			if err := copyPRDraftJSON(s.Dir, dir, name); err != nil {
				return err
			}
		}
		for _, name := range []string{"attachments", DraftsDir} {
			source := filepath.Join(s.Dir, name)
			if _, err := os.Stat(source); errors.Is(err, os.ErrNotExist) {
				continue
			} else if err != nil {
				return err
			}
			if err := os.CopyFS(filepath.Join(dir, name), os.DirFS(source)); err != nil {
				return err
			}
		}
		staged.prDraft = &prRoundDraft{target: s, base: baseline.saved}
		staged.CJ = baseline.CJ
		return staged.saveLocked()
	})
	if err != nil {
		return nil, errors.Join(err, os.RemoveAll(dir))
	}
	return staged, nil
}

func (s *Session) HasPRDraft() bool { return s.prDraft != nil && !s.prDraft.saved }

func (s *Session) ClosePRDraft() error {
	if s.prDraft == nil {
		return nil
	}
	return os.RemoveAll(s.Dir)
}

// SavedDir is the directory consumers of a completed round can reopen.
func (s *Session) SavedDir() string {
	if s.prDraft != nil {
		return s.prDraft.target.Dir
	}
	return s.Dir
}

func (s *Session) SavePRDraft() error {
	if !s.HasPRDraft() {
		return nil
	}
	draft := s.prDraft
	if err := draft.target.Update(func(target *Session) error {
		merged, err := mergeReview(draft.base, s.CJ, target.CJ)
		if err != nil {
			return err
		}

		if err := s.savePRDraftFiles(target); err != nil {
			return err
		}
		target.CJ = merged
		return nil
	}); err != nil {
		return fmt.Errorf("saving PR draft: %w", err)
	}
	draft.saved = true
	return nil
}

func (s *Session) savePRDraftFiles(target *Session) error {
	if err := s.CopyPRAttachmentsTo(target); err != nil {
		return err
	}
	files := []string{"documents.json", "forms.json"}
	if s.CJ.RoundState.Finished {
		files = append(files, fmt.Sprintf("result-%d.json", s.CJ.ReviewRound))
	}
	for _, name := range files {
		if err := copyPRDraftJSON(s.Dir, target.Dir, name); err != nil {
			return err
		}
	}
	return syncPREditorDrafts(s.Dir, target.Dir)
}

// CopyPRAttachmentsTo keeps image references in transferred PR comments readable.
func (s *Session) CopyPRAttachmentsTo(target *Session) error {
	attachments := filepath.Join(s.Dir, "attachments")
	entries, err := os.ReadDir(attachments)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(attachments, entry.Name()))
		if err != nil {
			return err
		}
		if _, err := target.saveAttachment(data, entry.Name()); err != nil {
			return err
		}
	}
	return nil
}

func syncPREditorDrafts(source, target string) error {
	source, target = filepath.Join(source, DraftsDir), filepath.Join(target, DraftsDir)
	entries, err := os.ReadDir(source)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(entries) > 0 {
		if err := os.MkdirAll(target, 0o700); err != nil {
			return err
		}
	}
	kept := make(map[string]bool, len(entries))
	for _, entry := range entries {
		kept[entry.Name()] = true
		if err := copyPRDraftJSON(source, target, entry.Name()); err != nil {
			return err
		}
	}
	old, err := os.ReadDir(target)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, entry := range old {
		if !kept[entry.Name()] {
			if err := os.Remove(filepath.Join(target, entry.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

func copyPRDraftJSON(source, target, name string) error {
	data, err := os.ReadFile(filepath.Join(source, name))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	to := filepath.Join(target, name)
	if previous, err := os.ReadFile(to); err == nil && bytes.Equal(data, previous) {
		return nil
	}
	return WriteJSON(to, json.RawMessage(data))
}

// DiscardInitialPR removes a new session that contains only the fetched PR
// baseline. Preserve any feedback saved outside the review window.
func (s *Session) DiscardInitialPR() error {
	return s.withLock(func() error {
		saved, err := openSessionAt(s.Key, s.Dir)
		if err != nil {
			return err
		}
		saved.CJ.UpdatedAt = s.CJ.UpdatedAt
		if !reflect.DeepEqual(s.CJ, saved.CJ) {
			return nil
		}
		return s.Clear()
	})
}

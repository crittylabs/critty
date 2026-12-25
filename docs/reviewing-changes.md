# Review changes with your agent

Ask your agent to use the `critty` skill to review its changes, a plan, or a document.  For example:

> Use critty to review these changes before committing.

Critty opens a review pane or tab in the detected multiplexer, or a new window of a supported terminal emulator.  Read the diff or document, leave inline comments on the relevant lines, and submit Approve, Reject, or Comment.

## Follow a Story into the diff

When a change needs explanation, your agent can add a **Story** beside the diff.  Follow a link to the lines the Story explains, then click the orange backlink to return to the passage.  To comment on the walkthrough, select a passage and press Enter.  The [critty-story skill](../internal/cli/skill/critty-story/SKILL.md) describes when agents include a walkthrough.

The agent's Story explains the retry budget and embeds a screenshot of the benchmark note.  Its link takes you to the retry limit in the diff.

![An embedded screenshot in the Story sidebar beside the staged retry policy change](https://github.com/user-attachments/assets/f2192a4e-d0f1-4526-98dc-19b3a4195b7c "Captured with v4.3.0")

## Compare rounds and commits

When your agent returns with revisions, read its replies and choose **round** from the diff menu (<kbd>D</kbd>) to compare against your last submission.  Choose **all** to see the full review again.  This works for Git changes, documents, and plans with complete text snapshots.

The header shows the current round, and comments and replies show the round when they were posted.  If commented lines have changed, the thread shows the original source alongside the feedback.

For a Git range such as `HEAD~3..HEAD`, choose **commit** to inspect one commit or the combined changes from several consecutive commits.  Open one with Enter, or press Space to start selecting a range.  The panel above the file tabs lists each selected commit's author, date, and message.  Use <kbd>M-n</kbd> and <kbd>M-p</kbd> in the panel to move to the next older or newer commit.  You can also search the log or copy text from it.  Comments retain the Git revisions your agent needs to find the original lines.  See [Selecting commits in a Git range](commit-selection.md) for the controls and an example.

![Reviewing one commit with its message and the changes to the retry policy](https://github.com/user-attachments/assets/eaf84819-b97b-4ba0-b11b-84e24841dbd7 "Captured with v4.0.0")

Watch a review through to the commit with [Claude Code](#review-round-trips-with-claude-code) or [Codex](#review-round-trips-with-codex).

## Start a local review

For a manual review:

```bash
critty review                 # Current Git changes
critty review --staged        # Staged changes
critty review --scope=HEAD    # One commit
critty review notes.md        # A document
critty plan design.md         # A versioned plan
```

The right gutter marks comment ranges in yellow for unresolved threads and green for resolved ones.  A speech bubble in both gutters marks the last line of an unresolved range.  A gold dot in the left gutter takes priority for unanswered fields.

To read a resolved thread, click the green checked bubble in the right gutter (✅ without Nerd Font) or move to its line and press <kbd>j</kbd> as shown in the footer.  If the thread stays folded, press <kbd>Enter</kbd> to unfold it.  Reading the thread keeps it resolved.

Reviews support mouse and keyboard navigation, search, inline comments, and your preferred editor.  After deleting a comment or reply, the cursor lands on the last line it covered.  From there, press <kbd>M-z</kbd> to restore it and <kbd>M-Z</kbd> to delete it again.  The same shortcuts undo and redo resolutions.  During review navigation, <kbd>C-y</kbd> also redoes the action.  Open Keyboard Help and press <kbd>/</kbd> to find a shortcut by key or action.  Use `critty --help` for commands.  The [CLI reference](../internal/cli/skill/critty-cli/SKILL.md) covers review inputs, attachments, saved sessions, configuration, and scripted comments.

Compact tabs leave two more rows for the document.  Each tab remembers your reading position in the document and Comments sidebar.  The Files tree shows pending comments and unanswered items.  In Files and Outline, fold branches to focus on a section or expand to a common depth to compare them.  Use <kbd>V</kbd> for full-width reading with all comments reduced to gutter markers.

Use **Viewed** to keep track of files you have finished reviewing.  Toggle it in the Files sidebar, or click **Viewed** in the lower-right corner of the file to mark it and continue to the next unviewed file.  Marks carry over when you resume.  They clear when the reviewed content or diff changes or a comment thread opens on the file.

The current line and selected ranges are highlighted across the pane, with diff colors preserved in the text.  Drag the line numbers to select a range.  Hover over a line number to reveal the add-comment button, or click the current or a selected line number to comment.

Word-level highlights estimate corresponding lines even when a change also adds or removes lines.  Side-by-side view uses the same matches.  Very long lines and expensive searches keep full-line highlighting so reviews stay responsive.

## Side-by-side code review

![Split diff view in Ghostty with a Markdown table in an inline reply](https://github.com/user-attachments/assets/e3944e2c-5b98-4627-a20d-2b03820b70e4 "Captured with v4.0.0")

## Review round trips with Claude Code

https://github.com/user-attachments/assets/9522310c-f02c-4ca7-8fce-6d2244acf37a

## Review round trips with Codex

https://github.com/user-attachments/assets/f302468a-0aa3-43aa-819b-3e2318c2c682

## Watch a review update

https://github.com/user-attachments/assets/2a86242b-7d1c-465f-b60e-6f69ea17427e

## Resume a saved review

Find a saved review and continue where you left off:

```bash
critty sessions                  # Reviews for this project, across worktrees
critty sessions --all            # Reviews from every project
critty sessions resume <id>      # Continue a saved review
```

The list shows each review's status and local start time.  Resume from any checkout of the same Git project, even after deleting the original worktree.  Git reviews use the current checkout, while comments, replies, attachments, and answers carry forward.  If your terminal closes while you are writing a comment or reply, resuming the review reopens its editor.  Critty saves the draft every two seconds.  Changed inputs require fresh confirmations and consents.

Saved text remains available when an original document is missing or a file is outside the current changes.  Plans and supplied diffs keep their saved snapshots; unavailable binary data cannot be restored.  See `critty sessions --help` for sorting, stopping, and removing sessions, and the [session reference](../internal/cli/skill/critty-cli/references/sessions.md#targeting-a-session-or-plan) for details.

Group related sessions by task to retain feedback or export an archive with its attachments.  See the [review history workflow](../internal/cli/skill/critty-history/SKILL.md).

## Follow live updates

Keep a review open while files change.  Click **Reload** to refresh the current Git scope, document, and file-backed attachments, or turn on **Watch** to follow edits automatically.  Watch starts off; agents can enable it with `--watch`.  Updates wait while you edit, select text, search, or use a dialog.  Updated background tabs show an unread dot until opened.

Saved plans, supplied diffs, and committed comparisons keep their snapshots.  File-backed attachments can still update.  Changed review inputs require fresh confirmations and consents.  See the [live source reference](../internal/cli/skill/critty-cli/references/inputs.md#live-sources) for limits.

## Review plists and other encodings

Review binary plists and text in other encodings as readable UTF-8 through Git `textconv` drivers.  For example, on macOS, configure a plist converter in your repository:

```sh
git config diff.plist.textconv 'plutil -convert xml1 -o -'
```

Add this rule to `.gitattributes` to select it for plist files:

```gitattributes
*.plist diff=plist
```

Then enable the driver in your global `~/.config/critty/config.toml`.

```toml
textconv_drivers = ["plist"]
```

Run `critty review` to review Git changes to these files as XML, including binary plists.  The original files keep their format.  Other formats and encodings work the same way with a converter that outputs UTF-8 text.

Conversions are disabled by default.  Comments on converted files refer to the converted text and its line numbers.  Agents receive the converter's name and command with the feedback to help locate the original content and preserve its format when editing.  See [configuration](configuration.md) and [Git text conversions](../internal/cli/skill/critty-cli/references/inputs.md#git-text-conversions) for driver setup and limitations.

## Review changes outside Git

Use Critty for personal notes, reports, configuration files, and other text files that are not in a repository.  Your agent can propose edits, create files, split a long document, or rename and remove files while keeping the originals unchanged until you approve.

For example:

> Use critty to review updates to my notes before applying them.  Split the long meeting notes into a summary and action items, and keep the originals unchanged until I approve.

The agent prepares copies with `critty tmp`, edits them, and opens the proposed diff with a request to apply it.  Leave comments and review revisions as usual.  After you approve the review and select the permission checkbox, the agent applies the reviewed changes.  Critty checks for changes to the originals and retains backups for recovery.

The application request lists the destination and files to create, update, or delete before the permission checkbox.  Exact file states remain available as JSON at the end.

See the [workflow for changes outside source control](../internal/cli/skill/critty/references/temporary-tree.md) and `critty tmp --help` for details.

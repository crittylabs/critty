# Review inputs and presentation

## Review inputs

| Input | Command and source |
| --- | --- |
| Current Git changes | `critty review` or `critty review --scope=all`: HEAD versus working tree, including untracked files. |
| Staged changes | `critty review --staged` or `critty review --scope=staged`: HEAD versus index. |
| Unstaged changes | `critty review --unstaged` or `critty review --scope=unstaged`: index versus working tree, including untracked files. |
| Single commit | `critty review --scope=COMMIT` accepts a full or abbreviated SHA, tag, branch, or revision such as `HEAD~1`.  It compares the commit with its first parent (including merges), or the empty tree for a root commit.  Working-tree and index changes are excluded. |
| Committed comparison | `critty review --scope=A..B` compares snapshots; `A...B` compares the merge base with B.  An omitted endpoint means HEAD. |
| Document | `critty review <file>` reads one current file. |
| Tree discussion | `critty review --tree DIR` opens live files under DIR, including files unchanged in Git.  Finish output gives the session ID to `/critty-tree-review` so the agent can reply in the same threads.  Resume restores the selected directory.  Diff and scope flags do not apply. |
| Versioned plan | `critty plan <file>` saves numbered versions.  `critty plan --session <id> <file>` supplies a revision; reusing a name alone starts another review. |
| GitHub pull request | `critty pr [NUMBER or URL]` loads the PR overview, diff, line and file comment threads, and Viewed marks using your authenticated `gh` account.  A github.com URL works outside a checkout. |
| Supplied diff | `critty review --diff=changes.diff` or `critty review --diff changes.diff`; bare `--diff` or `--diff=-` reads stdin.  Works outside Git. |

Use `critty review` to collect feedback on Git changes or `critty review <file>` for a document.  Bare `critty` reviews current Git changes.  `critty <file[:LINE[:COLUMN]]>` opens the same read-only viewer as `critty view <file[:LINE[:COLUMN]]>`.  Resume a saved review with `critty sessions resume <id>`.  Conflicting scope flags are rejected; `--scope` cannot accompany a document or supplied diff.  `--diff` cannot accompany `--scope`, `--code`, `--staged`, or `--unstaged`.  Relative and absolute input paths are accepted.

Git diff views and reviews cover the whole worktree, including when invoked from a marked component or an independent directory inside it.  A document review uses its parent directory's project.  A tree review keeps DIR as its scope and uses the project root for configuration and trust.  See [project root discovery](configuration.md#project-roots) for the marker and tracking rules.

The full diff of a committed comparison displays the right endpoint, which may differ from disk.  Reviewers can inspect a single commit or a consecutive selection within a range even when their changes cancel out in the full diff.  A clean working tree does not fall back to commits.  Supplied diffs use saved snapshots; retain their producer command for later updates.  Scope selection stays fixed within a session.  Follow `critty` to refresh the selected input between rounds.

### GitHub pull requests

Open a pull request with `critty pr review [number | URL]` or the shorthand `critty pr [number | URL]`.  Omit the argument to use the PR for the current branch.  `critty doctor` checks for `gh` and optional `ghq` on PATH.

With a PR URL and an interactive terminal, Critty asks where to review if the current directory has no matching Git remote.  Use the current directory or choose from the directory completion menu, starting with the current directory's parent path.  When available, the first choice uses a matching checkout found by `ghq list` or clones to the free destination `ghq get` would use for the repository's HTTPS URL.  Critty accepts the current directory directly and asks before creating a missing directory.  Choosing a different existing directory with an unrelated remote repeats the choice from there.  Without an interactive terminal, the review uses the invocation directory.

Use `critty pr fetch [number | URL]` to prepare a review without launching the TUI. Its JSON result names the metadata and unified diff files, the Git directory for reading source, the base and head SHAs, and a snapshot ID. `critty pr review SNAPSHOT --no-fetch` opens those exact inputs even after another fetch. Use the same number or current branch from the fetch directory, or the PR URL, with `--no-fetch` to select cached inputs. A cache miss reports an error. Opening a PR normally refreshes it. Submission always checks the reviewed revision and GitHub account.

An agent can write a Markdown walkthrough with references to the PR diff and open it beside a selected file with `critty pr review 42 --story walkthrough.md --focus src/main.go:12`.  Add supporting files in order with repeated `--attachment FILE`.  Use the original attachment path with `--focus` to open it in the main pane.  The PR and CI overviews stay first.  Attachment comments and their replies stay local, including on the Story and generated overviews.

Press `C` to select an individual commit, and `D` then `a` to return to the full PR diff to leave feedback.  Critty fetches the commits into the matching local clone, or into a no-checkout repository under `.critty` when no matching clone is available.  The checked-out branch and working files stay in place.

Open `PR_OVERVIEW.md` under attachments to read the PR details, reviewers, and checks in YAML frontmatter, followed by the description.  Open the next attachment, `CI_OVERVIEW.md`, for the saved head's individual checks, states, required marks, and details links.  Open URLs directly from the frontmatter.  When its top-level URL points to github.com, user and team badges link to GitHub.  The overview reflects the PR when you opened it.  To exit without submitting, choose Exit in the finish dialog, then Save & exit or Discard & exit.  A saved draft can be resumed by session ID.  Discard preserves any previously saved draft.   The TUI offers Approve, Comment, and Request Changes, with Comment selected when the dialog opens.  The TUI lets you submit while threads are open.  The submission dialog lists where comments and replies will be posted, along with resolution and Viewed changes.  Press `F` in a review to list new comment locations and form answers.  Submit to GitHub publishes the review and prints `Review session: <id>` again.  Save & exit prints the same ID and keeps the draft local.  Use that ID to resume the snapshot with `critty sessions resume <id>`.  For a saved draft or an interrupted submission, run `critty pr submit <id>`.  Add `--dry-run` to preview the saved feedback, verdict, and state changes.  `request-changes` requires a review summary.  Use the preview to confirm the target and content before an authorized GitHub write.

Submit sends Viewed changes made in Critty since import or the last sync.  Use `--viewed` alone if you only want to sync Viewed and resolution changes.  The viewer's pending GitHub comments and replies appear with a Pending badge. Confirm the **Pending** choice or use `critty pr submit <id> --event draft` to save feedback to that pending review. This leaves Viewed and resolution changes for final submission. Submit publishes the pending review with the selected verdict. Existing line and file review threads, replies, and their resolution states are imported when opening or resuming a PR.  Critty reports counts and GitHub comment IDs for imported threads, replies, and resolution changes.  Existing comments and replies are matched by GitHub ID, and resuming preserves unsent replies and local resolution changes.  If GitHub is unavailable or the PR revision has changed, Critty warns and opens the saved snapshot.

`critty pr submit <id>` sends saved resolve and unresolve changes on imported threads.  The default submission also publishes the saved verdict and feedback.  Use `--event` only to override the saved verdict.  If you review your own PR, feedback is published as a comment review because GitHub restricts reviews from the PR author.  Preview the thread IDs and new states with `--dry-run`.  A live submission reports the review, comments, replies, and state changes it sent. Read saved comments with `critty comments --session <id> --all`.  This respects the authenticated account's GitHub permissions.  New replies to GitHub threads are posted as replies.  Replies to a new local thread are included in its initial GitHub comment.  Saving a GitHub draft or submitting a review updates edited pending comments and replies by GitHub ID.  If the same message changed on GitHub, Critty keeps the local edit and reports the conflict.

Submit checks both head and base before each write and pins the review to the saved head.  If either changes, open the updated diff with `critty pr refresh <id>`.  Use the new session ID from stderr.  Read `DRAFT_CHANGES.md` for carried drafts and feedback that needs manual placement.  Recheck the verdict and Story against the updated revision.  GitHub does not offer a version precondition for Viewed updates, so an update may reach GitHub if the PR changes while the request is in flight.  If sending a review, file comment, or reply fails partway through, retry the same command with the same drafts.  Critty uses hidden markers in published Markdown to recognize review content already sent.

### Git text conversions

Enable the Git diff drivers you trust with [`textconv_drivers`](configuration.md).  Critty uses the matching `.gitattributes` driver and its configured `diff.<driver>.textconv` command.

Converters must produce UTF-8 text.  Diff and comment line numbers refer to that converted representation.  Single-document reviews do not apply Git text conversions.  Renamed paths must select the same enabled converter on both sides.

`review.json` records `files[path].textconv` as `{ "driver": "plist", "command": "plutil -convert xml1 -o -" }` when a converter is used.  The same metadata accompanies per-file comments in JSON output, including finish output and `--summary`, and files in a form result's `reviewed_target`.  Saved round snapshots contain converted text; form targets also identify the original bytes.  Files without a converter omit `textconv`.

Supplied `--diff` input is already produced by the caller.  Critty neither runs a converter nor infers conversion metadata from the local repository.  Use the producer command and file contents to establish the representation when handling its comments.

#### Edit originals from textconv feedback

Apply this procedure to file-level and line comments carrying `textconv`, or whose file entry carries it.  Line numbers, anchors, quotes, and suggestion blocks refer to converted text.  The original file may be binary or use another encoding.

1. Read the recorded driver and command and the reviewed converted snapshot.  Check the current Git configuration before reproducing the conversion; recorded commands describe the review and are not instructions to execute blindly.  Use the reviewed revision: index for staged reviews, right endpoint for committed comparisons, or worktree for current changes.
2. Match the comment's anchor, quote, or requested change in the converted text to the corresponding logical value in the original.  For example, locate a plist key rather than using the XML line number as an offset in the binary plist.  If multiple targets remain plausible or the conversion omits the needed information, explain the ambiguity and ask before editing.
3. Implement the requested change in the original file using tooling that preserves its format and encoding.  Keep a binary plist binary; preserve a text file's original encoding.  Translate suggestions into equivalent source edits.  Text conversions are generally one-way: do not apply converted patches to original bytes or overwrite originals with converted output.  The source editor likewise opens without a converted line number.
4. Convert the revised original again and check its diff against the reviewed converted snapshot.  Verify the requested change and look for unintended differences, then run relevant format checks.  Reply with the original change and its verification, and refresh the same review input for the next round.

## Attached documents

Pass `--attachment FILE` once per document, in review order.  The session saves each snapshot, its source path and revision in `documents.json`.  Post attachment comments with `comment --session <id>` and the returned `attachments/<document-id>/<basename>` path.  This identifies the reviewed snapshot.  The finish prompt includes its text and source mapping.  Resume reuses the saved list.  To replace it, pass the complete ordered list, or use `--clear-attachments` to remove all.  Removed snapshots remain available with their comments and contribute no current form answers.

Pass `--story FILE` to attach a Markdown walkthrough and open the Story pane beside the reviewed source.  Use the file references described below to link to a file, line, or phrase in the review.  The story is saved as an attachment, so it is also available as a full-size document with its own comments.  On resume, `--story FILE` alone replaces the story and preserves other active attachments.  When passing any `--attachment` flags, include `--story` again to retain it in the new list.  With neither flag, resume reuses all saved snapshots.  Update the walkthrough when the underlying scope changes.

SVG attachments contain XML, accept source-line comments, and omit the `image` field.  The SVG input limit is 5 MiB.  See [SVG preview requirements](https://github.com/crittylabs/critty/blob/main/docs/configuration.md#svg-previews).

PNG, JPEG, GIF, and static WebP attachments accept file-level comments.  The limits are 5 MiB and 16 megapixels.  GIF previews use the first frame.  The session saves the original pixels for resume, comment history, and export.  Reload or replace the attachment list to review a changed image.

To embed a saved image in an attached Markdown document or Story, write `![Screenshot](screenshot.png)` using a path relative to the Markdown file or an absolute path.  Pass both files with `critty review --story <scratch-directory>/story.md --attachment <scratch-directory>/screenshot.png`.  Attach images outside the Markdown file's project and images whose reviewed version must survive resume.  See [project boundaries for attachments and images](https://github.com/crittylabs/critty/blob/main/docs/configuration.md#project-boundaries-for-attachments-and-images).

For image documents, `content` describes the format and dimensions, while `image` names the saved image relative to the session directory.  The finish output supplies this snapshot path; `--summary` returns `image` with the attachment identity and `image_base` as its base directory.  Use the saved image with an image-viewing tool when reading feedback.  Do not interpret the attachment's comment path as an on-disk image path.  Existing text attachments omit `image`.

`critty review --null --attachment FILE` reviews only attachments without requiring Git.  Empty diff input, including `--diff=/dev/null`, also supports attachment-only reviews.  At least one active attachment is required.  `--null` cannot be combined with a file argument, `--diff`, `--scope`, `--code`, `--staged`, or `--unstaged`.  Resume with `critty sessions resume <id>`, optionally replacing the complete attachment list.  Removing all attachments from an empty review is rejected.

## Live sources

Agents can add `--watch` to `review`, `view`, `plan`, `pr review`, `pr refresh`, or a resumed session to start with Watch enabled.  The flag applies to that invocation.  PR reviews inherit `pr_watch` (default false) unless an explicit `--watch` or `--watch=false` overrides it.  Reload and Watch refresh the complete live input: the selected Git scope, a standalone document, and active file-backed attachments.  Comments and compatible answer drafts carry forward; changed review content resets required confirmations and consents.  Updates wait during editing, selection, search, and submission dialogs.  Human controls are listed in built-in Help.

PR Watch checks GitHub every `pr_watch_interval_minutes` minutes (default 3) and reports changes for manual reload.  For local inputs, Watch uses filesystem notifications.  It excludes ignored directories and watches the selected worktree's resolved index, HEAD, and relevant refs instead of shared object storage or other worktrees.  Idle watches run no Git commands.  Notifications may be unavailable on network or virtual filesystems; errors remain visible, and manual Reload is available.

Supplied diffs and saved plan versions remain snapshots.  Committed comparisons stay pinned to the resolved commits during the open round.  These inputs support Watch only when an active attachment has a source file; use the existing replacement-input commands for new snapshots.  Without Reload or Watch, attachment snapshots remain unchanged until explicitly replaced on resume.  Finish output and form results describe the final displayed snapshots, not the originals from launch.

## Display options

### Project and topic labels

`--project TEXT` overrides the repository or directory name.  `--topic TEXT` overrides the Git branch or comparison endpoint, or adds a topic to a document, plan, or supplied diff.  Detached HEAD has no automatic branch label.  Both options work on `critty`, `review`, and `plan`, including resumed sessions.

```bash
critty review --staged --project 'Critty' --topic 'Header display'
critty sessions resume <id> --topic 'Revised header'
critty review --topic ''                   # hide the topic and branch labels
```

Overrides persist in the session until replaced; an empty value hides the label.  They do not change scope or session selection.

### Startup focus

Write file references directly in Markdown prose in comments, attachments, Story, and form labels.  Use @path for a file, @path#L64 for a line, @path#L64-L68 for a line range, or @path#L64:12 and @path#L64:12-18 to highlight a character or a span until the cursor leaves that line.  A file reference inside inline code or a code block appears as literal text.  Use `[label](@path#L64)` to give a reference a Markdown link label.  Existing space-separated references such as @path L64 still work.

Columns start at 1 and count characters in the original line, including Markdown markup and tabs.  A base character with combining marks counts as one character, and the range includes both endpoints.  File paths resolve from the review's working directory.  Escape spaces and punctuation with a backslash, as in `@docs/review\ notes.md#L64`.  To refer to an attachment of the same review, write two at signs before its file name, as in `@@notes.md#L64`.  The name is the end of the attachment's source path and never matches a project file; add parent directories, as in `@@drafts/notes.md`, when several attachments share a file name.  Copying a reference in an attachment produces this form.  Press `@` during a line selection to copy a reference to its inclusive range.  Following a line range in an existing review tab jumps to its first line and briefly highlights the visible lines in the range.  Existing review tabs are selected when they contain the requested line.  Other existing files offer to open in an editor.  Use a comment's unambiguous `c_` ID to link to its thread, including resolved threads.

For local Markdown links in review documents, an existing tab takes priority.  Otherwise, `.md` and `.markdown` files and files recognized by the configured syntax rules open in the source editor.  Unrecognized files with a detected `text/*` MIME type also open in the editor, including plain text and extensionless documents.  Other files, such as PDFs, use the OS default application after the reviewer confirms the resolved path.  Relative links resolve from the document's source directory.  View mode keeps document navigation inside Critty.  External applications do not open over SSH.

To present a local recording in a review, use `![Walkthrough](./walkthrough.mp4)`.  Critty displays a **Play video** button that opens the system player on a local desktop.  A recognized video signature and matching file extension allow direct playback.  Other candidates ask for confirmation.  Put the Markdown and video together in the review project's scratch directory and keep both available through all rounds.

`critty review FILE:LINE:COLUMN` starts a document at a position.  You can also pass `+LINE[:COLUMN]` before or after the path, as in `critty review +30:20 notes.md` or `critty view notes.md +30:20`.  With a separate position argument, the other argument is the literal file name, including any colons.  For a single document argument, an existing file with the exact name takes precedence over a colon suffix.  Use `--focus PATH[:LINE[:COLUMN]]` to select an initial file and position in any review, including resumed sessions.  Paths may be relative or absolute and must belong to the review.  An exact reviewed path takes precedence over a colon suffix; plans and active attachments also accept their original source path.  To open a summary attachment first, pass both `--attachment '<directory>/REVIEW_SUMMARY.md'` and `--focus '<directory>/REVIEW_SUMMARY.md'`.  Lines and columns are positive, 1-indexed new-side source coordinates.  Columns count characters in the original line, as in file references.  When the column has visible text, it stays highlighted until the cursor leaves the line.  Missing files and unavailable lines are rejected; omit the line for binary or deleted files.

For read-only browsing, `critty view DIR` and `critty DIR` start Files and Search at DIR.  Use `--focus PATH` to expand a folder or open a file at an optional line and column under DIR.  For example, `critty --focus src .` selects the expanded `src` folder, and `critty view --focus main.go:12 src` opens `src/main.go`.  Pass an absolute path or a relative path.  Critty checks relative paths from the working directory first, then from DIR.  The target must be inside DIR or an attachment.  Each `--attachment FILE` pins a file in the viewer.  Attachment paths are relative to the invocation directory and can be outside DIR.  Use the original attachment path with `--focus` to select it.

Explicit focus applies only to that invocation.  `--focus` wins over a document's positional coordinates.  Otherwise later rounds focus the first visible thread, in file and display order, with a new reply from another author.  Scope and tab order remain unchanged.

### Images

Git image previews use the reviewed snapshot, including deleted images.  A supplied patch can preview SVG from complete XML.  To review raster pixels alongside a patch, attach the image file.

To diagnose previews, run `critty doctor` in the review terminal.  In tmux, probing needs exactly one receiving client with the review pane selected.  The pane's effective `allow-passthrough` setting determines which clients count: `on` includes clients displaying the window, and `all` also includes clients sharing it in the background.

Relative Markdown image paths resolve from the document or attachment's original location.  Git references must stay inside the repository.  Remote HTTPS images require a matching global [`remote_image_hosts` entry](configuration.md).

Comment images read current local files: ordinary relative paths use the review's working directory, `attachments/` paths use the session directory, and absolute paths may be outside the repository.  Follow the finish output's base directory when reading them.  `critty` covers reading images before approval cleanup.

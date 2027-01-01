# Changelog

## Unreleased

## 4.4.2

### Security

- Filter 8-bit terminal control sequences from rendered views so text in a preview cannot send those commands to the terminal.

### Fixed

- Includes a fix for recursion limit handling in the regular expression engine.

[Dependency update](https://github.com/crittylabs/critty/pull/124)

## 4.4.1

### Fixed

- Project Search in the viewer checks the first 4 KiB of matching files to skip binary files such as JAR archives.
  Project Search and incremental search across Files reuse recent checks for unchanged binary files.

## 4.4.0

### Move seamlessly from Incremental Search to Project Search

- Press `C-x /`, `M-#`, or `F3` during Incremental Search to search the whole project with the same query and matching options.
- Use `M-p` and `M-n` in either search to recall queries from both.  Project Search saves a query when you press Enter or use its results.

### Syntax highlighting

- Two more kinds of files now have syntax highlighting in previews and diffs.
  - In `go.mod`, spot directives, versions, replacement arrows, and comments.
  - In `.*ignore` files such as `.gitignore`, comments and leading `!` markers stand out while patterns keep the terminal's default text color.

### Preview images in place

- With Images on, Critty caches the dimensions of images, Mermaid diagrams, and math expressions.  When you return to a file, it reserves that space before the previews load, so text stays put unless their size changes.
- Previews load faster when you switch files or views.  Critty reuses cached PNGs instead of encoding the same image again.
- See a preview below a self-contained `<svg>` element written directly in a Markdown document.

### Restart Critty

- Press Enter with the Executable field empty in Reboot to restart with `critty` from PATH.  The field now shows `critty` as a dimmed placeholder.  Previously it looked like typed text, but pressing Enter produced an error.

## 4.3.0

### Review with screenshots and fewer interruptions

- See embedded screenshots beside the diff in the Story sidebar, including images in untracked scratch directories inside the project.  Attached documents resolve images within their own project.  Attach a screenshot to preserve its reviewed pixels on resume or include an image from outside that project.  [Review with a Story](https://github.com/crittylabs/critty/blob/v4.3.0/docs/reviewing-changes.md).
- Start reviews opened by Codex or Claude Code in **Restricted** mode when the checkout has no trust decision.  You can comment and approve while restricted.  Use the header to decide about trust when a feature requires it.  Existing decisions still apply, and starting a review saves no new decision.  [Project trust](https://github.com/crittylabs/critty/blob/v4.3.0/docs/configuration.md#project-trust).
- The Codex second-opinion integration uses MCP Python SDK 2.4.1.  `critty doctor` checks the version bundled with the integration.

### Browse files and folders

- In `critty view`, move through Files to preview each item in the content pane.  Press Enter to focus it.  In Files, use `n` and `N` to cycle pinned tabs.
- Keep SmartCase, Lines, Caret, and Images visible while directory previews load.  The same Lines setting applies to files and directories, and numbering starts at 1 for the directory entries after a folder note.
- Comments and leading `!` markers are highlighted in Git, ripgrep, fd, and Resilio Sync ignore files.

### Fixed

- Open HTTP and HTTPS links in the default browser, including from restricted projects.  Remote image embeds open in the lightbox when a preview is available and in the browser otherwise.
- See the resolved path before a local link opens a file in the default desktop application.  The confirmation applies to that open only.  Embedded videos with a recognized media signature can play directly.
- Keep spaces visible at soft wraps in code and diffs, so adjacent words do not appear joined across rows.

## 4.2.0

### Browse and review symbolic links

- Open symbolic links using the destination project's settings and trust, including Obsidian Bases queries.  In Files, inspect the stored path of a link in amber and follow it into the same or a separate viewer.
- Review changes to symbolic links and follow either side of the diff.  Diffs also show type changes between links and files, including binary files.

### Browse and search files

- Show ignored files with the shared Ignored control in Files and Search.  Ignored filenames use muted colors.  Tracked files and non-ignored dotfiles remain visible by default.
- Continue incremental multi-file searches from directory indexes into file contents.  Repeating or wrapping the search skips the indexes.

### Help and reboot

- Open keyboard Help with `M-?` from dialogs, pickers, and searches.
- Edit global settings with `M-,` and reboot from the Exit menu (`Q` or `C-x C-c`) to apply changes or load an updated executable.  Saved reviews and waiting agents continue in the same terminal.

### Rendering and responsiveness

- Faster cursor navigation in large code diffs, attachment navigation, and comment editing.
- Preview pasted images in comments on attachments outside the project, including scratch Story documents.
- Show missing-final-newline markers on both sides of diffs.
- Correct directory preview colors when the terminal background is detected after the initial render.

## 4.1.0

### Navigate Markdown tables

- Press `T` or click the small triangle that appears when you hover over a cell to enter table mode.  Click the triangle again to leave table mode.  Move between cells in all four directions, following the displayed row order.  Click a cell to focus it at the clicked text position.  Sorting and column resizing operate on that cell's column.  Toggle horizontal row lines with `-`, `_`, or a click on a horizontal rule, keeping the row above the clicked rule in place where possible.
- Select the complete cell with `M-h` and copy its Markdown text with `M-w`.  Switch to Caret browsing or start an incremental search from the cell.  Table mode ends when the caret or accepted search match leaves the table.
- Select rectangular cell ranges with Shift and the arrow keys or by dragging from cell padding.  Copy the selected cells as a Markdown table with the original column headers.  On local macOS, the clipboard also carries an HTML table of the exact selected cells for spreadsheet applications.  Drag from text or use Caret browsing to select individual characters.
- Browse Story attachments in the sidebar using Caret and incremental search, including outside tables, while keeping your location in the reviewed file.

### Select ranges with Shift and arrow keys

- Use Shift+Up/Down to select source lines, or Shift with any arrow key to select text in Caret browsing, including in tables and Story attachments.  Shift+Left/Right starts Caret browsing from the line cursor.  Use `C-u` / `C-d` for half-page navigation.

### Fixed

- The line cursor in Markdown tables no longer highlights the optional horizontal lines between rows.
- Dragging to select text responds faster, especially in long Markdown tables.  The selection stays inside a cell's left border on wrapped rows.

## 4.0.0

### Project trust

Critty 4 introduces [project trust](https://github.com/crittylabs/critty/blob/main/docs/configuration.md#project-trust) so you can inspect unfamiliar files before allowing external commands to run.  When you first open a project, Critty asks whether to trust it and shows examples of the filters enabled there.

- **Trust** lets Critty run Markdown fence filters, including filters you enable later, and launch registered applications.  **Restricted** lets you read and review files, open your editor with `M-e`, and render local images, Mermaid and RaTeX.  Critty skips filters, applications, external link openers, remote images, LaTeX, project prompts and Git text conversion in restricted projects.
- Choose **Trust once** to grant trust for the current Critty process or **Untrust once** to stay restricted for this visit.  Both preserve saved settings.  Pass `--trusted` or `--untrusted` to override trust for a viewer or review invocation, including when recording demos.  Linked child viewers make their own trust decisions.
- Click **Restricted** or press `M-T` to change your decision in place.  Use `critty trust [DIR]` and `critty untrust [DIR]` from the command line, `critty trust --show [DIR]` to check the current status, and `critty trust --reset [DIR]` to forget a saved decision.  Grant trust before loading a diff if you want Git text conversion.
- Set `trust_codex = true`, `trust_claude = true` or `trust_mise = true` to accept existing trust decisions from those tools for the same project.  When Codex or Claude Code launches Critty in a trusted project, Critty can offer to enable inheritance if the corresponding preference is unset.  Saved Critty decisions take precedence over inherited trust.

### Migrating project settings

**Breaking change.**  Critty ignores project `.critty.toml` files, even in trusted projects.  Review the settings you want to keep before moving them to `~/.config/critty/config.toml` or `config.d/*.toml`, where they apply across projects.  Relative `file:` prompt paths now start in the user configuration directory.

When installing with Go, use `github.com/crittylabs/critty/v4/cmd/critty`.  Rerun the skill installer with `--force` to refresh your agent's instructions.

### Browse and follow links

- Set [`root_markers`](https://github.com/crittylabs/critty/blob/main/docs/configuration.md#project-roots) to identify projects by file or directory names such as `.project` or `.svn`, including individual monorepo components.  A file uses its parent directory's project, even if the file itself is untracked.  Directories inside a Git worktree with no tracked files below them can be browsed as independent projects with their own trust and ignore rules.  Directory viewers and tree reviews preserve the selected directory as their scope.  Git diff views and reviews always cover the worktree.
- Folder previews render Mermaid, math and images from the README or folder note, just as when opening the document directly.  Press `I` to toggle the previews.  Follow Markdown and Wiki links, including those generated by Obsidian Bases queries.  Back and Forward restore your position in the folder note or directory index.  Links throughout the viewer respond to clicks on either cell of a wide character.
- Follow directory links outside the review's file tree and open images outside the current project in a child viewer.  Opening an image requires trust in the destination project.  Close the viewer to return to the original session.
- Assign keys to [application presets or custom commands](https://github.com/crittylabs/critty/blob/main/docs/configuration.md#applications) in `keybindings.applications`.  Press `a` and the assigned key to open a file or directory from Files, a content tab or Outline.  `M-e` also follows the selection in Files and Outline.
- Return from your editor to automatically reloaded live files, reviews and folder previews, including when Watch is off.  Unchanged content stays in place, and reloads preserve the cursor and scroll position where possible.
- See the [Obsidian guide](https://github.com/crittylabs/critty/blob/main/docs/obsidian.md) for supported Markdown extensions, community plugins and ways to display Bases and DataviewJS results.

### Read Markdown and copy references

- Long Markdown frontmatter shows five physical body lines by default, with scroll controls and automatic expansion when you enter it or review changes inside it.  Set `max_frontmatter_lines` to adjust the limit or use `0` for unlimited display.  Authors can place a `# ...` comment after essential metadata to keep those fields visible.
- Move over rendered Mermaid diagrams and multiline formulas in one line-cursor step.  The gutter shows the first source line's number, and brackets remain connected when line numbers are hidden.
- Copying source lines, selected text, code blocks, links or file references briefly highlights the copied content.  File references highlight the filename and referenced line numbers.  Press `@` with a line range selected to copy a reference to that range.

### Read review feedback

- Look for the same speech bubble in both gutters, Files and file tabs to find open threads.  A green checked bubble (✅ without Nerd Font) marks resolved threads in the right gutter, Files and file tabs.  The footer shows when you can press `j` to read a resolved thread.
- Frontmatter, comment threads and scrollable file and answer lists share a visible-range indicator such as `1–10/30`.  Inline threads and dialogs use the bottom border to save space.
- Comment lists retain the terminal background in light and dark schemes so the text remains readable.

### Diagnose missing output

- Move to the affected source to see why a filter, image or preview command failed, or why Critty skipped a filter or LaTeX in a restricted project.  The error appears alongside the footer's keyboard guide.  Image errors identify the 5 MiB size limit or project boundary when applicable, and command failures, including application launches, show a short excerpt from standard error when available.
- Run `critty doctor` to check Markdown fence filters and applications, including unused presets.  It reports project trust without prompting.  Both `doctor` and its `check` alias skip startup migration, isolate Python imports and run availability tests in a private temporary directory.

## 3.4.0

### Step through and follow links

- Press `L` in a Markdown file to step through its links.  The focused link shows where it leads, and you can open it or copy its destination or text with the keyboard or the mouse.  Searching and link stepping continue from each other's position.  See [Step through links](https://github.com/crittylabs/critty/blob/main/docs/reading-and-navigation.md#step-through-links).
- Follow links to documents outside the project.  Critty asks whether to open the document in a read-only viewer rooted at its own project, such as an Obsidian vault, and returns to where you were when the viewer closes.  Images keep opening in the Lightbox, and other files such as recordings in their applications.  Links in a document opened through a symbolic link now resolve from the document's real location.

### Work on Markdown tables

- Press `T` on a Markdown table to sort it, resize its columns, and show lines between its rows from the keyboard.  This replaces the earlier sorting keys; see the new Tables section in Help.
- Drag a column divider to resize a column, or double-click it to fit the longest cell.
- Wrapped table cells show where they wrap, as wrapped lines do.

### Added

- A SmartCase switch in the footer turns smart case off when searches should match case exactly.  It applies to incremental search and project search, and the configuration can set its initial state.
- Inline HTML such as `<b>`, `<i>`, `<u>`, `<s>`, `<code>`, `<mark>`, `<a href>`, `<abbr>`, and `<ruby>` is shown as formatting in Markdown documents and comments.  Unmatched tags and other elements still appear as written.
- Refer to an attachment by its file name with `@@name`, as in `@@notes.md#L12`.  Copying a reference in an attachment produces this form instead of the long internal path.

### UI improvements

- The footer guide shows the actions available at the cursor, such as following a link or copying a code block.
- A jump to a heading or from the outline puts its target near the top of the pane, so that the text below it is on screen.  See [Where a jump lands](https://github.com/crittylabs/critty/blob/main/docs/reading-and-navigation.md#where-a-jump-lands).
- A notice that appears while a dialog is open is shown in the dialog itself, not only in the dimmed footer behind it.
- Go to line shows the range of line numbers, and a number past the end goes to the end of the file.
- The project Search form shows its matching options in one clickable bar, and Help lists its keys in their own section.

### Changed

- Inserting a suggestion in the comment editor moves from `M-s` to `M-.`.
- `o` copies a Markdown code block only on its opening line, where the Copy button is.
- `RET` on a folder in Files moves to its preview, as `RET` on a file moves to the file.  Use the arrow keys or a click to fold a folder.
- Markdown fence filter results are reused when you return to an unchanged file.  Each filter's cache lifetime is configurable.

### Fixed

- `f` on a file that already has your file comment opened an empty reply to it.  It now edits your latest message while it can still change.
- Reloading a review dropped the cursor from a comment thread or form field back to the source line.
- Markdown fence filters did not run in folder previews.
- Long Markdown documents were slow to open and to redraw.
- In a long session with large screenshots, the image viewer could open empty and inline previews could go blank.
- Table columns lost their alignment when a cell wrapped at a hyphen near the column edge.
- The space at a wrap disappeared when the row before it was full, so the words on both sides looked joined.
- Ordered list numbers were colored inconsistently, and escaped list and quote markers were treated as Markdown.
- Color swatches turned black in the highlight shown on a line after a jump.

## 3.3.0

### Discuss a project with your agent

- Start a codebase walkthrough, discuss a refactor, or ask questions while you read with `critty review --tree DIR`.  Open any file in the live directory and comment on the file or specific lines.  The bundled [`critty-tree-review` skill](https://github.com/crittylabs/critty/tree/main/internal/cli/skill/critty-tree-review) can attach a Story that links to source files and continue the conversation in saved threads.  When you start from the terminal, Critty prints a command you can give your agent to pick up the discussion.
- Press `C-x C-q` in a directory view to start a tree review at the file and line you are reading, with your pinned tabs intact.  Repeat `--pin FILE` when opening a view or starting a tree review to open related live files as tabs.  Tree reviews restore their pins when resumed.
- During a diff review backed by a Git worktree, press `C-x /` to search the version you are reviewing, whether it is the working tree, index, or a commit.  Matches outside the diff appear in Files.  Comment on a reference file to pin it automatically and keep its source and thread in the review.  Incremental search includes the open reference and pinned references, and `M-e` opens committed references in a temporary checkout.

### Read Markdown and browse files

- Read live Obsidian Bases and DataviewJS results in the terminal with [Markdown fence filters](https://github.com/crittylabs/critty/blob/main/docs/configuration.md#markdown-fence-filters).  Enable presets in your user configuration for trusted directories.  The official Obsidian CLI preset runs Bases queries when the app is running.  obaq can render Bases and DataviewJS with the app closed.  Critty tries the next configured filter if one fails.  Use `M-u` to view the source, `M-r` to rerun queries, or `W` to refresh them periodically.
- Browse [Obsidian Tab Panels](https://github.com/GnoxNahte/obsidian-tab-panels#syntax) and [R Markdown tabsets](https://pkg.yihui.org/rmarkdown-cookbook/html-tabs) with clickable tabs and keyboard navigation.  Search can find text in any panel.
- Files in `critty view` omits folders with no listed files anywhere below them.  In Git worktrees, the tree honors Git's ignore rules, including global exclusions, keeps tracked files visible, and dims untracked names.  Outside Git worktrees, Files and project search follow the same ripgrep ignore rules when ripgrep is installed.

### Find and act in the current pane

- Incremental search shows which pane it is searching.  Click another pane or use `C-x` followed by an arrow key to continue the same search there.  The search buttons sit on the pane border, or below the draft in comment editors.  Press `C-s C-s` to recall the last query when switching between files, folder previews, and commit comparisons.
- Click the amber shortcuts in the footer to act on the current selection, switch to source, sort a table, open a link, or scroll wide content.  Temporary notices give way to the current shortcuts on your next action.
- Caret mode highlights selections on added and deleted diff lines.  When a line selection would cross between the old and new versions, Critty explains why it cannot extend.
- Dialogs give more space to their contents by putting the title and close button in the top border.  In text editors, `M-f` and `M-b` use the reading caret's Japanese word boundaries.  Multiline word selection uses the same boundaries.

### Share settings across machines

- Keep common settings in `config.toml` and local paths and overrides in [`config.d/*.toml`](https://github.com/crittylabs/critty/blob/main/docs/configuration.md).  Critty loads the drop-ins in filename order before applying project settings.

## 3.2.1

### Added

- Resize the focused pane with `|` or `C-x w` and the arrow keys.  Press Enter to keep the size or `C-g` to restore it.  A dashed border shows which edge moves, including when you drag it.
- Click a scrollbar to jump to the corresponding position or drag the thumb vertically to scroll.  Drag horizontally on the same border to resize the panes.

### Changed

- `critty DIR` and `critty view DIR` now start Files and Search at DIR.  Use `critty --focus src .` to expand a subdirectory while keeping its siblings visible.  To open a file in its parent directory, use `critty view --focus "$file" "$(dirname "$file")"`.  Use `--attachment` to pin additional files.  Opening a file directly still finds the enclosing project.
- When you open a file with `critty FILE` or `critty view FILE`, incremental search defaults to the current file.  Use `M-s m` to switch scope for the rest of the session.  New searches reset to regular expressions and smart case.  Recalling a query restores its matching options.
- Press `D` to see the current diff layout and whitespace filter.  Use `DS` to switch between unified and side-by-side views and `DW` to toggle whitespace filtering.  These replace `S` and `w`.  The diff and commit menus now use the terminal background with a border that follows the light or dark theme.
- Folder previews mark the end of the README or folder note with the same symbol as the file viewer.  Without Nerd Fonts, the symbol changes from `☒` to `∅`.

### Fixed

- In diffs, the ends of color badges and the dots beside color codes now show the exact source color.
- In `critty .`, dragging the Files border had no effect when no file tabs were open, including during a folder preview.
- With Nerd Fonts, clicking the second cell of the diff layout icon toggled whitespace filtering instead of switching between unified and side-by-side views.

## 3.2.0

### Project browser

- Open a project with `critty DIR` and search across its files with `C-x /` or `M-#`.  Filter by path or file type.  Browse matches in a directory tree or a list grouped by file, with formatted Markdown previews.
  - At Git roots, Search includes tracked files and non-ignored untracked files.  It uses ripgrep or a compatible `grep -E`.
- Pin files to keep them open while browsing.  With pins, Tab and Shift+Tab cycle only through pinned tabs.  In Search, use the All button to pin or unpin all matching files.
- Open a read-only viewer in another pane or window with `critty view --launcher NAME`.  The file and directory shortcuts support the same option.  Without it, Critty uses the current terminal when available and falls back to [configured and automatic launchers](https://github.com/crittylabs/critty/blob/main/internal/cli/skill/critty-cli/references/terminals.md#review-launchers) otherwise.

### Directory index

- Select a folder in Files while browsing or reviewing to open a temporary tab with links to its files and subfolders.  Follow a directory link to open another index.  The tab disappears when you switch away.
- Read the folder's README above the index.  Critty recognizes README names regardless of case and uses the first supported file in filename order.  If none is available, it looks for an Obsidian folder note such as `Notes/Notes.md`.

### Read Markdown and sort tables

- Click a table header or press `T` to cycle through ascending, descending, and source order.  Use `M-t` to sort by the next column.  Original line numbers, links, and comments stay with their rows.
- Compare numbers, byte sizes, and quantities with matching units or common SI prefixes by value.  This works within labels too.  For example, `build-2` sorts before `build-10`, and `cache 850 us` before `cache 1 ms`.  Dates sort as text.
- Spot ISO dates and timestamps in tables.  Colors vary by unit prefix, including for byte sizes in image captions and binary diffs.
- Press `u` to switch just the current line between formatted Markdown and source until you move away.  Use it to inspect matches in hidden markup or link destinations.

### Changed

- Click a folder icon or the space to its left to expand or collapse the folder without moving focus.  When you open a directory, the empty content pane prompts you to select a file.
- Read Obsidian `base` and `dataviewjs` code blocks with YAML and JavaScript highlighting.
- Inline code stands out against the current line in Markdown documents and the Story sidebar.  Highlights extend to the inside of both code edges, including when a jump briefly highlights a line.

## 3.1.0

### Browse and search local files

- Browse files with `critty DIR` or `critty FILE`.  Files starts at the nearest Git or Obsidian root, or at your home directory or the filesystem root.  Open folders on demand, reach the ellipsis to show more entries, or select `..` to go up.  Use `Tab` and `Shift+Tab` to open the next or previous file.  Incremental search with `C-s` and `C-r` searches file contents in tree order and skips unsupported files.  In other large files, it searches the first page.
- Read large text files in pages of up to 1 MiB or 10,000 lines.  Click Load more or select it and press Enter to read the next page.  When forward incremental search reaches the end of the loaded text, press `y` to read another page or `n` to move to the next file.

### Read GitHub and Obsidian Markdown

- Copy a Markdown code block with `o` or `M-o`.  When a line has other link destinations, choose Copy code from the same menu.
- Read known GitHub emoji shortcodes as Unicode emoji in formatted Markdown.  A shortcode must stand on its own, with whitespace or a text boundary on both sides.
- Read numbered footnotes in Markdown, jump to a definition, and use ↩ to return to the reference you followed.  When you open a definition directly, choose from its references.
- Follow Markdown reference links in formatted view.  Link definitions stay visible in a muted color, with underlined destinations you can open directly.
- Read Obsidian highlights in Markdown, including all six colors written with markers such as `==🔴text==`.
- Follow Obsidian Wiki links to notes, headings, and blocks.  Critty detects the vault from its `.obsidian` folder and lets you choose among matching notes.
- Identify Obsidian block IDs and empty HTML anchors by their muted bookmark labels.
- Spot inline Obsidian tags such as `#todo` and `#work/next` by their tinted background.
- Read Obsidian Tasks statuses such as `[/]` and `[-]` with Minimal-compatible symbols and plain Unicode fallbacks.
- Expand Obsidian note embeds, including headings and blocks, in formatted Markdown.  A blue bar marks the indented text, and the line number appears only on the first row.
- Preview Obsidian image embeds at a requested width with `![[image.png|120]]`.  Add a height, as in `120x80`, to fit the image within both dimensions while preserving its proportions.
- Open and close Markdown `<details>` sections with Enter or by clicking their summaries.  Sections start closed unless the opening tag includes `open`.
- Find open and closed branches and sections by the shared cyan indicators in the file tree, outline, and formatted Markdown.
- Open and close Obsidian callouts marked with `+` or `-`.  A `+` starts open, and a `-` starts closed.
- Read Markdown strikethrough written with one or two tildes.
- See swatches for HEX, RGB, and HSL values in source files and Markdown code.  Inline Markdown and ambiguous hash values use a color dot.
- Hide Obsidian and HTML comments when reading rendered Markdown, including fenced code inside Obsidian block comments such as Kanban settings.  Comments remain visible in a muted color during reviews.
- Read numbers and common signs in HTML `<sub>` and `<sup>` tags as subscripts and superscripts.

### Review a GitHub pull request from another checkout

- Choose where to review a GitHub PR by URL when the current directory has no matching checkout.  Use the current directory or enter a directory with completion.  With `ghq`, Critty offers to use a matching checkout or clone to the location configured for that repository.  Critty asks before creating a missing directory you enter.

### Changed

- See a brief highlight on activated buttons and links, including the Copy button on Markdown code blocks.
- Read unordered Markdown lists with middle dots in place of hyphen and asterisk bullets.
- See `↩` at the end of a wrapped content row and `↪` at the start of its continuation.  Both marks appear inside the borders of Markdown code blocks.
- Use Backspace or `C-h` in Files or Outline to move to the parent and keep the branch expanded.  At the Files root, these keys select `..` when it is available.
- See the line ending format (LF or CRLF) next to the file type in the header.  Paired carriage returns no longer appear as `^M` in file contents or diffs.
- Press Backspace after a trailing `/` in a path field or `@path` reference to remove one path component and see the parent directory's completion candidates.
- Use `C-c` or `C-g` to clear the current selection or close a dialog.  The footer announces when a selection starts or clears.  Use `C-x h` to select all text in the file pane or a comment editor.
- In the viewer, open the current file in your external editor with `M-e` and see updates when you return.  In a commit diff, the shortcut opens a temporary copy from the side under the cursor.
- Use a muted amber border for pending comments in light terminals.
- Hide the branch label on detached HEAD.  Pass `--topic ''` to hide both the topic and branch labels.

### Fixed

- Follow same-page links within the Story pane and see the destination briefly highlighted.  Use Back and Forward or `M-b` and `M-f` to retrace jumps within Story.  Links to other reviewed files switch the active file.
- Read the current source line above the Viewed button, even when the last line wraps in a narrow pane.
- Open videos embedded with `![]()` using **Play video** below the embed or `o` on its line.  Remote HTTPS videos use the same host allowlist as remote images.

## 3.0.0

### Upgrading from v2

- If you installed Critty with Go, run `go install github.com/crittylabs/critty/v3/cmd/critty@latest`.  Your v2 settings, saved comments, and form answers carry over.  Rerun the skill installer with `--force` to pick up the new `critty-pr` skill.
- GitHub PR reviews require an authenticated GitHub CLI 2.48.0 or later.  Run `critty doctor` to check the installed version.  Local reviews work without GitHub CLI.

### Review a GitHub pull request

- Open a PR with `critty pr <URL>`, or give its number in the local repository.  Critty fetches the commits without switching branches.  Read the author's description and CI results alongside the diff, inspect individual commits, and pick up existing threads and your pending comments.
- Ask an agent to guide you with the `critty-pr` skill.  Attach a Story, open at a selected file or line, and ask questions on a line, thread, or draft.  Questions, answers, and attachment discussions stay private.  When questions await a reply, Submit defaults to Ask AI.  The agent can draft or revise the feedback you choose to publish.  [Walk through a review](https://github.com/crittylabs/critty/blob/v3.0.0/docs/github-pr-review.md).
- Preview what will reach GitHub, including comments, replies, the review decision, thread resolutions, and files marked as viewed.  Save locally to resume later, save pending feedback on GitHub, or submit the review.  Use `critty pr submit` to publish a saved review later.
- Critty checks whether the head or base changed before submission.  Enable Watch to check in the background (every three minutes by default).  Reload in the TUI or use `critty pr refresh SESSION` to carry drafts forward.  Agents can use `critty pr fetch` and `--no-fetch` to prepare a Story against a fixed snapshot.

### Added

- Find the next place to review.
  - Search filenames in Files, headings and declarations in Outline, or threads in Comments.  Select a match to jump to it.  In the comment editor, incremental search covers the draft and earlier messages in the thread.
  - Jump to new comment locations and form answers with `F`.  In PR reviews, separate counters track open GitHub threads and unanswered Ask AI questions.
- Inspect more of a change without leaving the review.
  - Open either side of a commit diff read-only at the exact revision.  Expand up to 20 unchanged lines from either end of a gap.
  - Drag the borders between the commit log, file content, and sidebar to give a pane more room.
- Follow links and read metadata in Markdown.
  - Open linked screenshots in the lightbox from a document or comment.  Local files and images on allowed HTTPS hosts work, including GitHub attachments without filename extensions.  [Remote image settings](https://github.com/crittylabs/critty/blob/v3.0.0/docs/configuration.md#remote-image-previews).
  - Open web links in frontmatter and see issue, PR, and check states as colored labels.  When the document URL points to GitHub, user and team badges open their GitHub pages.
  - Read escaped punctuation as ordinary text in formatted documents.  Source view keeps the original spelling.
- Identify unsent feedback in Critty and GitHub PR reviews.  Draft comments and replies have a Pending badge and an amber dashed frame.  Use the trash button in a draft's header to delete it.

### Changed

- Navigate trees and wide content from the keyboard.
  - In Files and Outline, move between visible rows with `C-n` and `C-p`, navigate branches with `C-f` and `C-b`, and scroll long labels with `(` and `)`.
  - In the File pane, the same parentheses scroll wide tables and formulas while keeping the caret and selection in place.  Find these controls in the reorganized Keyboard Help.
- Track discussions and form answers while reviewing.
  - The header and Submit dialog show progress counters once there is at least one item to count.
  - Bubble marks identify comment threads.  PR threads and open Ask AI questions use a purple bubble.  Resolving an AI-only thread changes its bubble to a purple check.
  - Completed and pending marks can appear together.  Form marks turn green when all fields are answered.  The Files gutter stays visible while scrolling filenames, and narrow layouts hide completed marks first.
- Clear a radio group by clicking its selected option or pressing Space on it.

### Fixed

- Outline entries at the same depth now line up, including entries with no children.
- File references in Markdown code are displayed literally.  Write references directly in prose to make them clickable.
- After dragging a ranked branch to another row, move left or right to adjust its nesting before releasing the mouse button.

## 2.8.0

### Added

- Move through a Git range one commit at a time.  Choosing a commit or range focuses the Commit panel, where <kbd>M-n</kbd> and <kbd>M-p</kbd> select the next older or newer commit.  From a range, they select the adjacent commit outside the range.  The terminal bell and footer explain when a shortcut is unavailable.
- Follow local Markdown links to HTML elements with an `id` or legacy `<a name="...">` anchors in the viewer and in reviewed documents.
- Focus on the parts of a project or document you want to review.  In Files and Outline, you can expand or collapse whole branches, fold siblings to isolate the current branch, and compare branches at the same depth using <kbd>+</kbd>, <kbd>-</kbd>, and <kbd>=</kbd>.  Click the triangle beside an Outline entry to toggle its descendants.  See Tree controls in Keyboard Help.

### Changed

- Word diffs use punctuation to narrow highlights inside changed words.  In a unified diff with formatted Markdown, a changed inline link destination highlights the entire link.  When the destination stays the same, only the edited label words are highlighted.
- Keyboard Help opens with review and form shortcuts, starting with the key for submitting a review.
- Markdown key labels use blue-gray shades for the text, brackets, and background in light and dark terminals.  Edits inside a key label keep the word diff colors.

### Fixed

- In formatted Markdown diffs, inline code edges match the code fill.  On the current line, inline code and word-level changes use distinct shades against the cursor background.  Light terminals use a slightly darker inline code fill in Markdown documents and diffs.

## 2.7.0

### Changed

- A more compact review screen leaves room for longer filenames and makes it easier to find controls and follow comment threads.
  - The file header reaches both screen edges, and pane tabs fit together without gaps.  Dialog close buttons have rounded ends and a larger click target.  Without Nerd Fonts, the ends use half blocks.
  - See the keys for the focused thread, form item, or selection in the footer.  Warnings appear in yellow.  Click Lines, Caret, or Images to change the view.  Dialog buttons show their shortcuts, and the idle footer shows how to open Keyboard Help with <kbd>M-?</kbd>.
  - Inline threads show controls and the message count in their top border.  Each expanded message has its own frame, and a pencil marks your own posts.  Folded resolved threads take one row with a heavier rule.
  - Keyboard Help groups shortcuts by task and uses softer key backgrounds in light and dark terminals.  Press <kbd>q</kbd> to close it.
- See image status beside each Markdown image label.  A sun marks loaded remote images.  If some images on a line can be previewed, icons fill in for the others so previews stay in source order.  Lines with no usable images show only the labels.

### Fixed

- Editing a comment or reply before submission updates the timestamp on the edited message.
- Inline code in form labels stays distinct from the cursor highlight, including on ranking rows.
- Shell variables and other dollar signs in code blocks stay visible as written.  In `md` and `markdown` fences, formula previews appear below the source line and keep the frame continuous, including in split diffs.  Suggestions for Markdown files preview math in the proposed Markdown.

## 2.6.0

### Changed

- Comment threads are easier to follow across review rounds.
  - Each comment and reply has a header with the author, local posting time, and posting round.  The app header shows the current round.
  - When the commented lines change in a later round, the thread quotes the source as it appeared when the comment was posted, with line numbers and syntax highlighting.
  - Scrollable inline threads show a scrollbar even when they lose focus.
- Follow comment ranges in a single column at the right edge, with yellow for unresolved threads and green for resolved ones.  The left gutter marks the last line of each unresolved range with a yellow checkbox.
- Image changes show byte sizes in file and commit lists.  Image captions show the format, dimensions, and file size when available, including for attachments and for each side of a diff.  Raster image metadata can still appear when the image is too large to preview.
- The Rex launcher supports the stable macOS app and its bundled CLI.  It uses the pane ID and local Unix server endpoint provided by Rex.  Enable Remote Control for automatic tab switching and return.  See the [Rex launcher requirements](https://github.com/crittylabs/critty/blob/v2.6.0/internal/cli/skill/critty-cli/references/terminals.md#rex).

### Fixed

- The Add Comment dialog shows selected blank lines with their line numbers.
- Comment and reply deletion dialogs show the undo shortcut.
- Markdown heading bands and the current-line highlight end at the same column, even with a wrap limit or a comment gutter.  Side-by-side diffs keep the cursor off empty cells beside wrapped lines.
- Markdown code fences use gray borders on all four sides.  The border stays readable on the cursor row, and wide characters no longer displace the right edge.
- Form labels, copy buttons, and bold inline code keep an even fill in terminals that brighten bold text, including in 16-color mode.  A focused progress counter's underline keeps the same color across the count, space, and icon.

## 2.5.1

### Changed

- See your scroll position on the right border of Help, file and commit panes, sidebar sections, and other scrollable views.  The indicator appears when the content extends beyond the visible area.
- Binary diffs show the full size of each version, using compact labels such as `+9.8KB -2.0KB`.
- Formatted Markdown shows heading levels with block markers and full-width tinted bands in documents and diffs.  The current-line highlight follows an ATX heading's band onto the row below.  Setext underlines match the displayed title's width and color.
- Inline code uses narrow edges that let the surrounding background show through.  Fenced code blocks use reversed top, bottom, and left borders.
- When a menu or dialog dims the screen, the shading stays continuous across the block graphics in tabs, headings, and inline code.

### Fixed

- Inertial scrolling past the end of a file or Help no longer delays the next action.
- Progress counters and form badges keep the same color across the label and its edges in terminals that brighten bold foreground colors.

## 2.5.0

### Added

- In a Git range review, inspect one commit or the combined changes from consecutive commits.  Search commit messages, copy a SHA, or jump from a commit's file statistics to its diff.  Your agent can trace each comment to the revisions and lines you reviewed.  See [Selecting commits in a Git range](https://github.com/crittylabs/critty/blob/v2.5.0/docs/commit-selection.md).
- Search Keyboard Help for a shortcut or action, or scroll with the same navigation keys as the file pane.  A scrollbar shows your position in the list.
- Press <kbd>F7</kbd> or <kbd>Shift+Enter</kbd> to move a terminal cursor through file text by character or word, including individual words in Japanese sentences.  Select part of a line or several lines with the keyboard to copy the source or quote it in a comment.  In the comment editor, <kbd>Ctrl+Space</kbd> or <kbd>Ctrl+@</kbd> starts or finishes a selection.
- Resume the same review after a crash or closed terminal to continue writing your comment or reply in its original editor.  Critty saves changes to the draft every two seconds.

### Changed

- Use <kbd>M-B</kbd> and <kbd>M-F</kbd> to go back and forward through visited locations.  In the file pane, lowercase <kbd>M-b</kbd> and <kbd>M-f</kbd> move by word while caret browsing is on and keep their usual shortcuts when it is off.
- Menus and dialogs mark each hidden image with a tinted background and a centered picture icon.
- YAML timestamps use the same color for the `T` separator and time zone in source files, Markdown frontmatter and commit details.
- The tab bar shows hidden tabs as a compact `+N` count, leaving more room for filenames.
- A thin divider follows the project name in the review header when there is no topic.

### Fixed

- Short commands and paths in Markdown now move to the next line together with their padding, including inside lists, blockquotes, and table cells.  For example, `ls -a` stays on one line when it fits.  Longer code spans still wrap within the available width.
- Clicking empty space below the file tree focuses Files and keeps the current file selected.
- Markdown code blocks now shade the left border, including both corners.
- Removed attachments no longer appear among files that left a Git review.  If no files can be compared with the previous submission, pressing <kbd>D</kbd> explains why the view stays unchanged.

## 2.4.3

### Changed

- Form labels highlight required fields, defaults, and consent.  Select-all controls highlight their state and how many consent items they include.
- Comment and form progress counters have individual labels in the header and Submit dialog.  An empty comment count uses a neutral color.
- With Nerd Fonts off, tabs, header controls, and buttons use half-block edges.

### Fixed

- Fixed awkward line breaks caused by relying on spaces to wrap Markdown paragraphs and form labels in languages such as Japanese and Chinese.
- Wrapped form labels now line up under the label text, with the same background alignment on every row.

## 2.4.2

### Fixed

- Markdown image previews that went blank during rapid scrolling in tmux now retry automatically.
- Reloading a document or review attachment after scrolling with the mouse wheel keeps the reading position, including within an image preview.

## 2.4.1

### Changed

- Markdown tables use spare pane width for long columns, so descriptions wrap less in wide terminals.  Short columns keep their natural widths.

### Fixed

- Rapid mouse-wheel scrolling could delay clicks and keystrokes behind repeated screen redraws.
- Forms now line up with other files at the same depth in the Files sidebar, including when a neighbor shows its Viewed checkbox.

## 2.4.0

### Added

- Compare a revision with the previous submission in Git, document, and plan reviews.  From the second round, click **round** or press <kbd>D</kbd> to see what changed since you submitted feedback.  Choose **all** to return to the full review.  Staged reviews compare the submitted index snapshots.  The comparison requires complete text on both sides for previously reviewed files.
- Follow a Markdown **Story** beside the diff.  Follow a link to the lines it explains, then use the orange backlink to return to the passage.  You can also quote or comment on the walkthrough.  Agents use [critty-story](https://github.com/crittylabs/critty/blob/v2.4.0/internal/cli/skill/critty-story/SKILL.md) to explain decisions that need context and update the Story as a review progresses.  You can also supply your own with `--story`.
- Mark finished files **Viewed** in the Files sidebar, or mark a file and advance with its lower-right checkbox.  Marks survive resuming and clear when the reviewed content or diff changes or a thread opens.  Navigation keeps unresolved threads and forms within reach.  The header shows the current file's change counts.
- Quote a word, phrase, or multiline selection in a document, diff, or Story.  Orange links connect the quote to its thread in both directions and survive resuming.  If the source moves and the quote can no longer be matched, the comment keeps the original text.
- Link to exact source columns with `@path#L30:20-21`, including in Markdown links.  File references in comments, replies, and attachments add backlinks at their destination.  Open a link or choose among links on the line with <kbd>o</kbd>.  Links can follow punctuation or symbols, and existing space-separated references still work.
- Start at a line or column with `--focus path:30:20` or place `+30:20` before or after a document path.  An exact file name takes precedence over a location suffix.  Jumps leave reading room below the target, briefly highlight the line, and keep the specified columns highlighted until you leave it.
- Compare rendered Markdown side by side in Split, including tables.  Press <kbd>M-u</kbd> for the source diff and word-level highlights.  Preview standalone `.mmd` and `.mermaid` diagrams above their source and click to enlarge.
- Copy a fenced code block or frontmatter with **Copy** on its opening rule.  Press <kbd>M-h</kbd> to select a paragraph in a text file, or a heading, list item, or code body in formatted Markdown.  On a delimiter it selects the whole block.  For a list split by nested items, a comment covers the contiguous selection under the cursor.
- Detect the language beneath template suffixes such as `.py.tmpl`.  Customize the suffixes with `syntax.trim_suffixes` and match project-relative paths with patterns such as `nginx/**/*.conf` in `syntax.files`.  Syntax highlighting now uses Chroma v3.

### Changed

- Markdown parsing and table redraws do less work during navigation.  Fences and frontmatter have labeled opening rules with rounded corners, and Nerd Font mode marks image labels with a picture icon.
- A muted end-of-file marker follows the last character when the file has no final newline.  Otherwise it appears when you move to the row after the final newline, which uses the same cursor background as a source line.

### Fixed

- Opening a file or comment containing malformed ANSI escape sequences could crash the terminal renderer.  This release includes the [Bubble Tea fix](https://github.com/charmbracelet/bubbletea/releases/tag/v2.1.3).
- Read images from earlier comments inline while replying.  Markdown headings, quote bars, and list markers in comments use the same highlighting as in documents.  HTML `<br>` tags produce visible line breaks in Markdown text and table cells.
- See **Resolved** take effect before the thread folds, navigation advances, or Submit opens.  Form choices also show the selection before moving to a follow-up input.
- Open comment drafts in an external terminal editor from demos and inline patch reviews, including with <kbd>M-E</kbd>.
- Unavailable image previews stay at **N/A** during navigation.  Press <kbd>I</kbd> to check again.
- Identify an invalid custom finish prompt at startup.  If the selected prompt fails during submission, correct it and retry in the same review.  Finish-prompt and link-opening errors explain the problem and ring the terminal bell.

## 2.3.0

### Added

- Reorder items in a nested form ranking, move them between parents, or change their nesting depth.  Each move keeps the item and its descendants together.  Agents receive both the ranked order and the parent relationships.  Form authors can fix items in place, cap the depth below an item, or keep items within an allowed range of levels.
- Press <kbd>M-u</kbd> or click the syntax name in the file header to switch between formatted Markdown and its syntax-highlighted source.  Source view keeps markup and table spacing as written and uses a subdued color for cell separators.
- Use the same highlighting for Markdown source references and suggestions, including suggestions for lines that contain code fences.

### Changed

- Undo and redo now cover review actions, ranking moves, and successive text edits with the same shortcuts.  Undo with <kbd>C-/</kbd>, <kbd>C-\_</kbd>, <kbd>C-z</kbd>, or <kbd>M-z</kbd>.  Redo with <kbd>M-\_</kbd> or <kbd>M-Z</kbd>.
  - In reviews, undo a resolution or deletion.  Deleting a comment or reply returns to the last line of its range.  Undo there to restore the thread, then redo to delete the same comment or reply again.  The footer offers both actions, and <kbd>C-y</kbd> also redoes the action during review navigation.
  - Each ranking keeps its own history.  One drag from pickup to drop counts as one move, as does each keyboard move.
  - Each open text field keeps up to 100 edits.  <kbd>C-y</kbd> still yanks from the kill ring.
- Page and half-page keys scroll the content pane while keeping the current line if it is visible.  When the current line leaves the pane, it moves to the second visible row from the top when scrolling down or from the bottom when scrolling up.  At a scroll limit, half-page keys move the current line by half a page and full-page keys move it to the beginning or end.
- The row after a final newline appears without a line number and uses reverse video when current.  The file header shows the source line count and labels that cursor position EOF.
- Find unanswered form fields and unresolved comment threads by the gold dot in the gutter.  Colored brackets identify ranking and radio-button groups, even when their rows are separated.

## 2.2.0

### Added

- Read Markdown tables in comments and replies with aligned columns and cells that wrap to fit the pane.
- Read HTML tags in Markdown with subdued syntax colors that adapt to the terminal background.

### Changed

- Scan the project, topic, and diff scope beside the controls in a compact Powerline-style header.  Without Nerd Fonts, the header uses single-column text symbols.  The file row shows the Git project and branch, file position, and progress through the file when space permits.  The selected line range has an orange background.
  - The Diff group shows the layout and whether whitespace changes are ignored.  Click the layout symbol to switch between unified and split, or click Diff to toggle the whitespace filter.
- When Nerd Fonts are disabled, see `M` for modified text files and `R` for renamed text files alongside the line counts in tabs and file lists.
- Added and deleted lines use background colors that adapt to the terminal, with stronger color on changed words.  Syntax colors with low contrast are adjusted against the diff background.
- Clouds after remote Markdown image labels show whether images can be downloaded, have loaded, or failed to load.  With Nerd Fonts, a crossed-out cloud also identifies images outside the download allowlist.
- Reuse downloaded images when scrolling back to them or reopening a document.  The disk cache discards the least recently used images first and defaults to 256 MiB.  Set the global `remote_image_cache_max_bytes` to change the limit or use `0` to disable caching.  See [remote image previews](https://github.com/crittylabs/critty/blob/v2.2.0/docs/configuration.md#remote-image-previews).

### Fixed

- Keep Markdown table borders aligned when horizontal scrolling cuts through a wide character.
- Preserve truecolor in tmux when the client advertises RGB through terminal features.

## 2.1.0

### Added

- Preview remote HTTPS images in Markdown and comments using the global `remote_image_hosts` allowlist.  It supports exact hostnames, dot-prefixed subdomain suffixes, and `*` wildcards within DNS labels.  Each redirect must match the same allowlist.
- Use the horizontal mouse wheel over a truncated row in the Files sidebar to read its full name without opening the file or moving the selection.
- Paste from the system clipboard with <kbd>M-v</kbd> anywhere <kbd>C-v</kbd> already pastes, including images in comment editors.

### Changed

- Markdown headings in the document use distinct colors for each level.  Fourth-level headings use upright text.
- Outlines match the source pane's colors in light and dark terminals.  Markdown headings follow their level colors.  Code declarations use syntax colors for names and keywords, with neutral punctuation in Go method receivers.
- External web links use the Octicons external link marker when Nerd Fonts are enabled.
- **Line selection** uses a distinct background across the pane, including the line-number gutter.  A blue bar next to the line numbers marks every selected line.  Diff colors stay visible in the text.
  - Drag from anywhere in the line-number gutter to select a range.
  - Hover over a line number to reveal an add-comment button.  Click the button, the current line number, or any line number in the selection to comment.
  - Press Space to check form boxes and the topmost option of each choice group in the selection.  Press Space again to clear them.

### Fixed

- SVG changes in supplied patches show inline Before and After previews when complete source snapshots are available.  In Split View, SVG previews align with the source columns and their divider.  Incomplete patches keep the XML diff visible.
- SVG previews support self-contained SVG icons embedded through data URLs, including coverage badges.  Embedded documents receive the same resource validation as the outer SVG.

## 2.0.1

### Fixed

- Large reviews stay responsive while the mouse moves.  Drawing hidden file tabs no longer delays keyboard actions such as opening the submit dialog with <kbd>q</kbd>.
- Large reviews open faster by loading diffs and staged or committed file contents in batches, without rereading documents for the saved review snapshot.  Text conversions and renamed diffs retain their existing handling.
- Reviewers receive summary attachments only for meaningful implementation choices, specific checks or confirmations, or disagreements left after AI review.  The bundled agent skills have both participants resolve settled threads, keeping AI agreements in comments.  Answers to the task initiator and departures from their proposals stay open until they confirm.
- Image previews and `critty doctor` can detect image support in tmux with multiple connected clients.  With `allow-passthrough on`, only clients displaying the target window count; with `all`, clients sharing hidden windows also count.  Probing requires one receiving client with the pane selected and respects inherited settings and pane overrides.

## 2.0.0

### Upgrading from v1

- **Go installation uses a new module path**: Run `go install github.com/crittylabs/critty/v2/cmd/critty@latest`.  Release archives and mise keep their existing names.  Existing settings and saved reviews remain supported.
- **File arguments open the viewer**: Use `critty review <file>` when you want to collect feedback.  Bare `critty` still reviews Git changes.
- **Copy references with <kbd>@</kbd>**: <kbd>M-w</kbd> now copies source text or comment content; use <kbd>@</kbd> for file/line references and comment IDs.  Input fields keep their existing copy behavior.

### Added

- **Syntax highlighting and Markdown rendering**
  - **Markdown**
    - **Fenced code uses language highlighting** in documents, comments, and the comment editor.  `suggestion` blocks use the target file's language.  Multiline strings and comments keep their context; unknown languages remain plain text.  Recognized language names use the accent color, while fence markers and attributes stay muted.  The first class in `{#id .language key="value"}` can specify the language.
    - **Markdown highlighting throughout reviews**: Comment sidebars, inline threads, and reply context support bold, italic, inline code, headings, block quotes, and formatting across source lines.  Regular and emphasized text retain each author's color; links and code keep their own colors.
    - **GitHub alerts and Obsidian callouts**: Read callouts with colored left bars, tinted titles, and type icons in documents and comments.  Icons use Nerd Font glyphs when enabled.  Custom titles retain inline formatting, nested callouts keep their own colors, and unknown types use the note style.  Shared types, including `important` and `caution`, use GitHub colors.  Obsidian `+` / `-` markers are recognized; bodies remain expanded.
    - **Distinguishable external links**: HTTP(S) links have a clickable `↗` marker after their labels.  Copying retains the Markdown without the display marker.
    - `<kbd>` labels appear as `⟦X⟧` or `⟦Enter⟧` in documents and comments.  Nested combinations keep one pair of brackets per key.  Copying retains the original Markdown without the display brackets.
    - **Wrapped list items align with their text**; nested quotes repeat their vertical bars.  Callouts keep their colors across wrapped rows.  Decorative indentation and bars stay out of copied text, including in split diffs.
    - Fenced and indented code blocks have faint backgrounds across blank lines, wrapped rows, and the available text width.  Selection, search, and diff colors take priority; copying excludes decorative padding.
  - **Diff and patch files**
    - **Source-language highlighting and side-by-side view**: Read standalone diff/patch files and review attachments with syntax colors and red/green change backgrounds.  Toggle the layout with <kbd>S</kbd> or Split.  Unified remains the default; narrow panes fall back to it.  Git changes to a patch file keep their existing outer diff without a nested split.
    - **Consistent Markdown highlighting**: Markdown in diffs uses the same heading and inline text styles as the document viewer while keeping the source syntax visible.
  - **Custom syntax associations**
    - Map code-fence language names and filename patterns to supported languages in global or project settings.  Associations control highlighting, supported outlines, and Markdown rendering; project rules take precedence.  See [configuration](https://github.com/crittylabs/critty/blob/main/docs/configuration.md#syntax-associations).

- **View mode and reading layout**
  - **Use Critty as a full-featured terminal viewer for Markdown, source code, and images.**  `critty <file[:LINE]>` opens a read-only view in the current terminal without saving a review or migrating stored data.  Use `critty review <file>` to collect feedback.  Bare `critty` still reviews Git changes, and `--session` still resumes a saved review.
  - Follow local file and heading links within the viewer, reusing existing tabs when available.  Back and Forward restore documents and reading positions, with up to 64 visits in memory.  Web links open in the browser; unsupported files offer external opening.  Browsing saves no review or history files.
  - Toggle line numbers in view or review mode with <kbd>#</kbd> or Lines, keeping a one-column marker gutter.  View mode hides numbers by default; reviews retain them.  Set `line_numbers` to override the default.
  - Set `max_wrap_width` or pass `--max-wrap-width` to cap text wrapping without shrinking the pane or changing source coordinates.  By default, text uses the available width; `0` means no limit.  See [configuration](https://github.com/crittylabs/critty/blob/main/docs/configuration.md#reading-layout).
  - Single-file views omit the file tree and Comments sidebar.  They show only Outline when document structure is available and use the full width otherwise.

- **Nerd Font support**
  - **Icons throughout the UI**: Identify file types, Git changes, comment and form states, and document structure with icons while keeping names, unread markers, and counts.  Select `auto`, `on`, or `off` with `nerd_fonts`; `critty doctor` reports the result and reason.  Automatic detection uses terminal signals and installed font names; `off` keeps portable symbols and labels.
  - File icons use nvim-web-devicons' light or dark colors independently of filenames.  Markdown files and outline headings share an icon.  Outline icons replace redundant declaration keywords while retaining names and Go receivers.
  - Decorate file and sidebar tabs with pointed Powerline ends.

- **Navigation improvements**
  - **Copying and references**
    - Use <kbd>M-w</kbd> or <kbd>Y</kbd> to copy selected text, the current line or selected source range, a comment body, or a complete thread with author names.  Source text and Markdown are independent of wrapping and display options.  Press <kbd>@</kbd> to copy a file/line reference or comment ID.  Both operations use the kill ring and system clipboard.  Input fields keep their existing copy behavior.
  - **Keyboard navigation**
    - **Emacs- and vi-style navigation**: Use either style for line and page movement, line selection, and horizontal scrolling in tables and block formulas.  Jump to file boundaries or either horizontal edge.  <kbd>C-v</kbd> / <kbd>M-v</kbd> and Page Down / Up scroll with two rows of overlap, keeping the cursor position while visible; half-page movement remains available.  See Help for all navigation keys.
  - **File navigation**
    - In reviews, local Markdown links jump to an existing tab first.  Otherwise, Markdown, files recognized by the configured syntax rules, and files detected as text open in the editor; other files, including videos and PDFs, use the OS default application.  Relative links resolve from the document's source directory.  Back and Forward also restore positions after following file or thread references, including links from summary attachments, without undoing review edits.  The header buttons show <kbd>M-b</kbd> / <kbd>M-f</kbd> when history is available.  See Help for all bindings.

### Changed

- **Agent handoffs**: When review discussions span several threads, bundled skills direct agents to attach and focus a decision summary with internal links to the relevant comments and source lines, including after AI review or cowork.

### Fixed

- **Markdown and diff rendering**
  - Focusing a comment or selecting source lines keeps Markdown emphasis and links visible in split diffs and deleted lines.
  - Copying across blank Markdown lines no longer adds extra closing code fences.
  - Inline code has its shaded background immediately after opening a document in a dark terminal.
  - Diff/patch additions and deletions remain distinguishable on light backgrounds, with distinct hunk and metadata colors in both schemes.
  - Thematic breaks extend across the available text width in the muted gray used for frontmatter boundaries.  They resize with the pane, select as a whole, and copy as their original Markdown.
- **Viewer UI and paths**
  - Dimmed file-tree and outline selections keep a uniform row background, including the blank space after labels.
  - Paths resolve `.` and `..` before repository highlighting and abbreviation, so `foo/../bar/notes.md` identifies `bar`.
  - Read-only views show image-preview status and its toggle even when previews are unavailable.  Navigation hints appear only when applicable.
  - Shell completion offers subcommands before filenames where ordered candidates are supported.  Explicit paths keep native file completion.

## 1.11.2

### Added

- **YAML frontmatter in Markdown**: Read document metadata with syntax highlighting.  Frontmatter keys and comments no longer appear as headings in the outline.

## 1.11.1

### Changed

- **Readable math**: Inline formulas sit closer to the surrounding text size without extra side padding, and thin strokes stay visible after rasterization.  Block formulas in document views retain their size and scroll horizontally with the same keyboard, mouse wheel, and edge controls as tables.
- **Stable previews when switching files**: Recently viewed images, math, and Mermaid diagrams remain cached.  Known preview dimensions stay in memory with the loaded document even after image data is evicted, keeping its layout stable while it reloads.

### Fixed

- **Display math environments**: Markdown formulas using display environments such as `eqnarray*` and `align*` render through LaTeX instead of falling back to source text because of nested math delimiters.

## 1.11.0

### Added

- **Math previews in Markdown**: Read `$...$` and `$$...$$` expressions as images in documents and comments, including suggestions and Markdown code blocks, in supported terminals.  Copying keeps their original TeX, and source-line navigation and review coordinates are retained.  The comment editor keeps the source with previews below it.  Single-line expressions try RaTeX found on PATH, then fall back to LaTeX plus dvipng; multiline expressions use LaTeX directly.  These optional tools are installed separately; `critty doctor` checks their executable availability.  Missing tools or failed rendering leave the source visible.  See [setup and limits](https://github.com/crittylabs/critty/blob/main/docs/configuration.md#math-previews).
- **Mermaid diagram previews**: Read fenced Mermaid blocks as diagrams in documents and comments through the optional native Merman CLI, with mmdr as fallback.  The comment editor keeps editable source with a preview below it; copying and review coordinates retain the source.  Missing tools or rendering failures leave the source visible.  `critty doctor` checks renderer and font-selection tools.  See [setup and compatibility limits](https://github.com/crittylabs/critty/blob/main/docs/configuration.md#mermaid-previews).
- **SVG image previews**: Preview SVGs in Markdown, comments, editors, and the lightbox using `rsvg-convert`, Merman, or resvg found on PATH, in that order.  SVG file reviews retain the XML source and line coordinates below the preview, including saved attachment snapshots.  <kbd>I</kbd> / <kbd>M-i</kbd> toggle SVG with other images; missing or failed conversion leaves the source visible.  See [limits and supported resources](https://github.com/crittylabs/critty/blob/main/docs/configuration.md#svg-previews).
- **Preview tool installation**: Run `critty install tools` to set up missing SVG, math, and Mermaid renderers with an existing mise or Homebrew installation.  `critty doctor` suggests the relevant install command when preview tools are missing.  Select individual features or a package manager, and inspect commands with `--dry-run`.  mise is preferred automatically; Homebrew's math setup uses the full TeX Live distribution.  Existing PATH tools and renderer settings are kept.  See [setup and requirements](https://github.com/crittylabs/critty/blob/main/docs/configuration.md#install-preview-tools).

### Changed

- **Preview controls while writing**: Press <kbd>M-i</kbd> (<kbd>Alt+i</kbd>) or click **Images** in the comment editor to show or hide image, math, and Mermaid previews without changing the text.  Outside input, <kbd>I</kbd> and <kbd>M-i</kbd> both toggle them together.
- **More room for review content**: Footer key hints use at most 5% of terminal height, capped at two rows.  They remain hidden at 21 rows or fewer.  Omitted hints are marked with `…`; open Help for the full controls.

### Fixed

- **Inline code spacing**: Markdown code spans now normalize embedded newlines and surrounding spaces according to CommonMark, avoiding extra padding from the original markup.

## 1.10.1

### Added

- **Rex review tabs**: Agents running in Rex can open reviews in the same session with the new `rex` launcher.  Automatic tab selection and return to the invoking pane require the Rex app's Remote Control setting; otherwise select the review tab manually.  The launcher supports local Unix servers, including the macOS preview app's bundled CLI; `critty env` and `critty doctor` cover its terminal identity.  Agents without inherited terminal variables need a notifying terminal filter because preview capture includes scrollback.  See the [launcher requirements](https://github.com/crittylabs/critty/blob/main/internal/cli/skill/critty-cli/references/terminals.md#rex).
- **Orca workspaces**: Agents can open a Critty review in a dedicated terminal in the same local workspace through the new `orca` launcher.  It requires a Unix host with a POSIX-compatible terminal shell and the app's matching CLI; Linux uses `orca-ide`.  Terminal and chat-agent identity pin the workspace, and only the review's terminal is closed when it ends.  `critty env` and `critty doctor` cover the host.  See the [launcher requirements](https://github.com/crittylabs/critty/blob/main/internal/cli/skill/critty-cli/references/terminals.md#orca).
- **Finding Codex's review terminal**: Agents can locate the conversation in tmux, Herdr TUI, Herdr App, cmux, Zellij, and Orca without starting Codex through a wrapper.  Critty enumerates reachable local muxes and searches visible panes for a fresh marker, with bounded parallel searches.  Filter notifications take precedence; multiple matches or unread candidate screens prevent an uncertain selection.  The wrapper remains useful for custom connections and client hints.  See the [marker requirements and fallbacks](https://github.com/crittylabs/critty/blob/main/internal/cli/skill/critty-cli/references/terminals.md#terminal-marker-requests).

### Changed

- **Checklists and optional answers**: Ordinary Markdown checklists use cyan boxes, with completed text dimmed.  Optional form items use cyan status markers and counts in tabs, Files, the header, and the Answers list, plus cyan notices and attention borders in Submit dialogs.  Required items remain red, and cyan adapts to light and dark backgrounds.

### Fixed

- **Review colors in multiplexers**: Reviews opened in a pane or tab no longer become monochrome when the multiplexer server inherits `NO_COLOR` from an agent.  All launcher-generated TUI commands clear it, including commands supplied to custom launchers; foreground reviews and other commands still honor it.
- **Image previews after returning to a review**: A review opened in a background tmux pane could stay at `Images: N/A` until you pressed a key or clicked.  Returning focus or moving the mouse over the review now retries the detection that tmux had withheld.  Focus events require tmux's `focus-events on`; Critty leaves that server setting unchanged.

## 1.10.0

### Added

- **Waiting status in your terminal**: While a review waits for you, Critty reports that it is blocked through the [Program Status Protocol](https://www.superlogical.com/rex/docs/build/program-status) (OSC 7501), naming the project, branch, and topic; approval requests with consent items report a permission request, other reviews a question.  Terminals and agent inboxes that read it, such as the Herdr desktop app, cmux, iTerm2, and kitty, mark the review as needing attention and clear it when the review ends.  Inside tmux, the report reaches the outer terminal when `allow-passthrough` is on.  Other terminals ignore it.
- **Herdr desktop app**: If you chat with your agent in the [Herdr](https://herdr.dev/) desktop app, reviews open in the same space and return focus to your chat when you finish.  The `herdr-app` launcher requires the `hc` command installed by the app.  On a remote machine connected with `hc machine`, where `herdr-app` is absent, reviews open in the space without taking focus; terminals outside an app window fall back to a desktop terminal.  Image previews work in the app.  Keyboard Help covers tab and pane navigation, `critty doctor` checks the app connection and current terminal, and `critty env` identifies the app in `CRITTY_TERMINAL_APP`.  See the [launcher requirements](https://github.com/crittylabs/critty/blob/main/internal/cli/skill/critty-cli/references/terminals.md#review-launchers).

### Changed

- **Yes-or-no decisions**: When an agent needs you to settle a question either way, the [critty-approval](https://github.com/crittylabs/critty/blob/main/internal/cli/skill/critty-approval/SKILL.md) skill now asks it as a required choice with a Yes and a No option instead of a single checkbox, so leaving the box unchecked no longer reads as a silent no.
- **Herdr TUI naming**: Documentation, `critty doctor`, launcher messages, and Keyboard Help now say Herdr TUI, the terminal app, since the Herdr desktop app does not share terminals with it.  The `herdr` launcher name and `HERDR_*` variables are unchanged.

## 1.9.0

### Added

- **Improved search experience**: Regexp search accepts backreferences and lookaround, such as `([a-z])\1` or `foo(?=bar)`, through the [regexp2](https://github.com/dlclark/regexp2) engine in RE2-compatible mode, so existing patterns keep working.  A pattern that backtracks for too long on a very long line stops after a short timeout and shows `[match timed out]`.  Queries are remembered per repository, shared across its worktrees, with their regexp, word, and case-folding settings: press <kbd>M-p</kbd> / <kbd>M-n</kbd> in search mode to recall them, or <kbd>C-s</kbd> <kbd>C-s</kbd> for the most recent one.  <kbd>M-e</kbd> edits the current query in place with the usual line-editing keys.  History is saved under `$XDG_STATE_HOME/critty`; demos keep it in memory only.
- **Undo**: Press <kbd>C-z</kbd> (or <kbd>C-/</kbd>) to take back a review action or a text edit.
  - **Review actions**: Undo reverts the last resolve made with <kbd>r</kbd>, <kbd>space</kbd>, or <kbd>R</kbd>, or the last deleted comment or reply, restores the thread, and moves the cursor back to it, so <kbd>R</kbd> followed by undo returns to the thread it left, even from the Submit dialog it opened.  <kbd>C-y</kbd> redoes the action as if its key had been pressed again.
  - **Text fields**: In the comment editor and single-line inputs, undo restores the text before the last deletion, overwrite, or paste, such as a word killed with <kbd>C-w</kbd>, a selection replaced by typing, or a stray <kbd>C-y</kbd> / <kbd>C-v</kbd>; pressing it again returns to the edited text.  One step is kept.
- **Mouse selection in input fields**: In the comment editor and single-line input fields, click to place the cursor, drag to select text, and copy the selection with <kbd>M-w</kbd> or the `Copy` button; <kbd>esc</kbd> cancels the selection.  The comment editor also selects with Shift and the arrow keys.  Typing or deleting replaces the selection, <kbd>C-v</kbd> pastes clipboard text, and single-line fields share the kill ring with the comment editor.

### Changed

- **Branch context**: The current Git branch appears beside the project name, making reviews across worktrees easier to distinguish.
- **Compact, readable file navigation**: File navigation stays readable in small terminals by omitting redundant path components and making important parts of project paths stand out.  When space is tight, colored change markers replace line counts.
- **Faster large reviews**: Moving the cursor through a file re-renders in a few milliseconds even for thousands of lines, and word diffs of Markdown no longer re-render their changed lines on every keystroke.  Reviews with several large files highlight them concurrently at startup, and the Files sidebar outline reuses the syntax highlighting pass instead of lexing the file again.

### Fixed

- **Readable syntax highlighting**: Characters the syntax highlighter cannot classify use ordinary text colors instead of dark error backgrounds, including punctuation in TOML multiline strings.
- **Preserved form decisions**: The [critty-approval](https://github.com/crittylabs/critty/blob/main/internal/cli/skill/critty-approval/SKILL.md) skill keeps each round's answers and consents before revising a request instead of losing them, and explains when changed review inputs need fresh consent.

## 1.8.1

### Fixed

- **Antigravity CLI reviews**: Skills now load within the agent's size limit, with detailed instructions in linked references.  After upgrading, run `critty install --user --force agy` to refresh them.
- **Noninteractive terminal handling**: Agent command terminals such as Antigravity CLI's no longer cause unnecessary response waits or misleading warnings in `critty doctor`.  Reviews avoid opening directly in these terminals, and terminal discovery can use the parent terminal instead.

## 1.8.0

### Changed

- **UI and UX refinements**:
  - **Compact tab bar**: Gain two rows for documents and code.  Tabs no longer jump sideways when many files are open, and colors are easier to read.  Unread dots flag updated tabs.
  - **More informative Files tree**: Entries show the same review indicators as tab titles, making pending comments and unanswered form items easier to find.
  - **Clearer navigation**: <kbd>n</kbd>/<kbd>N</kbd> visits all hunks and review items, including resolved threads and answered items.  Help and footer hints are easier to follow.
  - **Fold comments with arrow keys**: Use left/right arrows to fold or unfold comments.  Enter now opens comments whose original source location cannot be tracked.
  - **Focus on reading**: View mode (<kbd>V</kbd>) minimizes every comment to a speech-bubble marker so you can focus on documents and code.
  - **Per-tab scroll positions**: Each tab remembers its document and Comments sidebar scroll positions.
- **Launcher refinements**:
  - **More desktop terminals**: Desktop reviews prefer terminals with image previews.  New launchers support kitty, WezTerm, and Alacritty; Ghostty also works on Linux.  WezTerm and Alacritty also work with Windows terminals from WSL; xterm is the final Linux fallback after `xdg-terminal-exec`.  Explicit launcher order takes precedence.  See [launcher requirements](https://github.com/crittylabs/critty/blob/main/internal/cli/skill/critty-cli/references/terminals.md#review-launchers).
  - **Reliable fallback**: Marker lookup failures, including ambiguous matches, no longer stop reviews from trying desktop or custom launchers.  SSH restrictions still apply.
  - **Steadier launcher selection**: Updated review skills help Critty consistently select a suitable launcher and guide users to configure a preferred terminal.  Startup messages and review summaries explain launcher choices and fallback failures.

## 1.7.0

### Added

- **Source outlines**: jump to Markdown headings and source declarations from the Files sidebar, including in attachments.  Supports Go, JS/TS, Rust, Ruby, Python, Swift, Kotlin, C/C++, Objective-C/C++, Java, Zig, Lua, Bourne-family shell scripts, Perl, Emacs Lisp, and VimL.  Entries follow source order, with nesting where available; Go methods include their receiver type in a flat list.  Go uses its standard parser, while other source languages use lightweight heuristics and may miss unusual syntax.  The outline follows the cursor, and short outlines leave more room for files.  <kbd>M-G</kbd> focuses the outline directly; contextual footer hints show how to reach it and switch between the file tree and outline.  See Keyboard Help for navigation and resizing.
- **Image attachments**: attach PNG, JPEG, GIF, and WebP images alongside documents or in attachment-only reviews.  Preview them inline and in the lightbox on supported terminals, or read their format and dimensions otherwise.  Saved images survive source changes and history exports.  The limit is 5 MiB and 16 megapixels; GIFs preview their first frame, and animated WebP is unsupported.

### Changed

- Read at full width with <kbd>V</kbd>, which hides the sidebar and folds comments, then restores the previous expansion setting when leaving View.  <kbd>O</kbd> opens all comments or returns to the default display, which folds resolved threads.  These replace the former <kbd>h</kbd>/<kbd>H</kbd> controls; see Keyboard Help.
- Open the image, link, or reference on the current line with <kbd>o</kbd>; <kbd>M-o</kbd> remains available.  Focused Resolve checkboxes are bold and accept Space as well as <kbd>r</kbd>.  The search shortcut now appears with footer hints.
- Image placeholders show the format and original dimensions when previews are unavailable or hidden, including Before/After details.  Animated GIFs are identified.

### Fixed

- Markdown image previews remain available when browsing documents with many large images.  Offscreen previews release terminal image storage and reload on return, keeping their layout space.
- Attached source files keep their syntax highlighting.  Highlighting and outlines share filename-pattern and shebang detection, including plain `env` and `env -S`, for scripts without language suffixes.  Source code, including comments, leaves URLs and review references as source text; text documents and review comments retain links.
- Empty Markdown link and image labels show their destination instead of disappearing or leaving only an image marker.  Image references to other file types, such as videos, open in the default external application.
- Markdown tables retain links, emphasis, and inline code.  Short columns keep their natural widths, long cells wrap at 40 display columns, and wide tables scroll horizontally.  Search reveals hidden matches; copying retains Markdown source across wrapped and scrolled cells.
- Incremental search highlights visible labels or text when matches fall in hidden Markdown URLs, titles, or formatting.  Multiline matches follow source order and retain text styles and links.
- Codex review workflows can fall back to the user's usual terminal window when multiplexer binding is unavailable.  Desktop launches no longer require a terminal marker.

## 1.6.0

### Added

- **Per-project Session Management**: find and continue saved reviews with `critty sessions`.  Reviews from linked Git worktrees appear together, with status and local start time.  Humans and agents can list, resume, stop, or remove sessions through the same command group.
  - Resume from another checkout of the same project, even after the original worktree is removed.  Git reviews use the current checkout; comments, replies, attachments, and answers carry forward.  Changed inputs require fresh confirmations and consents.
  - Saved text remains readable when a document is missing or a file is outside the current changes.  Saved plans and supplied diffs retain their snapshots; unavailable binary data cannot be reconstructed.  Older sessions need the original checkout or its Git registration to identify the project.  Existing `--session`, `stop`, and `clear` forms remain supported.  See the [session reference](https://github.com/crittylabs/critty/blob/main/internal/cli/skill/critty-cli/references/sessions.md#targeting-a-session-or-plan).
- **Live Review Updates**: use Reload to refresh Git changes, documents, and file-backed attachments without reopening the review, or enable Watch to follow edits automatically.  Updated background tabs show an unread dot until opened; updates to the visible tab briefly show a notice.
  - Watch defaults off, and agents can enable it with `--watch`.  Updates wait during editing, selection, search, and dialogs.  Supplied diffs, saved plans, and committed comparisons keep their snapshots; file-backed attachments can still refresh.  See the [live source reference](https://github.com/crittylabs/critty/blob/main/internal/cli/skill/critty-cli/references/inputs.md#live-sources).
- **Text Selection and Copying**: drag across a document or code diff, then press <kbd>M-w</kbd> or click Copy text to reuse the source text.  Copies exclude gutters and annotations, join wrapped rows, and preserve Markdown formatting and link targets, including partial link labels.  Text goes to the kill ring and system clipboard; system clipboard access requires terminal OSC 52 support.  Without a selection, <kbd>M-w</kbd> still copies a reference.
- **Clickable References in Attachments**: follow file references such as `@src/main.go L64` and comment IDs by clicking them or pressing <kbd>M-o</kbd> on their line, including in form labels.  File references select an existing review tab or offer to open the file in an editor; comment references select the thread, including resolved comments.
- Review a single commit with `--scope=COMMIT`, such as `--scope=HEAD`, in `critty review` or `critty view`.  Merge commits compare against their first parent; root commits show all files as additions.
- Herdr, Zellij, and cmux users can find their host's default pane and tab controls in Keyboard Help, including in read-only views.

### Changed

- Incremental search covers all review files by default.  Use <kbd>M-s</kbd> <kbd>m</kbd> or the Files button to search only the current file; the choice lasts for the current run.  Selecting lines confines search to their file.
- Send comments or reject a review without warnings or extra confirmation for unanswered form items and unresolved threads.  Approval retains its completion checks and confirmations.
- The Files tab highlights the current file across the full row, including when scrolling long filenames or reading in the content pane.
- Copying a reference shows a brief confirmation before restoring the footer hints.

### Fixed

- Word-level highlights exclude matching spaces and tabs around changed words or phrases, while keeping each changed phrase continuous.  Changes to whitespace itself remain highlighted.
- Keyboard Help hides its scroll controls when all shortcuts fit the window, including the shorter list in `critty view`.

## 1.5.1

### Added

- cmux and Zellij users can open reviews beside their agent and return to the invoking terminal afterward.  cmux opens a terminal tab in the invoking pane; Zellij 0.45+ opens a floating pane in the invoking tab.  The default launcher detects both; agents can select `--launcher cmux` or `--launcher zellij`, reuse their context with `critty env`, and locate them through terminal markers.  Zellij detection requires its inherited session and pane variables.
- Rio users can open reviews in a dedicated window with `--launcher rio-window` on macOS and Linux, or from Critty running in WSL using Windows Rio.  The default desktop launcher prefers Rio when client terminal hints identify it; `doctor` checks its availability.  See the [launcher reference](https://github.com/crittylabs/critty/blob/main/internal/cli/skill/critty-cli/references/terminals.md#review-launchers) for requirements.

### Changed

- Review setup guidance shares common multiplexer behavior and keeps terminal-specific requirements in the launcher reference.
- Focused dialog actions stand out more clearly, with stronger blue backgrounds in both color schemes and a clearer red in light terminals.

### Fixed

- Shortcuts using Alt with shifted punctuation work in terminals that report Shift separately: <kbd>M-?</kbd> opens and closes Help, and <kbd>M-&lt;</kbd> / <kbd>M-&gt;</kbd> move to the beginning or end of comment and answer text.

## 1.5.0

### Added

- Review binary plists and text in other encodings by listing Git diff driver names or glob patterns in Critty's `textconv_drivers` setting; `["*"]` enables all configured converters.  Conversions are disabled by default, preserving inline image previews.  Comments refer to the converted UTF-8 text; review and comment JSON records the driver and command so agents can locate and edit the original content.  See the [CLI reference](https://github.com/crittylabs/critty/blob/main/internal/cli/skill/critty-cli/references/inputs.md#git-text-conversions).
- Word-level highlights now estimate line alignment when changes increase or decrease the line count.  Side-by-side diffs use the same matches, leaving unmatched additions and deletions on their own side.  Very long lines and expensive searches retain full-line highlighting to keep review startup responsive.

### Changed

- **Agent skills and AI collaboration** clarify how agents act on your answers, permissions, and review feedback:
  - [critty-ai-review](https://github.com/crittylabs/critty/blob/main/internal/cli/skill/critty-ai-review/SKILL.md) and [critty-ai-cowork](https://github.com/crittylabs/critty/blob/main/internal/cli/skill/critty-ai-cowork/SKILL.md) keep reviewers focused on static findings and missing evidence.  Your agent owns edits, tests, measurements, and reproductions, including requests between Claude and Codex.
  - Cowork requires both agents to agree on each finding's disposition and the reviewer to resolve satisfied findings.  Substantiated disagreements remain open for your decision.
  - Naming a reviewer in a human Critty request authorizes necessary review material and follow-up rounds.  Host permission checks remain separate.
  - Claude Code can return findings using read/search tools without Python.  `doctor` clarifies the optional posting gate's requirements; the Codex guide covers requests from Claude, result collection, and follow-up rounds.
  - [critty-approval](https://github.com/crittylabs/critty/blob/main/internal/cli/skill/critty-approval/SKILL.md) keeps preference answers in stable fields, separate from execution permissions.  Changed execution requests require renewed consent.
  - Ordinary Markdown checklists remain display-only.  Agents add a `<!-- form: ... -->` annotation to each interactive item, including simple checkboxes, to collect your answer.  See [attachment forms](https://github.com/crittylabs/critty/blob/main/internal/cli/skill/critty-cli/references/forms.md).

### Fixed

- README videos now play for signed-in GitHub readers.

## 1.4.0

### Added

- **Design interviews**: use [critty-grill](https://github.com/crittylabs/critty/blob/main/internal/cli/skill/critty-grill/SKILL.md) to stress-test an idea or document with your agent.  Choose decision summaries, glossaries, ADRs, or a combination, and agree on their destinations and languages before saving.
- **New attachment form widgets** let AI agents ask for your preferences and collect your answers in attached documents.  See [attachment forms](https://github.com/crittylabs/critty/blob/main/internal/cli/skill/critty-cli/references/forms.md).
  - **Select-all checkboxes**: select or clear related items together, such as every check in a section or every recommended answer.  Mixed selections are shown, and each affected item records the human answer.
  - **Text and path inputs**: collect written answers and file or directory paths, on their own or alongside choices and checkboxes.  Path fields offer completion and optional defaults; require an existing path when needed.  Only selected inputs are exported.
  - **Rankings**: reorder list items with the keyboard or drag handle, for example to decide task order or priorities.  Comments stay attached to their original items.
- Review your selections and written answers before submitting with the new **Answers** list.  Fields are grouped by section; filter unanswered items or jump to a field to complete or revise it.  Exported history archives also include form answers and their images.
- The CLI option `--answers` lets agents open questionnaires with **Confirm answers** selected in Submit.  Submitting that choice returns answers to the agent without approving the reviewed design; the JSON result records `"verdict": "comment"` and `"approved": false`.
- Create private scratch directories for review documents and results with `critty tmp create`, including outside Git repositories.

### Changed

- Use `critty view` to inspect changes, documents, patches, and attachments without starting or saving a review.  It replaces `--dry-run`; search and display controls remain available in the current terminal.
- Dialogs make the primary action easier to find, with blue buttons at the right and red warnings for Abort and destructive actions.  Submit starts on the verdict choices: choose a verdict and press Enter, or Shift-Tab to write a comment and save it to return to the verdict.  See in-app Help for controls.
- The Images control highlights its <kbd>I</kbd> shortcut like Split highlights <kbd>S</kbd>.

### Fixed

- Word-level diff highlights remain visible inside Markdown code spans.
- Markdown code spans, bold, italic, and inline links now continue across source lines in documents and diffs.  Formatting is limited to a paragraph and stops at blank lines or other block boundaries to keep rendering responsive.  Source lines and comment locations are preserved; incomplete patch context stays literal.
- `critty doctor` no longer treats an unset Herdr image setting as disabled; Herdr enables image rendering by default.

## 1.3.2

### Changed

- File application requests put destinations, creations, updates, deletions, and the consent checkbox before the machine-readable details.  Exact file states remain available as JSON at the end of the request.

- Bundled skills use explicit review commands that match their narrow tool grants.  AI review and cowork reuse task authorization for in-scope revisions, distinguish each assignment from host execution permission, and ask only for missing decisions or expanded scope. Requests to have another AI review and finish the work select cowork; requests to hear its opinion first return findings for the human to decide.

### Fixed

- `critty doctor` reports optional tfil installation and detected process ancestry together as information.  Missing or uninspectable ancestry no longer appears as a separate session check suggesting setup changes; marker tests remain the check for terminal binding.

## 1.3.1

### Fixed

- OpenCode’s `/critty` command now links to the installed supporting skills and review references.  `critty doctor` recognizes installations with these corrected links as current.

## 1.3.0

### Added

- **History management** — group reviews by task with `critty history` and the bundled [critty-history skill](https://github.com/crittylabs/critty/blob/main/internal/cli/skill/critty-history/SKILL.md).  Save portable Markdown archives with attachments and images, inspect task storage, and defer maintenance across conversations.  Reviews are retained by default.  Automatic retention rotates eligible completed backups within a per-directory disk budget, while protecting ongoing reviews and explicit archives.  Ordinary reviews report history warnings; `critty doctor` provides fresh checks and remedies.  See [history settings](https://github.com/crittylabs/critty/blob/main/docs/configuration.md#history-settings).

- **Review before editing** — review proposed updates to notes, reports, configuration files, and other text outside Git while the originals stay untouched.  Use `critty tmp prepare`, `snapshot`, and `apply` to create, split, rename, or delete files through reviewed copies.  Originals stay unchanged until approval and explicit application consent.  Concurrent-edit checks, backups, and saved progress support safe retries; application is atomic per file, not across the batch.  See the [workflow](https://github.com/crittylabs/critty/blob/main/internal/cli/skill/critty/references/temporary-tree.md).

- **Side-by-side diffs** — compare code in unified or side-by-side diffs.  Switch with the `Split: off/on` header control or <kbd>S</kbd>, and set `split = true` to start with two columns.  Both views preserve comment anchors and support supplied patches without original files; narrow panes temporarily use unified rendering.  See [configuration](https://github.com/crittylabs/critty/blob/main/docs/configuration.md).

- Check Git prerequisites and local marker delivery with `critty doctor`.  It reports missing Git or versions below 2.31.0 and tests marker delivery in a foreground terminal without launching an agent.  Unsupported terminal contexts are skipped; standalone documents and attachment-only reviews remain available without Git.  See [setup](https://github.com/crittylabs/critty#check-prerequisites).

- Inspect changes, documents, patches, and attachments with `critty --dry-run` in the current terminal.  Search and display controls remain available without saving a review or history, migrating configuration, or allowing edits and external applications.

### Changed

- User settings now use TOML: `$XDG_CONFIG_HOME/critty/config.toml` globally and `.critty.toml` in projects.  Existing JSON settings are converted once when the TOML destination is absent; remove or replace JSON `null` values before migration.  Review records and JSON command output keep their formats.  See [configuration](https://github.com/crittylabs/critty/blob/main/docs/configuration.md).

- Local state, configuration, custom prompts, and launcher variables use Critty names.  Startup migrates old paths only when the corresponding Critty destination is absent, without merging directories or retaining compatibility aliases.  Update launchers to use `CRITTY_HOST`.

- Approval requests use a short description and ordinary approval for a single action.  The [approval skill](https://github.com/crittylabs/critty/blob/main/internal/cli/skill/critty-approval/SKILL.md) covers publication details and separate permissions or choices.  AI review and cowork skills carry authorization across covered task revisions while tying each review to its exact snapshot; new services, broader access, and publication require separate authorization.

### Fixed

- Paste text with <kbd>C-v</kbd> in comment and reply editors.  Prefer plain text on Linux and macOS, with HTML text extraction when needed and an additional RTF fallback on macOS.  Image paste remains available.

- Replaced attachments appear in collapsed, read-only history after current attachments.  Their checkboxes are inactive, and answers belong to current forms.

- Markdown formatting and link click targets survive wrapped rows and deleted lines.  Links in attachment choices open without changing the answer; use the checkbox or surrounding space to select it.

- `critty review --help` explains desktop terminal launchers outside a multiplexer, replacing the removed `auto` launcher description.

## 1.2.0

### Added

- Inspect local images in a lightbox from documents, comments, and image diffs.  Click a preview or press <kbd>M-o</kbd> to open it, zoom with the keyboard or mouse wheel, and use the arrow keys to browse images on the same line or labeled Before/After revisions.  Comments show image previews while you write.  <kbd>M-o</kbd> also opens Markdown links, HTML links, and plain web URLs with the system browser or viewer; external applications do not open over SSH.  See [image previews](https://github.com/crittylabs/critty#image-previews).

- Open reviews in a floating pane on capable tmux 3.8+ servers, a split on older servers, or a desktop terminal window without a multiplexer.  Choose built-in or custom launchers with `--launcher` or configuration.  Desktop launchers support macOS, Linux with `xdg-terminal-exec`, and WSL with Windows Terminal; they skip known SSH connections.  See [review launchers](https://github.com/crittylabs/critty/blob/main/internal/cli/skill/critty-cli/references/terminals.md#review-launchers).

- Review changes and approval requests from Antigravity CLI (`agy`) with `critty install agy` (or `antigravity`), using the ordinary `/critty` and `/critty-approval` skill names.  `install all` includes Antigravity; legacy Gemini CLI remains available explicitly.  Restricted AI reviewer launches continue to support Claude Code and Codex.  See [agent integration installation](https://github.com/crittylabs/critty/blob/main/internal/cli/skill/critty-cli/references/storage.md).

- Install user integrations from any directory with `critty install --user <target>`.  Codex skills now use `.codex/skills` in projects and `~/.codex/skills` for users.  Choose `install agents` for shared skills in `.agents/skills` or `~/.agents/skills`.  Existing copies in old locations remain in place; remove obsolete copies to avoid duplicate skill names.  See [agent skill installation](https://github.com/crittylabs/critty#agent-skills).

### Changed

- `critty --version` shows a colored brand mark on terminals, and Help opens in the pager selected by `PAGER` (`less` by default).  Colors adapt to the terminal background.  Redirected output, `NO_COLOR`, and agent tools retain plain output.

- The Submit dialog starts on one Approve/Comment/Reject choice group, with keyboard navigation between choices, the overall comment, and action buttons.  Bracket navigation continues through the dialog and wraps between matching threads and form items.

- `critty doctor` checks supported desktop launchers without opening windows, identifies Critty and tfil Codex wrappers, and can test terminal marker binding and notifications.  Its paged report groups checks by area, highlights status and advice, wraps to the terminal width, and ends with a summary.

### Fixed

- Delayed image capability replies and mouse reports no longer spill into text fields when sequences arrive in separate reads, including tmux extended-key input.  Image detection starts only when needed or explicitly requested, retries when the review pane becomes visible, and rechecks unconfirmed support on image tabs.  Ordinary typing no longer triggers detection.  The Images control shows `N/A` while previews are inactive.

## 1.1.3

### Fixed

- Files containing a bare carriage return, such as shell scripts, no longer show the lines after it shifted against their line numbers and diff markers.  Carriage returns and other control characters in source lines now appear in caret notation such as `^M`.

## 1.1.2

### Changed

- Diagnose installed integrations, AI review Python/MCP prerequisites, and image forwarding settings with `critty doctor`; `critty check` remains an alias.  Partial installations report missing resources, `--python` selects a dedicated review environment, and color-coded text or `--json` reports present the results.  tmux pane settings and local Herdr configuration include advice without changing stored settings.  On macOS and Linux, image support is probed on the current foreground TTY; an unavailable TTY reports a skipped check without an error.

- AI review and collaboration skills are now named `critty-ai-review` and `critty-ai-cowork`, matching the other Critty skills.  Reinstall with `critty install --force <agent>` to update references and automatically remove recognized old `crit-ai-review` and `crit-ai-cowork` skill folders after installing their replacements.  See the [upgrade instructions](https://github.com/crittylabs/critty#ai-review-and-collaboration-experimental).

- Checkboxes and choices in attachments stand out with colored badges and highlighted labels.  Submitting asks for confirmation when an unanswered item has never scrolled into view, so items below the visible area are not missed.  You can review the item, submit anyway, or cancel.

- Review data now uses the `critty` state directory, with a compatibility link preserving old paths and running sessions.  If the directories conflict or cannot be linked, Critty keeps using the legacy directory.  Saved reviews use `critty_state`, with the old `tcrit_state` key retained for compatibility.  Review launchers use `CRITTY_HOST`, with `TCRIT_HOST` supported as a fallback.

### Fixed

- Improved readability on light terminal backgrounds.  Text that used pale ANSI colors, such as cursor markers, item counts, warnings, attachment names, Markdown code, links, and headings, now uses darker shades.  Code is highlighted with a light color scheme, line numbers are a subdued gray, and button keys are white on dark yellow.  Item counts in dialogs share the gray background of the header counts.

## 1.1.1

### Fixed

- Improved detection of inline image support, which could incorrectly report images as unavailable on supported terminals, especially through tmux.  Detection handles tmux's extended-key input and retries unanswered startup queries.  If support remains unconfirmed, the first keypress checks again after the terminal becomes visible.  Press <kbd>I</kbd> or click Images to restart an unsuccessful or ongoing check as often as needed.  The Images control shows when a check is in progress.

## 1.1.0

### Features

- **Experimental AI review:** Get second opinions with `crit-ai-review`, or refine work with another AI using `crit-ai-cowork` before final human review.  Both require an existing Critty session and authorized reviewer access.  Reviewers post findings and manage their own threads; your agent makes edits and runs checks.  All agent install targets include these skills, with restricted CLI setups for Claude Code (Python 3.10+) and Codex (Python 3.11+ with the MCP SDK).  See the [README](https://github.com/crittylabs/critty#ai-review-and-collaboration-experimental) for usage and setup.

- Navigate attachment checkboxes and choices alongside review threads.  <kbd>[</kbd> / <kbd>]</kbd> visit every thread and form item; <kbd>{</kbd> / <kbd>}</kbd> visit unresolved threads and unanswered required items.  <kbd>n</kbd> / <kbd>N</kbd> visit diff hunks, unresolved threads, unanswered required items, and optional form items.  A required choice group has one unresolved stop until answered.  See the [attachment forms reference](https://github.com/crittylabs/critty/blob/main/internal/cli/skill/critty-cli/references/forms.md).

- Added actionable counters to the main screen and decision dialogs to show item counts and completion status.  Click a counter to jump to an item.  Tab titles flag unresolved threads and unanswered checkboxes and choices instead of underlining filenames.  Prominent messages and colors highlight unresolved threads and unanswered items to help prevent omissions.  Required answers block approval; optional answers remain optional, and unchecked consents stay unauthorized.

- Switch to the previous or next file tab with <kbd>M-{</kbd> or <kbd>M-}</kbd>, alongside <kbd>S-TAB</kbd> and <kbd>TAB</kbd>.

- Export verdicts, feedback, and attachment identities as compact JSON with `--summary FILE`.  Bundled skills use it to read results and retain original human feedback for host permission checks.

### Changed

- Configuration uses `~/.config/critty/config.json` and `.critty.config.json`, falling back to the legacy TCrit file only when the new file is absent at that level.  Custom prompts use the corresponding `critty/prompts/` and `.critty/prompts/` directories, with TCrit paths as fallbacks.  Project settings still override global settings, and review storage stays unchanged.

- **Resolve** and **Images** controls underline their shortcut keys, <kbd>r</kbd> and <kbd>I</kbd>; the Images button uses less footer space.

## 1.0.0

Critty 1.0 brings code and document reviews, approvals, and user choices into one terminal session.  Review proposed changes alongside an approval checklist or a choice of next steps, or use the same workflow for a standalone decision.  Your agent receives both your review feedback and explicit answers.

### Features

- Submit reviews with Approve, Reject, or Comment and an optional overall comment thread, as on GitHub.  Individual threads' resolution state informs the suggested decision, and approval asks before resolving remaining threads.

- Preview images referenced by relative paths in Markdown documents, image files in diff reviews, and images pasted into comments and replies.  PNG, JPEG, GIF, and WebP are supported.

- Image previews require a terminal that implements the [Kitty graphics protocol](https://sw.kovidgoyal.net/kitty/graphics-protocol/) with Unicode image placeholders, such as Kitty, Ghostty, and iTerm2.  Within these terminals, previews work through tmux or Herdr with passthrough enabled.  Press <kbd>I</kbd> or click the Images button to toggle image previews.

- Incremental search supports regular expressions, smart case, Unicode word search, and searching across files.  Matching text is highlighted as you type.  Keyboard and clickable controls let you change search modes, move between matches across files, keep the result, or cancel.

- Search supports pasted text, the shared kill ring, and multilingual IME input.  Long queries keep their input end visible.  Controls stay available in short terminals and wrap after resizing.

### Changed

- <kbd>n</kbd> / <kbd>N</kbd> also stop on whole-file reviews, attachments, and files whose diffs have disappeared, even without unresolved comments.

- Buttons without a background now use the same subtle gray background as the Submit dialog, including close, comment navigation, and resolution controls.

- Keyboard Help shows the running build's version beside a colored logo.  Help and the review banner share the logo, with a terminal prompt and green accents.  Help keeps its scroll controls on the bottom row, beside the version when space allows.

- Building from source requires Go 1.27.2 or later.

- The bundled `critty`, `critty-cli`, and `critty-approval` skills cover interactive reviews, CLI operations, and approval requests, with input and display rules in the CLI reference.

- Keyboard Help moves to <kbd>M-?</kbd>, leaving <kbd>?</kbd> for incremental search.

- Updated Keyboard Help includes the search-mode shortcuts and scrolls with keys, the mouse wheel, and Up/Down buttons when it does not fit the terminal.

### Fixes

- Dialog buttons remain clickable when submission or clipboard status messages wrap.

- `critty env` and `critty env tty` report output write failures instead of returning success.

- Unresolved drifted comments show their threads by default.  Resolved threads expand while focused with <kbd>[</kbd>, <kbd>]</kbd>, or the arrow keys, without requiring Enter.

- TUI saves preserve comments and replies added or changed by concurrent CLI commands.  Conflicting edits to the same field report a save error instead of overwriting another writer's changes.

- Demo recordings select the build prepared by `demo/setup.sh`, even when a tmux pane's login shell changes PATH.

- Bundled skills refresh the selected review input after edits, distinguish ordinary approval from interactive forms, and preserve complete output for manually launched reviews.  Comment examples consistently target a session and handle bodies that need JSON input.

## 0.18.1

### Features

- The bundled `critty-approval` skill prepares Markdown approval attachments with YAML frontmatter and interactive confirmations, choices, and consents, then ties execution to the exact human-approved result.  All four agent integrations install it.

- `--null` reviews only attached documents without requiring a Git repository.

### Fixes

- Empty diff input, including `--diff=/dev/null`, can be reviewed with attachments and resumed from its saved session.

- Markdown quotes and italic text use the primary text color to stay readable on diff backgrounds.
- <kbd>n</kbd> and <kbd>N</kbd> stop at added, deleted, and modified binary files even though they have no diff hunks.
- `demo/release.sh` can upload recordings to a draft release before its tag exists.

## 0.18.0

Critty is the new name of crit.  This first release from `crittylabs/critty`, the original crit repository, brings in everything developed as the TCrit fork since crit 0.2.2.  The [changelog](https://github.com/crittylabs/critty/blob/main/CHANGELOG.md) lists every change in detail under TCrit 0.3.0 through 0.17.0.

### Moving to Critty

- Install from the new repository and Go module path, `github.com/crittylabs/critty`: `go install github.com/crittylabs/critty/cmd/critty@latest` or `mise install github:crittylabs/critty`.  Release archives are named `critty_*`.
- The command and the bundled agent skills are `critty` and `critty-cli`.  Old `tcrit` commands and skills are not aliases: update scripts, reinstall the skills with `critty install`, and remove the old `tcrit` and `tcrit-cli` skills.
- Reviews, configuration, and custom prompts saved by TCrit stay available.  Their paths, `.tcrit.config.json`, the `tcrit_state` field, and `TCRIT_HOST` are unchanged.
- Codex terminal markers start with `CRITTY-`.  tfil 0.4.1 and later report them with `--critty-notify`; `--tcrit-notify` remains an alias.
- TCrit releases remain available as the `tcrit-v0.3.0` through `tcrit-v0.17.0` tags.
- Critty has its own logo and icon.

### Agent workflow

- Review commands follow the [Crit](https://crit.md/) workflow: they block until the reviewer finishes, print a result for the agent, and continue in later rounds with `critty --session <id>`.  Reviews keep [Crit](https://crit.md/)-compatible `review.json` data, and `critty comment` and `critty comments` script them.
- `critty install` adds the shared `critty` review loop and `critty-cli` reference to Claude Code, Codex, OpenCode, and Gemini CLI.  `critty check` reports stale integrations, and finish prompts can be customized.  The skills describe local effects and the scope of a human approval.
- Reviews open in a full-width Herdr tab or a tmux split, found from process ancestry when the multiplexer environment is missing.  Each round closes its pane or tab.
- Codex reviews find their pane through the bundled `codex` wrapper or `critty codex`, a one-time marker shown by the skill, and optional notifications from terminal filters such as tfil.
- `critty env` prints the terminal variables of the pane a review would use, as `NAME=value` lines or JSON.  `critty env tty` prints only the terminal device, and `critty env run <command>` runs a command with those variables.

### What to review

- `--scope` selects `all`, `staged`, `unstaged`, or a committed comparison such as `main..HEAD` or `main...`; `--staged` and `--unstaged` are shortcuts.  Each scope keeps its own session, shown in the header.
- `git diff <base> <head> | critty --diff` reviews any Git unified diff, including outside a repository.
- `critty plan` saves each revision of a plan and carries comment threads forward.
- Repeated `--attachment FILE` flags show documents such as commit messages before the reviewed files.  Task lists in attached Markdown become forms for required confirmations, choices, and individual permissions, and `--result FILE` exports the approved answers.
- Every review gets its own session ID.  `critty stop --session <id>` keeps it, and `critty --session <id>` resumes it.
- `--focus PATH[:LINE]` and `critty FILE:LINE` start at a file or line.
- The header names the project and the Git branch under review; `--project` and `--topic` replace them.

### Comments

- Threads support replies, resolution, and reopening.  <kbd>r</kbd> toggles resolution in place, and <kbd>R</kbd> resolves and moves to the next unresolved thread, or opens the finish dialog after the last one.
- <kbd>f</kbd> comments on the whole file, and removed lines can be commented on too.
- <kbd>ctrl+v</kbd> pastes clipboard images into comments as Markdown attachments.
- The comment editor has a kill ring (<kbd>ctrl+y</kbd>, <kbd>alt+y</kbd>), GitHub-style suggestions (<kbd>alt+s</kbd>), `$EDITOR` editing (<kbd>ctrl+o</kbd>), and `@path` completion.  <kbd>alt+w</kbd> copies a source or thread reference, and clicking `@path L40` or a comment ID jumps to it.
- Comments follow edits between rounds: anchors match moved text, multi-line ranges resize with insertions and deletions, and comments without a matching line fold into markers at the right edge of the code.
- <kbd>h</kbd> folds all resolved threads and <kbd>H</kbd> hides comment boxes for reading the diff.
- A new round focuses the first thread with a fresh reply from another author.
- Each author has a color, unfocused threads shrink to the latest message, and the focused thread has a bright border.

### Navigation and display

- The sidebar has a **Files** tab with a foldable tree that follows the active file.  File tabs use compact paths, follow the tree order, and mark new and deleted files as `(A +12)` and `(D -8)`.
- <kbd>n</kbd> / <kbd>N</kbd> visit changes and unresolved comments across files; <kbd>[</kbd> / <kbd>]</kbd> and <kbd>{</kbd> / <kbd>}</kbd> move between all or unresolved threads.  <kbd>alt+p</kbd> switches files by fuzzy search.
- The top line names what is under review and ends with a **Submit** button.  The mouse can click tabs, lines, threads, and buttons, scroll, and drag the gutter to select lines.
- <kbd>w</kbd> ignores whitespace in diffs.
- Text adapts to light terminal backgrounds, approval dialogs are light green, and editors place the real terminal cursor for input methods.

### Diffs

- Inline replacements keep whitespace, long highlighted lines wrap, and syntax highlighting starts faster.
- Paths with spaces or special characters work, and binary files keep their added, deleted, modified, or renamed status.

### Fixed

- Tab-indented code quoted in comment and reply dialogs stays inside the preview border when it wraps.
- The second click of a double-click that opens a dialog no longer activates a control under the pointer.

## TCrit 0.17.0

### Added

- Attach text and Markdown documents to any review with repeatable `--attachment FILE` flags.  Documents appear before the reviewed files, keep their own comments, and survive review restarts as saved snapshots.  Pass the complete attachment list to refresh it, or use `--clear-attachments` to remove it.
- Answer task-list forms in attached Markdown with <kbd>Space</kbd> or by clicking their checkboxes and labels.  Forms support required human confirmations, single choices, and individual operation permissions.  Answers persist separately from source documents; changes to the review invalidate confirmations and permissions.
- Export self-contained form results with `--result FILE`.  Results include the reviewed content, field definitions, human answers, and permissions explicitly granted on approval.  Overall approval alone grants no individual permission.
- Bundled agent skills explain attachment snapshots, form answers, result verification, and cleanup.

### Changed

- File tabs follow the expanded file tree: directories first, then names within each directory.  Attached documents stay together before project files, including removed documents with saved comments.

## TCrit 0.16.5

### Changed

- File tabs, the file tree, and the file selector show new files as `(A +12)` and deleted files as `(D -8)`.  Binary files show `(A)`, `(D)`, or `(M)` without line counts, including in their content placeholders.  Only the text inside parentheses is colored: green for additions, red for deletions, and yellow for binary modifications.
- Bundled agent skills explain local storage, communication, command side effects, and the scope of human approval.

### Fixed

- Binary detection preserves whether a file was added, deleted, modified, or renamed across review scopes and supplied diffs.

## TCrit 0.16.4

### Added

- The review header shows the project name and Git branch, with `--project` and `--topic` overrides retained across review rounds.

### Changed

- The file tree starts fully expanded under the project name.  Folding or unfolding a folder cascades through single-child directory chains.

## TCrit 0.16.3

### Added

- `--focus PATH[:LINE]` opens a review at a specific file or line, including when resuming a session.  Single-document reviews also accept `FILE:LINE`.
- Bundled agent skills document startup file and line focus.

### Changed

- Submit dialogs for Approve and Resolve All & Approve use light green borders, titles, and messages.
- Update Go dependencies.

## TCrit 0.16.2

### Added

- `tcrit env tty` prints only the terminal device, and `tcrit env run <command>` runs a command with the terminal variables set.  `tcrit env -- <command>` keeps working.
- The `tcrit-cli` skill documents `tcrit env`.

### Changed

- When no Herdr or tmux pane reports a terminal, `tcrit env` takes `TTY` from the controlling terminal of the process or its nearest ancestor, then from `SSH_TTY`, and succeeds with `TTY` alone outside a multiplexer.

## TCrit 0.16.1

### Added

- `tcrit env` prints the `TMUX`, `TMUX_PANE`, and `TTY` or `HERDR_*` variables that identify the current Herdr or tmux pane, as `NAME=value` lines or JSON with `--json`.  `tcrit env -- <command>` runs a command with those variables set.  The pane is found through process ancestry when the variables are missing.

### Changed

- The README embeds the demo recordings as inline video players.
- Automated releases publish an existing draft release, keeping its attached recordings and replacing its notes with the matching `CHANGELOG.md` section.

## TCrit 0.16.0

### Added

- Resolution indicators on displaced comment markers and a clickable resolution control in reply dialogs, also available with <kbd>alt+r</kbd>.
- Three comment display modes: normal display, <kbd>h</kbd> to fold all resolved threads, and <kbd>H</kbd> to hide comments.  Normal display keeps threads resolved in the current round visible.
- A Codex review-and-commit demo alongside refreshed Claude Code and document-review recordings.

### Changed

- Clicking a grouped displaced-comment marker expands or folds all its threads together.  Its checkbox only displays status.
- Resolution changes in reply dialogs apply immediately, independently of saving reply text.
- Unfocused comment borders use dark gray; grouped marker counts use blue.
- Demo recordings use MP4 and are hosted as versioned release assets instead of being tracked in Git.  The upload helper accepts GIF and MP4 files, including attachments to draft releases.
- `make -C demo` records full-color MP4s directly, without GIF palette processing.

### Fixed

- Unresolved displaced threads expand when a new round focuses a fresh agent reply.
- Displaced threads and reply dialogs start at the latest message, with the original quote available by scrolling up.

## TCrit 0.15.0

### Added

- **Displaced comment markers** — comments whose positions no longer match the source stay accessible through faint `💬` markers.  Focus a marker and press <kbd>enter</kbd> to expand it, or click it; the thread shows its original text for context.
- **Unresolved thread navigation** — <kbd>{</kbd> / <kbd>}</kbd> visits only unresolved comments; <kbd>[</kbd> / <kbd>]</kbd> visits all comments.
- A custom review-and-commit flow demo, plus MP4 recording targets for the demos.

### Changed

- Resolved threads stay folded when focused; <kbd>enter</kbd> opens their contents in the comment editor.  The <kbd>h</kbd> folding toggle is removed.
- Clicking **Resolve** folds the thread; clicking **Resolved** reopens it with its history visible.
- <kbd>]</kbd>, <kbd>}</kbd>, and the thread header's **↓** open the finish dialog at the last eligible thread.  <kbd>R</kbd> opens it when no unresolved threads remain.
- The whitespace indicator is shortened to `[WS: ignored]` and placed beside **Submit**, remaining visible on narrow terminals.
- Bundled agent skills wait on the review command itself and explain how to keep its execution timeout from interrupting an open review.
- The README focuses on usage, with the full fork comparison in `docs/upstream-differences.md` and recording instructions in `demo/README.md`.
- `tcrit comment --help` describes the fields accepted by bulk JSON import.

### Fixed

- Comment anchors prefer exact matches over nearby similar text and follow edits within a line more reliably.
- Multi-line comment ranges expand or shrink with internal insertions and deletions, preserving their original anchor text across rounds.

### Removed

- The Claude Code plugin.  Use `tcrit install claude-code` to install the bundled review skills.

## TCrit 0.14.0

### Added

- **Review bar** — the top line names what is under review and where.  The button that opens the finish dialog moves there from the footer as **Submit q**.
- **Thread navigation buttons** — **↑** / **↓** in each comment header move to the previous or next thread like <kbd>[</kbd> / <kbd>]</kbd>, and the buttons line up across threads.
- **Light terminal backgrounds** — text, the comment editor, and dialog dimming adapt to light backgrounds.

### Changed

- The header and footer are tidied up: the header line shows the path, line position, and comment count, and the footer keeps the key hints and **Help**, disappearing when the terminal is too short for it.
- File tabs abbreviate directories to their first letter, bold the active file, and underline files with unresolved comments.
- Counts use the singular for one.
- The bundled skill returns from the review wait as soon as TCrit finishes.
- The demo recordings are redone with a revised scenario.

### Fixed

- Renamed files are diffed against their previous path, so a rename no longer counts every line as added.
- The last file tab joins the pane border when the tabs fill the width exactly.

## TCrit 0.13.0

### Added

- **File tree sidebar** — the sidebar now has **Files** and **Comments** tabs and opens on **Files**, a directory tree of the reviewed files with foldable folders.  <kbd>t</kbd> switches views and focuses the sidebar; clicking a tab does the same.  The tree cursor follows the active file tab and vice versa, unfolding folders as needed.  Each level indents by one column, and rows too long for the sidebar scroll sideways with <kbd>→</kbd> / <kbd>l</kbd>, returning with <kbd>←</kbd> / <kbd>h</kbd> before those keys fold or climb.
- **Help button** — the footer shows a **Help ?** button next to **Approve** / **Finish Review**; clicking it opens the keyboard help.
- **Dialog dismissal** — every dialog has a red `x` at the right edge of its title row, and clicking outside a dialog dismisses it.  Both act like <kbd>esc</kbd>, so unsaved comment edits still ask before discarding.

### Changed

- <kbd>r</kbd> resolves or reopens the focused thread without moving.  The new <kbd>R</kbd> resolves it, or leaves an already resolved thread as is, and advances to the next unresolved thread as <kbd>r</kbd> used to.  Clicking **☐ Resolve** stays in place.
- The comment sidebar is a separate pane to the right of the tabbed source pane, with the same height and its own tabs, instead of a divider inside the frame.  Hiding comments with <kbd>H</kbd> keeps the narrow gutter inside the source pane.  The sidebar is at least 26 columns wide.
- Focused comment boxes, the sidebar, and dialogs keep rounded borders; focus is shown by a brighter border color instead of thick borders.
- Footer key hints use bold cyan keys on a gray background with normal-colored descriptions, separated by middle dots, so they are readable and distinct from the clickable buttons.

## TCrit 0.12.0

### Changed

- Codex wrappers register the invoking terminal and preserve all original arguments and environment values.  Remove automatic daemon startup and injected `--remote`, `--cd`, and shell settings, restoring Codex's normal directory, permission, and worktree behavior.

### Added

- One-time terminal markers for Codex reviews.  The skill displays a fresh marker before each round; TCrit searches only the visible text in registered live panes and rejects missing or ambiguous matches.
- `tcrit terminal prepare`, `tcrit terminal notify <id>`, and `--terminal-request <id>`.  [tfil](https://github.com/knu/tfil) 0.4.0 supports marker detection and notification with `--tcrit-notify`, letting TCrit skip pane text searches.  Requests expire and are consumed once; Herdr operations retain the selected server socket.

## TCrit 0.11.1

### Added

- **Codex launch wrappers** — `tcrit codex` and the bundled `codex` binary preserve tmux and Herdr context through per-thread shell settings.  [Codex 0.157.0](https://github.com/openai/codex/releases/tag/rust-v0.157.0) enabled automatic background-server startup by default, separating shell tools from the terminal process ancestry TCrit used for detection.  The wrappers start and connect to the local daemon when supported, pass through older CLIs, and chain with forward-searching PATH wrappers such as tfil.  Explicit local `--remote` reconnects preserve the selected Unix socket and terminal context.
- When terminal detection fails, suggest correcting PATH order if another `codex` precedes TCrit's bundled wrapper, including `[tools]` ordering for mise.

## TCrit 0.11.0

### Added

- **File path completion in comment editors** — typing <kbd>@</kbd> and a path character at the start of a line or after whitespace lists the entries of that directory, one level at a time, below the `@` or above it when the screen is short.  Candidates match fuzzily; <kbd>tab</kbd> accepts the first one, Up/Down with <kbd>enter</kbd> accept a chosen one, and <kbd>esc</kbd> closes the list.  A file completes with a trailing space; a directory completes with `/` and lists its entries.
- **Fuzzy file selector** — <kbd>alt+p</kbd> opens a dialog with a search field over the review's file tabs.  Space-separated words must all match, and basename matches rank first.  Up/Down or <kbd>ctrl+p</kbd> / <kbd>ctrl+n</kbd> choose, <kbd>enter</kbd> switches tabs, and the dialog keeps a fixed size while typing.

### Changed

- File references accept unescaped letters, digits, and combining marks of any script; non-ASCII punctuation still ends a reference.  Prose may follow a path directly without a space, as full-width text commonly does in some languages; the longest leading part naming an existing file is linked.  Copied and completed paths escape underscores at word boundaries so names such as `__init__.py` survive Markdown rendering; both spellings are recognized.
- Added `github.com/sahilm/fuzzy` as a direct dependency for fuzzy matching.

### Removed

- The <kbd>/</kbd> tab search.  The key is reserved for a future in-source search.

## TCrit 0.10.0

### Added

- **Clipboard images in comments and replies** — <kbd>ctrl+v</kbd> pastes copied image files or bitmap data on macOS through AppKit, and images on Linux through `wl-paste` or `xclip`.  When no image is available, it falls back to text.  Attachments support PNG, JPEG, GIF, and WebP up to 5 MiB each; Escape cancels a pending paste.
- Image attachments persist across review rounds and stop/resume.  The agent reads images in the final review result before running the printed session cleanup command.  The TUI shows Markdown references rather than inline image previews.

### Changed

- Bundled agent skills reduce excessive token use during human review waits by keeping waits inside tools and avoiding repeated reasoning and status polling.  They now bound the overall wait to ten minutes, then preserve the running review and recoverable output; `hey` resumes result collection when the host cannot resume the agent automatically.
- CI runs formatting checks, vet, and tests on both Linux and macOS, including the AppKit clipboard tests.  The required `test` check succeeds only when both platforms pass.
- Updated Go to 1.27.1, Go dependencies, and Harden-Runner.

## TCrit 0.9.5

### Added

- **File references and source navigation** — comments and replies link existing `@path/to/file` references, with optional ` L40` line numbers and backslash escapes for paths containing spaces.  Click to jump within the review or confirm opening other locations in `$EDITOR`.  <kbd>alt+g</kbd> asks for a line number, and <kbd>alt+e</kbd> opens the current file at the cursor line.  Editor navigation supports both `--goto FILE:LINE` and `+LINE FILE`.

### Changed

- Bundled agent skills distinguish recoverable launch failures from interruptions after the TUI opens.  They keep waiting for review submission unless the host can automatically resume the agent and preserve the result, and clarify completion notifications and nested wait handling.
- Check previously unhandled errors in CLI setup, socket cleanup, and tests; simplify test code and clear all lint findings.

### Fixed

- Reply editors omit the reply being edited from the reference thread, so its saved body is not duplicated above the input field.  Other replies and their original numbering remain visible.

## TCrit 0.9.4

### Changed

- New review rounds focus the first visible thread, in file and display order, with a reply added by another author since the previous submission.  The thread expands and scrolls to its latest new reply, including resolved threads and file comments.  Without a new reply, or when resuming an unfinished round, the starting position is unchanged.  <kbd>[</kbd> / <kbd>]</kbd> navigation is unchanged.
- File tabs show both added and deleted line counts, such as `(+12 -5)`, omitting zero counts.
- Syntax highlighting reuses the lexer, style, and formatter within each file, substantially reducing startup time for diffs with many deleted lines while preserving rendered output.
- Refactored TUI internals and consolidated overlapping tests without changing their intended behavior.

## TCrit 0.9.3

### Added

- **Kill ring** — comment and reply editors share up to 60 entries during the current TUI run.  Line and word kills (<kbd>ctrl+k</kbd>, <kbd>ctrl+u</kbd>, <kbd>ctrl+w</kbd>, <kbd>alt+d</kbd>, and their aliases) save deleted text; consecutive kills combine in text order.  <kbd>ctrl+y</kbd> yanks the latest entry, and <kbd>alt+y</kbd> immediately after a yank or yank-pop cycles through older entries.  Other input ends the sequence.  The ring is independent of the system clipboard; ordinary Delete/Backspace do not add entries.

### Changed

- File-comment threads appear above the first source or deleted line, directly below the tabs, including for empty, deleted, and binary files.  They remain listed in the sidebar; creating a file comment or navigating to one focuses its inline box.  Inline reply, resolve, delete, folding, and visibility controls apply to file comments too.

### Breaking changes

- Suggestion insertion moves from <kbd>ctrl+y</kbd> to <kbd>alt+s</kbd> (<kbd>M-s</kbd>).  <kbd>ctrl+y</kbd> now yanks from the kill ring; the Suggest button remains available.

## TCrit 0.9.2

### Changed

- <kbd>f</kbd> replies to an existing file-comment thread, including resolved threads, and creates a new thread only when none exists.  Saving a reply reopens a resolved thread.
- Inline and sidebar thread headers now have clickable **Resolve / Resolved** toggles and a right-aligned red **x** deletion button.  Deletion remains limited to your comments from the current round with no replies and requires confirmation.
- Resolution controls stay in place when toggled; collapsed resolved threads omit the author name.
- Keyboard help uses distinct colors for section headings and key names, with brighter descriptions.
- Bundled agent skills read saved feedback after a nonzero review exit, then stop work and wait for explicit chat instructions instead of automatically restarting TCrit.

### Fixed

- Keep the right outer frame visible when the comment sidebar is open, with mouse targets aligned to the pane layout.

## TCrit 0.9.1

### Added

- **Ignore whitespace** — <kbd>w</kbd> toggles whitespace-insensitive diffs across all files in Git and supplied-diff reviews.  Whitespace-only changes are excluded from highlighting and <kbd>n</kbd> / <kbd>N</kbd> navigation while source text, line numbers, and comment context remain intact.  Added and deleted blank lines remain visible; the setting lasts for the current TUI run.

### Changed

- <kbd>n</kbd> / <kbd>N</kbd> visits change hunks and unresolved comment threads in display order from either pane, including file comments, deleted-line comments, and multiple threads on one line.  Selecting a hidden comment reveals it; resolved threads are skipped.
- <kbd>Tab</kbd> / <kbd>Shift+Tab</kbd> switches file tabs from the sidebar as well as the content pane, preserving pane focus.

## TCrit 0.9.0

### Added

- **Saved review sessions** — stop a review with `tcrit stop --session <id>`, discover saved sessions with `tcrit status`, and resume after process exit with `tcrit --session <id>`.  Source snapshots preserve comment context across rounds; `tcrit clear --session <id>` deletes a stopped review.
- **Read diffs without comment boxes** — <kbd>H</kbd> hides inline comments and replaces the sidebar with a narrow gutter.  Click a comment marker to open its thread; press <kbd>H</kbd> again to restore comments without changing resolved-comment folding.

### Changed

- Every submitted round closes its TUI and dedicated Herdr tab or tmux pane.  The next round opens a new process and restores saved comments and replies.
- Review results include resolved threads and replies, even on approval, so final instructions survive automatic cleanup.  Bundled skills read all returned threads and reply only to new feedback or substantive updates.
- Focused comments and editors use bright, thick borders; unfocused comments use thin blue borders.  Modal dialogs also use thick borders.
- Saving an empty new comment or reply closes the editor without creating an entry.  Saving an unchanged edit leaves review state unchanged; clearing an existing entry and saving deletes it without another confirmation.
- Legacy review state is ignored without a warning.

### Breaking changes

- Each new review receives an independent session ID, even for the same directory, scope, or plan name.  Continue an existing review explicitly with `--session <id>` instead of repeating its original command.
- Plan revisions are stored inside their review session directory.  Submit revised plans with `tcrit plan --session <id> <file>`; plain `tcrit --session <id>` reopens saved plan or supplied-diff input.
- `tcrit clear` refuses active reviews.  Stop the review before deleting its saved state.

## TCrit 0.8.2

### Changed

- Resolving a thread with <kbd>r</kbd> now moves focus to the next unresolved thread, wrapping across files and skipping resolved threads even when unfolded with <kbd>h</kbd>.  When none remain, focus returns to the source.  Reopening a thread keeps its focus.

## TCrit 0.8.1

### Fixed

- <kbd>[</kbd> / <kbd>]</kbd> now visit resolved line and file comments when unfolded with <kbd>h</kbd>, while continuing to skip them when folded

### Documentation

- Clarified comment editing shortcuts, suggestion replacement, and scrolling through code context and thread history

## TCrit 0.8.0

### Added

- **Supplied diff reviews** — `tcrit --diff[=FILE]` accepts Git unified diffs from a file or stdin, including outside a repository; snapshots survive Herdr/tmux launches and can be replaced for another review round
- **Fixed review scopes** — `--scope=all|staged|unstaged|A..B|A...B` keeps each comparison and its comments in a separate session; `--staged` and `--unstaged` are aliases, and committed comparisons display the right-hand commit's content
- **Native input cursor** — comment and reply editors expose the real terminal cursor so IME composition follows the insertion point after wrapping and scrolling
- **Resolved-thread display toggle** — <kbd>h</kbd> folds or unfolds resolved comments across all files, including their visibility in the sidebar

### Changed

- **Author-based comment colors** — comments and replies share a color per author, with your own messages in white
- Unfocused threads show only the latest message; focused histories use at most 10 wrapped rows, and reply dialogs use up to 16, with older or longer content accessible by scrolling
- The mouse wheel focuses and scrolls comment threads; resolved threads expand on focus and fold again on blur unless folding is disabled
- <kbd>[</kbd> / <kbd>]</kbd> skip resolved comments; vertical movement still visits them, while visual range selection skips comment boxes
- Suggest selects the inserted code for immediate deletion or replacement while preserving the fences and existing comment
- Gemini installs the same shared `tcrit` and `tcrit-cli` skills as the other integrations, with review rounds handled by the original agent

### Breaking changes

- Git review defaults to `--scope=all` (staged, unstaged, and untracked changes).  To review against a branch, specify a comparison such as `--scope=main...HEAD`
- Removed `--base`, `--base-branch`, the `base_branch` setting, and automatic base-branch fallback; use `--scope` instead
- Existing installations of the old Gemini subagent may retain `.gemini/agents/tcrit.md`; check for customizations before removing it and reinstall the shared skills with `tcrit install gemini`

## TCrit 0.7.3

### Added

- **Staged-only reviews** — `tcrit --staged` and `tcrit review --staged` read the file list, content, and diffs exclusively from the Git index; bundled agent integrations document the safer scope
- **Visible review scope** — the code-review header always identifies staged changes, the working tree, or the active base ref

## TCrit 0.7.2

### Fixed

- `tcrit install opencode` run from the home directory now installs into OpenCode's global config directory (`$XDG_CONFIG_HOME/opencode`, `~/.config/opencode` by default) instead of `~/.opencode`

## TCrit 0.7.1

### Added

- **OpenCode integration** — `tcrit install opencode` installs the `/tcrit` command and the `tcrit-cli` skill; the `all` target now includes OpenCode
- **`tcrit-cli` reference skill** — documents `tcrit comment`, `tcrit comments`, session and plan targeting, bulk JSON input, the review file format, and clearing, so agents no longer guess at headless usage

### Changed

- **Simpler skill set** — a single `tcrit` skill passes its arguments straight to the CLI, which chooses between git changes, a document, and a plan, instead of asking the user which mode to use; Claude Code, Codex, OpenCode, and Gemini all install the same `tcrit` + `tcrit-cli` pair
- The Claude Code plugin ships the skills under `plugin/tcrit/skills/` and is invoked as `/tcrit:tcrit`

### Fixed

- Files deleted since the base ref now show their removed lines in the code review TUI instead of an empty tab
- A commented file whose addition is reverted in a later round now shows a placeholder instead of its stale content; the comments stay in the sidebar and in `review.json`
- Resolved file comments stay in the sidebar as collapsed headers so they can be reopened with <kbd>r</kbd>, instead of vanishing
- <kbd>[</kbd> and <kbd>]</kbd> now visit file comments too, moving focus to their sidebar entry, and work from the sidebar as well as the content pane

### Removed

- The `tcrit-review`, `tcrit-code-review`, and `tcrit-plan-review` skills, the `tcrit:review`, `tcrit:code-review`, and `tcrit:plan-review` plugin commands, and the legacy root-level plugin manifest inherited from upstream

## TCrit 0.7.0

### Added

- **Native Herdr workflow** — discover the invoking Herdr workspace, tab, and pane from inherited context or process ancestry, open reviews in a dedicated full-width tab, and restore focus to the agent tab between rounds

### Changed

- Multiplexer discovery now supports Herdr and tmux together and selects whichever context is nearest in the process ancestry when they are nested

## TCrit 0.6.3

### Added

- **Codex skill installer** — `tcrit install codex` installs project-local or global review skills with Codex invocation syntax and reply attribution; the `all` target now includes Codex

### Changed

- <kbd>Ctrl-PgUp</kbd> and <kbd>Ctrl-PgDn</kbd> scroll through complete code context and thread history while the comment textarea keeps focus

### Fixed

- A reviewer can edit only their latest reply when it is also the thread's latest reply, preventing an earlier response from being overwritten after another participant replies

## TCrit 0.6.2

### Changed

- Agent replies now use cyan text so they remain visually distinct from reviewer comments in inline and sidebar threads
- Dialog shortcut keys use highlighted backgrounds, with labels matching their actual keys
- Reply editors keep complete code context and thread history together in one scrollable region while leaving actions accessible in short terminal panes
- Newly saved comments remain selected so they can be deleted immediately if needed

### Fixed

- Inserting a suggestion leaves the cursor at the end of the final suggested code line and scrolls it into view

## TCrit 0.6.1

### Added

- **Deleted-line comments** — select and comment on removed lines with the keyboard or mouse, including lines in fully deleted files
- **Direct comment deletion** — press <kbd>d</kbd> to delete the selected comment after confirmation without opening its thread first

### Fixed

- Application headers consistently use TCrit branding
- The code header remains stable while dragging a mouse selection beyond the viewport

## TCrit 0.6.0

### Added

- **Mouse-first TUI controls** — click file tabs, code lines, comment threads, sidebar items, dialog buttons, and the review-finish button; scroll with the mouse wheel, and drag the gutter to select line ranges

## TCrit 0.5.1

### Added

- **Suggestion blocks** — press <kbd>Ctrl-Y</kbd> to insert a GitHub-compatible `suggestion` block for the selected line or a line comment's anchor, including in replies
- **External editor support** — press <kbd>Ctrl-O</kbd> to edit comment and reply bodies in `$EDITOR` without leaving the review session

### Fixed

- Changed-line backgrounds remain continuous across Markdown bold and code spans

## TCrit 0.5.0

### Added

- **File-level comments** — press <kbd>f</kbd> to comment on the active file without attaching feedback to a specific line; file threads appear at the top of the comment sidebar
- **Keyboard help** — press <kbd>?</kbd> for a compact reference covering navigation, review, search, selection, and dialog controls
- **Native tmux context discovery** — tcrit can find the invoking pane through process ancestry when agent environments do not inherit `TMUX` or `TMUX_PANE`

### Changed

- Resolved comment threads collapse out of the active sidebar while remaining available inline for reopening
- Code review tabs refresh between rounds so newly added and removed files appear without restarting the TUI
- The persistent footer now emphasizes review-specific actions and leaves conventional navigation keys to the help screen

### Fixed

- Concurrent CLI comments and replies no longer overwrite one another
- Long syntax-highlighted source lines wrap instead of being truncated
- Nested Markdown styles preserve ANSI colors and backgrounds correctly

## TCrit 0.4.0

### Changed

- **Crit-compatible review workflow** — review state now uses CritJSON, review commands block until feedback is finished, and `tcrit comment` / `tcrit comments` use crit-compatible syntax for agent replies and automation
- **Installation commands** — `tcrit install` and `tcrit check` replace the former `setup-claude` and `setup-gemini` commands

### Added

- **Versioned plan reviews** — `tcrit plan` stores immutable revisions and carries comments forward as plans change
- **Thread lifecycle controls** — reviewers can resolve or reopen threads, reply from the TUI, and delete only comments or replies they authored in the current round
- **Cross-file navigation** — <kbd>[</kbd> / <kbd>]</kbd> traverse comment threads, while <kbd>n</kbd> / <kbd>N</kbd> traverse changes without wrapping; <kbd>&lt;</kbd> / <kbd>&gt;</kbd> jump to the current file's first or last line
- **Resolve-all approval** — finishing a round without new feedback can resolve every remaining thread and approve in one step

### Fixed

- Comments retain their intended location across edited review rounds, including drift detection when the original text disappears
- Inline replacement diffs preserve whitespace and highlight only the words that actually changed

## TCrit 0.3.1

### Added

- **`--version` flag** — `tcrit --version` reports the build version, resolved from release ldflags or Go build info

### Fixed

- **Release automation** — GoReleaser still pointed at the pre-rebrand `cmd/crit` path, so tagged releases failed to build; releases now ship `tcrit` binaries again
- Release builds are now gated behind a passing CI run (gofmt, `go vet`, `go test`) with hardened, SHA-pinned workflows, and Renovate keeps dependencies and action refs up to date

## TCrit 0.3.0

Forked from [crit](https://github.com/kevindutra/crit) and rebranded to **tcrit**.

### Changed

- **Renamed to tcrit** — the binary, embedded skills, commands, and plugin are now `tcrit`; the Go module moved to `github.com/knu/tcrit`

### Added

- **`tcrit clear`** — clear comments for a document or code review session; `--all` deletes all saved review state (upstream PR #9)
- **Re-review flow** — starting a new review asks whether to keep or clear existing comments
- **Approval confirmation** — quitting a review without new comments asks for confirmation before approving
- **Gemini CLI support** — `tcrit setup-gemini` installs Gemini CLI agents for the review workflow (upstream PR #8)
- **Paging keybindings** — <kbd>PgUp</kbd>/<kbd>PgDn</kbd>/<kbd>Home</kbd>/<kbd>End</kbd> in the review TUI (upstream PR #10)

### Fixed

- Paths with spaces and special characters are handled correctly in git operations
- <kbd>n</kbd>/<kbd>N</kbd> change navigation jumps to the correct offsets in files with long wrapped lines
- Detached reviews open the tmux split from the invoking pane

## 0.2.2

### Changed

- Bumped plugin versions to 1.2.2

## 0.2.1

### Fixed

- `crit review --code --detach --wait` now correctly opens in a tmux split pane instead of failing with a TTY error

## 0.2.0

### Added

- **Multi-file code review** — `crit review --code` detects changed files in your git repo and opens a tabbed TUI with syntax highlighting and diff markers
- **Tabbed file navigation** — <kbd>tab</kbd>/<kbd>shift+tab</kbd> to switch files, <kbd>/</kbd> to search
- **Change navigation** — <kbd>n</kbd>/<kbd>N</kbd> to jump between changed lines within a file
- **Aggregate status** — `crit status --code` outputs comments across all reviewed files as JSON
- **Session management** — code review sessions are persisted to `.crit/code-review.yaml`
- **Review router skill** — `/crit:review` asks whether to review code or a document, then routes to the appropriate workflow
- **Code review skill** — `/crit:code-review` runs the full code review workflow in Claude Code
- **Plan review skill** — `/crit:plan-review` routes single-file document reviews

### Changed

- <kbd>tab</kbd> now switches between file tabs in code review mode (was: switch panes)
- <kbd>s</kbd> toggles the comment sidebar (was: <kbd>tab</kbd>)
- Review skill restructured into router pattern with separate code and plan review skills

## 0.1.0

Initial release.

- Interactive TUI for reviewing markdown documents
- Inline comments with visual select mode
- tmux split pane integration (`--detach --wait`)
- Scriptable CLI (`crit comment`, `crit status`)
- Claude Code skill (`/crit-review`)
- Shell completions (bash, zsh, fish)

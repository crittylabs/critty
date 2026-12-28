# Read documents, patches, and images

```bash
critty README.md              # Read a document in the current terminal
critty src/main.go:64         # Open source at a line
critty changes.patch          # Read a patch with syntax highlighting
```

Follow local Markdown links to browse related documents or jump to headings and HTML anchors.  Back and Forward restore your reading position without creating a saved review.  Press <kbd>D</kbd> <kbd>S</kbd> to switch a standalone patch between unified and side-by-side layouts.  Highlighting uses the patch's filenames and available hunk context, so a hunk starting inside a multiline string or comment may have limited syntax context.

The viewer hides line numbers by default and shows an outline when one is available.  Markdown headings and source declarations carry their colors into the outline.  To inspect the original markup, press <kbd>M-u</kbd> or click the syntax name in the file header.  Repeat to return to formatted Markdown.  Set line-number visibility, wrapping width, and syntax associations in [configuration](configuration.md#reading-layout).  Use Help for the full mouse and keyboard controls.

## Browse local files

Open a directory with `critty DIR` or `critty view DIR` to start Files and Search there.  For example, `critty src` starts at `src`, while `critty --focus src .` expands and selects `src` in the current directory.  Select `..` to go up or use Tab and Shift+Tab to open adjacent files.

Use `critty view --focus main.go:64 src` to open `src/main.go` at line 64 with `src` as the root.  Opening the file directly with `critty src/main.go:64` starts Files at the [project root](configuration.md#project-roots) of its parent directory.  A directory inside a Git worktree with no tracked files below it can be browsed as an independent project, even if the enclosing Git repository ignores it.  Outside Git, without a project marker, Files starts at your home directory or the filesystem root.

To browse a file's parent directory, run `critty view --focus "$file" "$(dirname "$file")"`.  This works with absolute and relative paths.  For relative paths, Critty first looks for a match under the selected root from the working directory, then tries the path relative to the root.

When you open a symbolic link directly, Critty opens the target in its own project, using that project's configuration and trust.  A dangling or cyclic link opens as a document containing its target path.

Files displays symbolic links with amber names and a link icon, including links to directories.  Select a link to read the stored path.  Click the path or press <kbd>o</kbd> to follow it.  A link outside the current project offers a separate viewer.  Press <kbd>q</kbd> to return to the original viewer.  To inspect a link directly, use `critty view --focus LINK DIR` with its containing directory or open it in Files.

![A symbolic link destination with ordinary and ignored symbolic links in Files](https://github.com/user-attachments/assets/e689a82b-dc40-4b14-bcf1-9fca6539e38b "Captured with v4.4.0")

In Git diffs and document reviews, the stored path is reviewable text.  A changed symbolic link has a destination on either side of the diff, and a type change between a link and a regular file shows the link path alongside the file's changes.  The header identifies a binary file on the other side of a type change.  Following a destination opens the corresponding live filesystem path.

Use `--attachment FILE` to pin a file alongside the directory, even if it lives outside the tree.  Repeat the option to pin more files.  To start on an attachment, pass its original path to `--focus`.

Select a folder to read its README or Obsidian folder note above a linked index.  Click the folder icon to expand or collapse it while keeping your place in the open file.

![A folder README above its linked directory index in a dark terminal](https://github.com/user-attachments/assets/9866c2fa-c93e-435f-be4d-372ae705af0f "Captured with v4.4.0")

![The same folder preview in a light terminal](https://github.com/user-attachments/assets/2433f70d-34cb-4e82-a83e-65cf51b81733 "Captured with v4.4.0")

Move up or down in the Files tree to preview the selected file.  Press Enter to move focus into the file or offer to open it in an external application.  Browsing past files leaves the navigation history unchanged.  From the Files sidebar, use `n` and `N` to move to the next or previous pinned tab while keeping focus in the sidebar.

Press <kbd>a</kbd> in Files, a content tab, or Outline to open the selection in a [configured application](configuration.md#applications).  Press its key to launch it immediately, or click its name.  <kbd>M-a</kbd> also opens the menu, including from a project search field, except where it invokes Ask AI.  <kbd>M-e</kbd> opens the selection directly in your editor.  Critty reloads changed live source after the editor exits, including in reviews and folder previews, even with Watch off.  The cursor and scroll position are preserved where possible.  In Outline, both commands use the selected heading or symbol's line.

Use `C-x /`, `M-#`, or `F3` to search across the project.  During incremental search, all three shortcuts carry the current query and matching options into Project Search.  Press Enter or use a result to save the query in the shared search history.

Narrow the results by path or file type.  Click the **Ignored** control in the sidebar's lower-right border to include ignored files in both Search and Files.  Tracked files and non-ignored dotfiles are included by default.  Press `u` to inspect the source of a formatted line until you move away.  Press `P` to pin a file or `M-A` to pin all matching files.  While any tabs are pinned, Tab and Shift+Tab cycle through those tabs.

![Project search with ignored files hidden and a formatted Markdown preview](https://github.com/user-attachments/assets/a2638317-57f3-4351-9252-4e5d80ba1599 "Captured with v4.4.0")

Click a Markdown table header to sort in ascending order.  Click again to reverse the order and a third time to restore the original rows.  For example, you can compare working sets measured in KiB, MiB, and GiB.

When a column is too narrow or too wide, drag its divider, or double-click the divider to fit the longest cell.  Press <kbd>T</kbd> or click the triangle next to a hovered cell to enter table mode.  Use the arrow keys or click to move between cells.  <kbd>s</kbd> sorts by the focused column, <kbd>w</kbd> sets its width, <kbd>-</kbd> or clicking a horizontal rule shows or hides lines between rows, and <kbd>g</kbd> puts the table back as written.  <kbd>q</kbd> returns and keeps your changes.

Hold Shift while moving with the arrow keys, or drag from cell padding, to select a rectangular range.  Copy with <kbd>M-w</kbd> to get a Markdown table with the original column headers.  On local macOS, spreadsheet applications can paste the exact selected cells as an HTML table.

![A pinned benchmark report with a sorted Markdown table and rectangular cell selection](https://github.com/user-attachments/assets/b4bef8e7-2231-4aa8-9968-e4474546066c "Captured with v4.4.0")

For a large text file, press `>` to reach **Load more** and press Enter or click to read the next page.  When forward incremental search reaches the end of the loaded text, press `y` to read another page or `n` to move to the next file.

![Incremental search asks whether to read another page](https://github.com/user-attachments/assets/73ff2bed-b7f0-4eb2-ac12-0292dd241040 "Captured with v4.4.0")

## Reading Markdown in view mode

Browse documents without starting a review.  Headings, highlighted code blocks, tables, task lists, alerts, and callouts stay readable in dark and light terminals.  Common inline HTML such as `<b>`, `<u>`, `<del>`, `<mark>`, `<kbd>`, and `<a href>` is shown as formatting when its tags are matched.

![Markdown view with code, a table, task lists, and callouts in a dark terminal](https://github.com/user-attachments/assets/b9738bcb-b302-4403-9a08-3d1fae33d103 "Captured with v4.4.0")

![The same Markdown document in a light terminal](https://github.com/user-attachments/assets/c7819838-0257-4e18-b495-b68be6bb44b3 "Captured with v4.4.0")

In an Obsidian vault, follow Wiki links and read embedded notes and blocks, highlights, foldable callouts, tags, and Tasks statuses.  See [Read an Obsidian vault in Critty](obsidian.md) for examples, community plugin support, and how to run Bases and DataviewJS queries.

![Obsidian highlights, a Wiki link, a callout, task statuses, and an embedded block](https://github.com/user-attachments/assets/e294d443-c60d-4f1d-aa9e-b73680297b31 "Captured with v4.4.0")

## Inspecting Markdown source

Press <kbd>M-u</kbd> to inspect the markup behind the formatted document.

![Syntax-highlighted Markdown source in a dark terminal](https://github.com/user-attachments/assets/155c767f-0dc5-4c77-9b6e-fa7307434a73 "Captured with v4.4.0")

![Syntax-highlighted Markdown source in a light terminal](https://github.com/user-attachments/assets/1af9acf3-b036-4ed0-85db-2fe07d91dadb "Captured with v4.4.0")

## Reading standalone patches

Inspect a patch in unified or side-by-side view, with syntax highlighting for the changed source.

![A standalone patch in side-by-side view in a dark terminal](https://github.com/user-attachments/assets/4777fe25-b31a-440a-a1e3-b2f5d9d77667 "Captured with v4.4.0")

![The same patch in a light terminal](https://github.com/user-attachments/assets/7e337fe5-6589-4828-bfb0-61a422455c3d "Captured with v4.4.0")

## Select and copy text

To quote part of a line, drag across the text or press <kbd>F7</kbd> to turn on caret browsing.  Move the terminal cursor to the start, press <kbd>v</kbd>, then extend the selection by character or word.  You can also hold Shift while using the arrow keys.  Press <kbd>M-w</kbd> or <kbd>Y</kbd> to copy it.  Copies contain the source text, with wrapped rows joined and gutters and annotations left out.  Markdown retains its formatting and link targets, even when selecting part of a link label.  Text goes to the kill ring and system clipboard; system clipboard access requires terminal OSC 52 support.

Input fields select the same way: drag in the comment editor or a single-line input, copy with <kbd>M-w</kbd> or **Copy text**, paste the clipboard with <kbd>C-v</kbd> or <kbd>M-v</kbd>, and use <kbd>M-z</kbd> and <kbd>M-Z</kbd> to undo and redo successive edits.  In text fields, <kbd>C-y</kbd> yanks from the kill ring.

Without a text selection, <kbd>M-w</kbd> copies the current source line or selected line range.  On a comment it copies the body; on a thread it copies the parent and all replies with author names, retaining the original Markdown.  Press <kbd>@</kbd> to copy a file/line reference or comment ID.  With a line range selected, it copies a reference such as `@src/main.go#L64-L68`.  Follow these references in comments and attached documents by clicking them.  In an attachment, <kbd>M-o</kbd> follows a reference on the cursor line.  A reference such as `@src/main.go#L64:8-12` highlights the specified characters.  The orange gutter link takes you back to the referring comment.  Comment IDs select their thread.

Local Markdown links in review documents select an existing tab first.  Without a matching tab, Markdown, files recognized by your syntax rules, and files detected as text open in the editor.  Other files, such as PDFs, open in the OS default application after you confirm the resolved path.  A video embed offers a **Play video** button that opens recognized media directly.  View mode keeps document navigation inside Critty.  External applications do not open over SSH.

## Navigate source and Markdown outlines

The outline below the Files tree lets you jump to Markdown headings or source declarations, including in attachments.  Source outlines support Go, JS/TS, Rust, Ruby, Python, Swift, Kotlin, C/C++, Objective-C/C++, Java, Zig, Lua, Bourne-family shell scripts, Perl, Emacs Lisp, and VimL.  Known file names and shebangs such as `#!/usr/bin/env ruby` identify scripts without a language suffix for both syntax highlighting and outlines; `env -S` is also supported.  Go uses its standard parser; other languages use lightweight rules for conventionally formatted code and may miss or misidentify unusual syntax.  Entries stay in source order, with nesting where available.  See Keyboard Help for navigation and resizing.

Follow the source outline as you move through code, or jump to a Markdown heading.  <kbd>M-G</kbd> focuses the outline; Enter returns to the source.

![Source declarations and their outline in Ghostty](https://github.com/user-attachments/assets/a237d059-5f9f-43e3-8e3f-52fa71da642e "Captured with v4.4.0")

https://github.com/user-attachments/assets/33a6b03f-c7ab-4ee5-ab23-d5167089e752

## Step through links

Press <kbd>L</kbd> in a Markdown file to move to the next link and step through links from there, without moving the cursor to each link's line first.  The focused link is highlighted, and its destination appears in one row right under it, so your eyes stay in the text as you step.  The row moves left when a long destination would not fit before the edge of the pane, and a click on it follows the link.  The footer lists the keys that act on the link.

- The arrow keys, <kbd>j</kbd>/<kbd>k</kbd>, <kbd>h</kbd>/<kbd>l</kbd>, <kbd>n</kbd>/<kbd>N</kbd>, and their Emacs equivalents focus the next or previous link.  They stop at the first and last link of the file.
- <kbd>RET</kbd> or <kbd>o</kbd> opens the link and returns to normal reading.
- <kbd>M-w</kbd> copies the link's URL, path, or reference, and <kbd>M-W</kbd> its text.  Footnote references and their return marks lead only within the file, so they have nothing to copy.
- <kbd>q</kbd> or <kbd>ESC</kbd> returns.

Buttons on the pane's lower border do the same with the mouse.  A button is dimmed when the focused link gives it nothing to act on.  Any other mouse action returns first and then acts as usual.

<kbd>L</kbd> starts at the first link on the cursor line, or at the next link below when the line has none.  It continues from your position in the line, so it picks up where you stopped.  A search key such as <kbd>C-s</kbd> or <kbd>C-r</kbd> leaves the links and searches from the focused one.

Incremental search, link navigation, and caret browsing share that position.  As in Emacs, a search toward the end of the file leaves it after its match and a search toward the start leaves it before the match.  A link does the same with its text, and caret browsing leaves it at the caret.  Each of them starts from the position it finds: <kbd>L</kbd> right after a search focuses the link at or after the match, <kbd>F7</kbd> after leaving a link puts the caret beside that link, and a search in the opposite direction finds the same match again.  The position lasts while the cursor stays on the line.  On any other line, including one you come back to, everything starts from the beginning of the line.  A backward search from there begins with the line above.

## Where a jump lands

A jump places its target where you can keep reading, instead of scrolling only far enough to bring it into view.  A heading that lands on the last rows of the pane is on screen, but the text under it is not.

The rule has two parts.

1. **Leave a well-placed target alone.**  When the target is already in the upper third of the pane, below a top margin of two rows, the text does not move.  Stepping through nearby headings or search results then keeps the page still.
2. **Otherwise move the target to a fixed row**, whether it was above the pane, below it, or low inside it.  The row depends on what you jumped to.

| Target | Lands | Why |
| --- | --- | --- |
| A section: an outline entry, a heading or anchor link, a Wiki link to a heading or block | On the top margin, two rows from the top | You read on from a heading, so the pane shows as much as possible of what follows.  The margin keeps the end of the previous section in sight. |
| A line: a `#L30` or `@path#L30` reference, Go to line, a footnote, a quoted source line, a search result opened from the Search tab | A quarter of the way down | You read a line with the lines that lead up to it, so some of them stay above. |

Panes shorter than 16 rows use a smaller margin.  Near the start or end of a document the text can only scroll so far, and the target stays where the document allows.

The target line flashes briefly so that you can find it: yellow after following a link or reference, magenta after a jump from the outline.

Some movements keep their own behavior:

- Back and Forward restore the position you left, including in directory indexes and folder notes.
- Moving the cursor, and stepping through incremental search matches, scroll only as far as needed.  Repositioning on every step would make the text hard to follow.
- Moving between changes and between comments shows the whole change or thread.

## Search the focused pane

Press <kbd>C-s</kbd> or <kbd>/</kbd> to search forward, or <kbd>C-r</kbd> or <kbd>?</kbd> to search backward.  In Files and Outline, search covers the entries in expanded branches.  In Comments, it includes earlier messages and replies in the current file's listed threads.  Press <kbd>Enter</kbd> to select the match, or <kbd>Esc</kbd> to return to where you started.

While writing a comment or reply, press <kbd>C-r</kbd> to search backward from the draft cursor through the draft and earlier messages.  During search, <kbd>C-r</kbd> and <kbd>C-s</kbd> step backward and forward.  The search prompt replaces the action buttons.  Press <kbd>Enter</kbd> at a draft match to edit there.  At an earlier message, <kbd>Enter</kbd> keeps the thread scrolled to the match and returns to your draft cursor.  <kbd>Esc</kbd> restores both positions.  After leaving search, <kbd>C-s</kbd> saves the edit.

When you open a file with `critty FILE` or `critty view FILE`, incremental search defaults to the current file.  When you open a directory or review, search in the source pane covers all files by default.  Use the **Files** button or <kbd>M-s</kbd> <kbd>m</kbd> during search to switch scopes.  Critty keeps your choice for the rest of the session.  Selecting lines temporarily limits search to that file.

New searches use regular expressions and smart case: a lowercase query ignores case, and one with an uppercase letter matches case.  Turn the footer's **SmartCase** switch off, with a click or <kbd>M-s</kbd> <kbd>s</kbd>, to make every search match case; incremental search and project search share it.  Regular expressions support backreferences and lookaround.  Press <kbd>M-e</kbd> to edit a long query in place, or <kbd>M-p</kbd> / <kbd>M-n</kbd> to recall earlier queries with their original matching mode and case settings.  Project Search and incremental search share this history across worktrees of the same repository.

![Incremental search finds matches across attached files by default](https://github.com/user-attachments/assets/e5770c97-c306-41e7-b8ba-01f01d1ee7bc "Captured with v4.4.0")

## Image previews

With Images on, Critty reuses recent previews when you switch files.  It remembers the dimensions of images, math, and Mermaid diagrams separately, so text stays in place while a preview reloads.  If the size has changed, Critty adjusts the space to fit.

Image previews need a terminal with Kitty graphics protocol support and Unicode image placeholders, such as Kitty, Ghostty, iTerm2, or the Herdr desktop app.  Through tmux or Herdr TUI, enable image passthrough; for tmux, run `tmux set -g allow-passthrough on`.

With `allow-passthrough on`, keep the Critty pane selected in the only client displaying that window; other clients can view different windows.  With `all`, other clients must not share that window, even when it is hidden.  Nested tmux image previews are not supported.

After enabling passthrough, run `critty doctor` in the foreground of that terminal to probe image support and check forwarding settings.  Herdr TUI checks read local configuration; running server and remote client settings may differ.

PNG, JPEG, GIF, and WebP are supported directly.  SVG previews use `rsvg-convert`, `merman-cli`, or `resvg` found on PATH, with no extra setting.  A self-contained `<svg>` element in a Markdown document shows its preview below the closing tag.  SVG files retain their XML source alongside the preview; Markdown images and comment editors support SVG too.  Large or unsupported images appear as text placeholders.  Supplied patches can show Before and After SVG previews when they contain complete source snapshots.  You can opt in to previews from selected HTTPS hosts with `remote_image_hosts`.  See [SVG preview details](configuration.md#svg-previews) and [remote image setup](configuration.md#remote-image-previews).

Markdown math expressions in `$...$` and `$$...$$` can appear as images in documents and comments, including code blocks such as suggestions and Markdown examples.  Inline formulas follow the surrounding text size; wide block formulas in document views scroll horizontally.  Copying keeps the original TeX; searching, selecting lines, or turning Images off reveals the source.  The comment editor keeps the source with previews below it.  Single-line expressions try RaTeX found on PATH first, with LaTeX plus dvipng as fallback; multiline expressions use LaTeX directly.  These optional tools stay outside Critty, and missing tools or rendering failures leave the source visible.  See [math preview setup and limits](configuration.md#math-previews).

Fenced `mermaid` blocks can appear as diagrams through the optional native Merman CLI, with mmdr as fallback.  The comment editor keeps the source with a preview below it.  Press <kbd>I</kbd> or <kbd>M-i</kbd> (<kbd>Alt+i</kbd>) outside input, use <kbd>M-i</kbd> while editing comments, or click **Images** to toggle image, math, and Mermaid previews together.  See [Mermaid setup and limits](configuration.md#mermaid-previews).

Attach images alongside review documents with `--attachment image.png`, including in attachment-only reviews.  Images are saved with the review, so resuming keeps the reviewed version even if the original changes or disappears.  Supported terminals show the image inline and in the lightbox; other terminals show its format and dimensions.  Image attachments are limited to 5 MiB and 16 megapixels.  Animated GIFs display their first frame.

## Previewing an image attachment

![An image attached directly to a review in Ghostty](https://github.com/user-attachments/assets/a3e29f44-c968-446a-a871-6cbf9a14f32f "Captured with v4.4.0")

## Reviewing an image replacement

Compare the Before and After previews with the format, pixel dimensions, and file size listed for each image when available.

![Before and After image previews in Ghostty](https://github.com/user-attachments/assets/a5bdb0a7-926f-484d-91d8-eaf9fe028635 "Captured with v4.4.0")

## Previewing an image while writing a comment

![Image preview beneath a comment draft in Ghostty](https://github.com/user-attachments/assets/90756633-6152-4f54-9d2d-f92cd9b97ba5 "Captured with v4.4.0")

## Inspecting an attached image in the lightbox

Click **Open in viewer** or press `Enter` to open an image in the system viewer.  For videos embedded with `![]()`, click **Play video** below the embed to open the system player.  Remote videos use the [HTTPS host allowlist](configuration.md#remote-image-previews).

![Lightbox showing a local image from an attached Markdown document](https://github.com/user-attachments/assets/ff3cce75-393d-4333-99df-c9429f80925d "Captured with v4.4.0")

## Previewing math, Mermaid diagrams, and SVG images

Read formulas, diagrams, and vector images alongside their source.  Missing renderers can be installed with `critty install tools`.

## Block and inline math expressions

https://github.com/user-attachments/assets/6d9268d6-8b39-4221-be23-ed671de1bc23

![Math formulas rendered in a Critty review in Ghostty](https://github.com/user-attachments/assets/e10a848b-b691-4f24-a77f-62d63f13752f "Captured with v4.4.0")

## Mermaid diagrams

![A Mermaid flowchart rendered in a Critty review in Ghostty](https://github.com/user-attachments/assets/1238e859-7070-4838-a6f2-3a96fea1c742 "Captured with v4.4.0")

## SVG images

![An SVG image rendered in a Critty review](https://github.com/user-attachments/assets/f0855be3-4e88-4baf-9bfe-89087583a62f "Captured with v4.4.0")

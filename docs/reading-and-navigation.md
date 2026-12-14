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

Use `critty view --focus main.go:64 src` to open `src/main.go` at line 64 with `src` as the root.  Opening the file directly with `critty src/main.go:64` starts Files at the nearest Git or Obsidian root, falling back to your home directory or the filesystem root.

To browse a file's parent directory, run `critty view --focus "$file" "$(dirname "$file")"`.  This works with absolute and relative paths.  For relative paths, Critty first looks for a match under the selected root from the working directory, then tries the path relative to the root.

Use `--attachment FILE` to pin a file alongside the directory, even if it lives outside the tree.  Repeat the option to pin more files.  To start on an attachment, pass its original path to `--focus`.

Select a folder to read its README or Obsidian folder note above a linked index.  Click the folder icon to expand or collapse it while keeping your place in the open file.

Use `C-x /` or `M-#` to search across the project.  Narrow the results by path or file type.  Press `u` to inspect the source of a formatted line until you move away.  Press `P` to pin a file or `M-A` to pin all matching files.  While any tabs are pinned, Tab and Shift+Tab cycle through those tabs.

![Project search with seven matches across three files and a formatted Markdown preview](https://github.com/user-attachments/assets/77abfe4a-5dd5-488b-a0a6-c1218098fa90 "Captured with v3.2.0")

Click a Markdown table header to sort in ascending order.  Click again to reverse the order and a third time to restore the original rows.  For example, you can compare working sets measured in KiB, MiB, and GiB.

![A pinned benchmark report with a Markdown table sorted by working set size](https://github.com/user-attachments/assets/5cca076e-77f8-4f20-9579-4da2d2203edd "Captured with v3.2.0")

For a large text file, press `>` to reach **Load more** and press Enter or click to read the next page.  When forward incremental search reaches the end of the loaded text, press `y` to read another page or `n` to move to the next file.

![Incremental search asks whether to read another page](https://github.com/user-attachments/assets/4cbc6192-f209-422b-9a67-450065ab4071 "Captured with v3.2.0")

## Reading Markdown in view mode

Browse documents without starting a review.  Headings, highlighted code blocks, tables, task lists, alerts, and callouts stay readable in dark and light terminals.

![Markdown view with code, a table, task lists, and callouts in a dark terminal](https://github.com/user-attachments/assets/fe55eb31-6a24-4cd1-a071-06098442a863 "Captured with v3.2.0")

![The same Markdown document in a light terminal](https://github.com/user-attachments/assets/cd8c628e-d9d3-4e03-9a6f-47440706cc26 "Captured with v3.2.0")

Obsidian vaults support Wiki links, note and block embeds, highlights, foldable callouts, tags, and Tasks statuses.

![Obsidian highlights, a Wiki link, a callout, task statuses, and an embedded block](https://github.com/user-attachments/assets/647a4d2b-b50c-4e07-a952-c9f81f67edd3 "Captured with v3.2.0")

## Inspecting Markdown source

Press <kbd>M-u</kbd> to inspect the markup behind the formatted document.

![Syntax-highlighted Markdown source in a dark terminal](https://github.com/user-attachments/assets/7b091568-a995-4266-b34c-4db8102213dd "Captured with v3.2.0")

![Syntax-highlighted Markdown source in a light terminal](https://github.com/user-attachments/assets/203ba0be-42bf-42d4-b708-a52301e25529 "Captured with v3.2.0")

## Reading standalone patches

Inspect a patch in unified or side-by-side view, with syntax highlighting for the changed source.

![A standalone patch in side-by-side view in a dark terminal](https://github.com/user-attachments/assets/69e63400-b774-4d2b-81a1-af36793a7c6d "Captured with v3.2.0")

![The same patch in a light terminal](https://github.com/user-attachments/assets/ae6dd676-21f1-4c2c-b2bb-8849cc9ce1f5 "Captured with v3.2.0")

## Select and copy text

To quote part of a line, drag across the text or press <kbd>F7</kbd> to turn on caret browsing.  Move the terminal cursor to the start, press <kbd>v</kbd>, then extend the selection by character or word.  Press <kbd>M-w</kbd> or <kbd>Y</kbd> to copy it.  Copies contain the source text, with wrapped rows joined and gutters and annotations left out.  Markdown retains its formatting and link targets, even when selecting part of a link label.  Text goes to the kill ring and system clipboard; system clipboard access requires terminal OSC 52 support.

Input fields select the same way: drag in the comment editor or a single-line input, copy with <kbd>M-w</kbd> or **Copy text**, paste the clipboard with <kbd>C-v</kbd> or <kbd>M-v</kbd>, and use <kbd>M-z</kbd> and <kbd>M-Z</kbd> to undo and redo successive edits.  In text fields, <kbd>C-y</kbd> yanks from the kill ring.

Without a text selection, <kbd>M-w</kbd> copies the current source line or selected line range.  On a comment it copies the body; on a thread it copies the parent and all replies with author names, retaining the original Markdown.  Press <kbd>@</kbd> to copy a file/line reference or comment ID.  Follow these references in comments and attached documents by clicking them.  In an attachment, <kbd>M-o</kbd> follows a reference on the cursor line.  A reference such as `@src/main.go#L64:8-12` highlights the specified characters.  The orange gutter link takes you back to the referring comment.  Comment IDs select their thread.

Local Markdown links in review documents select an existing tab first.  Without a matching tab, Markdown, files recognized by your syntax rules, and files detected as text open in the editor; other files, including videos and PDFs, open in the OS default application.  View mode keeps document navigation inside Critty.  External applications do not open over SSH.

## Navigate source and Markdown outlines

The outline below the Files tree lets you jump to Markdown headings or source declarations, including in attachments.  Source outlines support Go, JS/TS, Rust, Ruby, Python, Swift, Kotlin, C/C++, Objective-C/C++, Java, Zig, Lua, Bourne-family shell scripts, Perl, Emacs Lisp, and VimL.  Known file names and shebangs such as `#!/usr/bin/env ruby` identify scripts without a language suffix for both syntax highlighting and outlines; `env -S` is also supported.  Go uses its standard parser; other languages use lightweight rules for conventionally formatted code and may miss or misidentify unusual syntax.  Entries stay in source order, with nesting where available.  See Keyboard Help for navigation and resizing.

Follow the source outline as you move through code, or jump to a Markdown heading.  <kbd>M-G</kbd> focuses the outline; Enter returns to the source.

![Source declarations and their outline in Ghostty](https://github.com/user-attachments/assets/adae274a-66f5-4da5-ab58-94d681a3aad2 "Captured with v3.2.0")

## Search the focused pane

Press <kbd>C-s</kbd> or <kbd>/</kbd> to search forward, or <kbd>C-r</kbd> or <kbd>?</kbd> to search backward.  In Files and Outline, search covers the entries in expanded branches.  In Comments, it includes earlier messages and replies in the current file's listed threads.  Press <kbd>Enter</kbd> to select the match, or <kbd>Esc</kbd> to return to where you started.

While writing a comment or reply, press <kbd>C-r</kbd> to search backward from the draft cursor through the draft and earlier messages.  During search, <kbd>C-r</kbd> and <kbd>C-s</kbd> step backward and forward.  The search prompt replaces the action buttons.  Press <kbd>Enter</kbd> at a draft match to edit there.  At an earlier message, <kbd>Enter</kbd> keeps the thread scrolled to the match and returns to your draft cursor.  <kbd>Esc</kbd> restores both positions.  After leaving search, <kbd>C-s</kbd> saves the edit.

When you open a file with `critty FILE` or `critty view FILE`, incremental search defaults to the current file.  When you open a directory or review, search in the source pane covers all files by default.  Use the **Files** button or <kbd>M-s</kbd> <kbd>m</kbd> during search to switch scopes.  Critty keeps your choice for the rest of the session.  Selecting lines temporarily limits search to that file.

New searches use regular expressions and smart case.  Regular expressions support backreferences and lookaround.  Press <kbd>M-e</kbd> to edit a long query in place, or <kbd>M-p</kbd> / <kbd>M-n</kbd> to recall earlier queries with their original matching mode and case settings.  Worktrees of the same repository share this history.

![Incremental search finds matches across attached files by default](https://github.com/user-attachments/assets/73252b8c-a831-4bea-89a3-934a7ae76317 "Captured with v3.2.0")

## Image previews

Recently viewed image, math, and Mermaid previews stay cached when switching files.  Known preview dimensions remain available with the loaded document even when image data is evicted, keeping the layout stable while it reloads.

Image previews need a terminal with Kitty graphics protocol support and Unicode image placeholders, such as Kitty, Ghostty, iTerm2, or the Herdr desktop app.  Through tmux or Herdr TUI, enable image passthrough; for tmux, run `tmux set -g allow-passthrough on`.

With `allow-passthrough on`, keep the Critty pane selected in the only client displaying that window; other clients can view different windows.  With `all`, other clients must not share that window, even when it is hidden.  Nested tmux image previews are not supported.

After enabling passthrough, run `critty doctor` in the foreground of that terminal to probe image support and check forwarding settings.  Herdr TUI checks read local configuration; running server and remote client settings may differ.

PNG, JPEG, GIF, and WebP are supported directly.  SVG previews use `rsvg-convert`, `merman-cli`, or `resvg` found on PATH, with no extra setting.  SVG files retain their XML source alongside the preview; Markdown images and comment editors support SVG too.  Large or unsupported images appear as text placeholders.  Supplied patches can show Before and After SVG previews when they contain complete source snapshots.  You can opt in to previews from selected HTTPS hosts with `remote_image_hosts`.  See [SVG preview details](configuration.md#svg-previews) and [remote image setup](configuration.md#remote-image-previews).

Markdown math expressions in `$...$` and `$$...$$` can appear as images in documents and comments, including code blocks such as suggestions and Markdown examples.  Inline formulas follow the surrounding text size; wide block formulas in document views scroll horizontally.  Copying keeps the original TeX; searching, selecting lines, or turning Images off reveals the source.  The comment editor keeps the source with previews below it.  Single-line expressions try RaTeX found on PATH first, with LaTeX plus dvipng as fallback; multiline expressions use LaTeX directly.  These optional tools stay outside Critty, and missing tools or rendering failures leave the source visible.  See [math preview setup and limits](configuration.md#math-previews).

Fenced `mermaid` blocks can appear as diagrams through the optional native Merman CLI, with mmdr as fallback.  The comment editor keeps the source with a preview below it.  Press <kbd>I</kbd> or <kbd>M-i</kbd> (<kbd>Alt+i</kbd>) outside input, use <kbd>M-i</kbd> while editing comments, or click **Images** to toggle image, math, and Mermaid previews together.  See [Mermaid setup and limits](configuration.md#mermaid-previews).

Attach images alongside review documents with `--attachment image.png`, including in attachment-only reviews.  Images are saved with the review, so resuming keeps the reviewed version even if the original changes or disappears.  Supported terminals show the image inline and in the lightbox; other terminals show its format and dimensions.  Image attachments are limited to 5 MiB and 16 megapixels.  Animated GIFs display their first frame.

## Previewing an image attachment

![An image attached directly to a review in Ghostty](https://github.com/user-attachments/assets/36c3b64b-4c45-4468-8e32-7ab121baf8ed "Captured with v3.2.0")

## Reviewing an image replacement

Compare the Before and After previews with the format, pixel dimensions, and file size listed for each image when available.

![Before and After image previews in Ghostty](https://github.com/user-attachments/assets/9922cf0b-1328-4e6c-8dd6-870ba55e1b95 "Captured with v3.2.0")

## Previewing an image while writing a comment

![Image preview beneath a comment draft in Ghostty](https://github.com/user-attachments/assets/2a8887ef-5843-4ef3-8c18-74c032dbe16a "Captured with v3.2.0")

## Inspecting an attached image in the lightbox

Click **Open in viewer** or press `Enter` to open an image in the system viewer.  For videos embedded with `![]()`, click **Play video** below the embed to open the system player.  Remote videos use the [HTTPS host allowlist](configuration.md#remote-image-previews).

![Lightbox showing a local image from an attached Markdown document](https://github.com/user-attachments/assets/a34996a6-11c3-4532-b2fb-0f6e0623c61f "Captured with v3.2.0")

## Previewing math, Mermaid diagrams, and SVG images

Read formulas, diagrams, and vector images alongside their source.  Missing renderers can be installed with `critty install tools`.

## Block and inline math expressions

![Math formulas rendered in a Critty review in Ghostty](https://github.com/user-attachments/assets/bd7ccab8-d58b-4a49-978b-c6124bcb529c "Captured with v3.2.0")

## Mermaid diagrams

![A Mermaid flowchart rendered in a Critty review in Ghostty](https://github.com/user-attachments/assets/bbfece2b-9491-4b88-aeb1-a6788386d8aa "Captured with v3.2.0")

## SVG images

![An SVG image rendered in a Critty review](https://github.com/user-attachments/assets/42f8aca7-b385-43c6-bb0a-657074b056e6 "Captured with v3.2.0")

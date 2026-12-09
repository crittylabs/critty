# Read documents, patches, and images

```bash
critty README.md              # Read a document in the current terminal
critty src/main.go:64         # Open source at a line
critty changes.patch          # Read a patch with syntax highlighting
```

Follow local Markdown links to browse related documents or jump to headings and HTML anchors.  Back and Forward restore your reading position without creating a saved review.  Standalone patches support unified and side-by-side layouts; press <kbd>S</kbd> to switch.  Highlighting uses the patch's filenames and available hunk context, so a hunk starting inside a multiline string or comment may have limited syntax context.

The viewer hides line numbers by default and shows an outline when one is available.  Markdown headings and source declarations carry their colors into the outline.  To inspect the original markup, press <kbd>M-u</kbd> or click the syntax name in the file header.  Repeat to return to formatted Markdown.  Set line-number visibility, wrapping width, and syntax associations in [configuration](configuration.md#reading-layout).  Use Help for the full mouse and keyboard controls.

## Reading Markdown in view mode

Browse documents without starting a review.  Headings, highlighted code blocks, tables, task lists, alerts, and callouts stay readable in dark and light terminals.

![Markdown view with code, a table, task lists, and callouts in a dark terminal](https://github.com/user-attachments/assets/bfed82bb-90be-4d82-9146-931ed19c7574 "Captured with v3.0.0")

![The same Markdown document in a light terminal](https://github.com/user-attachments/assets/1d3d2629-72de-4de1-9d18-40a290699037 "Captured with v3.0.0")

## Inspecting Markdown source

Press <kbd>M-u</kbd> to inspect the markup behind the formatted document.

![Syntax-highlighted Markdown source in a dark terminal](https://github.com/user-attachments/assets/58f43b6b-347e-42c6-a683-0a1637bcd48f "Captured with v3.0.0")

![Syntax-highlighted Markdown source in a light terminal](https://github.com/user-attachments/assets/fe61445a-827d-49b1-8100-a32156da9456 "Captured with v3.0.0")

## Reading standalone patches

Inspect a patch in unified or side-by-side view, with syntax highlighting for the changed source.

![A standalone patch in side-by-side view in a dark terminal](https://github.com/user-attachments/assets/84f0981d-df8f-4ce6-a7dc-a836154da376 "Captured with v3.0.0")

![The same patch in a light terminal](https://github.com/user-attachments/assets/bc53bdf9-1293-4631-af93-8e4647750c1e "Captured with v3.0.0")

## Select and copy text

To quote part of a line, drag across the text or press <kbd>F7</kbd> to turn on caret browsing.  Move the terminal cursor to the start, press <kbd>v</kbd>, then extend the selection by character or word.  Press <kbd>M-w</kbd> or <kbd>Y</kbd> to copy it.  Copies contain the source text, with wrapped rows joined and gutters and annotations left out.  Markdown retains its formatting and link targets, even when selecting part of a link label.  Text goes to the kill ring and system clipboard; system clipboard access requires terminal OSC 52 support.

Input fields select the same way: drag in the comment editor or a single-line input, copy with <kbd>M-w</kbd> or **Copy text**, paste the clipboard with <kbd>C-v</kbd> or <kbd>M-v</kbd>, and use <kbd>M-z</kbd> and <kbd>M-Z</kbd> to undo and redo successive edits.  In text fields, <kbd>C-y</kbd> yanks from the kill ring.

Without a text selection, <kbd>M-w</kbd> copies the current source line or selected line range.  On a comment it copies the body; on a thread it copies the parent and all replies with author names, retaining the original Markdown.  Press <kbd>@</kbd> to copy a file/line reference or comment ID.  Follow these references in comments and attached documents by clicking them.  In an attachment, <kbd>M-o</kbd> follows a reference on the cursor line.  A reference such as `@src/main.go#L64:8-12` highlights the specified characters.  The orange gutter link takes you back to the referring comment.  Comment IDs select their thread.

Local Markdown links in review documents select an existing tab first.  Without a matching tab, Markdown, files recognized by your syntax rules, and files detected as text open in the editor; other files, including videos and PDFs, open in the OS default application.  View mode keeps document navigation inside Critty.  External applications do not open over SSH.

## Navigate source and Markdown outlines

The outline below the Files tree lets you jump to Markdown headings or source declarations, including in attachments.  Source outlines support Go, JS/TS, Rust, Ruby, Python, Swift, Kotlin, C/C++, Objective-C/C++, Java, Zig, Lua, Bourne-family shell scripts, Perl, Emacs Lisp, and VimL.  Known file names and shebangs such as `#!/usr/bin/env ruby` identify scripts without a language suffix for both syntax highlighting and outlines; `env -S` is also supported.  Go uses its standard parser; other languages use lightweight rules for conventionally formatted code and may miss or misidentify unusual syntax.  Entries stay in source order, with nesting where available.  See Keyboard Help for navigation and resizing.

Follow the source outline as you move through code, or jump to a Markdown heading.  <kbd>M-G</kbd> focuses the outline; Enter returns to the source.

https://github.com/user-attachments/assets/bcffae77-d00f-4f3e-b006-c6349e2937cc

![Source declarations and their outline in Ghostty](https://github.com/user-attachments/assets/1e139b24-8eff-49f7-a909-a9d143049f04 "Captured with v3.0.0")

## Search the focused pane

Press <kbd>C-s</kbd> or <kbd>/</kbd> to search forward, or <kbd>C-r</kbd> or <kbd>?</kbd> to search backward.  In Files and Outline, search covers the entries in expanded branches.  In Comments, it includes earlier messages and replies in the current file's listed threads.  Press <kbd>Enter</kbd> to select the match, or <kbd>Esc</kbd> to return to where you started.

While writing a comment or reply, press <kbd>C-r</kbd> to search backward from the draft cursor through the draft and earlier messages.  During search, <kbd>C-r</kbd> and <kbd>C-s</kbd> step backward and forward.  The search prompt replaces the action buttons.  Press <kbd>Enter</kbd> at a draft match to edit there.  At an earlier message, <kbd>Enter</kbd> keeps the thread scrolled to the match and returns to your draft cursor.  <kbd>Esc</kbd> restores both positions.  After leaving search, <kbd>C-s</kbd> saves the edit.

From the source pane, search covers all review files by default.  Use the **Files** button or <kbd>M-s</kbd> <kbd>m</kbd> during search to restrict it to the current file.  Selecting lines keeps search in that file.  Regular expressions support backreferences and lookaround.  Press <kbd>M-e</kbd> to edit a long query in place, and <kbd>M-p</kbd> / <kbd>M-n</kbd> to recall earlier queries; Critty remembers them per repository, with their regexp, word, and case settings, across its worktrees.

![Incremental search finds matches across attached files by default](https://github.com/user-attachments/assets/8fc624c8-1247-48de-8936-9b76f88d379a "Captured with v3.0.0")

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

![An image attached directly to a review in Ghostty](https://github.com/user-attachments/assets/03f2c8a4-6673-4548-858a-3f8331a88ff3 "Captured with v3.0.0")

## Reviewing an image replacement

Compare the Before and After previews with the format, pixel dimensions, and file size listed for each image when available.

![Before and After image previews in Ghostty](https://github.com/user-attachments/assets/412361ad-7c44-4bd3-94e8-deeaba9f84fa "Captured with v3.0.0")

## Previewing an image while writing a comment

![Image preview beneath a comment draft in Ghostty](https://github.com/user-attachments/assets/7ba78697-ef5d-4a7c-9aa4-971164f6fdc0 "Captured with v3.0.0")

## Inspecting an attached image in the lightbox

![Lightbox showing a local image from an attached Markdown document](https://github.com/user-attachments/assets/acf63ee9-ab3e-4f83-a003-83c95e94eb42 "Captured with v3.0.0")

## Previewing math, Mermaid diagrams, and SVG images

Read formulas, diagrams, and vector images alongside their source.  Missing renderers can be installed with `critty install tools`.

https://github.com/user-attachments/assets/1d155e92-75c6-4631-b9ea-8b4f9b0ea6fa

## Block and inline math expressions

![Math formulas rendered in a Critty review in Ghostty](https://github.com/user-attachments/assets/9e9a65da-083f-470e-b435-dda5cd421090 "Captured with v3.0.0")

## Mermaid diagrams

![A Mermaid flowchart rendered in a Critty review in Ghostty](https://github.com/user-attachments/assets/f2617f23-c84c-4a6d-9b46-19d8d72b644d "Captured with v3.0.0")

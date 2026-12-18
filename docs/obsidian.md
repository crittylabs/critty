# Read an Obsidian vault in Critty

Critty renders Obsidian Flavored Markdown and many extensions from popular [community plugins](#community-plugins) in your terminal.  You can follow Wiki links, expand callouts, and switch between tab panels even with Obsidian closed.

Open your vault directory to browse all your notes.  These examples use `~/TravelNotes` as the vault root.  The second command opens `Dashboard.md` with the whole vault in the Files pane.

```sh
critty ~/TravelNotes
critty --focus Dashboard.md ~/TravelNotes
```

Press <kbd>C-x /</kbd> to search across the vault with ripgrep or grep.  This is the same [project search](reading-and-navigation.md#browse-local-files) you can use in any directory.

When you open a note, Critty formats [Obsidian Markdown](#read-obsidian-markdown) and can show [images, math, and diagrams](#images-math-and-mermaid) in terminals that support image previews.  It can also display [Bases and DataviewJS results](#bases-and-dataviewjs) alongside the text.  Press <kbd>M-u</kbd> to see the Markdown source and press it again to return to the formatted note.

Install external tools to render math, Mermaid diagrams, and SVG images or to run queries.  The sections below explain which tools you need for each feature.

## Work with your notes

### Edit a note where you are reading

Critty has no built-in note editor.  To correct a departure time, move to the line in the note and press <kbd>M-e</kbd> (<kbd>Alt+e</kbd>).  Critty opens the file at that line in your `$EDITOR` (default `vi`).  Save and exit the editor to see the updated note in Critty.

### Compare related notes

Search for a station name with <kbd>C-x /</kbd>.  Press <kbd>P</kbd> on each result you want to keep open, then use <kbd>Tab</kbd> and <kbd>Shift+Tab</kbd> to switch between the pinned notes.  You can compare the itinerary with the timetable without repeating the search.

### Ask an AI agent to investigate or edit

When you open the vault as a directory, press <kbd>C-x C-q</kbd> while reading a note to start a [tree review](../internal/cli/skill/critty-tree-review/SKILL.md).  You keep your current file, line, and pinned tabs.

Press <kbd>Enter</kbd> on a line to leave a question or request.  For example, ask "Which notes still mention the old departure time?" or "Update the itinerary to match the new timetable."  When you submit your comments, Critty prints a continuation command.  Give your agent that command to continue the discussion in the same threads.

## Follow links and read embeds

Critty looks for a `.obsidian` directory to locate the vault.  Click a link or press <kbd>L</kbd> to [step through links](reading-and-navigation.md#step-through-links) and <kbd>Enter</kbd> to follow one.  If several notes match a short name such as `[[Plan]]`, Critty lets you choose.

- Use `[[Trips/Plan#Schedule|dates]]` to show "dates" and jump to the Schedule heading.  Use `[[#Schedule]]` for a heading in the current note.
- Give a paragraph an ID by ending it with `^deadline`.  Critty marks the ID with a bookmark.  Follow `[[Plan#^deadline]]` to jump straight to it.
- Add `!` to read the content in place.  `![[Plan]]` embeds the note, `![[Plan#Schedule]]` embeds one section, and `![[Plan#^deadline]]` embeds just the block.  A vertical bar marks the embedded text.

## Read Obsidian Markdown

![Highlights, a Wiki link, a callout, task statuses, and an embedded block in Critty](https://github.com/user-attachments/assets/daba735b-a116-46e2-9e06-e62232cb00df "Captured with v4.0.0-pre1")

### Callouts

Click a foldable [callout](https://obsidian.md/help/callouts) title or press <kbd>Enter</kbd> on it.  In this example, the outer callout starts open (`+`) and the nested one starts closed (`-`).  Without a marker, the body stays visible.

```markdown
> [!tip]+ **Plan the trip**
> Check the train schedule.
>
> > [!warning]- Weekend service
> > The last train leaves an hour earlier.
```

Critty gives each [callout type](nerd-font-symbols.md#markdown-callouts) a color and symbol.  Unknown types use the note style.

### Highlights, comments, and references

| In the note | In Critty |
| --- | --- |
| `==key point==`, `==🔴urgent==` | Highlight text in the default color or choose one of [six colors](https://obsidian.md/help/syntax#highlight-colors) with 🔴, 🟠, 🟡, 🟢, 🔵, or 🟣. |
| `%%draft%%`, `<!-- draft -->` | Formatted view hides inline and multiline comments.  Reviews and diffs show them in a muted color. |
| `#travel`, `#travel/rail` | A tinted background marks tags, including nested tags. |
| YAML properties between `---` lines at the start of a note | Read the properties in a labeled frontmatter block. |
| `[^1]` and `[^1]: Timetable` | Follow a footnote to its definition and use ↩ to return. |

## Images, math, and Mermaid

Run `critty doctor` in your terminal to check for Kitty graphics and Unicode image placeholders.  If you use tmux, check [image passthrough](reading-and-navigation.md#image-previews) too.  Run [`critty install tools`](configuration.md#install-preview-tools) to add missing math, Mermaid, and SVG renderers.

- **Images.**  `![[map.png|320]]` requests a width of 320 pixels.  `![[map.png|320x200]]` fits the image within both dimensions and keeps its proportions.
- **[Math](configuration.md#math-previews).**  Use `$x^2$` inline or `$$x^2$$` for display math.  Keep multiline expressions in one paragraph.  Critty tries RaTeX first for single-line expressions and uses LaTeX with dvipng for multiline expressions or as a fallback.  MathJax extensions are unsupported.
- **[Mermaid](configuration.md#mermaid-previews).**  Critty renders fenced `mermaid` blocks with Merman and can fall back to mmdr.  Syntax coverage and layout can differ from Obsidian.

Press <kbd>I</kbd> to toggle previews.  If a formula or diagram fails to render, its source stays visible.

## Community plugins

Critty reads the Markdown saved by these plugins.  It does not load the plugins or their settings.

| Plugin | What you can do in Critty |
| --- | --- |
| [Tasks](https://github.com/obsidian-tasks-group/obsidian-tasks) | Read task lists with Minimal-style symbols for statuses such as `[ ]`, `[/]` (in progress), `[x]`, and `[-]` (cancelled).  Unrecognized markers stay as text.  Use Obsidian to change statuses or run `tasks` queries. |
| [Folder notes](https://github.com/LostPaul/obsidian-folder-notes) | Select `Trips` to read `Trips/Trips.md` above a linked directory index.  If the folder also contains a supported README, Critty shows it instead.  Enabled query filters also work in folder previews. |
| [Tab Panels](https://github.com/GnoxNahte/obsidian-tab-panels#syntax) | Switch between panels, including nested panels.  Search finds text even in inactive tabs. |
| [Dataview](https://github.com/blacksmithgu/obsidian-dataview) | Run a subset of DataviewJS through [obaq](#bases-and-dataviewjs).  The presets leave Dataview Query Language (DQL) blocks tagged `dataview` and inline queries as source. |

Critty currently has no dedicated [Kanban](https://github.com/community-archive/obsidian-kanban) view.  Boards appear as simple Markdown to-do lists under headings.

### Try Tab Panels

Copy this block into a note.  The `(default)` marker opens **By train** first.  Click **By bus** or use the left and right arrows on the tab bar to switch panels.

````markdown
```tabs
--- By bus
Take route 12.

--- By train (default)
Change at Central.
```
````

## Bases and DataviewJS

By default, Critty highlights `base` blocks as YAML and `dataviewjs` blocks as JavaScript.  To see results inline, choose a [Markdown fence filter](configuration.md#markdown-fence-filters) for each kind of block.

| Preset | When to use it | Current file for the query |
| --- | --- | --- |
| `preset:obsidian-base` | Enable the [official Obsidian CLI](https://obsidian.md/help/cli#bases) and open the vault in Obsidian.  Critty runs `obsidian base:query` for the default view. | A temporary `.base` file in the vault |
| `preset:obaq-base` | Run Bases with [obaq](https://github.com/knu/obaq), even when Obsidian is closed. | The note containing the block |
| `preset:obaq-dataviewjs` | Use obaq to generate lists and tables with functions such as `dv.pages()`, `dv.list()`, and `dv.table()`.  Scripts that depend on Obsidian's DOM or plugin APIs are unsupported. | The note containing the block |

If a Base uses `this.file.folder` to list neighboring notes, put obaq first so the query uses the note's folder.  The official CLI sees the folder containing the temporary file instead.

### Enable filters for a trusted vault

**Filters run with your user permissions.**  Enabling DataviewJS lets a note run JavaScript when you open it.  Choose **Trust** when first opening the vault or run `critty trust` in the vault and reopen it.  [Restricted projects](configuration.md#project-trust) skip filters.  Omit `preset:obaq-dataviewjs` if you only need Bases.

Install the tools you want on `PATH`.  Add the following to your [global configuration](configuration.md#paths-and-syntax), usually `~/.config/critty/config.toml`, replacing the example path with your vault root.  A project file cannot enable filters.

```toml
[projects."~/TravelNotes"]
fence_filters = [
  "preset:obsidian-base",
  "preset:obaq-base",
  "preset:obaq-dataviewjs",
]
```

This order tries the [official CLI](configuration.md#render-inline-bases-with-obsidian-cli) first for Bases and falls back to [obaq](configuration.md#render-inline-bases-and-dataviewjs-with-obaq) if the CLI is unavailable or fails.  Only obaq handles DataviewJS.  If no filter succeeds, Critty shows the original block.

### Try a dashboard

Create `Trips/Rail.md` with the tag `#travel` and save these blocks in `Dashboard.md` at the vault root.  The first lists files in `Trips`.  The second links to notes tagged `#travel`.  You should see Rail in both results.

````markdown
```base
filters:
  and:
    - file.inFolder("Trips")
views:
  - type: table
    name: Trips
    order: [file.name]
```

```dataviewjs
dv.list(dv.pages("#travel").file.link)
```
````

Run `critty ~/TravelNotes/Dashboard.md`.  Press <kbd>M-u</kbd> to inspect the queries, <kbd>M-r</kbd> to rerun them, or <kbd>W</kbd> to refresh every five seconds.

With [obaq's persistent index](https://github.com/knu/obaq#index-a-vault), rerunning a query reads the last indexed data.  If results are stale, run `obaq index -d ~/TravelNotes` and press <kbd>M-r</kbd>.  For continuous updates, run `obaq watch -d ~/TravelNotes` in another terminal and turn on <kbd>W</kbd> in Critty.

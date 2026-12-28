# Configuration

Critty uses TOML for user-edited settings.  Comments, tables, and literal strings make launcher lists, prompt overrides, and task retention policies easier to maintain.  Review records remain CritJSON; session metadata, manifests, and JSON command output retain their existing formats.

The loader is [internal/config](../internal/config).  The [agent configuration reference](../internal/cli/skill/critty-cli/references/configuration.md) covers editing settings.

## Paths and syntax

| Scope | Canonical file |
| --- | --- |
| Global | `$XDG_CONFIG_HOME/critty/config.toml`, usually `~/.config/critty/config.toml` |
| Drop-ins | `$XDG_CONFIG_HOME/critty/config.d/*.toml` |

Missing settings files are allowed.  An empty TOML file supplies no overrides.  Press <kbd>M-,</kbd> to edit the global configuration file in your editor.  If its contents change, Critty offers to reboot.  You can also open the Exit menu with <kbd>C-x C-c</kbd> and choose Reboot to load configuration changes or an updated executable.

```toml
# Try these launchers in order.
launchers = ["mux", "desktop-terminal"]
author = "Reviewer"
ignore_patterns = ["*.lock", "vendor/**"]
cleanup_on_approve = false

[prompts]
"on_finish_approved:diff" = "file:prompts/approved.md"
```

Prompt keys with `:` or `.` must be quoted.  The name is a single map key; an unquoted dot defines nested TOML tables.  Relative `file:` paths resolve from the user configuration directory (`~/.config/critty` by default).  Critty also looks for named templates under `.critty/prompts/` in trusted projects, then under `prompts/` in the user configuration directory.

Critty checks both finish prompts for the current review mode at startup.  If the selected prompt fails at submission, the error identifies the hook and its source.  Correct the configuration or template and retry in the same review.  Comments and the overall draft are kept while the submission is pending.

## Project trust

When you first open a project in a viewer or start a review yourself, check the directory shown in **Trust this project?**  Reviews opened by Codex or Claude Code start in **Restricted** mode when the project has no decision.  You can read the review, add comments and replies, and submit or approve it while restricted.  Open the trust dialog from the header whenever you need a feature that requires trust.  Starting a restricted review saves no trust decision.

![A staged review open in Restricted mode with Submit available](https://github.com/user-attachments/assets/65e13694-4ed5-44f4-b834-898e2f6ca5fa "Captured with v4.4.0")

Trust lets Critty run [filter commands](#markdown-fence-filters) automatically when you view matching Markdown code blocks.  The dialog shows up to three examples from your current settings.  Trust covers all filters you enable for this project, including those you add later.  It also lets you launch registered applications.  Choose **Untrust** to read and review without these features.  Choose **Untrust once** (Esc) at the first-visit prompt to restrict this visit without saving a choice.

![The first-visit project trust dialog with an example filter and four trust choices](https://github.com/user-attachments/assets/a49706c8-dbd6-4e64-b46d-68ae37f1eefc "Captured with v4.4.0")

Choose **Trust once** (<kbd>t</kbd>) to grant trust for the lifetime of the current Critty process.  This preserves any saved decision and applies if you switch between viewing and reviewing the same project within that process.  A child process or a fresh invocation makes its own trust decision.

To set trust at startup, pass `--trusted` or `--untrusted` to a viewer or review.  Either flag temporarily overrides the opening project's saved decision and inherited trust.  The flag also applies in the launched terminal when using a launcher.  Each linked child viewer makes its own decision.  For example, `critty review --demo --trusted note.md` opens a trusted demo without writing a trust record.

The header shows **Restricted** after the project name while restrictions apply.  Press <kbd>M-T</kbd> (Alt+Shift+T), click **Restricted**, or click the project name in a trusted project to change the decision.  Esc cancels.  The change applies to the current viewer or review and future visits.  Revoking trust restores the original Markdown in place of filter output.

![A restricted project shows the original unsorted code fence and explains why its filter was skipped](https://github.com/user-attachments/assets/10701774-1698-4e3a-b195-44355b57ed3a "Captured with v4.4.0")

You can always press <kbd>M-e</kbd> to open the selection in `$EDITOR` (default `vi`).  The editor applies its own security settings.  Launching the same editor through the applications menu still requires trust.

Critty stores each decision separately under `$XDG_CONFIG_HOME/critty/trust/`, normally `~/.config/critty/trust/`.  The [project root](#project-roots) identifies the directory, using the same marker and Git tracking rules as document browsing.  Git diff reviews use the worktree root.  Trust follows the physical directory path, including future changes to its contents.  Nested projects have separate trust decisions, and a child viewer uses the destination project's decision.

`critty trust` and `critty untrust` accept an optional directory.  For example, `critty trust ../project` asks about the project containing `../project`.  Omit the directory to use the current one.

- Run `critty trust --show [DIR]` to check the project's status.  Both this command and `critty doctor` show the source of inherited trust as `(codex)`, `(claude)` or `(mise)`.
- Run `critty trust --reset [DIR]` to forget the saved Critty decision and return to automatic detection.
- Run `critty trust [DIR]` to choose again or `critty untrust [DIR]` to revoke trust.  Reopen other viewers and reviews to pick up the saved decision.
- Unknown and restricted projects skip Markdown filters, project prompt templates, remote image previews, LaTeX, and registered applications.  You can still open HTTP and HTTPS links in your browser on a local desktop.  Git text conversion needs trust before the diff is loaded.  Reopen the review after granting trust to use it.

Restrictions cover these Critty features.  Git, search tools and other programs on your PATH still run with your user permissions.  Review the tools and configuration you use.

Local images, Mermaid diagrams and RaTeX previews work without trust.  Critty runs preview tools outside the restricted project and skips executables inside it.  When trust prevents a filter or LaTeX from running, the echo area explains why while the cursor is on the affected formula or anywhere in its code block.

When a local file link needs the default desktop application, Critty shows the resolved file path and asks whether to open it.  The confirmation applies to that open only, even in a trusted project.  Open a local video embed with **Play video**.  If its extension and media signature match a format Critty recognizes, it opens directly.  Otherwise Critty asks before opening the file.  The desktop application handles playback.

Images outside the current project open in their own viewer when you explicitly follow the link and trust the destination project.  If that project is untrusted or has no trust decision, its trust prompt appears first.  Declining or canceling returns to the original session without opening the image.

Critty ignores project TOML, including `.critty.toml`, even in trusted projects.  Existing files stay in place.  Review old settings individually before moving any into user settings, where they can affect every project.

### Trust projects through mise

To skip the prompt for projects you already trust in [mise](https://mise.jdx.dev/cli/trust.html), add this top-level setting to your user configuration.

```toml
trust_mise = true
```

A decision saved in Critty always takes precedence.  Otherwise, Critty runs `mise -C <project> trust --show` and accepts only a `trusted` result for the exact project directory.  Trust for a parent or an individual file does not qualify.  If mise reports the project as untrusted, is unavailable or gives no clear answer, the other enabled providers can still grant trust.  If the check fails and no provider grants trust, `critty doctor` and `critty trust --show` report the error.

Critty checks again when you reopen the project.  It neither saves the inherited decision nor changes mise's trust records.  Enable this option only if you want mise's trust decisions to allow all the Critty features above.  Trusting a project in Critty does not enable its mise configuration.  A command launched through a mise shim can still fail.

### Trust projects through Codex or Claude Code

To accept existing decisions from Codex or Claude Code, enable either or both top-level settings in the user configuration.

```toml
trust_codex = true
trust_claude = true
```

- `trust_codex` reads `~/.codex/config.toml` (or `$CODEX_HOME/config.toml`) and accepts `projects.<path>.trust_level = "trusted"` for the exact physical project root.  See the [Codex configuration reference](https://developers.openai.com/codex/config-reference).
- `trust_claude` reads `~/.claude.json` (or `$CLAUDE_CONFIG_DIR/.claude.json`) and accepts `projects["<path>"].hasTrustDialogAccepted = true` for the exact physical project root.  See the [Claude Code permissions reference](https://code.claude.com/docs/en/permissions#project-allow-rules-and-workspace-trust).

Critty reads the user configuration files without launching either agent.  Configured directories must be absolute, and the configuration file must be outside the project, including after resolving symlinks.  A saved Critty decision takes precedence over all providers.  Otherwise, the first enabled provider granting trust wins, in the order Codex, Claude Code, mise.  A missing or untrusted entry leaves the next enabled provider available.  If none grants trust, `critty trust --show` and `critty doctor` report any failed checks.

When Codex or Claude Code launches Critty, the trust dialog can offer to inherit that agent's saved trust for the current project.  In a restricted review, press <kbd>M-T</kbd> or click **Restricted** to see the offer when available.  **Inherit** saves `true`, **Don't inherit** saves `false`, and **Decide project** leaves the setting unset.  The choice applies globally and is saved in `config.d/00-critty-trust-codex.toml` or `config.d/00-critty-trust-claude.toml`.  After declining or deferring, choose the project's trust as usual.  An explicitly disabled provider never makes this offer.  The agent's environment identifies which offer to show.  Trust still requires the provider's saved record.

Codex and Claude Code entries match the exact physical project root.  A linked worktree or separate clone needs its own matching entry with these providers.  For mise, Critty uses the status mise reports for the current checkout, including any worktree trust it recognizes.  Critty checks again on reopening the project and leaves the source trust records untouched.  Enable these settings if you want these tools' saved trust decisions to allow the Critty features listed above.

## Split global settings across files

Place extra TOML files directly in `$XDG_CONFIG_HOME/critty/config.d/`, usually
`~/.config/critty/config.d/`.  Critty loads `config.toml` first, then the
`*.toml` files in filename order.  You can
use drop-ins without a main file.  For example, track `config.toml` and
`config.d/10-shared.toml` in your dotfiles and keep machine-specific settings in
an untracked `config.d/90-local.toml`.  Symlinks to TOML files are supported.

History fields merge individually across files.

## Supported settings and precedence

| Key | Type and role |
| --- | --- |
| `output` | String selecting review storage. |
| `author` | String used for comment attribution. |
| `max_frontmatter_lines` | Maximum physical YAML frontmatter body lines when compact (default `5`, `0` or negative values allow full display). |
| `max_wrap_width` | Nonnegative integer limiting document text wrapping width in terminal columns, excluding the gutter.  Defaults to `0` (unlimited). |
| `line_numbers` | Optional boolean overriding the mode default: off in `view`, on in `review`. |
| `smart_case` | Boolean setting the initial state of the SmartCase search switch.  Defaults to `true`. |
| `pr_watch` | Boolean enabling background checks for PR head and base updates when opening a PR review.  Defaults to `false`.  Override with `--watch` or `--watch=false` for one invocation. |
| `pr_watch_interval_minutes` | Positive whole number of minutes between PR checks while Watch is on.  Defaults to `3`. |
| `split` | Boolean enabling side-by-side diffs initially; defaults to `false` (unified). |
| `nerd_fonts` | String selecting Nerd Font support: `auto` (default), `on`, or `off`. |
| `ignore_patterns` | Array of glob strings excluded from review input. |
| `trust_mise` | Accept [project trust from mise](#trust-projects-through-mise) unless you saved a decision in Critty.  Defaults to `false`. |
| `trust_codex` | Accept [project trust from Codex](#trust-projects-through-codex-or-claude-code) unless you saved a decision in Critty.  When unset, an agent-launched review or viewer can offer to enable it. |
| `trust_claude` | Accept [project trust from Claude Code](#trust-projects-through-codex-or-claude-code) unless you saved a decision in Critty.  When unset, an agent-launched review or viewer can offer to enable it. |
| `root_markers` | Array of additional file or directory names that identify [project roots](#project-roots) when opening a document or directory.  Defaults to `[]`. |
| `applications` | Table of [custom application commands](#applications). |
| `keybindings.applications` | Table mapping shortcut keys to application IDs. |
| `launchers` | Ordered array of launcher names or custom launcher specifications. |
| `textconv_drivers` | Array of Git diff driver names or glob patterns enabled for text conversion; defaults to `[]`. |
| `quiet` | Boolean controlling finish-output verbosity. |
| `cleanup_on_approve` | Boolean enabling removal of eligible approved reviews. |
| `disable_stats` | Boolean disabling review statistics. |
| `prompts` | Table mapping prompt keys to overrides. |
| `syntax.aliases` | Table mapping code-fence language names to supported syntax languages. |
| `syntax.files` | Ordered array of filename or project-relative path patterns and syntax languages. |
| `syntax.trim_suffixes` | Ordered array of suffixes to remove for language detection. |
| `filters` | Table of named Markdown filter commands. |
| `projects` | Table assigning filters to trusted directories. |
| `history` | Table controlling task retention. |
| `math_ratex` | RaTeX selection: `auto` (default), `off`, a command name, or an absolute executable path. |
| `mermaid_merman`, `mermaid_mmdr` | Mermaid CLI selections with the same `auto`, `off`, command, or absolute path values. |
| `mermaid_fonts` | Array of up to eight absolute font-file paths for Merman; omission enables automatic font selection. |
| `remote_image_hosts` | Allowlist of exact hostnames, subdomain suffixes, and wildcard patterns for remote image previews.  Defaults to `[]`. |
| `remote_image_cache_max_bytes` | Disk cache limit in bytes for remote images.  Defaults to 256 MiB.  Set to `0` to disable the cache. |

Later files override earlier files according to these rules.

- Nonempty `output` and `author` strings override earlier values.  Empty strings leave the inherited value in place.  An absent author falls back to Git's user name.
- An explicitly supplied boolean overrides the previous value, including `false`.  Omission inherits the global value.
- Ignore patterns and extra root markers each form a union, preserving first occurrence order.  An empty array keeps inherited entries.
- `launchers` replaces the previous array.  `[]` clears that array; omission inherits it.  CLI launcher flags still take precedence, and the launcher resolver supplies its normal defaults.
- `textconv_drivers` replaces the previous array.  `[]` disables inherited conversions; omission inherits the global patterns.  For example, `["plist", "cp932"]` enables those Git diff drivers, `["plist*"]` matches names with that prefix, and `["*"]` enables all configured converters.  Patterns also support `?` and character classes such as `[12]`; invalid patterns are errors.  Unmatched drivers remain disabled, preserving inline image previews.
- Prompt tables merge by key.  A later value replaces the corresponding earlier value and leaves other keys intact.
- Syntax aliases merge by case-insensitive name.  Later files add filename rules before earlier rules; the first matching rule wins.  An empty rule array adds no rules and retains inherited rules.

Unknown keys are ignored by the current loader.  Omit a key when no override is intended; TOML has no `null`.

Press `DS` or click the layout icon next to `Diff:` in the header to switch between unified and side-by-side diffs.  Press `DW` or click `Diff:` to toggle whitespace filtering.  Runtime changes do not edit settings or comment coordinates.  Split views show all available source lines, including unchanged lines outside diff hunks.  Narrow panes temporarily use unified rendering and return to two columns when widened.  Both views support supplied unified patches without source files; missing context remains unavailable.

## Markdown fence filters

[Trust the project](#project-trust) before enabling filters.  A filter assignment alone does not grant trust.

In `critty view`, a filter replaces a code fence with the Markdown produced
by a command.  Add this rule to a global TOML file to sort lines in `sort`
fences under a trusted directory.

```toml
[filters.sort]
lang = ["sort"]
command = ["sort"]
cache_ttl = "10m"

[projects."~/Documents/Notes"]
fence_filters = ["sort"]
```

For example, the following fence displays three bullets in alphabetical order.

````markdown
```sort
- Pear
- Apple
- Banana
```
````

Define each command in `[filters.NAME]`.  List the exact fence language tags
it handles in `lang` and set `command` to an argument array or a shell script.
In `[projects."DIRECTORY"]`, list the filter names in `fence_filters` in the
order Critty should try them.  For each fence, Critty tries enabled filters
that match its language in that order and uses the first successful result.

Use an absolute directory or a path starting with `~/`.  Critty resolves
symlinks and selects the deepest directory with a `fence_filters` setting
that contains the file.  Set `fence_filters = []` to disable inherited filters
under that directory.  An optional project `exclude` array matches paths
relative to the directory with case-sensitive globs using `/` and `**`.
Conflicting directory aliases resolving to the same location disable filters
there.

Named commands can live in shared settings and directory assignments in a
local drop-in.  Later global files can replace individual settings, and
assignments can refer to definitions loaded from any global file.  Existing
`[[projects."DIRECTORY"]]` rules continue to work.

Critty runs an argument array directly.  In an array, an argument equal to
`{file}` becomes the absolute document path.  Use a string for shell syntax,
for example `command = "sort | uniq"`.  Critty runs a string with `$SHELL -ec`
and uses `/bin/sh -ec` when `$SHELL` is unset or empty.  Both forms run in
the selected directory.  The command reads the fence body on stdin and writes UTF-8
Markdown on stdout.  For commands that need a file, use `{input}` or a
placeholder with an extension such as `path={input.base}`.  Critty writes the
fence body to one temporary file in the working directory, substitutes its
relative path, and removes it after the command finishes.  Use the same
placeholder each time the command refers to that file.

Use an optional `test` to check whether a filter is available.  It accepts
the same array or string forms as `command`, for example
`test = "command -v obaq"`.  The first time a fence needs the filter, Critty
runs its test in the selected directory with only the configured arguments
and empty stdin.  Critty passes placeholders literally and uses only the exit
status.  A zero exit enables the filter, and a failure lets Critty try the
next matching filter.  Critty remembers the result for the filter and directory
until the viewer exits, including across refreshes.

Run [`critty doctor`](#check-filter-and-application-availability) to check
filters before assigning them to a project.

Critty shades the result and shows the closing fence's
line number in the middle of a bracket.  Move through the result with the
usual navigation keys, follow links with `o`, and work on tables with `T`.  A
line-range selection stays within one result or a contiguous part of the
original document.  Filter commands run only on fences from the original
document.
Use `M-u` to switch to the original Markdown.  If a command exits with a
nonzero status, fails to start, or times out, Critty tries the next enabled
filter within the time limit.  If none succeeds, the original fence remains
visible.  Move to the affected block to see the failure in the echo area.
A successful command can replace a fence with empty output.
Critty filters up to 32 closed fences per fully loaded document, each with up
to 64 KiB of input.  Tests and filter commands share a five-second deadline,
with up to three seconds per invocation.  Filter output has a 256 KiB budget.

When you return to a file with unchanged contents, Critty reuses each
successful result for 30 minutes by default.  Use `cache_ttl` in
`[filters.NAME]` to override this interval, including for built-in presets.
The duration accepts units such as `s`, `m` and `h`.  Set `cache_ttl = "0s"`
to evaluate that filter again when reopening a file.  The session cache holds
up to 256 results and 16 MiB.

Press `M-r` to refresh the results.  Use `W` or `--watch` to reevaluate filters
and refresh visible local images, math, and Mermaid previews every five
seconds.  Both work with unchanged source files.  A successful reevaluation
renews the cache lifetime and leaves the display in place if the result is
unchanged.

Only user-level configuration can enable filters.  Commands run with your
OS permissions, so enable filters in directories whose contents you trust.

### Render inline Bases with Obsidian CLI

Enable the [official Obsidian CLI](https://obsidian.md/help/cli#bases) in
Obsidian's General settings and open the vault in the app.  Select the built-in
`preset:obsidian-base` filter in a global TOML file and replace
`~/Documents/Vault` with the vault root.

```toml
[projects."~/Documents/Vault"]
fence_filters = ["preset:obsidian-base"]
```

On first use, the preset checks whether `obsidian` is on `PATH`.  Before each
CLI call, including retries, Critty checks that
`${XDG_RUNTIME_DIR-$HOME}/.obsidian-cli.sock` exists as a Unix socket.  Without
the socket, Critty skips the call and tries any remaining configured filters.
Critty writes the fence body to a temporary `.base` file in the vault and
uses `obsidian base:query` to render its default view.  Newly created Bases
often return `Base file not found` until Obsidian indexes them.  The preset
retries that response briefly.  Within queries that use `this.file`, Obsidian
uses the temporary Base as the context.

Put the Bases YAML in a `base` fence in a note in that vault.

````markdown
```base
filters:
  and:
    - file.inFolder("Projects")
views:
  - type: table
    name: Projects
    order: [file.name]
```
````

### Render inline Bases and DataviewJS with obaq

Install [obaq](https://www.npmjs.com/package/obaq) and select
`preset:obaq-base` for `base` fences or `preset:obaq-dataviewjs` for
`dataviewjs` fences in a global TOML file.  On first use, each preset checks
whether `obaq` is on `PATH`.  Both presets use the source note as the context
for queries and can run with the Obsidian app closed.  The DataviewJS preset
executes the JavaScript in the fence.

```toml
[projects."~/Documents/Vault"]
fence_filters = ["preset:obaq-base", "preset:obaq-dataviewjs"]
```

To prefer the official CLI for Bases and use obaq as a fallback, put
`preset:obsidian-base` before `preset:obaq-base` in `fence_filters`.

## Project roots

Critty identifies the project containing a directory by built-in markers
(`.git` files or directories and `.obsidian` directories) and optional
additional markers.  For example, add this top-level setting to `config.toml`
to recognize Subversion working copies and components in a monorepo.

```toml
root_markers = [".svn", ".project"]
```

Each additional name matches a regular file or a directory.  Names are literal
and must be a single path component.

- A file belongs to the project containing its parent directory, whether or
  not the file itself is tracked by Git.
- In a Git worktree, a directory containing tracked files anywhere below it
  belongs to the nearest marked project.  A marker inside a monorepo can
  identify an individual component.
- A directory beneath a worktree root with no tracked files below it is independent.
  Look for markers only within the untracked portion of the worktree, stopping
  before the first ancestor containing tracked files.  If there is no such
  marker, the starting directory is the project root.  This lets you open a
  scratch workspace or a nested vault with its own trust decision and file
  visibility.  Files and Search in an independent directory ignore the
  enclosing worktree's Git exclusion rules.
  Local `.ignore` and `.rgignore` files still apply.
- Outside Git, the nearest marker wins.  Without one, project trust uses the
  starting directory.  When opening a file directly, Files can extend to your
  home directory or the filesystem root, while Search stays in the file's
  directory.

The project root determines configuration and [project trust](#project-trust)
boundaries.  The reviewed or browsed scope depends on how you open Critty.

| Mode | Scope |
| --- | --- |
| `critty view FILE` | The file's project in Files and Search, resolving symbolic links to the file. |
| `critty review FILE` | The specified document or symbolic link, with its project's configuration and trust. |
| `critty view DIR`, `critty review --tree DIR` | The explicitly selected directory, even when its project marker is above it. |
| Git diff view or review | The whole Git worktree, even when started from a marked component. |

In a directory viewer, `..` extends the browsing scope to its parent and
applies the same Git tracking and marker rules to that directory.  Browsing
beyond the opening project does not grant trust to the new location.

### Project boundaries for attachments and images

A review can include notes and an asset manifest kept alongside release
files in another project.  Relative image paths in an attached document or
Story resolve from its original directory.  An attachment under the review
project uses that project's image and trust rules.  An attachment from
another project uses its own project's boundary and trust decision.  This
allows the document to show images from its own workspace while keeping
each project's access rules in effect.

A local image can be previewed when its resolved path is under the owning
project root and outside any explicitly marked child project.  This includes
untracked or ignored directories such as `.critty/tmp/`.  A scratch directory
can remain an independent workspace when opened directly and still supply a
screenshot to a review of the enclosing project.  Critty follows symbolic
links before enforcing this boundary, so an image link pointing outside the
project needs explicit attachment to preview automatically.

To make a screenshot part of the reviewed snapshot, add it with
`--attachment` and point the Story's Markdown image at its original path.
Critty uses the saved image for that reference, including on resume and when
the original is outside the project or has disappeared.  This keeps the
reviewed pixels tied to the review and keeps access scoped to the individual
file the author supplied.  Unattached local images are read from disk, and
remote previews use the owning project's trust and the global [remote
image allowlist](#remote-image-previews).

## Applications

All application shortcuts, including presets, require a [trusted project](#project-trust).  The separate <kbd>M-e</kbd> shortcut for `$EDITOR` works in restricted projects too.

Assign keys to the applications you want in the menu.  Put this table in
the global `config.toml` or a `config.d/*.toml` file.

```toml
[keybindings.applications]
a = "preset:obsidian"
c = "preset:vscode"
e = "preset:emacsclient"
o = "preset:open"
```

Press <kbd>a</kbd> to see the applications for the selected file or
directory.  Press the key beside a name or click its row to launch it.
With these bindings, <kbd>a</kbd> <kbd>a</kbd> opens a note in Obsidian.
No shortcuts are assigned by default.

| Preset ID | Opens | Requirements |
| --- | --- | --- |
| `preset:obsidian` | File in a vault | [Obsidian URI handler](https://obsidian.md/help/uri) |
| `preset:open` | File or directory in its default application | `open` on macOS or `xdg-open` on Linux and BSD |
| `preset:vscode` | File at line and column, or directory | [VS Code CLI](https://code.visualstudio.com/docs/configure/command-line) (`code`) |
| `preset:zed` | File at line and column, or directory | [Zed CLI](https://zed.dev/docs/reference/cli) (`zed`) |
| `preset:emacsclient` | File at line and column, or directory | `emacsclient` and a running Emacs server |
| `preset:vim`, `preset:nvim` | File at the current line in the terminal | `vim` or `nvim` |

Critty hides applications whose programs it cannot find.  For
`preset:obsidian` and `preset:open`, it checks the desktop opener and
hides both over SSH.  On macOS it looks for `Obsidian.app` in
`/Applications` or `~/Applications`.  On Linux and BSD it asks `xdg-mime`
for the Obsidian URI handler.  Other commands run on the machine running Critty.

### Define your own applications

An application definition describes the command.  Bind its ID separately
to put it in the menu.  For example, add `f = "reveal"` to the
`[keybindings.applications]` table above and define this command on macOS.

```toml
[applications.reveal]
name = "Show in Finder"
directory = true
command = ["open", "-R", "{file}"]
test = 'test "$(uname)" = Darwin'
```

- `name` defaults to the application ID.
- `file` defaults to `true` and `directory` to `false`.  The example above
  accepts both.  For folders only, set `file = false` and `directory = true`.
- Start `command` with a program name or absolute executable path.  Critty
  passes each remaining string as one argument, including paths with
  spaces.  No shell is involved.
- `chdir` sets the working directory for the command.  It defaults to
  `"{root}"`.  Relative directories start at that root.  For example,
  use `chdir = "{file:dirname}"` with `command = ["edit", "{file:basename}"]`
  to run an editor in the file's directory.
- Optional `test` accepts an argument array such as `["tool", "--version"]`
  or a script run with `$SHELL -ec` (default `/bin/sh -ec`).  Critty checks
  for the program and runs the test in the project root with empty stdin
  and literal arguments.  A missing program, nonzero exit or three-second
  timeout hides the entry.  Checks run on first use and Critty remembers
  the result for that project until you exit.
- Commands run in the background by default.  Set `terminal = true` for
  interactive programs that need the current terminal.  Critty resumes when
  the program exits.

Each key is one visible character.  Keys and IDs are case-sensitive.
The `preset:` prefix is reserved.  A later definition replaces the entire
custom application with the same ID.  Bindings merge by key.  Set a key to
`""` to remove an inherited binding.

### Limit an application to matching paths

Use `targets` to narrow the selection further.  For example, this command
appears for Markdown files or files with one of the listed JPEG extensions.
Bind a key to `preview` to use it.

```toml
[applications.preview]
command = ["preview", "{file}"]
targets = ["language:md", "glob:*.{jpg,jpeg,JPG}"]
```

Critty checks `file` or `directory` first.  If you omit `targets`, every
path of an enabled kind qualifies.  Otherwise, at least one entry must
match.  Critty tests availability only for matching applications.

- `language:` matches files by [syntax](#syntax-associations), including
  aliases and filename rules.  Directories have no language.
- `glob:` matches the name of a file or directory.  A pattern containing
  `/` matches the project-relative path instead.  Matching is case-sensitive.
  Use `glob:docs/**` to include paths under `docs` at any depth.
- `regexp:` uses [Go regular expressions](https://pkg.go.dev/regexp/syntax)
  with the same name or path rule.  It matches a substring unless you add
  anchors.  For example, `targets = ['regexp:(?i)\.jpe?g$']` accepts JPEG
  extensions in any case.  TOML single quotes preserve backslashes.

### Command placeholders

| Placeholder | Value |
| --- | --- |
| `{file}` | Absolute path to the selected file or directory on disk. |
| `{file:url}` | The same path encoded as a URL query value. |
| `{root}` | Project root of the viewer or working directory of the review. |
| `{file:relative}` | Path from that root to the target, or `.` for the root itself. |
| `{file:basename}` | Last path component, including any extension. |
| `{file:dirname}` | Absolute path to the target's parent directory. |
| `{line}`, `{line:1}`, `{line:0}` | Source line, starting at 1 unless you specify `:0`. |
| `{col}`, `{col:1}`, `{col:0}` | Source column in grapheme clusters, with the same numbering options. |

Combine placeholders in an argument such as `"{file}:{line}:{col}"` or in
`chdir`.  Changing `chdir` leaves `{root}` and `{file:relative}` unchanged.
Missing positions use the first line and column.  Applications open the
local path even when you are viewing a snapshot.  Use <kbd>M-e</kbd> to
inspect a temporary copy of a revision in your editor.

## Check filter and application availability

When a filter, preview converter or application fails, Critty shows a short
excerpt from standard error when available.  For previews, move the cursor
to the affected source.  A successful fallback suppresses earlier failures.
Interactive programs such as `$EDITOR` write directly to the terminal.

Run `critty doctor` to see every named filter and application, including
presets, filters without a project and applications without a key.  Critty
looks up each executable and runs its optional `test` with a three-second
timeout.  It does not run the filter or open a file.

`doctor` and its alias `check` use global settings only.  They skip startup
migration and run probes in a private temporary directory.  They omit
relative PATH entries and directories inside the current checkout.
The integration and history checks still inspect the original directory.
The Python probe uses isolated mode.  Pass an absolute path to `--python`
to check a specific environment.

Use trusted global tests and tools.  They run with your permissions and
can access files outside the temporary directory.  Tests that rely on
project files or project-local tools may give different results in the viewer.

Without a test, a successful check only confirms that the executable
exists.  For a shell script this checks the shell.  Add a `test` to check
other requirements.  Unavailable entries are informational and do not
affect the exit status.

## Reading layout

The Files tree in `critty view` follows Git's ignore rules in worktrees.
It shows tracked files and untracked files that Git does not ignore.
Untracked filenames use a muted color.  Symbolic link names use amber and a distinct icon.
With ignored files hidden (the default), the tree omits directories with no listed files anywhere below them.
Files opened directly also remain visible.

Outside Git worktrees, the Files tree lists files with ripgrep when available and includes symbolic links without traversing their targets.
Files shows dotfiles and uses the same ignore rules as ripgrep-backed project
search, including `.ignore` and `.rgignore`.  Files and Search share the
Ignored control in the sidebar's lower-right border.  Switch to shown to include
ignored files and directories.  Ignored filenames use a muted color in Files
and file tabs.  Both views exclude `.git` metadata.  Without
ripgrep, Files lists entries from the filesystem outside Git worktrees.

Documents use the available pane width by default.  Set `max_wrap_width = 80`
to cap the text wrapping width at 80 terminal columns, excluding the marker and
line-number gutter.  The CLI option `--max-wrap-width 80` overrides the setting
for the current invocation; `--max-wrap-width 0` removes an inherited cap.
Narrow panes use the available width.  The pane frame and tabs keep their width;
capped text stays left-aligned with unused space on the right.  These options
apply to document and file content, including review diffs, rather than comment
text or dialog fields.  Tables retain their horizontal scrolling controls.

Markdown frontmatter displays up to five physical body lines by default, plus the frame.  Set `max_frontmatter_lines` or pass `--max-frontmatter-lines N` to override the limit.  Use `0` or a negative value for unlimited display.  The cursor expands the block when it enters the YAML body, as do searches and jumps into the body.  The opening and closing frame rows remain compact.  Frontmatter with changes in a diff also expands.  Scroll within a compact block using its right scrollbar or horizontal scrolling controls.

Place a standalone `# ...` comment in the YAML body after important fields.  Critty displays at least the lines preceding that marker, even when the configured limit is smaller.  The marker is hidden in compact view, and optional fields after it have a subdued background.

Line numbers are hidden in `view` and shown in `review` by default.  Set
`line_numbers = true` or `false` to override both modes.  Press `#` or click the
footer's Lines button to toggle them across the open files.  Hidden numbers
leave a one-column gutter for cursor and change markers.  In files with line comments,
the gutter uses two columns to fit a speech bubble.  Toggling line numbers
preserves source coordinates, copied text, and configuration files.

Searches use smart case by default: a query in lowercase ignores case, and one
with an uppercase letter matches case.  Set `smart_case = false` to start with
searches that always match case.  Press `M-s` `s` or click the footer's
SmartCase switch to change it for the session; the configuration file is unchanged.

## Syntax associations

Critty highlights directives, versions, replacement arrows, and comments in `go.mod` files and diffs.  Use `gomod` or `go.mod` as the language for a fenced example.

Critty highlights comment lines beginning with `#` and leading `!` markers
in files matching `.*ignore`, such as `.gitignore`, `.ignore`, and
`.obsidianignore`.  It also highlights `.git/info/exclude` and Resilio Sync's
`.sync/IgnoreList`.  Patterns use the terminal's default text color.  Use the
`gitignore` language to apply the same highlighting to other files or code
fences.  In Resilio Sync, the shared `!` color is a display convention.  See the
[Ignore List guide](https://help.resilio.com/hc/en-us/articles/205458165-Ignoring-files-in-Sync-Ignore-List)
for Sync's pattern syntax.

Define custom code-fence language names and associate filenames with supported
languages in your user settings.

```toml
[syntax]
trim_suffixes = [".tmpl", ".tpl", ".template", ".j2"]

[syntax.aliases]
mygo = "go"
notes = "markdown"

[[syntax.files]]
pattern = "*.notes"
language = "notes"

[[syntax.files]]
pattern = "Buildfile.*"
language = "mygo"

[[syntax.files]]
pattern = "nginx/**/*.conf"
language = "nginx"
```

Aliases are case-insensitive and may refer to other aliases or override built-in
language names.  Targets are names or aliases supported by the syntax highlighter,
such as `go`, `ruby`, `python`, `markdown`, or `text` (plain text).  A fence such as
`mygo` or `{.mygo title="Example"}` uses the chosen language, including in comments
and editor previews.  A `suggestion` fence uses its target file's associated
language unless an explicit alias overrides `suggestion`.

File patterns match the basename or the path relative to the project root.
Use `/` to separate directories.  Matching is case-sensitive.  `*`, `?`, and
character classes such as `[ch]` match within one path segment.  A `**` segment
matches zero or more directories, so `nginx/**/*.conf` matches `nginx/site.conf`
and `nginx/sites/site.conf`.  For files outside the project, only the basename
is checked.  The first matching rule overrides built-in detection.  Put
specific patterns before broad ones.  The selected language also controls
outlines where supported.  Mapping a file to `markdown` enables Markdown
rendering, and mapping it to `text` keeps it plain.  To disable an inherited
association, add a rule in a later file mapping that pattern to `text`.

When no file rule matches the original name, Critty removes the first matching
suffix once and tries language detection on the remaining name.  The default
suffixes are `.tmpl`, `.tpl`, and `.template`, matched case-sensitively.  For
example, `main.py.tmpl` uses Python.  If the trimmed name is unrecognized, Critty
tries the original name, then its usual shebang detection.  A later list
replaces the inherited list.  Set `trim_suffixes = []` to disable trimming.

Unknown languages, alias cycles, duplicate alias names differing only in case,
and invalid patterns are configuration errors.  Associations select existing
formats; they do not define new syntax grammars or change source text.

## Nerd Font detection

For a side-by-side comparison of icons, plain symbols, and text labels, see [Nerd Font and plain symbols](nerd-font-symbols.md).

Set `nerd_fonts = "on"` or `nerd_fonts = "off"` to force glyph support.  Use `"auto"` to restore detection.  When enabled, file-tree folders and file types use Nerd Font icons, and file status indicators use matching added, modified, deleted, and renamed symbols.  Comments, replies, resolution states, and sidebar section labels also use icons.  Unread markers and line counts remain visible.  `"off"` retains portable symbols and labels.  Use a Nerd Font Mono variant for consistent icon cell widths.

Automatic detection runs once in the process displaying the TUI.  It uses [`charm.land/x/nerdfont`](https://github.com/charmbracelet/x/tree/nerdfont/v0.1.0/nerdfont): the `NERDFONT` environment override, Ghostty or kitty's bundled symbols, then installed font names from Fontconfig's optional `fc-list` and standard font directories.  The Fontconfig probe has a 500 ms deadline.  No fonts or tools are installed.  Explicit `on` and `off` settings take precedence over `NERDFONT`.

Detection estimates availability, not the terminal's selected font or actual glyph coverage.  Powerline font names also count as a positive signal, although they may contain only a subset of Nerd Font icons.  kitty's bundled symbols require version 0.36 or later.  Remote sessions inspect the remote host's fonts, which may differ from the display host.  Use `critty doctor` to see the effective result and reason, and force the setting if icons are missing or detection fails.

## Preview caching

Within one viewer, Critty keeps recently displayed previews across file
switches.  It evicts hidden images in order of last use when decoded pixels
exceed 64 MiB.  Visible images stay available even if they exceed that budget.
Critty remembers the dimensions of up to 256 previews separately, so it can
reserve space while an image, formula, or diagram reloads.  On refresh, Critty
compares SHA-256 digests in the background and keeps the displayed
preview when the content is unchanged.  Use `M-r` to refresh remote embeds.
If rendering fails, the source stays visible.  Resizing recomputes the
dimensions for the new pane size, and reloading changed content invalidates
them.

Critty also caches up to 16 MiB of encoded terminal images for reuse across
views, with a limit of 256 entries and a lifetime of 30 minutes.

Math, Mermaid, and SVG renderers each retain up to 16 MiB of generated PNGs,
with at most 256 results per renderer.  Math and Mermaid results expire after
30 minutes without reevaluation.  SVG results last for the viewer session,
subject to eviction.  Revisiting an entry keeps it recent for eviction, and
reevaluating it renews its lifetime.

## Remote image previews

To preview remote images in Markdown documents, attachments, and comments,
[trust the project](#project-trust) and add their hosts to the top level of your global `config.toml`.

```toml
remote_image_hosts = ["img.shields.io", ".cdn.example.org"]
remote_image_cache_max_bytes = 134217728 # 128 MiB
```

Use ASCII DNS names.  Matching ignores case.  An exact hostname applies to
that host alone.  A leading dot allows subdomains at any depth.  For example,
`.cdn.example.org` covers `media.cdn.example.org`.  Add `cdn.example.org`
separately to allow the base domain itself.

Use `*` to match zero or more characters within one DNS label.  For example,
`github-production-user-asset-*.s3.amazonaws.com` matches a GitHub attachment
bucket such as `github-production-user-asset-6210df.s3.amazonaws.com`.  A
wildcard does not span dots.  You can combine a leading dot with a wildcard
pattern.  For GitHub attachment URLs, allow `github.com` as well as the
matching redirect host.

Ordinary HTTP and HTTPS links open directly in your default browser.  HTTPS
image embeds can open in the lightbox when the document is eligible for
previews, the host is allowed, and terminal image support is available and
enabled.  When a preview is unavailable, following the embed opens its URL
in the browser.  The lightbox also offers an Open button.

Critty checks the headers of visible embeds and of embeds you open whose media
type is still unknown.  If HEAD returns 403, 405, or 501, Critty retries
from the original URL with a GET request for the first byte
(`Range: bytes=0-0`).  This also works for GitHub attachments whose redirect
URLs are signed for GET.  Both checks share
a five-second timeout and apply the same host rules to every redirect.

Critty reads the final response headers and closes the probe without reading
the body, even if the server ignores the range.  A successful response with a
PNG, JPEG, GIF, WebP, or SVG `Content-Type` opens the lightbox, including for
URLs without an extension.  Other formats, failed checks, and images known
to exceed 5 MiB use the usual link opener.  The full image download also
enforces the 5 MiB limit.

For HTTPS URLs embedded with `![]()` in Markdown documents, a `video/*`
response adds a **Play video** button that opens the original URL with the system opener.
The button also works in terminals without image support.

Each redirect must match the allowlist.  Critty fetches images over HTTPS on
port 443, connects to public IP addresses, and allows up to three redirects.
Requests time out after five seconds and accept up to 5 MiB per image.  SVG
responses use the same validation and renderer as local SVGs.

The setting also applies in comment editors and the image lightbox.  Fetches
use the host running Critty and require an image-capable terminal with previews
enabled.  Successful previews can reuse downloaded data across sessions.  The
disk cache under `$XDG_CACHE_HOME/critty/remote-images` (default
`~/.cache/critty/remote-images`) holds up to 256 MiB by default and drops the least
recently used images first.  Set `remote_image_cache_max_bytes` to adjust the limit.
A lower positive limit applies when Critty loads a remote image.  Set it to
`0` to bypass the cache and retain existing files.  Responses that prohibit
caching or have expired are fetched again.  Where Reload is available, press
`F5` or `M-r` to fetch fresh previews.  Setting `remote_image_hosts` to `[]`
disables fetching.  Links to images from other hosts can still be opened with
the system viewer.

## SVG previews

SVG images are previewed automatically when `rsvg-convert`, `merman-cli`, or `resvg` is available on PATH, in that order.  A command failure or invalid PNG output tries the next converter.  Merman uses Fontconfig's optional `fc-match` to select host fonts, sharing the Mermaid font-selection mechanism.  No converter is installed automatically, and SVG has no separate configuration switch.  `critty doctor` reports the available converters.

Run `critty install tools svg` to install a missing converter with mise or
Homebrew.  See [preview tool installation](#install-preview-tools).

Local SVG references work in Markdown, comments, the comment editor, and the image lightbox.  Self-contained `<svg>` elements in Markdown documents show a preview below their closing tag.  Opening an SVG file or attaching it for review shows a preview above its XML source, retaining source text, line comments, and diff coordinates.  Attached SVGs remain text snapshots, so their source and preview survive source-file removal and review resumption.  `I` / `M-i` outside input and `M-i` in the editor toggle SVG with other images.  When conversion is unavailable or fails, the source or image reference remains visible.

SVG diffs show Before and After previews above the source.  In Split View, the previews align with the corresponding source columns.  Supplied patches use their saved source snapshots, including for the image lightbox; patches without a complete source snapshot retain the XML diff without a preview.

Previews are static and retain the SVG's own colors and transparency.  Converter font handling and supported SVG features may differ.  Inputs and output PNGs are limited to 5 MiB, the output fits within 2048 pixels per side, and each converter has a three-second deadline.  Results are cached in memory for the viewer.  Common absolute SVG dimensions and `viewBox` aspect ratios determine the preview size; documents without usable dimensions use a 300 by 150 pixel viewport.

Converters receive validated SVG on stdin in a temporary directory.  External resource references, DTDs, XML stylesheet instructions, and XML base URLs are unsupported; use self-contained SVGs with internal references or embedded images.  Embedded SVGs are validated recursively, with at most eight embedding levels and 5 MiB of decoded embedded data in total.  Embedded raster metadata must fit the existing 16-megapixel limit.  Source viewing remains available for unsupported documents.

## Math previews

In terminals supporting image previews, Markdown `$...$` and `$$...$$` expressions in documents and comments can be replaced by PNG images.  Inline images share a row with surrounding text and move as a whole when wrapping.  Multiline display expressions hide their source lines while retaining their navigation and review coordinates.  Copying an image keeps its original TeX.  Searching, selecting source lines, or turning Images off reveals the source; comments retain image previews until Images is turned off.  Code blocks and inline code keep dollar signs visible.  Inside a fence labeled `md` or `markdown`, a formula preview appears below the source line where its closing delimiter appears.  Suggestions for Markdown files follow the same preview rules as Markdown prose.  Multiline display expressions must remain in one Markdown paragraph, without blank lines.  Missing tools or rendering failures leave the source visible.  The comment editor keeps editable source and shows previews below it after a typing pause.  Math previews do not implement MathJax extensions.

Critty tries RaTeX for expressions without physical newlines.  In [trusted projects](#project-trust), it falls back to `latex` and `dvipng` on PATH when RaTeX is unavailable or fails.  Expressions containing newlines go directly to LaTeX in trusted projects and stay as source elsewhere.  Line breaks between display delimiters and the expression are excluded; internal line breaks and TeX comments are preserved.  LaTeX needs `amsmath` and `amssymb`.  No renderer is installed or downloaded automatically.  Run `critty doctor` to check executable availability; RaTeX autodetection reads CLI help, but no formulas are rendered and TeX packages are not verified.  Missing optional tools are informational; an unavailable configured RaTeX executable produces a warning.

Inline formulas follow the surrounding text size.  Block formulas in document views keep their size when the pane narrows; use the horizontal scrolling controls in Help to read the rest.  Diff and comment previews fit the available area.  LaTeX display environments such as `eqnarray*` and `align*` can appear inside `$$...$$`; inner environments such as `aligned` also work.

### Install preview tools

Run `critty install tools math` to install missing math tools with mise, or
`critty install tools` for SVG, math, and Mermaid together.  The command prefers
mise when available; `--manager mise` or `--manager brew` selects one explicitly.
The selected package manager must already be installed.  Use `--dry-run` to
inspect the commands first.  Existing tools on PATH are kept.

`critty doctor` suggests the relevant install command for missing preview
tools.  RaTeX advice selects mise, and Fontconfig advice selects Homebrew;
those tools are not installed by the other manager.  Existing alternatives
and disabled or overridden renderer selections retain their own diagnostics.

mise installs RaTeX and TinyTeX in its global configuration, then updates
TinyTeX's package manager and installs `amsmath`, `amsfonts`, and `dvipng`.
Homebrew installs the full `texlive` formula for math, a larger download that
uses Critty's LaTeX fallback without RaTeX.  For SVG it installs `librsvg`; for
Mermaid it installs `merman-cli` and Fontconfig.  mise uses Merman for both SVG
and Mermaid.  Commands run from your home directory and can download packages
and run package-manager hooks.  Renderer settings and fonts are left unchanged.
Refresh your shell's PATH afterward and run `critty doctor`.

### Manual installation with mise

Install the [RaTeX](https://github.com/erweixin/RaTeX) PNG CLI for single-line expressions:

```sh
mise use -g 'github:erweixin/RaTeX[matching=ratex-cli]@latest'
```

For multiline expressions and fallback, install LaTeX and dvipng through [TinyTeX](https://yihui.org/tinytex/).  Its mise backend supports macOS and x86_64 Linux.  The postinstall updates the package manager before adding the AMS math packages and PNG converter:

```sh
mise use -g --tool-option 'os=["linux/x64","macos"]' \
  --postinstall 'tlmgr update --self && tlmgr install amsmath amsfonts dvipng' \
  tinytex@latest
```

No Critty configuration is needed.  Check detection, then reopen the document:

```sh
critty doctor
critty view notes.md
```

### Renderer selection

With no configuration, Critty looks for `render` on PATH and checks that its help advertises the RaTeX PNG CLI.  LaTeX and dvipng are also found on PATH.  To disable RaTeX while keeping the LaTeX fallback, set this global option:

```toml
math_ratex = "off"
```

Use `auto` (or omit the setting) for automatic discovery.  To select a wrapper or another installation, set `math_ratex` to its command name or absolute path.  Project files cannot override this selection.  Each renderer command has a three-second deadline.  Expressions are limited to 16 KiB and PNGs to 5 MiB and 16 megapixels.  Results are cached in memory for the open viewer.  LaTeX runs in a temporary directory with shell escape disabled and restrictive TeX file access; dvipng disables Ghostscript.  The subprocesses retain the user's OS permissions, so these controls do not provide an OS sandbox.

## Mermaid previews

Mermaid previews work with or without [project trust](#project-trust).  Standalone `.mmd` and `.mermaid` files show a diagram above the source, with Before/After diagrams in a Git diff when both versions are available.  Click a diagram to open the lightbox.  Comments stay on the original source lines.  A supplied patch can show a diagram when it contains the complete source.

In terminals supporting image previews, fenced `mermaid` blocks in documents and comments can appear as diagrams.  Copying keeps the original fence and Mermaid source, and review coordinates stay attached to the source lines.  The comment editor retains editable source and shows the diagram below its closing fence after a typing pause.  Press `I` or `M-i` (`Alt+i`) outside input, use `M-i` in the comment editor, or click **Images** to show or hide images, math, and Mermaid previews together.  Turning previews off does not change the document or editor text.  Searching or selecting document source also reveals its text.

Critty tries [Merman](https://github.com/Latias94/merman), then [mmdr](https://github.com/1jehuang/mermaid-rs-renderer) if it is installed and Merman is missing, fails, or produces an invalid PNG.  If neither renderer succeeds, the source remains visible.  These native CLIs run without a browser.  Their syntax coverage and layout can differ from official Mermaid; mmdr can accept malformed input and treats math labels as literal text.  It is a best-effort preview fallback.  Set `mermaid_mmdr = "off"` to keep the source on Merman failure instead.

### Install Mermaid tools

`critty install tools mermaid` installs the missing primary tools with mise
or Homebrew.  For manual installation with mise, including the optional mmdr
fallback:

```sh
mise use -g 'github:Latias94/merman[matching=merman-cli]@latest'
mise use -g github:1jehuang/mermaid-rs-renderer@latest
critty doctor
```

No Critty configuration is needed when the executables are on PATH.  Global `mermaid_merman` and `mermaid_mmdr` accept `auto` (or omission), `off`, a command name, or an absolute executable path.  Project files cannot override these selections.  Tools are never installed automatically.  `doctor` checks availability, not rendering correctness or complete font coverage.

### Fonts and limits

If Fontconfig's `fc-match` is available, Critty selects a generic sans face and a face matching the diagram's character set.  Merman receives their font files directly, avoiding a full system-font scan that can exceed Merman 0.9.3's limits on font-rich hosts.  mmdr receives the matching installed family through its configuration.  Without Fontconfig, each renderer uses its own system-font defaults.  The result depends on installed fonts; matching does not guarantee every glyph or weight.  Missing glyphs may be blank even when a renderer succeeds.  Install Fontconfig through your OS package manager if automatic discovery fails, or set `mermaid_fonts` globally to explicit font-file paths for Merman.  Those files do not supply fonts to mmdr.

Inputs are limited to 64 KiB.  Each command has a three-second deadline; generated PNGs are limited to 5 MiB, 4096 pixels per side, and 16 megapixels.  Merman applies raster limits before generation; mmdr's reported dimensions are checked before PNG generation.  Results are cached in memory for the open viewer.  Source code and font paths are passed as data, without shell evaluation.  Merman network access remains disabled, and subprocesses retain the user's OS permissions.

## History settings

Only global settings supply history policy.  Project history settings do not override it or authorize removing records.  See the [review history design](review-history.md) for task boundaries, archive layout, and retention decisions.

```toml
[history]
start = "auto"
end = "auto"
keep_days = 30
max_bytes = 1073741824
# archive_dir = "/absolute/path/to/archives"
```

Omitted or empty actions mean `auto`.  Routine completion retains originals quietly.  At task start, completed tasks beyond `keep_days` are offered for maintenance.  When allocated backup disk usage in this working directory exceeds `max_bytes`, auto removes the oldest eligible completed tasks in this working directory until usage reaches 80% of the limit, even within `keep_days`.  Ongoing and busy reviews, ungrouped sessions, explicit archives, and the task being finished are protected.  Usage counts allocated blocks, including review directories and counting hard links once.  It is an estimate of registered original-review locations in this working directory, not a disk quota; insufficient eligible records produce `limited` and a reason instead of expanding deletion scope or failing a successful completion.

Set `start` or `end` to `keep`, `archive`, or `delete` only for fixed behavior.  `keep` retains originals at that boundary regardless of capacity.  Fixed start actions use `keep_days`; fixed end actions apply to the named task.  `ask` is also accepted for callers that explicitly request a decision.  `keep_days` and `max_bytes` are positive integers; zero or omission uses 30 days and 1 GiB.  `archive_dir`, when set, must be absolute.  Invocation-level flags affect only that command, and one-time maintenance answers do not update settings.

Ordinary review start/resume emits history warnings on stderr without requiring a separate check.  Checks run at most hourly per working directory and policy, and repeated warning categories are suppressed for seven days.  These diagnostics retain records; retention actions run at explicit history boundaries.  Agents handle command-reported warnings/results or explicit maintenance requests through Critty commands; boundaries alone do not call for independent capacity or age checks.

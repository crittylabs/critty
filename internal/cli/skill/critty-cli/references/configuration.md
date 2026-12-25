# Configuration tasks

Read this reference when editing Critty settings or locating custom prompts.

## Locate and edit

Global settings use `$XDG_CONFIG_HOME/critty/config.toml`, usually `~/.config/critty/config.toml`.  Critty reads `config.d/*.toml` next, in filename order, from the same directory.  Use a drop-in for machine-specific settings.  Critty ignores project TOML even in trusted projects.  Relative `file:` prompt paths resolve from the user configuration directory.  Named prompt templates in trusted projects' `.critty/prompts/` take precedence over global templates in `critty/prompts/`.

Run `critty trust --show [DIR]` to inspect the project containing a directory or the current project by default.  Leave the trust decision to the user.  When trust is undecided, a review launched by Codex or Claude Code opens in Restricted mode.  The reviewer can use the Restricted button or M-T to decide about trust without restarting the review.  Other interactive first visits prompt for a decision.  The optional top-level `trust_codex = true`, `trust_claude = true` and `trust_mise = true` accept an explicit trusted entry matching the exact physical project root when Critty has no saved decision.  Critty reads the Codex user `config.toml` under `$CODEX_HOME` (default `~/.codex`) and Claude Code user `.claude.json` at `~/.claude.json` or under `$CLAUDE_CONFIG_DIR`.  All three options require explicit opt-in.  When the corresponding option is unset and the invoking agent has already trusted the project, the trust dialog can offer to enable global inheritance.  Answering yes or no saves the corresponding boolean in a user config drop-in, while deferring leaves it unset.  An explicit `false` suppresses the offer.  The first enabled provider granting trust wins, in the order Codex, Claude Code, mise.  The user decides if no enabled provider grants trust.  The prompt gives examples of configured Markdown filters.  Trust also covers filters enabled later.  Users can change trust in an open viewer or review.  After a separate `critty trust` or `critty untrust` command, reopen the project to apply the change.  Unknown or restricted projects disable Markdown filters, registered applications (including presets), project prompts, remote images, LaTeX and Git text conversion.  Local images, Mermaid and RaTeX previews remain available.  Users can still open files in `$EDITOR`.  Leave saved trust decisions to the user.

Users can grant trust for the current Critty process with Trust once, without saving a decision.  The `--trusted` and `--untrusted` options override the opening project's trust for an invocation, including its initial terminal launcher.  Linked child viewers evaluate trust independently.  Pass either option only when the user explicitly requests that trust decision for the invocation.  Leave a trust prompt for the user to answer.

Use a TOML parser and generator.  Preserve unrelated settings and distinguish an omitted value from an explicit `false` or empty array.  Later files override scalar values and replace `launchers`.  Ignore patterns accumulate and prompt keys merge.  An empty launcher array clears the inherited list.  Follow the caller's authorization requirements before changing live configuration.

```toml
launchers = ["mux", "desktop-terminal"]
textconv_drivers = ["plist", "cp932"] # opt in by Git diff driver name
cleanup_on_approve = false
split = false # true starts diff reviews in side-by-side view
max_wrap_width = 0 # unlimited document text wrapping width
max_frontmatter_lines = 5 # compact YAML body lines; 0 or negative allows all
# pr_watch = false
# pr_watch_interval_minutes = 3
# line_numbers = true # overrides the mode default (view: false, review: true)
# smart_case = false # start with searches that always match case
# root_markers = [".svn", ".project"]

[prompts]
"on_finish_approved:diff" = "file:.critty/prompts/approved.md"
```

Quote prompt keys containing `:` or `.`.  These characters are part of the key, not TOML table separators.

Resolve finish prompt errors using the hook and source named in the diagnostic.  A failed prompt leaves the round open.  After correcting the settings or template, retry submission in the same review and wait for a fresh result.

`textconv_drivers` is an allowlist of Git diff driver names or glob patterns.  It defaults to `[]`.  Only global settings can enable these commands.  A later global array replaces the earlier one.  See [Git text conversions](inputs.md#git-text-conversions) for the reviewed representation and comment metadata.

`split` selects the initial diff layout.  Switching layouts preserves the reviewed source and comment coordinates.

### Project roots

The global `root_markers` array adds literal file or directory names to the built-in Git and Obsidian markers.  Entries accumulate across global configuration files.

- A file's project is the project of its containing directory, regardless of whether the file is tracked.
- A directory with tracked files below it belongs to its nearest marked project, including markers within a monorepo.
- A directory beneath a worktree root with no tracked files below it is independent.  Find markers only before reaching the first ancestor containing tracked files.  If none exists, use the starting directory as the project root.  Files and Search disregard the enclosing worktree's Git ignores in that independent scope.
- Outside Git, the nearest marker wins.  Without one, project trust uses the starting directory or the file's parent.

Document views and reviews use the document's project.  Directory views and `review --tree DIR` keep the explicitly selected directory as their Files and Search scope, with configuration and trust from the discovered project.  Moving to the parent with `..` applies the same discovery and visibility rules without granting additional trust.  Git diff views and reviews use the whole worktree, even from a marked component.  Trust decisions use the physical project root.

### Applications and display settings

Assign keys to application IDs in the global `[keybindings.applications]` table, for example `a = "preset:obsidian"`.  Other presets are `preset:open`, `preset:vscode`, `preset:zed`, `preset:emacsclient`, `preset:vim` and `preset:nvim`.  Bindings merge by key.  Set a key to `""` to remove an inherited binding.

Define custom commands separately in global `[applications.ID]` tables.  The `preset:` prefix is reserved.  A later definition replaces the named application.  Set `command` to an argument array starting with a program name or absolute path.  Optional fields are `name` for the menu label, `chdir` for the working directory (default `{root}`), `terminal = true` for interactive programs and `test` for availability.  As with filters, use an argument array or a shell script for `test`.  A zero exit within three seconds enables the entry.  See [applications](https://github.com/crittylabs/critty/blob/main/docs/configuration.md#applications) for placeholders and examples.

`file = true` and `directory = false` are the defaults.  To restrict the enabled kinds further, set `targets = ["language:md", "glob:*.{jpg,jpeg,JPG}"]` or a similar list.  At least one selector must match.  Languages use Critty syntax associations and match files only.  Globs and Go regular expressions (`regexp:`) match the basename unless they contain `/`, in which case they match the project-relative path.  Globs are case-sensitive.  Regular expressions match substrings unless anchored.

`critty doctor --json` reports `filters/NAME` and `applications/ID` for all named definitions, including unused presets.  It checks the executable and runs only the optional `test` in a private temporary directory.  Tests run with the user's permissions.  Project-specific tests may give different results in the viewer.  `ok` means the executable was found and any test passed.  `info` gives the reason an entry is unavailable.  Without a test, a script check covers only the shell.

`max_wrap_width` limits document wrapping in terminal columns.  Use `0` for unlimited width or `--max-wrap-width N` to override the setting for one invocation.  `line_numbers` overrides the mode default (off in view, on in review).

`max_frontmatter_lines` limits the Markdown YAML frontmatter body to physical lines when compact.  Override it with `--max-frontmatter-lines N`.  Use `0` or a negative value to show all lines.  For documents presented to a human, put essential metadata before a standalone top-level `# ...` comment and optional metadata after it.  Critty will display at least the lines before the marker, even when the configured limit is smaller.

`syntax.aliases` maps case-insensitive fence language names to supported languages or other aliases.  `syntax.files` is an ordered array of tables with `pattern` and `language`.  Patterns match the basename or project-relative path.  Use case-sensitive globs such as `nginx/**/*.conf` for nested paths.  Later aliases replace earlier keys and later files prepend their rules, with the first match winning.  These settings affect highlighting, supported outlines, and Markdown rendering in reviews and views, including comment fences.  Use `text` to force plain text.  Invalid patterns, unknown languages, and alias cycles fail configuration loading.  See [syntax associations](https://github.com/crittylabs/critty/blob/main/docs/configuration.md#syntax-associations) for examples and limits.

`syntax.trim_suffixes` applies to built-in detection after `syntax.files` checks the original name.  A later list replaces the earlier list.  Use `[]` to disable trimming, or see [syntax associations](https://github.com/crittylabs/critty/blob/main/docs/configuration.md#syntax-associations) for the defaults.

`math_ratex`, `mermaid_merman`, and `mermaid_mmdr` select preview executables in global settings.  Each accepts `auto` (default), `off`, a command name, or an absolute executable path.  `mermaid_fonts` accepts up to eight absolute font paths for Merman.  Check tool availability with `critty doctor`.  See [math previews](https://github.com/crittylabs/critty/blob/main/docs/configuration.md#math-previews) and [Mermaid previews](https://github.com/crittylabs/critty/blob/main/docs/configuration.md#mermaid-previews) for installation and fallbacks.


`nerd_fonts` accepts `auto` (default), `on`, or `off`.  Check the detection result with `critty doctor`.  See [font detection and overrides](https://github.com/crittylabs/critty/blob/main/docs/configuration.md#nerd-font-detection).

`remote_image_hosts` is a global-only allowlist for HTTPS image previews in documents, attachments, comments, comment editors, and the lightbox.  It accepts exact DNS hostnames, dot-prefixed suffixes for subdomains, and `*` wildcards within a DNS label.  It defaults to `[]`, so opening review content makes no image requests by default.  Critty can check an embed's Content-Type with HEAD.  On HTTP 403, 405, or 501, Critty retries with a GET for the first byte.  Each redirect host must match the allowlist.  Ordinary HTTP and HTTPS links go directly to the default browser in local sessions.  See [remote image previews](https://github.com/crittylabs/critty/blob/main/docs/configuration.md#remote-image-previews) for matching examples and connection limits.

`remote_image_cache_max_bytes` is a global-only disk cache limit.  It defaults to 256 MiB.  Set it to `0` to bypass the cache.

`[filters.NAME]` defines a named filter in global settings.  Set `lang` to the
fence tags it handles and `command` to an argument array or a shell script
string.  Critty runs strings with `$SHELL -ec`, defaulting to `/bin/sh -ec`
when `$SHELL` is unset or empty.  In
`[projects."DIRECTORY"]`, list names in `fence_filters` and optionally set
directory-relative `exclude` globs.  The deepest matching real directory with
a fence filter assignment supplies the rules.  For each fence, Critty tries
the matching enabled filters in order until one succeeds.  An optional
`test` uses the same array or string form
as `command`.  Critty runs it once on first use per filter and project directory,
with literal arguments and empty stdin.  A zero exit enables the filter.
Commands receive the source fence body on stdin and produce
Markdown on stdout.  In an argument array, use `{file}` for the source document path.  Use
`{input.EXT}` for a temporary file containing the fence body.  The original
fence remains visible if all candidates fail.  The echo area shows the error at the affected fence.
To render `base` fences with the official Obsidian CLI, set
`fence_filters = ["preset:obsidian-base"]` on the vault root.  The preset
requires the CLI socket at `${XDG_RUNTIME_DIR-$HOME}/.obsidian-cli.sock` and
retries while Obsidian indexes the temporary Base.
For obaq, choose `preset:obaq-base` for `base` fences and
`preset:obaq-dataviewjs` for `dataviewjs` fences.
Watch mode refreshes results while the source file is unchanged.  See [Markdown fence filters](https://github.com/crittylabs/critty/blob/main/docs/configuration.md#markdown-fence-filters)
for examples and execution limits.

## History policy

Retention settings apply only in global TOML files.  Omitted or empty `start` and `end` mean `auto`: the CLI retains originals quietly, reports any maintenance decision at task start, and rotates completed backups when capacity is exceeded.  This describes command behavior; it does not instruct agents to inspect old records or usage independently.  Project settings cannot authorize history actions.

```toml
[history]
start = "auto"
end = "auto"
keep_days = 30
max_bytes = 1073741824
# archive_dir = "/absolute/path/to/archives"
```

`keep_days` is the desired retention period, not a minimum guarantee: capacity rotation can remove more recent completed backups.  `max_bytes` budgets allocated disk space in registered original-review locations belonging to the current working directory, including directory blocks and counting hard links once, excluding explicit archives.  Rotation stops at 80% of the limit and protects ongoing, busy, ungrouped, and just-finished records.  Report a target that cannot be reached; do not widen deletion scope.

Use `keep`, `archive`, or `delete` for fixed boundary behavior.  `ask` is available for an explicit decision request, usually through `--action ask`.  A one-time maintenance answer does not authorize editing global preferences.  Change settings only when the user requests persistent behavior.

For supported keys and full merge rules, see [configuration](https://github.com/crittylabs/critty/blob/main/docs/configuration.md).

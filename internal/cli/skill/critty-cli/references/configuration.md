# Configuration tasks

Read this reference when editing Critty settings or locating custom prompts.

## Locate and edit

Global settings use `$XDG_CONFIG_HOME/critty/config.toml`, usually `~/.config/critty/config.toml`.  Critty reads `config.d/*.toml` next, in filename order, from the same directory.  Use a drop-in for machine-specific settings.  Project settings use `.critty.toml` in the repository root, or the working directory outside a repository.  Custom prompt files use `.critty/prompts/` and the global `critty/prompts/` directory; `critty install prompts` installs these files.

Use a TOML parser and generator.  Preserve unrelated settings and distinguish an omitted value from an explicit `false` or empty array.  Project scalar settings override global values; ignore patterns are unioned, prompt keys are merged, and project `launchers` replaces the global array.  An empty launcher array clears the inherited list.  Follow the caller's authorization requirements before changing live configuration.

```toml
launchers = ["mux", "desktop-terminal"]
textconv_drivers = ["plist", "cp932"] # opt in by Git diff driver name
cleanup_on_approve = false
split = false # true starts diff reviews in side-by-side view
max_wrap_width = 0 # unlimited document text wrapping width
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

`textconv_drivers` is an allowlist of Git diff driver names or glob patterns.  It defaults to `[]`.  A project array replaces the global array, including an empty list that disables inherited drivers.  See [Git text conversions](inputs.md#git-text-conversions) for the reviewed representation and comment metadata.

`split` selects the initial diff layout.  Switching layouts preserves the reviewed source and comment coordinates.

`root_markers` adds literal file or directory names to the built-in Git and Obsidian markers.  Entries accumulate across configuration files.  When opening a file directly, the nearest matching directory sets the root of Files and Search.  An explicit directory takes precedence.  Marker discovery leaves the location of `.critty.toml` unchanged.

`max_wrap_width` limits document wrapping in terminal columns.  Use `0` for unlimited width or `--max-wrap-width N` to override the setting for one invocation.  `line_numbers` overrides the mode default (off in view, on in review).

`syntax.aliases` maps case-insensitive fence language names to supported languages or other aliases.  `syntax.files` is an ordered array of tables with `pattern` and `language`.  Patterns match the basename or project-relative path.  Use case-sensitive globs such as `nginx/**/*.conf` for nested paths.  Project aliases override global keys, and project file rules precede global rules, with the first match winning.  These settings affect highlighting, supported outlines, and Markdown rendering in reviews and views, including comment fences.  Use `text` to force plain text.  Invalid patterns, unknown languages, and alias cycles fail configuration loading.  See [syntax associations](https://github.com/crittylabs/critty/blob/main/docs/configuration.md#syntax-associations) for examples and limits.

`syntax.trim_suffixes` applies to built-in detection after `syntax.files` checks the original name.  A project list replaces the global list.  Use `[]` to disable trimming, or see [syntax associations](https://github.com/crittylabs/critty/blob/main/docs/configuration.md#syntax-associations) for the defaults.

`math_ratex`, `mermaid_merman`, and `mermaid_mmdr` select preview executables in global settings.  Each accepts `auto` (default), `off`, a command name, or an absolute executable path.  `mermaid_fonts` accepts up to eight absolute font paths for Merman.  Check tool availability with `critty doctor`.  See [math previews](https://github.com/crittylabs/critty/blob/main/docs/configuration.md#math-previews) and [Mermaid previews](https://github.com/crittylabs/critty/blob/main/docs/configuration.md#mermaid-previews) for installation and fallbacks.


`nerd_fonts` accepts `auto` (default), `on`, or `off`.  Project values override global values.  Check the detection result with `critty doctor`.  See [font detection and overrides](https://github.com/crittylabs/critty/blob/main/docs/configuration.md#nerd-font-detection).

`remote_image_hosts` is a global-only allowlist for HTTPS image previews in documents, attachments, comments, comment editors, and the lightbox.  It accepts exact DNS hostnames, dot-prefixed suffixes for subdomains, and `*` wildcards within a DNS label.  It defaults to `[]`, so opening review content makes no image requests by default.  Opening an ordinary link on an allowed host checks its Content-Type with HEAD.  On HTTP 403, 405, or 501, Critty retries with a GET for the first byte.  Each redirect host must match the allowlist.  See [remote image previews](https://github.com/crittylabs/critty/blob/main/docs/configuration.md#remote-image-previews) for matching examples and connection limits.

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
fence remains visible if all candidates fail.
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

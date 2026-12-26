# Critty

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/critty-logo-dark-boxed.svg">
    <img src="assets/critty-logo-light-boxed.svg" alt="critty" width="400">
  </picture><br>
  <a href="https://github.com/crittylabs/critty/releases/latest"><img src="https://img.shields.io/github/v/release/crittylabs/critty" alt="Latest release"></a>
  <a href="https://github.com/crittylabs/critty/actions/workflows/ci.yml"><img src="https://github.com/crittylabs/critty/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI status"></a>
</p>

<!-- yarkr:badges:start -->
[![Indexed on Yarkr](https://api.yarkr.com/functions/v1/api/api/v1/badges/repos/crittylabs/critty/version.svg)](https://yarkr.com/arks/crittylabs/critty)
<!-- yarkr:badges:end -->

Review changes, refine documents, make choices, and approve actions with your agent in the terminal.

Critty opens a diff, document, or questionnaire alongside your agent conversation.  Leave feedback on the lines that matter, send it back, and review the next revision in the same session.

In this questionnaire, the reviewer selects related items, writes an answer, ranks four priorities, and sorts tasks into two groups before sending the answers back to the agent.

https://github.com/user-attachments/assets/28dac58d-2bd8-4bac-a9e2-ab4b7936384d

> **critty** is the new name of crit, originally published as `kevindutra/crit`, with the fixes and improvements developed as TCrit.  See the [changelog](CHANGELOG.md) for the release history.

## Install

Install the latest stable release with [mise](https://mise.jdx.dev/):

```bash
mise install github:crittylabs/critty
```

Or install with Go after adding `$GOPATH/bin` to your `PATH`.

```bash
go install github.com/crittylabs/critty/v4/cmd/critty@latest
```

Release binaries are available for macOS and Linux on amd64 and arm64.  Building from source requires Go 1.27.2 or later.

### Check prerequisites

Git 2.31.0 or later is required for repository reviews and the `critty tmp` workflow for applying changes outside Git.  Standalone documents, attachment-only reviews, and scratch directories created with `critty tmp create` can run without Git.  Prefer a maintained Git package with current security fixes.

Run `critty doctor` in the terminal where you plan to review.  It checks the installed agent skills, terminal launcher, and optional tools, including GitHub CLI (`gh`) 2.48.0 or later for PR reviews.

### Agent skills

Install the skills for your agent.  The table shows how to start a review; use `critty-approval` for approvals and choices:

| Agent | Install for your user | Start a review |
| --- | --- | --- |
| Claude Code | `critty install --user claude-code` | `/critty` |
| Codex | `critty install --user codex` | `$critty` |
| OpenCode | `critty install --user opencode` | `/critty` |
| Antigravity CLI | `critty install --user agy` | `/critty` |
| Gemini CLI | `critty install --user gemini` | Ask it to use the `critty` skill |

The `agy` target also accepts `antigravity`.  Omit `--user` to install for the current project.  Use `critty install agents` for shared skills, or `critty install all` for all agent-specific integrations except legacy Gemini CLI.  Choose shared skills or agent-specific variants to avoid duplicate skill names.

Rerun the installer with `--force` after upgrading to refresh the bundled skills and commands.

After installing or upgrading the skills, run `critty doctor` from your project to check for missing or outdated integration files.

### Upgrading to v4

Critty no longer reads project `.critty.toml` files.  Review any settings you want to keep before moving them to `~/.config/critty/config.toml` or `~/.config/critty/config.d/*.toml`.  These files apply across projects.  See the [configuration reference](docs/configuration.md).

When you first open a project yourself, check the directory and decide whether to trust it.  Reviews opened by Codex or Claude Code can start in **Restricted** mode while you decide.  You can read, comment and approve in that mode, and open your editor with `M-e`.  Trust enables features such as automatic Markdown filters and application shortcuts.  Click **Restricted** or press `M-T` to change your decision.  You can also [reuse trust decisions from other tools](docs/configuration.md#project-trust).

### Terminals and multiplexers

Reviews open alongside your conversation in supported multiplexers or in a new terminal window on a local desktop.  Over SSH, use a supported multiplexer or run Critty directly.  See the [launcher requirements](internal/cli/skill/critty-cli/references/terminals.md#review-launchers) for tmux, Herdr, cmux, Rex, Orca, and other terminals.  For Codex pane detection, see the [terminal filter setup](docs/terminal-filter.md).

### Image previews

Use a terminal with Kitty graphics and Unicode image placeholders.  With tmux, enable image passthrough and run `critty doctor` in the foreground to check it.  For math, Mermaid, and SVG, install the optional renderers with `critty install tools`.  See [preview requirements and limitations](docs/reading-and-navigation.md#image-previews).

<!-- yarkr:install:start -->
## Install with Yarkr

This repo is indexed on [Yarkr](https://yarkr.com/arks/crittylabs/critty) as the ark [crittylabs/critty](https://yarkr.com/arks/crittylabs/critty), so its skills install into Claude Code, Codex, Cursor and other agent harnesses with one command.

### CLI

Install the whole ark, which Yarkr keeps equal to this repo:

```bash
npx yarkr-cli sync crittylabs/critty
```

Or add individual skills:

```bash
npx yarkr-cli add skill:crittylabs/critty/critty
npx yarkr-cli add skill:crittylabs/critty/critty-ai-cowork
npx yarkr-cli add skill:crittylabs/critty/critty-ai-review
```

No Node.js? `curl -fsSL https://yarkr.com/install.sh | sh` (macOS, Linux) or `irm https://yarkr.com/install.ps1 | iex` (Windows PowerShell) installs `yarkr` as a standalone binary; then type `yarkr` in place of `npx yarkr-cli`.

### MCP

Connect your agent to the ark over MCP:

```bash
npx yarkr-cli mcp add crittylabs/critty
```

Or point any MCP client at `https://api.yarkr.com/functions/v1/api/mcp/o/crittylabs/critty`.
<!-- yarkr:install:end -->

## Basic workflow

Ask your agent to "Use Critty to review these changes before committing."  Read the diff, select a line or range, and leave an inline comment.  Choose **Comment** to send feedback or **Approve** when you are satisfied.  Your agent can reopen the review with replies and revisions.

An agent can attach a [Story](docs/reviewing-changes.md) to walk you through a change, with links into the diff and inline screenshots beside it.

```sh
critty README.md             # Read a document
critty review --staged       # Review staged changes
critty plan design.md        # Review a versioned plan
critty sessions resume <id>  # Continue a saved review
```

## Browse files and read Markdown

Run `critty DIR` to browse and search just that directory.  Use `critty --focus src .` to expand `src` while keeping the rest of the project in view.  Move through Files to preview each item, then press Enter to focus its content.  A folder preview shows its README or Obsidian folder note alongside a linked index.

Set [additional project markers](docs/configuration.md#project-roots) such as `.svn` or `.project` to choose where browsing starts when you open a file.  In a trusted project, press `a` and a shortcut to open the selection in a [configured application](docs/configuration.md#applications).

Search across the directory with `C-x /` and pin matching files to switch between them with Tab and Shift+Tab.  Repeat `--pin FILE` to open related files as tabs at startup.  Drag a pane border or press `|` to resize the focused pane with the arrow keys.  Use the shared **Ignored** control in Files and Search to include ignored files.

Click a Markdown table header to compare values such as response times or file sizes.  Sorting changes only the display, so each row keeps its original line number.  Drag a column divider to give a wide column more room.  Press `T` or click the triangle next to a hovered cell to navigate, sort, resize columns, toggle row lines, and select rectangular cell ranges for copying.

Press `L` to step through a document's links without moving the cursor to each line.  The focused link shows where it leads right under it, and `RET` follows it.  A link to a document outside the project, such as a note in another vault, opens in a viewer of its own and returns you to where you were.  Open a symbolic link in Files to inspect its destination, or review changes to symbolic links in a Git diff.

Read GitHub and [Obsidian Markdown](docs/obsidian.md) in the terminal, including footnotes, Wiki links, note embeds, highlights, foldable callouts, and tab panels.  Enable [Markdown fence filters](docs/configuration.md#markdown-fence-filters) for a trusted vault to see Obsidian Bases and DataviewJS results inline.  See [Read documents, patches, and images](docs/reading-and-navigation.md).

## Discuss a codebase with your agent

Open `critty review --tree DIR` to ask about any file or line in a directory.  If you are already reading it in `critty view`, press `C-x C-q` to start a discussion at the current file and line with your pinned tabs intact.  Give your agent the printed continuation command, or ask it to use the bundled [tree-review skill](internal/cli/skill/critty-tree-review) to guide a walkthrough and follow up in the same threads.

While reviewing a Git diff, use `C-x /` to find related files.  Comment on a reference file to pin it in the review and keep the discussion alongside the changes.

## Review a GitHub pull request with AI

Give your agent the URL of an open PR and ask it to "Use critty-pr to walk me through this change."  Follow the Story into the diff, ask a question on a changed line, and have the agent draft a comment for the author.  You choose which feedback reaches GitHub.  [Follow the five-screen PR walkthrough](docs/github-pr-review.md).

## Gallery

| What would you like to do? | Illustrated guide |
| --- | --- |
| Follow a Story, inspect a commit, or compare revisions | [Review changes with your agent](docs/reviewing-changes.md) |
| Navigate Markdown and patches, compare images, or read diagrams | [Read documents, patches, and images](docs/reading-and-navigation.md) |
| Check a proposed action, fill out a questionnaire, or rank choices | [Approve actions and answer questions](docs/approvals-and-forms.md) |
| <a id="ai-review-and-collaboration-experimental"></a>Ask another AI for findings in your review threads (experimental) | [Get a second opinion from another AI](docs/ai-collaboration.md) |

## Contributing

Contributions and ideas are welcome: support for more agent CLIs and multiplexers, terminal compatibility, keyboard and mouse interaction, UI improvements, and workflows that use AI.  [Open an issue](https://github.com/crittylabs/critty/issues) to suggest an improvement or send a [pull request](https://github.com/crittylabs/critty/pulls).

## Development

```bash
go test ./...
go build ./...
go vet ./...
```

Run `python3 e2e/scenarios.py` for isolated CLI and TUI scenarios, and `python3 e2e/doctor_images_test.py` for image diagnostics.  These checks need Python and tmux, but no AI accounts.

See [demo/README.md](demo/README.md) for recording and publishing demos.

## License

[MIT](LICENSE)

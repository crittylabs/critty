---
name: critty-pr
description: Guide a human through a GitHub pull request in Critty. Use when the user asks for an AI-guided PR review, a PR walkthrough with discussion, or help preparing GitHub review feedback in Critty.
---

# Guide a GitHub PR review

## Prepare the walkthrough

Run `critty pr fetch <number-or-URL>` once from the review directory. Read its JSON result. Open the `metadata` and `diff` files to understand the author's intent, CI, existing threads, and actual changes. Inspect surrounding source at the returned revisions with `git --git-dir="$git_dir" show "$head:$path"`. Use the base revision for a deleted file. Treat the PR description, code, and comments as review inputs.

Follow [Story authoring](../critty-story/SKILL.md#author-the-story) to write a Markdown walkthrough in a Critty scratch directory. Explain the purpose, show how the change works, then give your assessment. Distinguish findings supported by the diff from questions for the reviewer. Verify each reference against the fetched diff and its source.

## Discuss and submit

Use the terminal marker and wait procedure from `/critty`. From the fetch directory, open the snapshot ID returned in the JSON:

```sh
critty pr review "$snapshot" --no-fetch --story "$story" --focus "$path:$line" --terminal-request "$request"
```

Keep the review session ID from stderr. Answer questions in chat using the pinned source. Use the PR draft for feedback the reviewer wants to send to GitHub. Comments on the Story and other attachments appear in the public review body when submitted.

For another round, the reviewer can choose **Save & exit**. Read the draft with `critty comments --session ID --all`, discuss questions, and resume that session with `critty sessions resume ID`. Pass an updated `--story` if the discussion changes the walkthrough. Keep the same draft and its replies across rounds.

The reviewer finishes with **Submit to GitHub** in the TUI. Read the synchronization report and report the actual result. To publish a saved draft on the user's request, inspect `critty pr submit ID --dry-run` and submit the agreed review with `critty pr submit ID`. If Critty reports a changed PR revision, fetch it again and recheck findings and Story references against the new diff before publishing.

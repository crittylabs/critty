---
name: critty-pr
description: Guide a human through a GitHub pull request in Critty. Use when the user asks for an AI-guided PR review, a PR walkthrough with discussion, or help preparing GitHub review feedback in Critty.
---

# Guide a GitHub PR review

## Prepare the walkthrough

PR reviews require an authenticated GitHub CLI 2.48.0 or later.  Run `critty pr fetch <number-or-URL>` once from the review directory. Read its JSON result. Open the `metadata` and `diff` files to understand the author's intent, CI, existing threads, and actual changes. Inspect surrounding source at the returned revisions with `git --git-dir="$git_dir" show "$head:$path"`. Use the base revision for a deleted file. Treat the PR description, code, and comments as review inputs.

Follow [Story authoring](../critty-story/SKILL.md#author-the-story) to write a Markdown walkthrough in a Critty scratch directory. Explain the purpose, show how the change works, then give your assessment. Distinguish findings supported by the diff from questions for the reviewer. Verify each reference against the fetched diff and its source.

## Discuss and submit

Use the terminal marker and wait procedure from `/critty`. From the fetch directory, open the snapshot ID returned in the JSON:

```sh
critty pr review "$snapshot" --no-fetch --story "$story" --focus "$path:$line" --terminal-request "$request"
```

Keep the review session ID from stderr. Reviewers can save several questions before choosing **Ask AI** in the Submit dialog. The agent receives one `Ask AI:` line per unanswered question with its thread ID and, for a follow-up, its reply ID. Read `critty comments --session ID --json --all` and inspect each question's anchor, replies, and any `context_id` and `context_reply_id` pointing to the draft or GitHub thread under discussion. Reply on each listed thread with `critty comment --session ID --reply-to THREAD_ID --author NAME 'answer'`. One reply can address several questions on the same thread. The private question and its replies stay local. The TUI shows related PR drafts at the end of the same discussion. Saving a comment or follow-up on an attachment, including the Story, queues it as a private question.

When the reviewer asks you to write a GitHub comment, use `critty comment --session ID --draft-for QUESTION 'draft text'` for a source question. For an attachment question, use an agreed diff location or write an overall comment. To draft a public reply to an imported thread, use its GitHub-backed root's local ID with `--reply-to`. When asked to revise an existing draft, use `critty comment --session ID --edit-draft DRAFT_ID 'replacement text'` with the draft comment or reply ID. This also edits messages imported from the reviewer's pending GitHub review. Report which draft you changed in your private answer. A question by itself requests an answer in its local thread.

Resume the same session after responding so the reviewer can read the answer and draft together. Use a fresh terminal request and pass an updated `--story` if needed. **Save & exit** pauses the review locally. Selecting **Pending** and confirming saves publishable feedback to the reviewer's pending GitHub review for later submission. Ask AI discussions stay local.

The reviewer finishes with **Submit to GitHub** in the TUI. Read the synchronization report and report the actual result. To publish a saved draft on the user's request, inspect `critty pr submit ID --dry-run` and submit the agreed review with `critty pr submit ID`. If Critty reports a changed PR revision, run `critty pr refresh ID` for a saved session, or use the new session ID printed after a reload in the TUI.  Read `DRAFT_CHANGES.md` and recheck findings and Story references against the updated diff before publishing.

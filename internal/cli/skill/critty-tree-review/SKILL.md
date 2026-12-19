---
name: critty-tree-review
description: Guide a codebase walkthrough, discuss a refactoring or performance plan, review a complete new project, or answer questions captured in a saved Critty tree review.
argument-hint: "[directory or session ID]"
---

# Critty tree review

Use `$ARGUMENTS` as the directory to review or the session ID to continue.

Use `critty review --tree DIR` to let the human browse the live tree and ask questions on files or lines.  Use `/critty-story` to write a walkthrough when it helps with the current task:

- **Explore an unfamiliar codebase.** Start at the relevant entry points and follow one representative request or operation.  Link each step to the files that explain how it works.
- **Plan a refactor or performance improvement.** Link to the code that would change.  Explain the proposed data structures or algorithms, their expected effects and tradeoffs, and how to verify the improvement.  Use the review to discuss the plan before carrying out authorized changes.
- **Review a new project built from a plan.** When work follows an agreed plan from `/critty-grill`, open the project tree so the human can read complete files.  Connect the plan's decisions to representative implementation files and tests.

DIR remains the review scope even when its project marker is above it.  The project root and Git tracking rules are described in the `critty-cli` configuration reference.  Keep Story references relative to DIR and verify their targets.  Attach the Story with `--story FILE` and use `--focus PATH:LINE` when a particular source line is the best place to begin.  Repeat `--pin FILE` to open several related files as persistent tabs.

Follow `/critty` for launcher selection, terminal binding, waiting for submission, and reading the result.  Keep the returned session ID.

The human may have started in Critty View, switched to a tree review to write down questions, and then supplied the printed continuation command.  When given a session ID, start with `critty comments --session ID --json --all` so the first response uses those saved questions.  Use `critty sessions list --all --json` to find that session's working directory if needed.  A file's path is relative to the review directory unless the entry is an attachment.  Use the saved anchor and quote to locate the context when lines move.

Read the whole thread.  Reply to each unanswered human question once using `critty comment --session ID --reply-to THREAD_ID --author 'Claude Code' 'Answer'`.  A follow-up is a reply with `ask_ai: true`.  Read through the latest replies before answering so an existing answer is preserved.  Keep answered threads available for follow-up.  Questions authorize discussion, and any edits require the human's corresponding request.

Read each submission's verdict and new messages, including any overall comment and messages on resolved threads.  If the human explicitly ends or cancels the discussion, acknowledge that in chat and leave the session closed.

- `comment`: Reply to new feedback in its existing threads, then run `critty sessions resume ID` yourself and collect the next submission.  Open the next round even if no new reply was needed.  Refresh the Story with `--story FILE` if the discussion has shifted and a new walkthrough would help.
- `approve` or `reject`: The tree review is complete.  Use the result in any remaining work on the calling task.  For a standalone discussion, acknowledge the verdict and address feedback or open questions in chat.

If the human asks you to stop at launch, confirm that the review opened and leave it running.

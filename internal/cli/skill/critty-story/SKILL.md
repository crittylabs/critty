---
name: critty-story
description: Author a walkthrough beside a Critty diff for consequential decisions, non-obvious choices, or implementation details that are hard to see in the diff. Use for a qualifying review round or when the user asks for a Critty story.
---

# Walk through a changeset with Critty

## Author the story

1. Use the user's review scope for both the walkthrough and `critty review`. For a branch, use its base-to-head comparison. For staged or working-tree reviews, inspect the changes in that scope, including new files. Keep the source stable while writing the story and recheck the scope before opening the review.
2. Create a scratch directory with `critty tmp create`.  Write a Markdown walkthrough in the reviewer's language.  Open with the change's purpose and visible behavior.  Use headings in reading order and group code by what it does, even across files.  For a choice, explain what you decided and why it matters.  For an implementation detail, connect the relevant parts of the code.  Give each chapter a compact set of verified references.  Write one bare reference per list item, such as @internal/store.go#L42.  A deleted file can be referenced by path alone.  In a later round, explain the new or revised work and keep earlier context only where it helps the reader follow it.

## Present and continue

Follow `/critty` to launch and continue the interactive review. Pass `--story <scratch-directory>/story.md` with the scope arguments and required attachments. For a GitHub PR, follow the [guided PR workflow](../critty-pr/SKILL.md) to fetch once and open the exact snapshot used for the walkthrough. Use `--focus PATH:LINE` to start at the first source reference. Verify that the Story tab opens beside the diff and that a source reference jumps to the intended line.

For a screenshot, save `screenshot.png` beside the Story in the scratch directory and write `![Screenshot](screenshot.png)`.  Attach every screenshot the reviewer needs to make an approval decision.  Pass `--attachment <scratch-directory>/screenshot.png` alongside `--story` to save its snapshot.  For an external image, point the Markdown path to the file passed to `--attachment`.  See [attached documents](../critty-cli/references/inputs.md#attached-documents) for image limits and resume syntax.

Apply feedback to the reviewed source or the walkthrough as appropriate. Before resuming, reply in each affected thread and apply `/critty`'s per-round Story criteria. Update the story for each round that displays one, using the current diff and verified source references.

See the [review input reference](../critty-cli/references/inputs.md) for source reference syntax and attachment replacement behavior.

# Approve actions and answer questions

Agree with your agent on which actions need your approval, such as committing, pushing a branch, or deploying.  Keep your project rules for reviews, approvals, and choices in `CLAUDE.md` or `AGENTS.md`.

When it needs your permission or a decision, the agent can use [critty-approval](../internal/cli/skill/critty-approval/SKILL.md) to prepare a document with the details and open it in Critty.  That document can be attached to the same session as the diff, so you can review the changes and next steps together.  It can include the proposed commit message, push destination, or deployment plan.

For example:

> Use critty-approval to review these changes and the proposed push together.  Include the commit message and exact repository and branch destination, and wait for my approval before pushing.

For a deployment, include the target environment and exact deployment actions alongside the changes.  Review the code and proposed operations together, leave feedback where needed, and approve the operations you want the agent to carry out.

Required confirmations must be complete before approval.  Approving the review does not authorize operations whose permission checkboxes remain unchecked.  Critty records your decisions; the agent executes the authorized actions.

You can send Comment or Reject with unfinished form items or unresolved threads without extra confirmation.  Completion checks apply when approving.

Ordinary Markdown checklists use cyan checked and unchecked boxes, keep their written state, and are display-only.  Agents add a `<!-- form: ... -->` annotation to each item that should collect an answer.  Optional answer status uses cyan across tabs, Files, the header, Answers, and Submit dialogs; required items use red.  Preference answers use separate fields from execution permissions.  Changed execution requests require renewed consent.

## Attached checklist with an inline image

![Attached review checklist with required confirmations, clickable checkboxes, and an inline image](https://github.com/user-attachments/assets/74af8bbf-7431-416b-ae9d-f3cffd15592b "Captured with v3.4.0")

## Approvals and choices without a code diff

The agent can also open a request document on its own, without a code diff.  Use the same `critty-approval` skill to choose an approach before implementation starts or approve an action that has no code changes to review:

> Use critty-approval to let me choose between these implementation approaches.
>
> Use critty-approval to show me the PR text and destination before publishing it.

Read the request and supporting material, leave comments, and use the checkboxes or radio buttons to give your answers.  Click a selected radio option or press Space on it to clear the group.  Select several lines and press Space to check their boxes and the first option in each choice group.  Press Space again to clear them.  Submit your decision, and the agent continues from your feedback and answers.  The installed skills handle the interaction with Critty.

## Answer questionnaires and refine ideas

Use attachment forms to give written answers, select file or directory paths, rank options, or select related items together.  Labels show which items require an answer or ask for consent, and how many consent items a select-all control includes.  In a nested ranking, moving a parent carries its children with it.  Undo or redo moves in the ranking under the cursor, one drag or keyboard move at a time.  Open **Answers** to check your selections and written answers before submitting, find unanswered fields, and jump back to revise them.  For questionnaire rounds, your agent can make **Confirm answers** the default Submit action.  Choosing it returns your answers to the agent without approving the whole design.  See [attachment forms](../internal/cli/skill/critty-cli/references/forms.md).

https://github.com/user-attachments/assets/81a9fc24-b472-4f92-b6d5-d3ac0cdbb1d6

![A release questionnaire in Critty with a mixed select-all control, checked and required items, a choice with a note, a text answer, and a reordered ranking](https://github.com/user-attachments/assets/68d94add-f01b-492d-a3ea-4ddcc83a5df5 "Captured with v3.4.0")

## Review progress and pending items

![Actionable counters, tab markers, and a thread on an attached checklist in Ghostty](https://github.com/user-attachments/assets/50dd20b2-70bc-4cd3-ab28-534b23672ed4 "Captured with v3.4.0")

## Approval checks for unfinished items

![Approval dialog warning about unresolved threads and unanswered required and optional items](https://github.com/user-attachments/assets/325a2ea0-bd2b-4c9b-a2cb-4e0d005cdaa0 "Captured with v3.4.0")

## Work through a design

Use [critty-grill](../internal/cli/skill/critty-grill/SKILL.md) to work through a design with your agent:

> Use critty-grill to stress-test this plan.  Agree on which decisions to record and where to save them.

The agent asks questions through comments and form choices, then confirms the shared understanding before saving a decision summary, glossary, ADRs, or a combination.  You choose the destinations and languages together.

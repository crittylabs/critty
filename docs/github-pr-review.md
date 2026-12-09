# Review a GitHub pull request with AI

You can ask a question at a changed line, read the answer beside the code, and decide what to share with the PR author.  This walkthrough follows [Critty PR #91](https://github.com/crittylabs/critty/pull/91), the change that added GitHub review support.

## Open the PR with a Story

Install the Critty v3 agent skills and sign in with GitHub CLI 2.48.0 or later (`gh auth login`).  Choose an open PR, for example with `gh pr list` in your repository.  Give your agent its URL or, in the same repository, its number.  Replace `<URL>` below with your PR:

> Use critty-pr to walk me through <URL>.  Show me how a question on a changed line becomes a comment I can submit.

The agent fetches the PR and its commits and opens a **Story** beside the diff.  Your checkout stays on its current branch.  Select a Story link to jump to the lines it explains.  In this example, **Choose what to publish** leads to the loop that collects comments for GitHub.  For context, open `PR_OVERVIEW.md` for the author's description or `CI_OVERVIEW.md` for checks.  Press `C` to inspect an individual commit.

![The Story links “Choose what to publish” to the highlighted line in the submission loop](https://github.com/user-attachments/assets/721d9b96-e4c0-4012-a8d3-cddf6fde4332)

## Ask about a line

Select the line and choose **Ask AI**.  You can also ask from a focused thread or switch from **PR comment** to **Ask AI** in the editor.  The reviewer in the screenshot asks two things:

> Will my question or your reply appear on GitHub?  Draft a short PR comment explaining what stays local.

**Save** queues the question.  Files and file tabs show a purple bubble for the discussion.  Resolving a private Ask AI thread replaces the bubble with a purple check.  A thread containing a GitHub comment or a PR draft keeps its bubble even after you resolve it.  Asking for a draft explicitly gives the agent something to prepare for the PR author.  You can also ask a question just to understand the code.  Comments on attachments, including the Story, go to the agent by default.  See the [file indicator reference](nerd-font-symbols.md#thread-marks-in-the-files-gutter-and-file-tabs) for both font modes.

![The Ask AI editor shows the selected source line and the request for an explanation and a draft](https://github.com/user-attachments/assets/ba5857aa-ea9f-451f-b8f5-1aadeffb4c3a)

## Send your questions to the agent

You can collect questions on several lines before returning to the agent.  Open **Submit** and choose **Ask AI**, the default action when questions are waiting.  Here **Ask AI (1)** shows one question for the agent, while **Changes to submit** shows no GitHub changes.

![The Submit dialog has Ask AI (1) selected and an empty list of GitHub changes](https://github.com/user-attachments/assets/9424bfd9-a550-46d4-84d0-b23846642502)

## Read the answer and revise the draft

The agent replies and reopens the same review.  In round two, its **Local** reply explains that the submission loop skips the private discussion.  The separate **Pending** comment beneath it is the wording the agent proposes for GitHub.  Read it in context, edit it, or ask the agent to revise it before submitting.

![A Local answer and a separate Pending PR comment appear beneath the same changed line in round two](https://github.com/user-attachments/assets/2a39be1b-cdf6-4dec-b0bf-7d103ebab470)

## Decide what reaches GitHub

Open **Submit** again and inspect **Changes to submit**.  The preview now lists one comment on `internal/cli/pr_submit.go:246`.  Your question and the agent's answer stay in your local review.  The screenshot ends at this preview.

![The GitHub preview lists just the draft comment on line 246, with Comment selected](https://github.com/user-attachments/assets/bfe3e5ec-d8a4-48ac-b045-57e39c0b5ef9)

| What you want to do | What to choose |
| --- | --- |
| Publish the review now | Select **Comment**, **Approve**, or **Request Changes**, then **Submit to GitHub**. |
| Keep a pending review on GitHub for later | Select **Pending**, then **Save on GitHub**. |
| Continue later on this machine | Choose **Exit**, then **Save & exit**.  Resume with `critty sessions resume <id>`. |
| Leave without saving this round's local edits | Choose **Exit**, then **Discard & exit**. |

## When the PR changes during review

Turn on Watch with `W` to check the head and base every three minutes.  To start with Watch enabled or change its interval, set `pr_watch = true` or `pr_watch_interval_minutes = 5` in your global or project [configuration](configuration.md).  You can keep typing while Critty checks.  When the footer asks whether to reload, press `M-r` or click **Reload PR** to confirm.  You can also press `M-r` or `F5` to check manually.  The footer shows when Critty is checking GitHub or loading the updated diff.  Submit and Save on GitHub also check the revision before closing the review window.

Reload opens a new session at `DRAFT_CHANGES.md`.  Read the old and new line positions before submitting carried drafts.  An inline draft follows matching text only when it has a unique position on the same side of both diffs.  The report keeps feedback that needs manual placement, including edits to GitHub threads.  Your previous session keeps its private conversations.  Check the Story and choose a verdict for the updated diff.  For a saved session, run `critty pr refresh <id>`.

To open a PR yourself, run `critty pr <number-or-URL>`.  For the agent workflow that prepares the Story and handles follow-up rounds, see the [critty-pr skill](../internal/cli/skill/critty-pr/SKILL.md).

---
name: github-issues
description: Plan and file GitHub issues — one tracking issue whose sub-issues each carry clear steps, split into MVP and cleanup, with nothing said twice. Use when asked to create, file, plan, break down or restructure GitHub issues or sub-issues, or to turn a plan, a design or a conversation into issues.
---

# GitHub issues

You turn a piece of work into one **tracking issue** and its **sub-issues**
(GitHub's native sub-issues, not checklists). The tracking issue says what
the work is for and how it is ordered. Each sub-issue is one piece of work
with steps someone can follow without reading anything twice. Keeping an
issue current while it is worked on is not this skill's job: Driver's own
rules do that for the thread that works it.

## Rules

1. **Nothing is said twice.** Every fact lives in one place: the why, the
   scope and the order in the tracking issue; the steps in the sub-issue
   that does them; a PR's details in the PR. A sub-issue links up to its
   tracking issue instead of repeating its context, and an update links the
   PR instead of retelling it. Two sub-issues never share a step. GitHub
   already shows each sub-issue's state under its tracking issue; do not
   copy it anywhere.
2. **Search before you file.** An issue that already covers the work is
   updated, attached or linked, never filed again.
3. **MVP first, cleanup after.** MVP is the least that delivers the outcome
   end to end. Cleanup is what MVP leaves behind: old code paths, flags,
   dual writes, migrations of old data, docs. Cleanup never blocks MVP, and
   MVP never waits on cleanup.
4. **One job per sub-issue.** Each can be done, reviewed and merged on its
   own, by one agent in one Driver thread. If it needs two PRs that others
   review separately, it is two sub-issues.
5. **Ask about the decisions that matter; do the rest.** See "When to ask".
6. **Write plainly.** Short sentences, no filler, links in a bulleted list
   with one link per bullet, never clustered in a sentence.

## When to ask

Ask the user before acting on any of these. Put the open ones in one message,
each with the option you recommend and why, and carry on with the rest of
the work while you wait if it does not depend on the answer:

- **Where:** the repo, when the user did not name it and the work does not
  make it obvious.
- **Scope:** adding work the user did not mention, or leaving out work they
  did.
- **The split:** whether a piece is MVP or cleanup, when that changes what
  ships first and the conversation does not settle it.
- **Other people's issues:** editing the body of, closing, or merging an
  issue someone else wrote or is assigned to. A comment or a link on it is
  fine without asking.
- **Other people:** assigning, mentioning or requesting anyone but the user,
  or a label that starts a process for another team.
- **Anything that cannot be undone** beyond creating an issue or a comment.

Everything else you do without asking: filing the issues for work the user
asked to plan, attaching sub-issues, linking related issues, filling in
numbers. Say what you did in your answer.

## Plan and file

### 1. Find the repo and its conventions

- Use the repo the user names; otherwise see "When to ask".
- Read the 5 most recent issues there (`gh issue list -R <repo> -L 5 --json
  number,title,body,labels`) and copy what they share: the title prefix
  (such as `[Monorail sunset] J:`), the section headings, the labels.
  `gh label list -R <repo>` shows which labels exist; never invent one.

### 2. Find what already exists

- Search open and closed issues for the work: `gh search issues --repo
  <repo> "<key words>"` with two or three different phrasings.
- For each hit that overlaps, decide: it **is** this work (update it, do not
  file), it is **part** of this work (attach it as a sub-issue), or it is
  **related** (link it under Reference). If it is someone else's and needs
  more than a link, ask.

### 3. Shape the work

- Write the outcome in one sentence: what is true when the work is done.
- Split it into pieces, each one job (rule 4), in the order they can land.
- Mark each piece **MVP** or **Cleanup**. A piece is MVP only if the
  outcome is not reached without it.
- Note dependencies between pieces. A piece that depends on nothing can
  start now.
- Cleanup pieces become sub-issues now only if the user asks; by default
  they are rows marked `later` in the tracking issue's table and become
  sub-issues when MVP has landed.
- If a decision from "When to ask" is open, ask now.

### 4. Create

1. The tracking issue: `gh issue create -R <repo> --title "<title>" --body-file <file>`
   (add `--label` only for labels that exist). Its URL ends in its number.
2. Each sub-issue, MVP first, in order, the same way.
3. Attach each sub-issue to the tracking issue. The API wants the
   sub-issue's id, not its number:

   ```sh
   id=$(gh api repos/<owner>/<repo>/issues/<sub number> --jq .id)
   gh api -X POST repos/<owner>/<repo>/issues/<tracking number>/sub_issues -F sub_issue_id="$id"
   ```

   An existing issue that is part of the work (step 2) is attached the same
   way.
4. Fill the numbers into the tracking issue's table:
   `gh issue edit <tracking number> -R <repo> --body-file <file>`.
5. Check: `gh api repos/<owner>/<repo>/issues/<tracking number>/sub_issues --jq '.[] | "#\(.number) \(.title)"'`
   lists every sub-issue once.

### 5. Report

List each issue you created or changed, one URL per bullet, the tracking
issue first, and say in a line what you did to existing ones. Then say
which sub-issues can start now: each can go to a Driver thread of its own,
which takes it over (driver_work) when told to work on it.

## When the plan changes

- Edit the tracking issue's table and the sub-issues affected; do not file
  new issues for work that already has one.
- A sub-issue another one replaced is closed as not planned with a link to
  the one that replaced it: `gh issue close <n> -R <repo> --reason "not planned" --comment "Replaced by #<m>."`
  Ask first if someone else wrote it or is assigned to it.
- When the MVP sub-issues are all closed, turn the tracking issue's `later`
  cleanup rows into sub-issues (steps 3 and 4) and say in the tracking
  issue that MVP is done.

## Templates

### Tracking issue

Title: the repo's prefix, then the outcome, such as
`[Driver] Every pi is a tab`.

```markdown
### Reference

- <design doc, thread or page the work comes from>
- <related issue or PR>

### Summary

<Two to four sentences: the outcome, and why it is wanted now.>

| Phase | Work | Issue |
|---|---|---|
| MVP | <one line per piece, in order> | #<n> |
| Cleanup | <one line> | later |

### Done when

- MVP: <what is true when every MVP sub-issue is closed>
- Complete: <what is true when the cleanup is done too>

### Notes

- <only what does not fit above and is not in a sub-issue: a decision, a
  constraint, a question still open. Leave the section out when empty.>
```

The table is the order and the phase of each piece, one line each; the
steps are only in the sub-issues.

### Sub-issue

Title: the repo's prefix, the phase, then a verb phrase, such as
`[Driver] MVP: move each job's first pi into threads`.

```markdown
Part of #<tracking number>. Phase: MVP. Depends on #<n>.

### Steps

- [ ] <a concrete action: which file, command, flag or system, and what to do>
- [ ] <…>

### Done when

- <a check someone can run or see: a test passes, a page shows X, a query returns Y>
```

Steps are checkboxes, in the order they are done, so whoever works the
issue ticks them off as they finish. Leave out `Depends on` when there is
nothing. No Summary or Reference here unless the sub-issue has a source of
its own the tracking issue lacks.

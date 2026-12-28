# 0040: A record says what is true now

*   **Status:** Accepted
*   **Date:** 2026-12-28
*   **Issue:** [#947](https://github.com/LeonBerner/tsune/issues/947)

## Context

The rule of this folder was that nobody edits an old record. A later record superseded or amended it, and a
reader had to put the two together.

That rule fits a project whose readers need the history of a decision. The readers here are mostly people and
agents who are about to change the code. They open one record and follow it. On 2026-12-28, 16 of the 39
records were partly wrong. They named tables, commands and modules that the code no longer had, or that it
never had. Four pull requests had already corrected old records against the rule, because a wrong record did
more harm than an edited one.

Tsune has no users yet ([ADR 0002](0002-no-backward-compatibility.md)), so its design still changes often.

## Decision

- **A record says what is true now.** When a change makes a sentence of a record wrong, the same pull request
  corrects the sentence.
- **The reasons stay.** A record is there for the reason of a decision and for the options that lost. An edit
  keeps both, as long as they are true. If a reason no longer holds, the record says what holds now.
- **A new decision gets a new record.** An edit describes a decision that somebody made. It never makes one.
  If the new decision changes a part of an older record, the same pull request corrects that part.
- **A record whose decision ended is deleted.** First move each reason, each option that lost and each
  rule that still holds to the record that replaces it. Then correct each link to the deleted record.
- **A number is never used again.** A new record takes the number after the highest one that ever existed. The
  gaps in the list are the deleted records.
- **Git has the history.** `git log --follow` shows how a record changed. This lists the deleted ones:
  `git log --diff-filter=D --name-only --format= -- docs/adr`.
- **A record says what the code does not do yet.** If a part of a decision is not built, the record says so in
  plain words.

This also ends a rule of [ADR 0039](0039-the-product-is-tsune.md): records 0001 to 0038 no longer keep the old
name.

## Alternatives

- **Keep the old rule.** Each record is then a true picture of its day. But a reader must know which later
  records changed it, and an agent that reads only one record follows a rule that ended.
- **Mark the wrong parts and leave the text.** The reader still reads the wrong text, and must work out what
  replaces it.
- **Keep the records that ended, with a mark.** The mark is easy to miss in a search that shows only one line
  of the text.

## Consequences

- A record is not proof of what somebody thought on its date. The date says when the decision was made, and
  git says what the text was.
- A reviewer must look at an edit of a record as at code. An edit can lose a reason without a trace in the
  text.
- A change of the code can now need an edit of a record, and no test finds a record that is wrong.

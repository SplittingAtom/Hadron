# User acceptance on lane gates

A lane's gate can carry a list of things for a person to try in the running application. The agent writes
the list before it submits the gate. People mark each item while they test, and the gate can be approved
only when every item has passed or been skipped with a reason.

**Read first:** section 2 (what was agreed) and section 3 (the rules).

## 1. What exists today

| Fact | Source |
|---|---|
| A lane ends at a gate: `open`, `submitted`, `approved` or `rejected`. Approving closes the lane; rejecting needs notes and returns the lane to active. | `migrations/017`, `internal/service/gate.go` |
| A gate has checklist items of the kinds `check`, `decision` and `deploy_step`. The agent resolves them, and a gate with an open item cannot be submitted. | `internal/models/gate.go` |
| Items do not change once the gate is submitted. So the person who decides has nothing to mark while testing. | `GateService.UpdateItem` |
| Deciding takes an owner key or a signed-in Project Admin. No MCP tool decides a gate. | `internal/api/access.go`; MCP server spec, decision 2 |
| An agent can withdraw a submitted gate, which takes its round back by one. | `GateService.Withdraw`; `gates_submission_check` |

The existing checklist says the agent's work is done. User acceptance says a person tried it. They stay two
lists.

## 2. What was agreed

By the owner, 2026-12-29.

| # | Decision |
|---|---|
| 1 | It is for **lane gates**. Ordinary tickets titled "Gate: ..." do not get it. |
| 2 | Items are marked by a signed-in **Contributor or Project Admin**, or with an owner key. Agents never mark them. Who may approve does not change. |
| 3 | An item that cannot be tested can be **skipped with a reason**, by a Project Admin or with an owner key. It then counts as done. |
| 4 | After a rejection, marks **start fresh**. The last result and note are shown beside each item. |
| 5 | The list is **optional**. Agents are told to write one when a lane changes something people can see. |

## 3. Rules

**The list**

- An item has what to do (`step`, required), what should happen (`expect`, required), an optional `url`
  (http or https only) and an optional source ticket. Items keep the order they were added in.
- Agents add, change and remove items while the gate is `open` or `rejected`. Once it is submitted or
  approved, the list does not change.
- Removing an item keeps its old results in the lane's log.
- A gate without items is submitted and decided as today.

**Marks**

- A mark is `passed`, `failed` or `skipped`, with who made it and when. `failed` and `skipped` need a note.
- Marks are made only while the gate is `submitted`. A mark can be changed or cleared until the decision.
- An agent key is refused with 403, whatever the request says about who is asking. So is a request with
  neither a session nor a key.
- A mark belongs to one submission. Submissions are counted by a number that only goes up, apart from
  `round`, so a withdrawn submission keeps its marks and they are not taken for marks of the next one.
- A mark names the submission it is for. If the gate was withdrawn or submitted again meanwhile, it is
  refused with 409, so nobody's result lands on a version they did not test.

**The decision**

- Approving is refused with 409 `ACCEPTANCE_INCOMPLETE` while an item is unmarked or failed. The answer
  lists those items. It is checked in the transaction of the decision.
- Rejecting is always possible and still needs notes.
- The decision's entry in the lane log has the counts, the failed items with their notes, and the skipped
  items with their reasons.

## 4. Data

One additive, reversible migration.

| Table | Change |
|---|---|
| `gates` | `submission` integer, 0 before the first and one more on each submission. Existing gates get their `round`. |
| `gate_acceptance_items` | `id`, `gate_id`, `seq`, `step`, `expect`, `url`, `source_ticket_id`, `created_by`, times |
| `gate_acceptance_marks` | `item_id`, `submission`, `result`, `note`, `marked_by`, `marked_at`; one per item and submission |

Both tables go in the project export, and an older export is brought past the migration.

## 5. REST

| Call | Who |
|---|---|
| `POST /gates/{id}/acceptance` adds an item | As gate items today |
| `PATCH`, `DELETE /gate-acceptance/{id}` change or remove one | As gate items today |
| `PUT /gate-acceptance/{id}/mark` with `submission`, `result`, `note` | Contributor, Project Admin or owner key; `skipped` takes Project Admin or owner key |
| `DELETE /gate-acceptance/{id}/mark` clears this submission's mark | As marking |

A gate's answer gains `submission` and `acceptance`: the counts, and each item with its mark and its latest
earlier one. Existing fields and `open_items` keep their meaning. The CLI's `hadron gate` can add items and
show the list. It does not mark.

## 6. The gate page

- A **User acceptance** section above the agent's checklist: step, expected result, a link that opens in a
  new tab, and **Pass**, **Fail** and **Skip** on each item. It must work on a phone, since people test there.
- A mark saves at once and shows who made it. Fail and Skip ask for the note first.
- Progress in words, for example "5 of 7 passed".
- **Approve** is disabled until the list is complete, and says what is missing. The approval dialog lists
  the skipped items with their reasons.
- **Reject** starts with the failed items and their notes in the comment, which can be edited.
- After a rejection, each item shows its last result and note.
- Somebody who cannot mark sees the list without controls. Without sign-in, marking asks for the owner
  key, as deciding does now.

## 7. Agents

- `hadron_gate` gains one argument to add items and one to remove them, on a gate that is not submitted. No new
  tool. It cannot mark.
- Reading a gate shows each item's result and note, so an agent sees after a rejection what failed.
- The coordinator instructions and the onboarding guide say: write the list when the lane changes something
  people can see; one action and one visible result per item; words a person who did not build it can
  follow; no passwords or keys in an item.
- The MCP server's spec is changed first. Its token targets stay as they are. If the new arguments do not
  fit, the work stops and the owner decides.

## 8. Not included

- A project setting that makes a list compulsory.
- Screenshots or files on a mark.
- Creating tickets from failed items.
- Notifying people that a gate is waiting.

## 9. Acceptance criteria

| # | Criterion |
|---|---|
| ac-1 | An agent adds items over MCP and REST before submission, and is refused afterwards |
| ac-2 | A signed-in Contributor and an owner key can mark; a Viewer, an agent key and an unsigned request cannot |
| ac-3 | Approving with an unmarked or failed item is refused by the server, also when two requests race |
| ac-4 | Skipping needs a reason and a Project Admin or owner key, and shows in the approval |
| ac-5 | After a rejection or a withdrawal, the next submission starts unmarked and shows the last results |
| ac-6 | A gate without a list behaves as before, and existing gates are unchanged |
| ac-7 | Export and import keep the list and its marks |
| ac-8 | Every MCP token target is still met |
| ac-9 | A real lane is accepted with a list, tested by a person in the running application |

## 10. Build order

1. Data, rules, REST and CLI.
2. The gate page, and the MCP tool with its instructions. These two can run at the same time.
3. Release, deploy, and one real lane accepted by a person.

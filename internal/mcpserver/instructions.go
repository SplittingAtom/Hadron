package mcpserver

import "github.com/splittingatom/hadron/internal/models"

// instructions is the workflow guidance a client gets once, from
// server/discover or from the handshake of an older revision. What applies to
// every tool is said here and not repeated in each tool's description.
const instructions = `Hadron tracks this project's work. The API key fixes the project.

Start with hadron_brief. hadron_take claims a task and returns what you need to do it; do not start on one you have not taken.
Results are short. What ends with a cursor goes on with the same call and that cursor, and hadron_read gives any record, or one part of it, by its reference.
While you work, hadron_report what happens: progress, criteria, cost, being blocked. hadron_complete with a summary and evidence finishes the task: before its merge, which can close it.
A choice that is the owner's to make is a hadron_decision; go on with something else until it is answered.
Learned something the next session needs? hadron_remember.`

// readingOnly is what a key that only reads is told instead.
const readingOnly = `Hadron tracks this project's work. The API key fixes the project, and may only read it.

Start with hadron_brief; with a lane it says where that lane stands. hadron_find searches and lists tasks, specs, lanes, decisions and notes. hadron_read gives any record, or one part of it, by its reference.
Results are short. What ends with a cursor goes on with the same call and that cursor.
You cannot claim, change or file anything: tell the person you work for what should change.`

// planning is what a key that files and shapes work is told as well.
const planning = `

You also shape work. hadron_file searches for a match itself; give a task criteria, or its result cannot be verified. hadron_update closes tasks once merged. hadron_spec writes specs; approving one is a person's decision: ask, and name them.`

// leading is what a key that runs lanes is told as well.
const leading = `

You also run lanes: work in waves, done by sub-agents. hadron_brief with a lane resumes it. hadron_lane plans one with all its waves in one call and, with status active, starts it. For each wave: hadron_wave to active, hadron_run for every sub-agent you start and when it ends, hadron_wave to merged once its tasks are, then its deploy, then closed.
Say with hadron_lane what is next before you stop. The lane ends at its gate: hadron_gate opens it, works its checklist and submits it. The owner decides it.
When the lane changes something people can see, give the gate a try list before you submit it. Each item is one action and the one result they should see, in words somebody who did not build it can follow, with a url where there is one. Never put a password or key in it. People mark the items; after a rejection hadron_read of the gate shows what failed and why.`

// instructionsFor are the instructions of the keys that carry set.
func instructionsFor(set models.ToolSet) string {
	if !set.Has(core) {
		return readingOnly
	}
	text := instructions
	if set.Has(planner) {
		text += planning
	}
	if set.Has(coordinator) {
		text += leading
	}
	return text
}

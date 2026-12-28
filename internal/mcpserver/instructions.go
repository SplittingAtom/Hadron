package mcpserver

// instructions is the workflow guidance a client gets once, from
// server/discover or from the handshake of an older revision. What applies to
// every tool is said here and not repeated in each tool's description.
const instructions = `Hadron tracks this project's work. The API key fixes the project.

Start with hadron_brief. hadron_take claims a task and returns what you need to do it; do not start on one you have not taken.
Results are short. What ends with a cursor goes on with the same call and that cursor, and hadron_read gives any record, or one part of it, by its reference.
While you work, hadron_report what happens: progress, criteria, cost, being blocked. hadron_complete with a summary and evidence finishes the task.
A choice that is the owner's to make is a hadron_decision; go on with something else until it is answered.
Learned something the next session needs? hadron_remember.`

package models

import (
	"time"

	"github.com/google/uuid"
)

// ProjectMemory is a durable insight, decision, or convention recorded for a
// project so agents can carry it between sessions. In a project with
// coordinator's notes it is a note, and carries NoteFields; in any other those
// are left out.
type ProjectMemory struct {
	ID        uuid.UUID `json:"id"`
	ProjectID uuid.UUID `json:"project_id"`
	Body      string    `json:"body"`
	Author    string    `json:"author,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	// AuthorID is the person behind Author, when one is known.
	AuthorID    *uuid.UUID `json:"-"`
	*NoteFields `openapi:"optional"`
}

// NoteFields is what a memory has in a project with coordinator's notes.
type NoteFields struct {
	DisplayID string     `json:"display_id" doc:"The note's reference, such as HDN-N12."`
	Title     string     `json:"title"`
	Type      NoteType   `json:"type"`
	Status    NoteStatus `json:"status"`
	Pinned    bool       `json:"pinned"`
	ReviewOn  string     `json:"review_on,omitempty" doc:"The date (2026-01-31) after which the note may be out of date."`
	OutOfDate bool       `json:"out_of_date" doc:"Whether review_on has passed, by the date in UTC now."`
	Version   int        `json:"version" doc:"Counts the note's changes, from 1. An edit names the version it started from."`
	UpdatedBy string     `json:"updated_by,omitempty"`
	UpdatedAt time.Time  `json:"updated_at"`
	// RemovalReason is set on a removed note, when one was given.
	RemovalReason NoteRemovalReason `json:"removal_reason,omitempty"`
}

// The bounds of a note.
const (
	MaxNoteTitle   = 120 // characters
	MaxPinnedNotes = 10  // of a project
	// PlanReviewDays is how long after its creation a plan is due for review,
	// when it is given no date.
	PlanReviewDays = 14
)

// NoteDate is how a review date is written.
const NoteDate = time.DateOnly

// NoteType is what a note tells.
type NoteType string

const (
	NoteFact       NoteType = "fact"
	NoteDefinition NoteType = "definition"
	NoteConvention NoteType = "convention"
	NoteHowto      NoteType = "howto"
	NoteWarning    NoteType = "warning"
	NotePlan       NoteType = "plan"
)

func (NoteType) EnumName() string { return "note type" }
func (NoteType) EnumValues() []string {
	return enumStrings([]NoteType{NoteFact, NoteDefinition, NoteConvention, NoteHowto, NoteWarning, NotePlan})
}

// NoteStatus says whether a coordinator or a person has looked at a note.
type NoteStatus string

const (
	NoteUnreviewed NoteStatus = "unreviewed"
	NoteAccepted   NoteStatus = "accepted"
	NoteRemoved    NoteStatus = "removed"
)

func (NoteStatus) EnumName() string { return "note status" }
func (NoteStatus) EnumValues() []string {
	return enumStrings([]NoteStatus{NoteUnreviewed, NoteAccepted, NoteRemoved})
}

// NoteRemovalReason is why a note was removed.
type NoteRemovalReason string

func (NoteRemovalReason) EnumName() string { return "removal reason" }
func (NoteRemovalReason) EnumValues() []string {
	return []string{"wrong", "out_of_date", "duplicate", "other"}
}

// NoteChange is what made a version of a note.
type NoteChange string

const (
	NoteChangeCreated  NoteChange = "created"
	NoteChangeEdited   NoteChange = "edited"
	NoteChangeAccepted NoteChange = "accepted"
	NoteChangePinned   NoteChange = "pinned"
	NoteChangeUnpinned NoteChange = "unpinned"
	NoteChangeRemoved  NoteChange = "removed"
	NoteChangeRestored NoteChange = "restored"
)

func (NoteChange) EnumName() string { return "note change" }
func (NoteChange) EnumValues() []string {
	return enumStrings([]NoteChange{NoteChangeCreated, NoteChangeEdited, NoteChangeAccepted, NoteChangePinned,
		NoteChangeUnpinned, NoteChangeRemoved, NoteChangeRestored})
}

// NoteVersion is a note as one change left it, with who made that change.
type NoteVersion struct {
	Version       int               `json:"version"`
	Change        NoteChange        `json:"change" doc:"What made this version."`
	ChangedBy     string            `json:"changed_by,omitempty"`
	ChangedAt     time.Time         `json:"changed_at"`
	AsCoordinator bool              `json:"as_coordinator" doc:"Whether who made the change said they were the coordinator. It is what they said, not a proof."`
	Title         string            `json:"title"`
	Body          string            `json:"body"`
	Type          NoteType          `json:"type"`
	Status        NoteStatus        `json:"status"`
	Pinned        bool              `json:"pinned"`
	ReviewOn      string            `json:"review_on,omitempty"`
	RemovalReason NoteRemovalReason `json:"removal_reason,omitempty"`
}

// NoteCounts is how many notes a project has of each kind. OutOfDate and Pinned
// count notes that Unreviewed or Accepted count too.
type NoteCounts struct {
	Unreviewed int `json:"unreviewed"`
	Accepted   int `json:"accepted"`
	Removed    int `json:"removed"`
	Pinned     int `json:"pinned"`
	OutOfDate  int `json:"out_of_date" doc:"Notes past their review date. Removed ones are not counted."`
}

// NoteFilter selects memories. Removed ones are left out unless Status asks for
// them.
type NoteFilter struct {
	Status    NoteStatus
	OutOfDate *bool
	// Pinned selects only pinned notes.
	Pinned bool
	// Words must all be in the text or, with InTitle, in it and the title
	// together.
	Words   []string
	InTitle bool
}

// CreateMemoryRequest stores a memory. The fields after author are for a
// project with coordinator's notes, and refused in any other.
type CreateMemoryRequest struct {
	Body     string   `json:"body" openapi:"required"`
	Author   string   `json:"author,omitempty" max:"255"`
	Title    string   `json:"title,omitempty" doc:"At most 120 characters. The first line of the text when left out. Like type and review_on it takes coordinator's notes."`
	Type     NoteType `json:"type,omitempty" doc:"fact when left out."`
	ReviewOn string   `json:"review_on,omitempty" doc:"The date (2026-01-31) after which the note may be out of date. A plan gets one 14 days from its creation when left out."`
}

// UpdateMemoryRequest changes the fields it has.
type UpdateMemoryRequest struct {
	Version       int       `json:"version" openapi:"required" doc:"The version the edit started from. When the note has another by now the answer is 409 NOTE_CHANGED."`
	Title         *string   `json:"title,omitempty" doc:"An empty one is taken from the first line of the text."`
	Body          *string   `json:"body,omitempty"`
	Type          *NoteType `json:"type,omitempty"`
	ReviewOn      *string   `json:"review_on,omitempty" doc:"A date (2026-01-31), or empty for none. A plan always has one: 14 days from its creation unless another is given."`
	AgentID       string    `json:"agent_id,omitempty" max:"255" doc:"Who makes the change. The key's agent label or name when left out."`
	AsCoordinator bool      `json:"as_coordinator,omitempty" doc:"Says that the caller coordinates the project's agents. An agent needs it for anything but editing its own unreviewed note."`
}

// NoteActionRequest accepts, pins, unpins or restores a note.
type NoteActionRequest struct {
	AgentID       string `json:"agent_id,omitempty" max:"255" doc:"Who makes the change. The key's agent label or name when left out."`
	AsCoordinator bool   `json:"as_coordinator,omitempty" doc:"Says that the caller coordinates the project's agents. An API key needs it here; a person in the web UI does not."`
	Version       *int   `json:"version,omitempty" doc:"The version the caller read. When given and no longer the note's, the answer is 409 NOTE_CHANGED."`
}

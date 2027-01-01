package models

import (
	"time"

	"github.com/google/uuid"
)

type SpecStatus string

const (
	SpecStatusDraft      SpecStatus = "draft"
	SpecStatusReview     SpecStatus = "review"
	SpecStatusApproved   SpecStatus = "approved"
	SpecStatusInProgress SpecStatus = "in_progress"
	SpecStatusComplete   SpecStatus = "complete"
)

var ValidSpecTransitions = map[SpecStatus][]SpecStatus{
	SpecStatusDraft:      {SpecStatusReview},
	SpecStatusReview:     {SpecStatusDraft, SpecStatusApproved},
	SpecStatusApproved:   {SpecStatusInProgress},
	SpecStatusInProgress: {SpecStatusComplete},
}

type Spec struct {
	ID uuid.UUID `json:"id"`
	// DisplayID is the spec's short reference, HDN-S3. It is accepted
	// wherever the UUID is.
	DisplayID          string                `json:"display_id"`
	ProjectID          uuid.UUID             `json:"project_id"`
	SubProjectID       *uuid.UUID            `json:"sub_project_id,omitempty"`
	Title              string                `json:"title"`
	Description        string                `json:"description"`
	Goals              []string              `json:"goals"`
	Architecture       *string               `json:"architecture,omitempty"`
	Constraints        []string              `json:"constraints,omitempty"`
	AcceptanceCriteria []AcceptanceCriterion `json:"acceptance_criteria"`
	Status             SpecStatus            `json:"status"`
	Author             string                `json:"author"`
	Reviewers          []string              `json:"reviewers,omitempty"`
	ApprovedBy         *string               `json:"approved_by,omitempty"`
	ApprovedAt         *time.Time            `json:"approved_at,omitempty"`
	CreatedAt          time.Time             `json:"created_at"`
	UpdatedAt          time.Time             `json:"updated_at"`
	// DeletedAt is set when the spec has been deleted. A deleted spec is left
	// out of lists and can still be read by id.
	DeletedAt *time.Time `json:"deleted_at,omitempty"`
	DeletedBy *string    `json:"deleted_by,omitempty"`
}

type CreateSpecRequest struct {
	SubProjectID       *uuid.UUID            `json:"sub_project_id,omitempty"`
	Title              string                `json:"title" max:"500" openapi:"required"`
	Description        string                `json:"description" openapi:"required"`
	Goals              []string              `json:"goals,omitempty"`
	Architecture       string                `json:"architecture,omitempty"`
	Constraints        []string              `json:"constraints,omitempty"`
	AcceptanceCriteria []AcceptanceCriterion `json:"acceptance_criteria,omitempty"`
	Author             string                `json:"author" max:"255" openapi:"required"`
	Reviewers          []string              `json:"reviewers,omitempty"`
}

type UpdateSpecRequest struct {
	Title              *string               `json:"title,omitempty" max:"500"`
	Description        *string               `json:"description,omitempty"`
	Goals              []string              `json:"goals,omitempty"`
	Architecture       *string               `json:"architecture,omitempty"`
	Constraints        []string              `json:"constraints,omitempty"`
	AcceptanceCriteria []AcceptanceCriterion `json:"acceptance_criteria,omitempty"`
	Reviewers          []string              `json:"reviewers,omitempty"`
}

type TransitionSpecRequest struct {
	Status     SpecStatus `json:"status" openapi:"required"`
	ApprovedBy string     `json:"approved_by,omitempty" max:"255"`
}

type SpecFilter struct {
	// Words must each be in the reference, title or description.
	Words        []string
	Status       *SpecStatus
	Statuses     []SpecStatus // any of these; empty for all
	SubProjectID *uuid.UUID
}

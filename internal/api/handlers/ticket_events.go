package handlers

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

// TicketEventHandler serves a ticket's milestone events.
type TicketEventHandler struct {
	svc     *service.TicketEventService
	tickets *service.TicketService
}

func NewTicketEventHandler(svc *service.TicketEventService, tickets *service.TicketService) *TicketEventHandler {
	return &TicketEventHandler{svc: svc, tickets: tickets}
}

// ticket finds the project and the ticket a request names, by UUID or
// display id. When it cannot, it answers and returns false.
func (h *TicketEventHandler) ticket(w http.ResponseWriter, r *http.Request) (*models.Project, uuid.UUID, bool) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return nil, uuid.Nil, false
	}
	raw := chi.URLParam(r, "ticketID")
	id, err := uuid.Parse(raw)
	if err != nil {
		id, err = h.tickets.ResolveDisplayID(r.Context(), project.ID, strings.ToUpper(raw))
	}
	if err != nil {
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "invalid or unknown ticket ID")
		return nil, uuid.Nil, false
	}
	return project, id, true
}

// Create records a milestone event: 201 for a new one, and 200 with the
// event stored first when the ticket already had the same one.
func (h *TicketEventHandler) Create(w http.ResponseWriter, r *http.Request) {
	project, ticketID, ok := h.ticket(w, r)
	if !ok {
		return
	}

	var req models.CreateTicketEventRequest
	sent, ok := decodeBodyFields(w, r, &req, nil)
	if !ok {
		return
	}
	if req.Type == "" {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST",
			"type: is required; valid values are "+strings.Join(req.Type.EnumValues(), ", "))
		return
	}
	data, err := CheckEventData(req.Type, sent["data"], func(kind models.ShortRefKind, raw string) (uuid.UUID, error) {
		return resolveShortRef(r, kind, raw)
	})
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}
	req.Data = data

	event, created, err := h.svc.RecordAs(r.Context(), project.ID, ticketID, req, requestActor(r, ""))
	if err != nil {
		var invalid *service.InvalidFieldError
		switch {
		case writeDeleted(w, r, err):
		case errors.Is(err, pgx.ErrNoRows):
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "ticket not found")
		case errors.As(err, &invalid):
			writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		default:
			writeInternal(w, r, err, "failed to record the event")
		}
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, r, status, event)
}

// List returns a ticket's events, oldest first.
func (h *TicketEventHandler) List(w http.ResponseWriter, r *http.Request) {
	project, ticketID, ok := h.ticket(w, r)
	if !ok {
		return
	}
	var types []models.EventType
	if t := r.URL.Query().Get("type"); t != "" {
		types = []models.EventType{models.EventType(t)}
	}
	params := parsePagination(r)
	events, total, err := h.svc.List(r.Context(), project.ID, ticketID, types, params)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "ticket not found")
			return
		}
		writeInternal(w, r, err, "failed to read the events")
		return
	}
	writePaginated(w, r, events, total, params)
}

// CheckEventData checks the data of an event against the struct that
// describes its type (models.EventDataTypes) and returns it as it is stored:
// that struct written back as JSON. The refusals are worded like the rest of
// a body's, with the path from the body's root:
//
//	data.pr_number: expected an integer, got a string
//	data.colour: unknown field; accepted fields are pr_number, pr_url, branch
//	data.pr_url: is required for a pr_opened event
//	data.round: expected 1 or more, got 0
//
// resolve looks up a run named by its short reference.
func CheckEventData(eventType models.EventType, raw json.RawMessage, resolve func(models.ShortRefKind, string) (uuid.UUID, error)) (models.EventData, error) {
	shape := reflect.TypeOf(models.EventDataTypes[eventType])
	raw, err := expandRefs(raw, shape, "data.", resolve)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var value any
	// decodeBody has read the body, so what is here is valid JSON or absent.
	_ = dec.Decode(&value)
	object, isObject := value.(map[string]any)
	if !isObject {
		return nil, &fieldError{Field: "data", Message: fmt.Sprintf(
			"is required for a %s event: expected %s", eventType, describeEventData(shape))}
	}
	if err := checkStruct("data", object, shape); err != nil {
		return nil, err
	}

	for i := range shape.NumField() {
		field := shape.Field(i)
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		at := "data." + name
		sent := object[name]
		if text, isText := sent.(string); sent == nil || (isText && strings.TrimSpace(text) == "") {
			if field.Tag.Get("openapi") == "required" {
				return nil, &fieldError{Field: at, Message: fmt.Sprintf("is required for a %s event", eventType)}
			}
			continue
		}
		if number, isNumber := sent.(json.Number); isNumber && field.Tag.Get("min") != "" {
			least, _ := strconv.ParseFloat(field.Tag.Get("min"), 64)
			if got, _ := number.Float64(); got < least {
				return nil, &fieldError{Field: at, Message: fmt.Sprintf("expected %s or more, got %s", field.Tag.Get("min"), number)}
			}
		}
	}

	// Stored as the type's struct writes it, so every stored event of a type
	// has the same fields.
	typed := reflect.New(shape).Interface()
	if err := json.Unmarshal(raw, typed); err != nil {
		return nil, &fieldError{Field: "data", Message: "could not be read as " + describeEventData(shape)}
	}
	encoded, _ := json.Marshal(typed)
	data := models.EventData{}
	_ = json.Unmarshal(encoded, &data)
	return data, nil
}

// describeEventData lists the fields of an event type's data, with a
// question mark on those that may be left out.
func describeEventData(shape reflect.Type) string {
	names := make([]string, shape.NumField())
	for i := range shape.NumField() {
		field := shape.Field(i)
		names[i], _, _ = strings.Cut(field.Tag.Get("json"), ",")
		if field.Tag.Get("openapi") != "required" {
			names[i] += "?"
		}
	}
	return "{" + strings.Join(names, ", ") + "}"
}

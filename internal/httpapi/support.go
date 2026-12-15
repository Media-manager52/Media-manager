package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/postgres/streamingstore"
	"github.com/media-manager/media-manager/internal/stremio"
)

// supportTicketView is one problem report a person sent from Min side.
type supportTicketView struct {
	ID         string                         `json:"id"`
	Viewer     string                         `json:"viewer"`
	Profile    string                         `json:"profile"`
	Title      string                         `json:"title"`
	IMDb       string                         `json:"imdb,omitempty"`
	Kind       string                         `json:"kind,omitempty"`
	Season     int                            `json:"season,omitempty"`
	Episode    int                            `json:"episode,omitempty"`
	Category   string                         `json:"category"`
	Message    string                         `json:"message"`
	Telemetry  map[string]any                 `json:"telemetry"`
	Actions    []streamingstore.SupportAction `json:"actions"`
	Status     string                         `json:"status"`
	Reply      string                         `json:"reply"`
	CreatedAt  time.Time                      `json:"created_at"`
	ResolvedAt *time.Time                     `json:"resolved_at,omitempty"`
}

type resolveSupportInput struct {
	// Reply is shown to the person on Min side (at most 500 characters).
	Reply string `json:"reply"`
}

func supportView(ticket streamingstore.SupportTicket) supportTicketView {
	actions := ticket.Actions
	if actions == nil {
		actions = []streamingstore.SupportAction{}
	}
	return supportTicketView{
		ID: ticket.ID.String(), Viewer: ticket.Viewer, Profile: ticket.Profile, Title: ticket.Title, IMDb: ticket.IMDb, Kind: ticket.Kind,
		Season: ticket.Season, Episode: ticket.Episode, Category: ticket.Category, Message: ticket.Message, Telemetry: ticket.Telemetry,
		Actions: actions, Status: ticket.Status, Reply: ticket.Reply, CreatedAt: ticket.CreatedAt, ResolvedAt: ticket.ResolvedAt,
	}
}

func (s *Server) listSupportTickets(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	if status != "" && status != "open" && status != "resolved" {
		writeError(w, http.StatusBadRequest, "invalid_status", "status must be open, resolved or empty")
		return
	}
	tickets, err := s.store.ListSupportTickets(r.Context(), status, 200)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "support_unavailable", "the reports could not be read")
		return
	}
	views := make([]supportTicketView, 0, len(tickets))
	for _, ticket := range tickets {
		views = append(views, supportView(ticket))
	}
	writeJSON(w, http.StatusOK, dataEnvelope{Data: views})
}

func (s *Server) resolveSupportTicket(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "no report with that id")
		return
	}
	var input resolveSupportInput
	if err := decodeJSON(r, &input, 4<<10); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "request body must be {\"reply\": \"...\"}")
		return
	}
	ticket, err := s.store.ResolveSupportTicket(r.Context(), id, input.Reply, time.Now())
	switch {
	case errors.Is(err, streamingstore.ErrSupportTicketNotFound):
		writeError(w, http.StatusNotFound, "not_found", "no report with that id")
	case errors.Is(err, streamingstore.ErrSupportTicketInvalid):
		writeError(w, http.StatusBadRequest, "invalid_reply", "the reply can be at most 500 characters")
	case err != nil:
		writeError(w, http.StatusInternalServerError, "support_unavailable", "the report could not be saved")
	default:
		writeJSON(w, http.StatusOK, dataEnvelope{Data: supportView(ticket)})
	}
}

// undoSupportAction lifts one automatic step on a report: a title-scoped
// release ban or a title-scoped failed-release marking.
func (s *Server) undoSupportAction(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "no report with that id")
		return
	}
	actionID := strings.TrimSpace(r.PathValue("actionID"))
	ticket, err := s.store.GetSupportTicket(r.Context(), id)
	switch {
	case errors.Is(err, streamingstore.ErrSupportTicketNotFound):
		writeError(w, http.StatusNotFound, "not_found", "no report with that id")
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, "support_unavailable", "the report could not be read")
		return
	}
	index := -1
	for i := range ticket.Actions {
		if ticket.Actions[i].ID == actionID {
			index = i
			break
		}
	}
	if index < 0 {
		writeError(w, http.StatusNotFound, "not_found", "no automatic action with that id")
		return
	}
	action := ticket.Actions[index]
	if action.Status != "undone" {
		switch action.Kind {
		case "ban_release":
			if action.UndoKey == "" {
				writeError(w, http.StatusConflict, "not_undoable", "the automatic step has no saved ban to lift")
				return
			}
			if s.stremio != nil {
				err = s.stremio.UnbanRelease(r.Context(), action.UndoKey)
			} else {
				err = s.store.RemoveReleaseBan(r.Context(), action.UndoKey)
			}
		case "fail_release":
			if action.ScopeKey == "" || action.ReleaseKey == "" {
				writeError(w, http.StatusConflict, "not_undoable", "the automatic step has no saved title to clear")
				return
			}
			if s.stremio != nil {
				err = s.stremio.ClearReleaseFailure(r.Context(), action.ScopeKey, action.ReleaseKey)
			} else {
				err = s.store.RemoveReleaseFailure(r.Context(), action.ScopeKey, action.ReleaseKey)
			}
		default:
			writeError(w, http.StatusConflict, "not_undoable", "this automatic step cannot be undone")
			return
		}
		if err != nil && !errors.Is(err, stremio.ErrBansUnavailable) && !errors.Is(err, stremio.ErrReleaseFailuresUnavailable) {
			writeError(w, http.StatusInternalServerError, "undo_failed", "the automatic step could not be undone")
			return
		}
	}
	updated, err := s.store.MarkSupportActionUndone(r.Context(), id, actionID, time.Now())
	switch {
	case errors.Is(err, streamingstore.ErrSupportTicketNotFound), errors.Is(err, streamingstore.ErrSupportActionNotFound):
		writeError(w, http.StatusNotFound, "not_found", "no automatic action with that id")
	case err != nil:
		writeError(w, http.StatusInternalServerError, "support_unavailable", "the report could not be saved")
	default:
		writeJSON(w, http.StatusOK, dataEnvelope{Data: supportView(updated)})
	}
}

package streamingstore

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
)

// SupportTicket is one problem report from a person's own page.
type SupportTicket struct {
	ID         uuid.UUID
	ViewerID   string
	Viewer     string
	Profile    string
	SessionID  string
	Title      string
	IMDb       string
	Kind       string
	Season     int
	Episode    int
	Category   string
	Message    string
	Telemetry  map[string]any
	Actions    []SupportAction
	Status     string
	Reply      string
	CreatedAt  time.Time
	ResolvedAt *time.Time
}

// SupportAction is one automatic step taken on a report. The owner sees it
// on the report and can undo a ban or failure.
type SupportAction struct {
	ID         string     `json:"id"`
	Kind       string     `json:"kind"`
	Status     string     `json:"status"`
	Release    string     `json:"release,omitempty"`
	ReleaseKey string     `json:"release_key,omitempty"`
	ScopeKey   string     `json:"scope_key,omitempty"`
	ScopeKind  string     `json:"scope_kind,omitempty"`
	ScopeIMDb  string     `json:"scope_imdb,omitempty"`
	ScopeTitle string     `json:"scope_title,omitempty"`
	Detail     string     `json:"detail,omitempty"`
	UndoKey    string     `json:"undo_key,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	UndoneAt   *time.Time `json:"undone_at,omitempty"`
}

// SupportCategories are the problems a person can pick.
var SupportCategories = []string{"danish_audio", "danish_subtitles", "stutters", "wrong_title", "poor_quality", "wrong_language", "wont_start", "other"}

// MaxSupportTicketsPerDay limits reports per person, so a page left open or
// a stuck button cannot flood the owner's list.
const MaxSupportTicketsPerDay = 20

var (
	ErrSupportTicketInvalid  = errors.New("a report needs a title and a known category, and texts of at most 500 characters")
	ErrSupportTicketNotFound = errors.New("no report with that id")
	ErrSupportTicketLimit    = errors.New("too many reports today")
	ErrSupportActionNotFound = errors.New("no automatic action with that id")
)

func validSupportCategory(category string) bool {
	for _, known := range SupportCategories {
		if category == known {
			return true
		}
	}
	return false
}

const supportColumns = `id::text, COALESCE(viewer_id::text,''), viewer, profile, session_id, title, imdb_id, kind, season, episode, category, message, telemetry, actions, status, reply, created_at, resolved_at`

func scanSupportTicket(row pgx.Row) (SupportTicket, error) {
	var ticket SupportTicket
	var id string
	var telemetry, actions []byte
	if err := row.Scan(&id, &ticket.ViewerID, &ticket.Viewer, &ticket.Profile, &ticket.SessionID, &ticket.Title, &ticket.IMDb, &ticket.Kind,
		&ticket.Season, &ticket.Episode, &ticket.Category, &ticket.Message, &telemetry, &actions, &ticket.Status, &ticket.Reply, &ticket.CreatedAt, &ticket.ResolvedAt); err != nil {
		return SupportTicket{}, err
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		return SupportTicket{}, err
	}
	ticket.ID = parsed
	_ = json.Unmarshal(telemetry, &ticket.Telemetry)
	ticket.Actions = []SupportAction{}
	if len(actions) > 0 {
		_ = json.Unmarshal(actions, &ticket.Actions)
	}
	return ticket, nil
}

// CreateSupportTicket stores a new open report.
func (store *Streaming) CreateSupportTicket(ctx context.Context, ticket SupportTicket, now time.Time) (SupportTicket, error) {
	ticket.Title = strings.TrimSpace(ticket.Title)
	ticket.Message = strings.TrimSpace(ticket.Message)
	if ticket.Title == "" || len(ticket.Title) > 300 || !validSupportCategory(ticket.Category) || len([]rune(ticket.Message)) > 500 {
		return SupportTicket{}, ErrSupportTicketInvalid
	}
	ticket.Profile = normalizeHealthProfile(ticket.Profile)
	if now.IsZero() {
		now = time.Now()
	}
	var recent int
	if err := store.Pool.QueryRow(ctx, `SELECT count(*) FROM support_tickets WHERE viewer=$1 AND profile=$2 AND created_at > $3`,
		ticket.Viewer, ticket.Profile, now.Add(-24*time.Hour)).Scan(&recent); err != nil {
		return SupportTicket{}, err
	}
	if recent >= MaxSupportTicketsPerDay {
		return SupportTicket{}, ErrSupportTicketLimit
	}
	if ticket.Telemetry == nil {
		ticket.Telemetry = map[string]any{}
	}
	telemetry, err := json.Marshal(ticket.Telemetry)
	if err != nil {
		return SupportTicket{}, err
	}
	ticket.ID = uuid.NewV7()
	ticket.Actions = []SupportAction{}
	ticket.Status = "open"
	ticket.CreatedAt = now.UTC()
	_, err = store.Pool.Exec(ctx, `INSERT INTO support_tickets (id, viewer_id, viewer, profile, session_id, title, imdb_id, kind, season, episode, category, message, telemetry, status, created_at)
		VALUES ($1, NULLIF($2,'')::uuid, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, 'open', $14)`,
		ticket.ID.String(), ticket.ViewerID, ticket.Viewer, ticket.Profile, ticket.SessionID, ticket.Title, ticket.IMDb, ticket.Kind,
		ticket.Season, ticket.Episode, ticket.Category, ticket.Message, telemetry, ticket.CreatedAt)
	return ticket, err
}

// GetSupportTicket returns one report by id.
func (store *Streaming) GetSupportTicket(ctx context.Context, id uuid.UUID) (SupportTicket, error) {
	ticket, err := scanSupportTicket(store.Pool.QueryRow(ctx, `SELECT `+supportColumns+` FROM support_tickets WHERE id=$1`, id.String()))
	if errors.Is(err, pgx.ErrNoRows) {
		return SupportTicket{}, ErrSupportTicketNotFound
	}
	return ticket, err
}

// AddSupportAction appends an automatic action to a report and, when the
// report has no reply yet, stores the plain-Danish message the person sees.
func (store *Streaming) AddSupportAction(ctx context.Context, id uuid.UUID, action SupportAction, reply string, now time.Time) (SupportTicket, error) {
	action.ID = strings.TrimSpace(action.ID)
	if action.ID == "" {
		action.ID = uuid.NewV7().String()
	}
	action.Kind, action.Status = strings.TrimSpace(action.Kind), strings.TrimSpace(action.Status)
	if action.Status == "" {
		action.Status = "applied"
	}
	action.Detail = strings.TrimSpace(action.Detail)
	reply = strings.TrimSpace(reply)
	if action.Kind == "" || len(action.Kind) > 80 || len(action.Status) > 40 || len(action.Release) > 500 || len(action.ReleaseKey) > 600 ||
		len(action.ScopeKey) > 200 || len(action.ScopeKind) > 50 || len(action.ScopeIMDb) > 100 || len(action.ScopeTitle) > 300 ||
		len([]rune(action.Detail)) > 500 || len(action.UndoKey) > 600 || len([]rune(reply)) > 500 {
		return SupportTicket{}, ErrSupportTicketInvalid
	}
	if now.IsZero() {
		now = time.Now()
	}
	action.CreatedAt = now.UTC()
	raw, err := json.Marshal(action)
	if err != nil {
		return SupportTicket{}, err
	}
	ticket, err := scanSupportTicket(store.Pool.QueryRow(ctx, `UPDATE support_tickets
		SET actions = actions || jsonb_build_array($2::jsonb), reply = CASE WHEN reply = '' THEN $3 ELSE reply END
		WHERE id=$1 RETURNING `+supportColumns, id.String(), raw, reply))
	if errors.Is(err, pgx.ErrNoRows) {
		return SupportTicket{}, ErrSupportTicketNotFound
	}
	return ticket, err
}

// MarkSupportActionUndone records that the owner lifted one automatic step.
// Marking it again is a no-op.
func (store *Streaming) MarkSupportActionUndone(ctx context.Context, id uuid.UUID, actionID string, now time.Time) (SupportTicket, error) {
	actionID = strings.TrimSpace(actionID)
	if now.IsZero() {
		now = time.Now()
	}
	tx, err := store.Pool.Begin(ctx)
	if err != nil {
		return SupportTicket{}, err
	}
	defer tx.Rollback(ctx)
	ticket, err := scanSupportTicket(tx.QueryRow(ctx, `SELECT `+supportColumns+` FROM support_tickets WHERE id=$1 FOR UPDATE`, id.String()))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return SupportTicket{}, ErrSupportTicketNotFound
		}
		return SupportTicket{}, err
	}
	found := false
	changed := false
	for i := range ticket.Actions {
		if ticket.Actions[i].ID != actionID {
			continue
		}
		found = true
		if ticket.Actions[i].Status != "undone" {
			at := now.UTC()
			ticket.Actions[i].Status = "undone"
			ticket.Actions[i].UndoneAt = &at
			changed = true
		}
		break
	}
	if !found {
		return SupportTicket{}, ErrSupportActionNotFound
	}
	if changed {
		raw, err := json.Marshal(ticket.Actions)
		if err != nil {
			return SupportTicket{}, err
		}
		if _, err := tx.Exec(ctx, `UPDATE support_tickets SET actions=$2 WHERE id=$1`, id.String(), raw); err != nil {
			return SupportTicket{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return SupportTicket{}, err
	}
	return ticket, nil
}

// ListSupportTickets returns reports newest first; status "" lists all.
func (store *Streaming) ListSupportTickets(ctx context.Context, status string, limit int) ([]SupportTicket, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := store.Pool.Query(ctx, `SELECT `+supportColumns+` FROM support_tickets WHERE ($1 = '' OR status = $1) ORDER BY created_at DESC LIMIT $2`, status, limit)
	if err != nil {
		return nil, err
	}
	return collectSupportTickets(rows)
}

// ListViewerSupportTickets returns one person's own reports, newest first.
func (store *Streaming) ListViewerSupportTickets(ctx context.Context, viewerID, viewer, profile string, limit int) ([]SupportTicket, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := store.Pool.Query(ctx, `SELECT `+supportColumns+` FROM support_tickets
		WHERE CASE WHEN $1 <> '' THEN viewer_id = NULLIF($1,'')::uuid ELSE viewer_id IS NULL AND lower(viewer) = lower($2) AND profile = $3 END
		ORDER BY created_at DESC LIMIT $4`, viewerID, viewer, normalizeHealthProfile(profile), limit)
	if err != nil {
		return nil, err
	}
	return collectSupportTickets(rows)
}

func collectSupportTickets(rows pgx.Rows) ([]SupportTicket, error) {
	defer rows.Close()
	tickets := []SupportTicket{}
	for rows.Next() {
		ticket, err := scanSupportTicket(rows)
		if err != nil {
			return nil, err
		}
		tickets = append(tickets, ticket)
	}
	return tickets, rows.Err()
}

// ResolveSupportTicket marks a report as solved with an optional reply the
// person sees on their page. Resolving again updates the reply.
func (store *Streaming) ResolveSupportTicket(ctx context.Context, id uuid.UUID, reply string, now time.Time) (SupportTicket, error) {
	reply = strings.TrimSpace(reply)
	if len([]rune(reply)) > 500 {
		return SupportTicket{}, ErrSupportTicketInvalid
	}
	if now.IsZero() {
		now = time.Now()
	}
	ticket, err := scanSupportTicket(store.Pool.QueryRow(ctx, `UPDATE support_tickets SET status='resolved', reply=$2, resolved_at=COALESCE(resolved_at, $3)
		WHERE id=$1 RETURNING `+supportColumns, id.String(), reply, now.UTC()))
	if errors.Is(err, pgx.ErrNoRows) {
		return SupportTicket{}, ErrSupportTicketNotFound
	}
	return ticket, err
}

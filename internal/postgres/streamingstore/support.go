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
	Status     string
	Reply      string
	CreatedAt  time.Time
	ResolvedAt *time.Time
}

// SupportCategories are the problems a person can pick.
var SupportCategories = []string{"danish_audio", "danish_subtitles", "stutters", "wrong_title", "poor_quality", "other"}

// MaxSupportTicketsPerDay limits reports per person, so a page left open or
// a stuck button cannot flood the owner's list.
const MaxSupportTicketsPerDay = 20

var (
	ErrSupportTicketInvalid  = errors.New("a report needs a title and a known category, and texts of at most 500 characters")
	ErrSupportTicketNotFound = errors.New("no report with that id")
	ErrSupportTicketLimit    = errors.New("too many reports today")
)

func validSupportCategory(category string) bool {
	for _, known := range SupportCategories {
		if category == known {
			return true
		}
	}
	return false
}

const supportColumns = `id::text, COALESCE(viewer_id::text,''), viewer, profile, session_id, title, imdb_id, kind, season, episode, category, message, telemetry, status, reply, created_at, resolved_at`

func scanSupportTicket(row pgx.Row) (SupportTicket, error) {
	var ticket SupportTicket
	var id string
	var telemetry []byte
	if err := row.Scan(&id, &ticket.ViewerID, &ticket.Viewer, &ticket.Profile, &ticket.SessionID, &ticket.Title, &ticket.IMDb, &ticket.Kind,
		&ticket.Season, &ticket.Episode, &ticket.Category, &ticket.Message, &telemetry, &ticket.Status, &ticket.Reply, &ticket.CreatedAt, &ticket.ResolvedAt); err != nil {
		return SupportTicket{}, err
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		return SupportTicket{}, err
	}
	ticket.ID = parsed
	_ = json.Unmarshal(telemetry, &ticket.Telemetry)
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
	ticket.Status = "open"
	ticket.CreatedAt = now.UTC()
	_, err = store.Pool.Exec(ctx, `INSERT INTO support_tickets (id, viewer_id, viewer, profile, session_id, title, imdb_id, kind, season, episode, category, message, telemetry, status, created_at)
		VALUES ($1, NULLIF($2,'')::uuid, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, 'open', $14)`,
		ticket.ID.String(), ticket.ViewerID, ticket.Viewer, ticket.Profile, ticket.SessionID, ticket.Title, ticket.IMDb, ticket.Kind,
		ticket.Season, ticket.Episode, ticket.Category, ticket.Message, telemetry, ticket.CreatedAt)
	return ticket, err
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

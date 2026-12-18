package prowlarrbackup

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	_ "modernc.org/sqlite"
)

func indexerTable(ctx context.Context, db *sql.DB) (string, map[string]string, error) {
	var table string
	if err := db.QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND lower(name)='indexers' LIMIT 1`).Scan(&table); err != nil {
		return "", nil, fmt.Errorf("%w: Indexers table is missing", ErrInvalidBackup)
	}
	rows, err := db.QueryContext(ctx, `PRAGMA table_info(`+quoteIdentifier(table)+`)`)
	if err != nil {
		return "", nil, ErrInvalidBackup
	}
	defer rows.Close()
	columns := map[string]string{}
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, kind string
		var defaultValue any
		if err := rows.Scan(&cid, &name, &kind, &notNull, &defaultValue, &primaryKey); err != nil {
			return "", nil, ErrInvalidBackup
		}
		columns[strings.ToLower(name)] = name
	}
	for _, required := range []string{"name", "implementation", "settings"} {
		if columns[required] == "" {
			return "", nil, fmt.Errorf("%w: Indexers.%s is missing", ErrInvalidBackup, required)
		}
	}
	return table, columns, rows.Err()
}

func readCandidates(ctx context.Context, db *sql.DB, table string, columns map[string]string) ([]Candidate, error) {
	expression := func(name string) string {
		if actual := columns[name]; actual != "" {
			return `COALESCE(CAST(` + quoteIdentifier(actual) + ` AS TEXT),'')`
		}
		return `''`
	}
	query := `SELECT ` + expression("name") + `,` + expression("implementation") + `,` + expression("configcontract") + `,` + expression("settings") + `,` + expression("enable") + ` FROM ` + quoteIdentifier(table) + ` ORDER BY ` + quoteIdentifier(columns["name"])
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, ErrInvalidBackup
	}
	defer rows.Close()
	var result []Candidate
	usedRefs := map[string]int{}
	for rows.Next() {
		var name, implementation, contract, settingsText, enabledText string
		if err := rows.Scan(&name, &implementation, &contract, &settingsText, &enabledText); err != nil {
			return nil, ErrInvalidBackup
		}
		name, implementation, contract = strings.TrimSpace(name), strings.TrimSpace(implementation), strings.TrimSpace(contract)
		if name == "" {
			continue
		}
		candidate := Candidate{Name: name, Implementation: implementation, ReviewState: "needs_attention"}
		if enabledText != "" && enabledText != "1" && !strings.EqualFold(enabledText, "true") {
			candidate.AttentionDetail = "Indexer is disabled in the Prowlarr backup"
		}
		var settings any
		if err := json.Unmarshal([]byte(settingsText), &settings); err != nil {
			candidate.AttentionDetail = "Prowlarr settings could not be decoded"
			candidate.SanitizedConfig = defaultSanitizedConfig("", nil, 0, 0, 0)
			result = append(result, candidate)
			continue
		}
		base := firstString(settings, "baseurl", "url", "indexerurl")
		apiPath := firstString(settings, "apipath")
		candidate.APIKey = firstString(settings, "apikey")
		candidate.Categories = firstIntegers(settings, "categories")
		queryLimit := firstPositiveInteger(settings, "querylimit")
		grabLimit := firstPositiveInteger(settings, "grablimit")
		budgetWindowSeconds := int64(24 * 60 * 60)
		if firstNonNegativeInteger(settings, "limitsunit") == 1 {
			budgetWindowSeconds = 60 * 60
		}
		candidate.BaseURL, err = normalizeEndpoint(base, apiPath)
		if err != nil {
			candidate.AttentionDetail = "A safe Newznab API endpoint was not found"
		}
		candidate.SanitizedConfig = defaultSanitizedConfig(candidate.BaseURL, candidate.Categories, queryLimit, grabLimit, budgetWindowSeconds)
		looksNewznab := strings.Contains(strings.ToLower(implementation+" "+contract), "newznab")
		if candidate.AttentionDetail == "" && looksNewznab && candidate.APIKey != "" {
			candidate.ReviewState = "pending"
		} else if candidate.AttentionDetail == "" {
			candidate.AttentionDetail = "Only Usenet Newznab indexers can be imported into the first release"
		}
		candidate.SuggestedSecretRef = suggestedSecretRef(candidate.Name, candidate.BaseURL, usedRefs)
		result = append(result, candidate)
	}
	return result, rows.Err()
}

func defaultSanitizedConfig(endpoint string, categories []int, queryLimit, grabLimit int, budgetWindowSeconds int64) json.RawMessage {
	allowHTTP := false
	if parsed, err := url.Parse(endpoint); err == nil {
		allowHTTP = parsed.Scheme == "http"
	}
	config := map[string]any{"base_url": endpoint, "allow_http": allowHTTP, "minimum_interval_ms": 3000, "mode": "search", "mode_verified": false, "categories": append([]int(nil), categories...), "extended": true}
	if queryLimit > 0 {
		config["query_limit"] = queryLimit
	}
	if grabLimit > 0 {
		config["grab_limit"] = grabLimit
	}
	if queryLimit > 0 || grabLimit > 0 {
		config["budget_window_seconds"] = budgetWindowSeconds
		config["budget_source"] = "prowlarr_backup"
	}
	value, _ := json.Marshal(config)
	return value
}

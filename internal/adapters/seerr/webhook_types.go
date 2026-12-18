package seerr

import (
	"encoding/json"
	"strconv"
	"strings"
)

type Identifier string

func (identifier *Identifier) UnmarshalJSON(value []byte) error {
	trimmed := strings.TrimSpace(string(value))
	if trimmed == "" || trimmed == "null" {
		*identifier = ""
		return nil
	}
	if strings.HasPrefix(trimmed, `"`) {
		var decoded string
		if err := json.Unmarshal(value, &decoded); err != nil {
			return err
		}
		trimmed = strings.TrimSpace(decoded)
		if trimmed == "" {
			*identifier = ""
			return nil
		}
	}
	if _, err := strconv.ParseInt(trimmed, 10, 64); err != nil {
		return err
	}
	*identifier = Identifier(trimmed)
	return nil
}
func (identifier Identifier) String() string { return string(identifier) }

type Webhook struct {
	NotificationType string     `json:"notification_type"`
	RequestID        Identifier `json:"request_id"`
	MediaType        string     `json:"media_type"`
	MediaTMDBID      Identifier `json:"media_tmdbid"`
	MediaTVDBID      Identifier `json:"media_tvdbid"`
}

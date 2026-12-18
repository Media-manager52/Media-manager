package newznab

import (
	"errors"
	"net/mail"
	"strconv"
	"strings"
	"time"
)

func parseUsenetDate(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	if parsed, err := mail.ParseDate(value); err == nil {
		return parsed.UTC(), nil
	}
	if parsed, err := time.Parse("2006-01-02", value); err == nil {
		return parsed.UTC(), nil
	}
	return time.Time{}, errors.New("unsupported date format")
}

func canonicalSeasonNumber(value string) (string, bool) {
	value = strings.TrimSpace(value)
	if len(value) > 1 && (value[0] == 's' || value[0] == 'S') {
		value = value[1:]
	}
	if value == "" || len(value) > 3 {
		return "", false
	}
	for _, character := range value {
		if character < '0' || character > '9' {
			return "", false
		}
	}
	season, err := strconv.ParseUint(value, 10, 16)
	if err != nil || season > 999 {
		return "", false
	}
	return strconv.FormatUint(season, 10), true
}

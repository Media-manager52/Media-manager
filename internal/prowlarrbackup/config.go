package prowlarrbackup

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

	_ "modernc.org/sqlite"
)

func normalizeEndpoint(base, apiPath string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(base))
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.Scheme != "https" && parsed.Scheme != "http" {
		return "", ErrInvalidBackup
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	apiPath = strings.TrimSpace(apiPath)
	if apiPath != "" {
		if !strings.HasPrefix(apiPath, "/") || strings.Contains(apiPath, "\\") || strings.Contains(apiPath, "..") {
			return "", ErrInvalidBackup
		}
		if !strings.HasSuffix(strings.ToLower(parsed.Path), strings.ToLower(strings.TrimRight(apiPath, "/"))) {
			parsed.Path += strings.TrimRight(apiPath, "/")
		}
	}
	if parsed.Path == "" {
		parsed.Path = "/api"
	}
	return parsed.String(), nil
}

func firstString(value any, wanted ...string) string {
	wantedSet := make(map[string]struct{}, len(wanted))
	for _, item := range wanted {
		wantedSet[normalizeKey(item)] = struct{}{}
	}
	var visit func(any) string
	visit = func(current any) string {
		switch typed := current.(type) {
		case map[string]any:
			keys := make([]string, 0, len(typed))
			for key := range typed {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				if _, ok := wantedSet[normalizeKey(key)]; ok {
					switch scalar := typed[key].(type) {
					case string:
						if strings.TrimSpace(scalar) != "" {
							return strings.TrimSpace(scalar)
						}
					case json.Number:
						return scalar.String()
					}
				}
			}
			for _, key := range keys {
				if found := visit(typed[key]); found != "" {
					return found
				}
			}
		case []any:
			for _, item := range typed {
				if found := visit(item); found != "" {
					return found
				}
			}
		}
		return ""
	}
	return visit(value)
}

func firstIntegers(value any, wanted string) []int {
	var result []int
	var visit func(any) bool
	visit = func(current any) bool {
		switch typed := current.(type) {
		case map[string]any:
			for key, item := range typed {
				if normalizeKey(key) == normalizeKey(wanted) {
					collectIntegers(item, &result)
					return true
				}
			}
			for _, item := range typed {
				if visit(item) {
					return true
				}
			}
		case []any:
			for _, item := range typed {
				if visit(item) {
					return true
				}
			}
		}
		return false
	}
	visit(value)
	sort.Ints(result)
	return compactIntegers(result)
}

func firstPositiveInteger(value any, wanted string) int {
	result := firstNonNegativeInteger(value, wanted)
	if result <= 0 {
		return 0
	}
	return result
}

func firstNonNegativeInteger(value any, wanted string) int {
	wanted = normalizeKey(wanted)
	var visit func(any) (int, bool)
	visit = func(current any) (int, bool) {
		switch typed := current.(type) {
		case map[string]any:
			keys := make([]string, 0, len(typed))
			for key := range typed {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				if normalizeKey(key) != wanted {
					continue
				}
				switch scalar := typed[key].(type) {
				case float64:
					if scalar >= 0 && scalar <= 1_000_000 && scalar == float64(int(scalar)) {
						return int(scalar), true
					}
				case json.Number:
					if parsed, err := strconv.Atoi(scalar.String()); err == nil && parsed >= 0 && parsed <= 1_000_000 {
						return parsed, true
					}
				}
			}
			for _, key := range keys {
				if found, ok := visit(typed[key]); ok {
					return found, true
				}
			}
		case []any:
			for _, item := range typed {
				if found, ok := visit(item); ok {
					return found, true
				}
			}
		}
		return 0, false
	}
	result, _ := visit(value)
	return result
}

func collectIntegers(value any, result *[]int) {
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			collectIntegers(item, result)
		}
	case float64:
		if typed >= 0 && typed <= 999999 && typed == float64(int(typed)) {
			*result = append(*result, int(typed))
		}
	case json.Number:
		if parsed, err := strconv.Atoi(typed.String()); err == nil && parsed >= 0 && parsed <= 999999 {
			*result = append(*result, parsed)
		}
	}
}

func compactIntegers(values []int) []int {
	result := values[:0]
	for _, value := range values {
		if len(result) == 0 || result[len(result)-1] != value {
			result = append(result, value)
		}
	}
	return result
}

func suggestedSecretRef(name, endpoint string, used map[string]int) string {
	base := strings.Trim(environmentToken.ReplaceAllString(strings.ToUpper(name), "_"), "_")
	if base == "" || base[0] < 'A' || base[0] > 'Z' {
		base = "INDEXER_" + base
	}
	if len(base) > 72 {
		base = base[:72]
	}
	result := "NEWZNAB_" + base + "_API_KEY"
	used[result]++
	if used[result] > 1 {
		digest := sha256.Sum256([]byte(endpoint))
		result = fmt.Sprintf("NEWZNAB_%s_%X_API_KEY", base, digest[:3])
	}
	return result
}

func normalizeKey(value string) string {
	var builder strings.Builder
	for _, character := range strings.ToLower(value) {
		if character >= 'a' && character <= 'z' || character >= '0' && character <= '9' {
			builder.WriteRune(character)
		}
	}
	return builder.String()
}

func quoteIdentifier(value string) string { return `"` + strings.ReplaceAll(value, `"`, `""`) + `"` }

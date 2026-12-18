package seerr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

func (client *Client) SetMediaStatus(ctx context.Context, id int64, status MediaStatus, seasons []int16, is4k bool) (Media, error) {
	if id <= 0 || (status != MediaStatusAvailable && status != MediaStatusPartial) {
		return Media{}, ErrInvalidConfig
	}
	payload := statusRequest{Is4K: is4k}
	if status == MediaStatusAvailable {
		seen := make(map[int16]struct{}, len(seasons))
		for _, season := range seasons {
			if season < 0 {
				return Media{}, ErrInvalidConfig
			}
			if _, exists := seen[season]; exists {
				continue
			}
			seen[season] = struct{}{}
			payload.Seasons = append(payload.Seasons, statusSeason{SeasonNumber: season})
		}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return Media{}, err
	}
	endpoint := *client.base
	endpoint.Path = strings.TrimSuffix(client.base.Path, "/") + "/api/v1/media/" + strconv.FormatInt(id, 10) + "/" + string(status)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(body))
	if err != nil {
		return Media{}, err
	}
	request.Header.Set("X-Api-Key", client.apiKey)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/json")
	response, err := client.http.Do(request)
	if err != nil {
		return Media{}, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return Media{}, fmt.Errorf("Seerr returned HTTP %d", response.StatusCode)
	}
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, client.responseLimit+1))
	if err != nil {
		return Media{}, err
	}
	if int64(len(responseBody)) > client.responseLimit {
		return Media{}, ErrResponseTooLarge
	}
	var result Media
	if err := json.Unmarshal(responseBody, &result); err != nil {
		return Media{}, err
	}
	if result.ID != id {
		return Media{}, errors.New("Seerr returned a different media identity")
	}
	return result, nil
}

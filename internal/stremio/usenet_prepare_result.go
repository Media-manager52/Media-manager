package stremio

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

// discardPreparationIntent forgets a failed initial intent. If the rename
// itself became visible despite a directory-sync error, the unused file is
// removed through the ordered removal marker before another preparation may
// read it as an interrupted attempt.
func (u *usenetService) discardPreparationIntent(id string, p *preparedStream, committed bool) {
	var removal chan struct{}
	removing := false
	u.mu.Lock()
	if u.streams[id] == p {
		delete(u.streams, id)
	}
	if committed {
		removal, removing = u.beginRecordRemovalLocked(id)
	}
	p.Error = "Kunne ikke gemme klargøringen. Prøv igen."
	p.SkipBlock = true
	close(p.done)
	u.mu.Unlock()
	if removing {
		u.finishRecordRemoval(id, removal)
	}
}

func (u *usenetService) finishPreparation(ctx context.Context, id string, p *preparedStream) {
	work, cancel := context.WithTimeout(ctx, 125*time.Second)
	defer cancel()
	play, e := u.prepareUnlessDead(work, id)
	if errors.Is(e, errBackgroundDeferred) {
		// The API declined before the provider grab and the AltMount submission.
		u.mu.Lock()
		p.deferred = true
		u.mu.Unlock()
		u.discardPreparationIntent(id, p, true)
		return
	}
	u.recordPrepareOutcome(id, e)
	u.lockRecordIdle(id)
	p.URL, p.Own = play, e == nil
	if e != nil {
		p.Error = e.Error()
		p.FallbackSafe = safePreparationFailure(e)
		p.SkipBlock = !blockablePrepareError(e)
		p.Failure = failureKind(e)
	}
	outcome := u.queueRecordLocked(id, p)
	u.mu.Unlock()
	if e = u.writeRecord(outcome); e != nil {
		u.applyPreparationWriteFailure(p, e)
	}
	close(p.done)
}

// applyPreparationWriteFailure keeps the preparation outcome visible when the
// atomic rename succeeded and only the directory sync failed, because a
// restart would load that same prepared URL from disk.
func (u *usenetService) applyPreparationWriteFailure(p *preparedStream, err error) {
	if replacementCommitted(err) {
		return
	}
	u.mu.Lock()
	p.URL = ""
	p.Error = "Kunne ikke gemme afspilningen. Prøv igen."
	u.mu.Unlock()
}

// prepareUpstream asks Media Manager to prepare the chosen release. Media
// Manager fetches the NZB and submits it to AltMount; the answer is only the
// prepared file's path on the read-only AltMount mount.
func (u *usenetService) prepareUpstream(ctx context.Context, id string) (string, error) {
	request, _ := http.NewRequestWithContext(ctx, "POST", u.a.cfg.MMBaseURL+"/api/v1/streaming/releases/"+id+"/prepare", nil)
	request.Header.Set("Authorization", "Bearer "+u.a.cfg.MMOwnerToken)
	meter, _ := ctx.Value(measurementCostKey{}).(*measurementCost)
	if meter != nil {
		meter.state.Store(costUnknown)
		mode := "background"
		if meter.cachedOnly {
			mode = "cached"
		}
		request.Header.Set("X-MM-Preparation", mode)
	}
	response, err := u.client.Do(request)
	if err != nil {
		return "", errors.New("Klargøringen blev afbrudt. Åbn listen med kilder igen og prøv igen.")
	}
	defer response.Body.Close()
	if meter != nil {
		switch response.Header.Get("X-MM-Grab") {
		case "true":
			meter.state.Store(costPaid)
		case "false":
			meter.state.Store(costFree)
		}
	}
	if response.StatusCode != http.StatusOK {
		return "", preparationHTTPError(response)
	}
	var result struct {
		Data struct {
			Path string `json:"path"`
		} `json:"data"`
	}
	if json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&result) != nil {
		return "", errors.New("Media Manager svarede uventet. Prøv igen.")
	}
	prepared, ok := preparedPath(result.Data.Path)
	if !ok || !strings.HasPrefix(result.Data.Path, "/") || !u.validPreparedSyntax(prepared) {
		return "", errors.New("Media Manager svarede med en ukendt filsti. Prøv igen.")
	}
	return prepared, nil
}

// mmErrorCode reads Media Manager's stable error code without consuming more
// than a small error body.
func mmErrorCode(response *http.Response) string {
	var envelope struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.NewDecoder(io.LimitReader(response.Body, 64<<10)).Decode(&envelope)
	return envelope.Error.Code
}

package main

import (
	"context"
	"time"

	"github.com/media-manager/media-manager/internal/notices"
	"github.com/media-manager/media-manager/internal/ownerdigest"
)

// maintainNotices sends owner notices to the configured notification
// destinations. The store's daily dedup makes each notice at most one send
// per day even if several processes run this loop.
func maintainNotices(ctx context.Context, service *notices.Service) {
	send := func() {
		sendCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		logPeriodicError("send_owner_notices", service.Send(sendCtx))
	}
	send()
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			send()
		case <-ctx.Done():
			return
		}
	}
}

// maintainOwnerDigest sends the owner one plain Danish daily summary of new
// problem reports and self-healing actions, only when there is something new.
// Both the service and the store's daily dedup keep it to one send per day.
func maintainOwnerDigest(ctx context.Context, service *ownerdigest.Service) {
	send := func() {
		sendCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		logPeriodicError("send_owner_digest", service.Send(sendCtx))
	}
	send()
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			send()
		case <-ctx.Done():
			return
		}
	}
}

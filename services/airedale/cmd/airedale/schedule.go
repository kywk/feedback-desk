package main

import (
	"airedale/internal/api"
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type scheduledWorkspace struct{ org, ws string }

func parseSchedule(raw string) ([]scheduledWorkspace, error) {
	if raw == "" {
		return nil, nil
	}
	var result []scheduledWorkspace
	seen := map[scheduledWorkspace]bool{}
	for _, pair := range strings.Split(raw, ",") {
		org, ws, ok := strings.Cut(pair, "/")
		if !ok || !scheduleID(org) || !scheduleID(ws) {
			return nil, errors.New("invalid AIREDALE_SCHEDULE_WORKSPACES")
		}
		s := scheduledWorkspace{strings.ToLower(org), strings.ToLower(ws)}
		if !seen[s] {
			result = append(result, s)
			seen[s] = true
		}
	}
	return result, nil
}

func scheduleID(s string) bool {
	var id pgtype.UUID
	return len(s) == 36 && id.Scan(s) == nil && strings.EqualFold(s, id.String()) && id.Bytes[6]>>4 == 7 && id.Bytes[8]>>6 == 2
}

func schedule(ctx context.Context, p *pgxpool.Pool, scopes []scheduledWorkspace) {
	go scanRuns(ctx, p, scopes)
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		for _, s := range scopes {
			run, cancel := context.WithTimeout(ctx, 30*time.Second)
			err := api.RunScheduled(run, p, s.org, s.ws, time.Now().UTC())
			cancel()
			if err != nil {
				log.Print("scheduled workspace processing failed")
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func scanRuns(ctx context.Context, p *pgxpool.Pool, scopes []scheduledWorkspace) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		for _, s := range scopes {
			run, cancel := context.WithTimeout(ctx, 30*time.Second)
			err := api.ScanRuns(run, p, s.org, s.ws, time.Time{}, false)
			cancel()
			if err != nil {
				log.Print("run reconciliation failed")
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

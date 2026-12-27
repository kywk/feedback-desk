package main

import (
	"context"
	"errors"
	"io"
	"log"
	"os"
	"strings"
	"time"

	"airedale/internal/api"
	"github.com/jackc/pgx/v5/pgxpool"
)

type retentionSchedule struct{ workspace, file string }

func parseRetention(ws, file string) (*retentionSchedule, error) {
	if ws == "" && file == "" {
		return nil, nil
	}
	if !scheduleID(ws) || strings.TrimSpace(file) == "" {
		return nil, errors.New("invalid retention workspace/session file pair")
	}
	return &retentionSchedule{strings.ToLower(ws), file}, nil
}

func (s retentionSchedule) run(ctx context.Context, pool *pgxpool.Pool) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.tick(ctx, pool); err != nil {
				log.Print("retention sweep refused")
			}
		}
	}
}

func (s retentionSchedule) tick(ctx context.Context, pool *pgxpool.Pool) error {
	f, err := os.Open(s.file)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 67))
	session := strings.TrimSpace(string(b))
	if err != nil || len(b) > 66 || len(session) != 64 {
		return errors.New("invalid retention session")
	}
	run, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return api.RunRetention(run, pool, s.workspace, session)
}

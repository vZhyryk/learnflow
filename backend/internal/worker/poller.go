package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/infrastructure/logger"
	"learnflow_backend/internal/infrastructure/metrics"
	"learnflow_backend/internal/shared/repository"
	"time"

	"github.com/redis/go-redis/v9"
)

// failImmediately makes markFailedSQL terminal on the first attempt (non-retryable errors).
const failImmediately = 1

// PollerEntry is a row fetched by a Poller[T] — T only distinguishes poller instantiations
// at the type level, it does not affect these fields.
type PollerEntry[T any] struct {
	ID           string
	EventType    events.EventType
	PayloadJSON  string
	QueueName    string
	AttemptCount int
}

// SQLList holds the queries and scan logic for one poller instantiation; scanEntry is needed because
// event_outbox and failed_jobs select different columns.
type SQLList[T any] struct {
	selectSQL      string
	markSuccessSQL string
	markFailedSQL  string
	scanEntry      func(row repository.RowScanner) (PollerEntry[T], error)
}

// Poller selects a batch under FOR UPDATE SKIP LOCKED each tick, publishes each row to Redis and marks it sent; only a
// rejected row counts an attempt (until maxAttemptsCount), an unavailable Redis leaves the rows as they were.
type Poller[T any] struct {
	txRunner
	publisher        events.Publisher
	logger           *logger.Logger
	transactor       Transactor
	actionName       string
	maxAttemptsCount int
	pollInterval     time.Duration
	sqlList          SQLList[T]
	metrics          *metrics.WorkerMetrics
}

// NewPoller returns a Poller wired with the given dependencies, queries, and poll interval.
func NewPoller[T any](queryRunner db.QueryRunner, publisher events.Publisher, jsonLogger *logger.Logger, transactor Transactor, actionName string, pollInterval time.Duration, maxAttemptsCount int, sqlList SQLList[T]) *Poller[T] {
	return &Poller[T]{txRunner: txRunner{db: queryRunner}, publisher: publisher, logger: jsonLogger, transactor: transactor, actionName: actionName, pollInterval: pollInterval, sqlList: sqlList, maxAttemptsCount: maxAttemptsCount}
}

// Run polls on pollInterval until ctx is cancelled.
func (p *Poller[T]) Run(ctx context.Context) {
	ticker := time.NewTicker(p.pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			p.poll(ctx)
		}
	}
}

func (p *Poller[T]) attachMetrics(m *metrics.WorkerMetrics) { p.metrics = m }

func (p *Poller[T]) metricName() string { return p.actionName }

func (p *Poller[T]) poll(ctx context.Context) {
	start := time.Now()
	var picked, published int

	err := p.transactor.InTransaction(ctx, func(ctx context.Context) error {
		entries, err := p.getList(ctx)
		if err != nil {
			return err
		}

		picked, published = len(entries), p.handleEntries(ctx, entries)

		return nil
	})
	if err != nil {
		picked, published = 0, 0
		if !errors.Is(err, context.Canceled) {
			p.logger.Error(fmt.Errorf("%s.poll transaction: %w", p.actionName, err), map[string]any{"worker": p.actionName})
		}
	}

	p.metrics.ObserveTick(p.actionName, time.Since(start), picked, published)
}

func (p *Poller[T]) getList(ctx context.Context) ([]PollerEntry[T], error) {
	rows, err := p.queryRunner(ctx).Query(ctx, p.sqlList.selectSQL)
	if err != nil {
		return nil, fmt.Errorf("%s.poll query: %w", p.actionName, err)
	}

	defer rows.Close()

	return repository.CollectRows(rows, fmt.Sprintf("%s.poll", p.actionName), p.sqlList.scanEntry)
}

// handleEntries publishes each entry, then marks all successfully published ones in one UPDATE; it returns how many were published.
func (p *Poller[T]) handleEntries(ctx context.Context, entries []PollerEntry[T]) int {
	published := make([]string, 0, len(entries))
	for _, entry := range entries {
		ok, unavailable := p.handleEntry(ctx, entry)
		if unavailable {
			break
		}
		if ok {
			published = append(published, entry.ID)
		}
	}

	p.markPublished(ctx, published)

	return len(published)
}

// handleEntry publishes one entry and reports whether it must be marked as published, or that Redis cannot take any.
// Only a failure of the row itself is recorded: an outage must not use up its attempts.
func (p *Poller[T]) handleEntry(ctx context.Context, entry PollerEntry[T]) (published, unavailable bool) {
	if !events.IsKnownEventType(entry.EventType) {
		p.markEntryFailed(ctx, fmt.Errorf("%s.poll: unknown event_type: %s", p.actionName, entry.EventType), entry.ID, failImmediately)
		return false, false
	}

	if err := p.publisher.Publish(ctx, entry.EventType, json.RawMessage(entry.PayloadJSON)); err != nil {
		err = fmt.Errorf("%s.poll publish: %w", p.actionName, err)
		if !redis.HasErrorPrefix(err, "WRONGTYPE") {
			p.logger.Error(err, map[string]any{"entry_id": entry.ID})
			return false, true
		}
		p.markEntryFailed(ctx, err, entry.ID, p.maxAttemptsCount)
		return false, false
	}

	return true, false
}

func (p *Poller[T]) markPublished(ctx context.Context, ids []string) {
	if len(ids) == 0 {
		return
	}

	tag, err := p.queryRunner(ctx).Exec(ctx, p.sqlList.markSuccessSQL, ids)
	if err != nil {
		p.logger.Error(fmt.Errorf("%s.poll update status: %w", p.actionName, err), map[string]any{"entry_ids": ids})
		return
	}

	if int(tag.RowsAffected()) != len(ids) {
		p.logger.Error(fmt.Errorf("%s.poll update status: updated %d of %d", p.actionName, tag.RowsAffected(), len(ids)), map[string]any{"entry_ids": ids})
	}
}

func (p *Poller[T]) markEntryFailed(ctx context.Context, failErr error, entryID string, maxAttempts int) {
	p.logger.Error(failErr, map[string]any{"entry_id": entryID})
	tag, err := p.queryRunner(ctx).Exec(ctx, p.sqlList.markFailedSQL, entryID, failErr.Error(), maxAttempts)
	if err != nil {
		p.logger.Error(fmt.Errorf("%s.poll mark failed: %w", p.actionName, err), map[string]any{"entry_id": entryID})
		return
	}

	if tag.RowsAffected() == 0 {
		p.logger.Error(fmt.Errorf("%s.poll mark failed: no changes", p.actionName), map[string]any{"entry_id": entryID})
	}
}

package worker

import (
	"context"
	"encoding/csv"
	"fmt"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/shared/repository"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const failedJobCSVLimit = 500

var queryFailedJobsOfBatch = fmt.Sprintf(`
	SELECT id, event_type, queue_name, attempt_count, failed_at, resolved_at IS NOT NULL, COALESCE(error_message, '')
	FROM failed_jobs
	WHERE alerted_at = $1 AND event_type <> ALL($2::text[])
	ORDER BY failed_at
	LIMIT %d`, failedJobCSVLimit)

var criticalReasonTitles = map[string]string{
	failedJobReasonPanic: "a worker panicked",
	failedJobReasonBurst: "a burst of failed jobs",
}

// NewFailedJobDigestEmail returns an EmailWorker that sends the failed-job digest with the details attached as CSV.
func NewFailedJobDigestEmail(deps EmailDeps) *EmailWorker[events.FailedJobDigestPayload] {
	return NewEmailWorker(deps, Config[events.FailedJobDigestPayload]{
		EventType:        string(events.EventFailedJobDigest),
		AggregationType:  string(events.AggregationTypeFailedJob),
		Name:             "email_failed_job_digest",
		NotificationKind: "failed_job_alert",
		RecipientID:      func(p events.FailedJobDigestPayload) string { return p.RecipientID },
		Schema:           "email_failed_job_digest.html",
		SchemaFields: []SchemaField[events.FailedJobDigestPayload]{
			{Name: "name", Value: func(p events.FailedJobDigestPayload, _ string) string { return p.AdminName }},
			{Name: "total", Value: func(p events.FailedJobDigestPayload, _ string) string { return strconv.Itoa(p.Total) }},
			{Name: "summary", Value: func(p events.FailedJobDigestPayload, _ string) string { return p.Summary }},
		},
		Attachments: failedJobsCSV,
	})
}

// NewFailedJobCriticalEmail returns an EmailWorker that sends a critical alert (worker panic or burst of failures).
func NewFailedJobCriticalEmail(deps EmailDeps) *EmailWorker[events.FailedJobCriticalPayload] {
	return NewEmailWorker(deps, Config[events.FailedJobCriticalPayload]{
		EventType:        string(events.EventFailedJobCritical),
		AggregationType:  string(events.AggregationTypeFailedJob),
		Name:             "email_failed_job_critical",
		NotificationKind: "failed_job_alert",
		RecipientID:      func(p events.FailedJobCriticalPayload) string { return p.RecipientID },
		Schema:           "email_failed_job_critical.html",
		SchemaFields: []SchemaField[events.FailedJobCriticalPayload]{
			{Name: "name", Value: func(p events.FailedJobCriticalPayload, _ string) string { return p.AdminName }},
			{Name: "reason", Value: func(p events.FailedJobCriticalPayload, _ string) string { return criticalReasonTitle(p.Reason) }},
			{Name: "detail", Value: func(p events.FailedJobCriticalPayload, _ string) string { return p.Detail }},
			{Name: "occurred_at", Value: func(p events.FailedJobCriticalPayload, _ string) string { return p.OccurredAt }},
		},
	})
}

func criticalReasonTitle(reason string) string {
	if title, ok := criticalReasonTitles[reason]; ok {
		return title
	}

	return reason
}

// failedJobsCSV writes the failed jobs of the digest batch to a temporary CSV file and returns its path.
func failedJobsCSV(ctx context.Context, q db.QueryRunner, p events.FailedJobDigestPayload) (paths []string, cleanup func(), err error) {
	batch, err := time.Parse(time.RFC3339Nano, p.BatchID)
	if err != nil {
		return nil, nil, fmt.Errorf("worker.failedJobsCSV: batch id: %w", err)
	}

	rows, err := q.Query(ctx, queryFailedJobsOfBatch, batch, failedJobAlertEvents)
	if err != nil {
		return nil, nil, fmt.Errorf("worker.failedJobsCSV: query: %w", err)
	}
	defer rows.Close()

	jobs, err := repository.CollectRows(rows, "worker.failedJobsCSV", scanFailedJobRecord)
	if err != nil {
		return nil, nil, err
	}

	records := [][]string{{"id", "event_type", "queue_name", "attempt_count", "failed_at", "resolved", "error_message"}}
	for _, job := range jobs {
		records = append(records, job.csvRow())
	}

	return writeCSVFile(batch, records)
}

// failedJobRecord is one failed_jobs row of a digest batch as the CSV lists it.
type failedJobRecord struct {
	id, eventType, queueName, errorMessage string
	attempts                               int
	failedAt                               time.Time
	resolved                               bool
}

// scanFailedJobRecord reads the 7 columns queryFailedJobsOfBatch selects.
func scanFailedJobRecord(row repository.RowScanner) (failedJobRecord, error) {
	var r failedJobRecord
	err := row.Scan(&r.id, &r.eventType, &r.queueName, &r.attempts, &r.failedAt, &r.resolved, &r.errorMessage)

	return r, err
}

// csvRow returns the CSV cells of the row; the error text is neutralized against spreadsheet formulas.
func (r failedJobRecord) csvRow() []string {
	return []string{r.id, r.eventType, r.queueName, strconv.Itoa(r.attempts), r.failedAt.UTC().Format(time.RFC3339), strconv.FormatBool(r.resolved), neutralizeCSVCell(r.errorMessage)}
}

// neutralizeCSVCell stops a spreadsheet from running a cell as a formula (CWE-1236) by prefixing such text with a quote.
func neutralizeCSVCell(value string) string {
	if value != "" && strings.ContainsRune("=+-@\t\r", rune(value[0])) {
		return "'" + value
	}

	return value
}

// writeCSVFile writes records as UTF-8 CSV with a byte order mark (so Excel reads it right) into a private temp dir.
func writeCSVFile(batch time.Time, records [][]string) (paths []string, cleanup func(), err error) {
	dir, err := os.MkdirTemp("", "failed-jobs-")
	if err != nil {
		return nil, nil, fmt.Errorf("worker.writeCSVFile: %w", err)
	}
	cleanup = func() { _ = os.RemoveAll(dir) } //nolint:errcheck // best-effort removal of a temp dir

	path := filepath.Join(dir, "failed-jobs-"+batch.UTC().Format("2006-01-02T15-04")+".csv")
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // path is built from our own temp dir
	if err != nil {
		cleanup()
		return nil, nil, fmt.Errorf("worker.writeCSVFile: %w", err)
	}

	if _, err = file.WriteString("\ufeff"); err == nil {
		err = csv.NewWriter(file).WriteAll(records)
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		cleanup()
		return nil, nil, fmt.Errorf("worker.writeCSVFile: %w", err)
	}

	return []string{path}, cleanup, nil
}

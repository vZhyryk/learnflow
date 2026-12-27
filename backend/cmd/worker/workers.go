package main

import (
	"time"

	adminrepository "learnflow_backend/internal/admin/repository"
	articlerepository "learnflow_backend/internal/article/repository"
	consultationsdomain "learnflow_backend/internal/consultations/domain"
	consultationsservice "learnflow_backend/internal/consultations/service"
	contentrepository "learnflow_backend/internal/content/repository"
	courserepository "learnflow_backend/internal/courses/repository"
	"learnflow_backend/internal/infrastructure/env"
	"learnflow_backend/internal/infrastructure/redis"
	"learnflow_backend/internal/worker"

	"github.com/jackc/pgx/v5/pgxpool"
)

// cleanUpPollInterval and slotGenerationInterval are how often the cleanup jobs and the slot generation run.
const (
	cleanUpPollInterval    = 24 * time.Hour
	slotGenerationInterval = 24 * time.Hour
	bookingExpiryInterval  = time.Hour
	supportUnreadInterval  = 5 * time.Minute
)

// workerDeps are the shared dependencies every worker is built from.
type workerDeps struct {
	app             *App
	db              *pgxpool.Pool
	redis           *redis.Instance
	transactor      worker.Transactor
	slotSchedule    consultationsdomain.SlotSchedule
	consultationSvc *consultationsservice.Service
	alerter         *worker.FailedJobAlerter
	baseURL         string
}

// buildWorkers creates every worker the process runs: pollers, cleanup and scheduled jobs, the announcement fan-out
// and one email worker per event type.
func buildWorkers(d workerDeps) []worker.Worker {
	log := d.app.Logger
	adminRepo := adminrepository.NewRepository(d.db)
	contentRepo := contentrepository.NewRepository(d.db)
	articleRepo := articlerepository.NewRepository(d.db)
	courseRepo := courserepository.NewRepository(d.db)

	workers := []worker.Worker{
		worker.NewOutboxPoller(d.db, d.app.Publisher, log, d.transactor),
		worker.NewDLQRetryWorker(d.db, d.app.Publisher, log, d.transactor),
		worker.NewAnnouncementDeliveryPoller(d.db, d.app.Publisher, log, d.transactor),
		worker.NewBookingReminderPoller(d.db, d.app.Publisher, log, d.transactor, d.slotSchedule.Location),
		worker.NewOutboxCleanupWorker(d.db, log, cleanUpPollInterval),
		worker.NewAnnouncementCleanUpWorker(d.db, log, cleanUpPollInterval),
		worker.NewSessionCleanupWorker(d.db, log, cleanUpPollInterval),
		worker.NewNotificationCleanupWorker(d.db, log, cleanUpPollInterval),
		worker.NewBookingReminderCleanupWorker(d.db, log, cleanUpPollInterval),
		worker.NewFailedJobCleanupWorker(d.db, log, cleanUpPollInterval),
		worker.NewAnnouncementFanOutWorker(d.db, d.redis.Raw(), log, adminRepo, contentRepo, courseRepo, articleRepo),
		worker.NewGenerateSlotsWorker(log, slotGenerationInterval, d.consultationSvc),
		worker.NewExpireBookingsWorker(log, bookingExpiryInterval, d.consultationSvc),
		worker.NewFailedJobDigestWorker(log, env.GetDurationEnv("FAILED_JOB_DIGEST_INTERVAL", 3*time.Hour), d.alerter),
		worker.NewFailedJobBurstWorker(log, d.alerter),
		worker.NewSupportUnreadWorker(d.db, log, supportUnreadInterval),
	}
	workers = append(workers, worker.NewEmailWorkers(worker.EmailDeps{QueryRunner: d.db, Redis: d.redis.Raw(), Logger: log, Mailer: d.app.Mailer, BaseURL: d.baseURL})...)

	return append(workers, worker.NewTokenCleanupWorkers(d.db, log, cleanUpPollInterval)...)
}

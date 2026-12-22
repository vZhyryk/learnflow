package main

import (
	"context"
	"errors"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	activityrepository "learnflow_backend/internal/activity/repository"
	adminrepository "learnflow_backend/internal/admin/repository"
	articlerepository "learnflow_backend/internal/article/repository"
	auditrepository "learnflow_backend/internal/audit/repository"
	"learnflow_backend/internal/consultations"
	consultationsdomain "learnflow_backend/internal/consultations/domain"
	consultationsrepository "learnflow_backend/internal/consultations/repository"
	consultationsservice "learnflow_backend/internal/consultations/service"
	contentrepository "learnflow_backend/internal/content/repository"
	courserepository "learnflow_backend/internal/courses/repository"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/infrastructure/bootstrap"
	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/infrastructure/env"
	"learnflow_backend/internal/worker"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	environment := env.GetStringEnv("ENVIRONMENT", "production")
	jsonLogger := bootstrap.NewLogger(environment)

	appConfig, err := getAppConfig(environment)
	if err != nil {
		jsonLogger.Fatal(err, nil)
	}

	dbInstance, redisClient, cleanup := bootstrap.MustInitInfra(appConfig.Database, jsonLogger)
	defer cleanup()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	app := NewApp(appConfig, jsonLogger, dbInstance, redisClient)

	transactor := db.NewTransactor(dbInstance)

	baseURL := env.GetStringEnv("BASE_URL", "")
	if err = validateBaseURL(baseURL, environment); err != nil {
		jsonLogger.Fatal(err, nil)
	}

	adminRepo := adminrepository.NewRepository(dbInstance)
	contentRepo := contentrepository.NewRepository(dbInstance)
	articleRepo := articlerepository.NewRepository(dbInstance)
	courseRepo := courserepository.NewRepository(dbInstance)

	slotSchedule, err := consultations.LoadSlotSchedule()
	if err != nil {
		jsonLogger.Fatal(err, nil)
	}

	consultationSvc := newConsultationService(dbInstance, transactor, slotSchedule, app.Outbox)

	alerter := worker.NewFailedJobAlerter(dbInstance, transactor, app.Outbox, redisClient.Raw(), app.Logger)
	workerMetrics, stopMetrics := setupObservability(dbInstance, redisClient, app.Logger)
	defer stopMetrics()

	workers := append([]worker.Worker{
		worker.NewOutboxPoller(dbInstance, app.Publisher, app.Logger, transactor),
		worker.NewDLQRetryWorker(dbInstance, app.Publisher, app.Logger, transactor),
		worker.NewAnnouncementDeliveryPoller(dbInstance, app.Publisher, app.Logger, transactor),
		worker.NewBookingReminderPoller(dbInstance, app.Publisher, app.Logger, transactor, slotSchedule.Location),
		worker.NewOutboxCleanupWorker(dbInstance, app.Logger, cleanUpPollInterval),
		worker.NewAnnouncementCleanUpWorker(dbInstance, app.Logger, cleanUpPollInterval),
		worker.NewSessionCleanupWorker(dbInstance, app.Logger, cleanUpPollInterval),
		worker.NewNotificationCleanupWorker(dbInstance, app.Logger, cleanUpPollInterval),
		worker.NewBookingReminderCleanupWorker(dbInstance, app.Logger, cleanUpPollInterval),
		worker.NewAnnouncementFanOutWorker(dbInstance, redisClient.Raw(), app.Logger, adminRepo, contentRepo, courseRepo, articleRepo),
		worker.NewGenerateSlotsWorker(app.Logger, slotGenerationInterval, consultationSvc),
		worker.NewFailedJobDigestWorker(app.Logger, env.GetDurationEnv("FAILED_JOB_DIGEST_INTERVAL", 3*time.Hour), alerter),
		worker.NewFailedJobBurstWorker(app.Logger, alerter),
	}, worker.NewEmailWorkers(worker.EmailDeps{QueryRunner: dbInstance, Redis: redisClient.Raw(), Logger: app.Logger, Mailer: app.Mailer, BaseURL: baseURL})...)
	workers = append(workers, worker.NewTokenCleanupWorkers(dbInstance, app.Logger, cleanUpPollInterval)...)

	worker.AttachMetrics(workers, workerMetrics)
	startWorkers(ctx, app, worker.Supervision{Alerter: alerter, Metrics: workerMetrics}, workers)

	app.Logger.Info("starting worker", nil)

	// graceful shutdown при SIGTERM/SIGINT
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGTERM, syscall.SIGINT)
	<-quit
	cancel()
	if !waitForWorkers(&app.Wg, shutdownTimeout) {
		jsonLogger.Error(errors.New("shutdown timed out: some workers are still running"), nil)
	}
}

// startWorkers runs every worker in its own supervised goroutine, tracked by app.Wg.
func startWorkers(ctx context.Context, app *App, sup worker.Supervision, workers []worker.Worker) {
	for _, w := range workers {
		app.Wg.Add(1)
		go func(w worker.Worker) {
			defer app.Wg.Done()
			worker.RunSupervised(ctx, app.Logger, sup, w)
		}(w)
	}
}

// cleanUpPollInterval and slotGenerationInterval are how often the cleanup jobs and the slot generation run.
const (
	cleanUpPollInterval    = 24 * time.Hour
	slotGenerationInterval = 24 * time.Hour
)

// newConsultationService wires the consultations service the slot generation worker calls.
func newConsultationService(dbInstance *pgxpool.Pool, transactor consultationsdomain.Transactor, schedule consultationsdomain.SlotSchedule, outbox *events.OutboxWriter) *consultationsservice.Service {
	repo := consultationsrepository.NewRepository(dbInstance)

	return consultationsservice.New(
		consultationsservice.Repos{
			SlotRepo:    repo,
			BriefRepo:   repo,
			BookingRepo: repo,
			ActionRepo:  auditrepository.New(dbInstance),
			ActivityLog: activityrepository.NewRepository(dbInstance),
		},
		transactor, schedule, outbox)
}

// shutdownTimeout bounds how long the worker waits for its goroutines after SIGTERM, so one stuck send cannot hold the
// process until the orchestrator kills it.
const shutdownTimeout = 30 * time.Second

// waitForWorkers reports whether wg finished within timeout.
func waitForWorkers(wg *sync.WaitGroup, timeout time.Duration) bool {
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
}

// validateBaseURL checks the public base URL that email links are built from: an absolute http(s) URL without a trailing
// slash (paths are appended to it), and https in production.
func validateBaseURL(baseURL, environment string) error {
	if baseURL == "" {
		return errors.New("BASE_URL env var is required and must not be empty")
	}

	u, err := url.Parse(baseURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("BASE_URL must be an absolute http(s) URL")
	}

	if strings.HasSuffix(baseURL, "/") {
		return errors.New("BASE_URL must not end with a slash")
	}

	if environment == "production" && u.Scheme != "https" {
		return errors.New("BASE_URL must use https in production")
	}

	return nil
}

func getAppConfig(environment string) (Config, error) {
	cfg := Config{}
	cfg.Env = environment

	var err error
	cfg.Database, err = bootstrap.LoadDatabaseConfig()
	if err != nil {
		return cfg, err
	}

	if err := bootstrap.ValidateRedisConfig(environment); err != nil {
		return cfg, err
	}

	if err := getMailerConfig(&cfg, environment); err != nil {
		return cfg, err
	}

	return cfg, nil
}

func getMailerConfig(cfg *Config, environment string) error {
	cfg.SMTP = SMTP{
		Host:     env.GetStringEnv("SMTP_HOST", "stub"),
		Username: env.GetStringEnv("SMTP_USERNAME", ""),
		Password: env.GetStringEnv("SMTP_PASSWORD", ""),
		Sender:   env.GetStringEnv("SMTP_SENDER", ""),
		Port:     env.GetIntEnv("SMTP_PORT", 587),
	}

	if cfg.SMTP.Host == "" || (cfg.SMTP.Host == "stub" && environment == "production") {
		return errors.New("SMTP_HOST env var is required in production and must not be the stub value")
	}

	if cfg.SMTP.Host == "stub" {
		return nil
	}

	if cfg.SMTP.Username == "" {
		return errors.New("SMTP_USERNAME env var is required and must not be empty")
	}

	if cfg.SMTP.Password == "" {
		return errors.New("SMTP_PASSWORD env var is required and must not be empty")
	}

	if cfg.SMTP.Sender == "" {
		return errors.New("SMTP_SENDER env var is required and must not be empty")
	}

	return nil
}

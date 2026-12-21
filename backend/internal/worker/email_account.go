package worker

import (
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/infrastructure/logger"

	"github.com/redis/go-redis/v9"
)

// NewEmailVerificationWorker returns an EmailWorker configured to handle email verification events.
func NewEmailVerificationWorker(
	queryRunner db.QueryRunner,
	redisClient *redis.Client,
	jsonLogger *logger.Logger,
	m Mailer,
	baseURL string,
) *EmailWorker[events.TokenPayload] {
	return NewEmailWorker(queryRunner, redisClient, jsonLogger, m, baseURL, Config[events.TokenPayload]{
		EventType:       string(events.EventUserRegistered),
		AggregationType: string(events.AggregationTypeEmail),
		Name:            "email_verification",
		Schema:          "email_verification.html",
		SchemaFields:    tokenFields("verificationUrl", "/api/v1/auth/email/verify"),
	})
}

// NewEmailChangeWorker returns an EmailWorker configured to handle email change events.
func NewEmailChangeWorker(
	queryRunner db.QueryRunner,
	redisClient *redis.Client,
	jsonLogger *logger.Logger,
	m Mailer,
	baseURL string,
) *EmailWorker[events.TokenPayload] {
	fields := append(tokenFields("confirmationUrl", "/api/v1/auth/email/change"), SchemaField[events.TokenPayload]{
		Name:  "newEmail",
		Value: func(p events.TokenPayload, _ string) string { return p.Email },
	})

	return NewEmailWorker(queryRunner, redisClient, jsonLogger, m, baseURL, Config[events.TokenPayload]{
		EventType:       string(events.EventEmailChange),
		AggregationType: string(events.AggregationTypeEmail),
		Name:            "email_change",
		Schema:          "email_change.html",
		SchemaFields:    fields,
	})
}

// NewPasswordResetWorker returns an EmailWorker configured to handle password reset events.
func NewPasswordResetWorker(
	queryRunner db.QueryRunner,
	redisClient *redis.Client,
	jsonLogger *logger.Logger,
	m Mailer,
	baseURL string,
) *EmailWorker[events.TokenPayload] {
	return NewEmailWorker(queryRunner, redisClient, jsonLogger, m, baseURL, Config[events.TokenPayload]{
		EventType:       string(events.EventPasswordReset),
		AggregationType: string(events.AggregationTypePassword),
		Name:            "password_reset",
		Schema:          "password_reset.html",
		SchemaFields:    tokenFields("resetUrl", "/api/v1/auth/password/reset"),
	})
}

// NewRegistrationAttemptsWorker returns an EmailWorker configured to handle registration attempt events.
func NewRegistrationAttemptsWorker(
	queryRunner db.QueryRunner,
	redisClient *redis.Client,
	jsonLogger *logger.Logger,
	m Mailer,
	baseURL string,
) *EmailWorker[events.RegistrationAttemptPayload] {
	return NewEmailWorker(queryRunner, redisClient, jsonLogger, m, baseURL, Config[events.RegistrationAttemptPayload]{
		EventType:       string(events.EventRegistrationAttemptOnExistingEmail),
		AggregationType: string(events.AggregationTypeUser),
		Name:            "registration_attempt",
		Schema:          "registration_attempt.html",
		SchemaFields: []SchemaField[events.RegistrationAttemptPayload]{
			{Name: "email", Value: func(p events.RegistrationAttemptPayload, _ string) string { return p.Email }},
			{Name: "name", Value: func(p events.RegistrationAttemptPayload, _ string) string { return p.UserName }},
		},
	})
}

// NewAccountRecoveryWorker returns an EmailWorker configured to handle account recovery events.
func NewAccountRecoveryWorker(
	queryRunner db.QueryRunner,
	redisClient *redis.Client,
	jsonLogger *logger.Logger,
	m Mailer,
	baseURL string,
) *EmailWorker[events.TokenPayload] {
	return NewEmailWorker(queryRunner, redisClient, jsonLogger, m, baseURL, Config[events.TokenPayload]{
		EventType:       string(events.EventAccountRecovery),
		AggregationType: string(events.AggregationTypeAccount),
		Name:            "account_recovery",
		Schema:          "account_recovery.html",
		SchemaFields:    tokenFields("recoveryUrl", "/api/v1/auth/account/recover"),
	})
}

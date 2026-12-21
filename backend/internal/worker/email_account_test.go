package worker

import (
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/shared/testutil"
	"testing"
)

func TestEmailVerificationWorker(t *testing.T) {
	runEmailWorkerCase(t, "email_verification", emailWorkerCase[events.TokenPayload]{
		worker: NewEmailVerificationWorker(EmailDeps{QueryRunner: nil, Redis: nil, Logger: testutil.NewTestLogger(), Mailer: nil, BaseURL: testBaseURL}),
		valid: events.TokenPayload{
			UserID: "user-123", Email: "user@example.com", RawToken: "token", UserName: "John Doe", ExpiresAt: testExpiresAt,
		},
		invalid:     events.TokenPayload{UserID: "user-123", Email: "user@example.com"},
		wantMissing: []string{"RawToken", "UserName", "ExpiresAt"},
		wantKey:     "processed:email_verification:user-123:" + tokenKeyPart,
		wantData: map[string]string{
			"name":            "John Doe",
			"verificationUrl": testBaseURL + "/api/v1/auth/email/verify?token=token",
			"expirationTime":  "2 Jan 2026, 15:04 UTC",
		},
		wantTo: "user@example.com",
	})
}

func TestEmailChangeWorker(t *testing.T) {
	runEmailWorkerCase(t, "email_change", emailWorkerCase[events.TokenPayload]{
		worker: NewEmailChangeWorker(EmailDeps{QueryRunner: nil, Redis: nil, Logger: testutil.NewTestLogger(), Mailer: nil, BaseURL: testBaseURL}),
		valid: events.TokenPayload{
			UserID: "user-123", Email: "new@example.com", RawToken: "token", UserName: "John Doe", ExpiresAt: testExpiresAt,
		},
		invalid:     events.TokenPayload{UserID: "user-123", Email: "new@example.com"},
		wantMissing: []string{"RawToken", "UserName", "ExpiresAt"},
		wantKey:     "processed:email_change:user-123:" + tokenKeyPart,
		wantData: map[string]string{
			"name":            "John Doe",
			"newEmail":        "new@example.com",
			"confirmationUrl": testBaseURL + "/api/v1/auth/email/change?token=token",
			"expirationTime":  "2 Jan 2026, 15:04 UTC",
		},
		wantTo: "new@example.com",
	})
}

func TestPasswordResetWorker(t *testing.T) {
	runEmailWorkerCase(t, "password_reset", emailWorkerCase[events.TokenPayload]{
		worker: NewPasswordResetWorker(EmailDeps{QueryRunner: nil, Redis: nil, Logger: testutil.NewTestLogger(), Mailer: nil, BaseURL: testBaseURL}),
		valid: events.TokenPayload{
			UserID: "user-123", Email: "user@example.com", RawToken: "token", UserName: "John Doe", ExpiresAt: testExpiresAt,
		},
		invalid:     events.TokenPayload{UserID: "user-123", Email: "user@example.com"},
		wantMissing: []string{"RawToken", "UserName", "ExpiresAt"},
		wantKey:     "processed:password_reset:user-123:" + tokenKeyPart,
		wantData: map[string]string{
			"name":           "John Doe",
			"resetUrl":       testBaseURL + "/api/v1/auth/password/reset?token=token",
			"expirationTime": "2 Jan 2026, 15:04 UTC",
		},
		wantTo: "user@example.com",
	})
}

func TestRegistrationAttemptWorker(t *testing.T) {
	runEmailWorkerCase(t, "registration_attempt", emailWorkerCase[events.RegistrationAttemptPayload]{
		worker:      NewRegistrationAttemptsWorker(EmailDeps{QueryRunner: nil, Redis: nil, Logger: testutil.NewTestLogger(), Mailer: nil, BaseURL: testBaseURL}),
		valid:       events.RegistrationAttemptPayload{UserID: "user-123", Email: "user@example.com", UserName: "John Doe"},
		invalid:     events.RegistrationAttemptPayload{UserID: "user-123"},
		wantMissing: []string{"Email", "UserName"},
		wantKey:     "processed:registration_attempt:user-123",
		wantData:    map[string]string{"name": "John Doe", "email": "user@example.com"},
		wantTo:      "user@example.com",
	})
}

func TestAccountRecoveryWorker(t *testing.T) {
	runEmailWorkerCase(t, "account_recovery", emailWorkerCase[events.TokenPayload]{
		worker: NewAccountRecoveryWorker(EmailDeps{QueryRunner: nil, Redis: nil, Logger: testutil.NewTestLogger(), Mailer: nil, BaseURL: testBaseURL}),
		valid: events.TokenPayload{
			UserID: "user-123", Email: "user@example.com", RawToken: "token", UserName: "John Doe", ExpiresAt: testExpiresAt,
		},
		invalid:     events.TokenPayload{UserID: "user-123", Email: "user@example.com"},
		wantMissing: []string{"RawToken", "UserName", "ExpiresAt"},
		wantKey:     "processed:account_recovery:user-123:" + tokenKeyPart,
		wantData: map[string]string{
			"name":           "John Doe",
			"recoveryUrl":    testBaseURL + "/api/v1/auth/account/recover?token=token",
			"expirationTime": "2 Jan 2026, 15:04 UTC",
		},
		wantTo: "user@example.com",
	})
}

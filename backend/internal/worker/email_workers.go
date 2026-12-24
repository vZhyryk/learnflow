package worker

// NewEmailWorkers returns every email-sending worker, so cmd/worker registers them in one place.
func NewEmailWorkers(deps EmailDeps) []Worker {
	return []Worker{
		NewEmailVerificationWorker(deps),
		NewEmailChangeWorker(deps),
		NewPasswordResetWorker(deps),
		NewRegistrationAttemptsWorker(deps),
		NewAccountRecoveryWorker(deps),
		NewAnnouncementDeliveryWorker(deps),
		NewEmailUserBlockWorker(deps),
		NewEmailUserUnBlockWorker(deps),
		NewEmailUserDeleteWorker(deps),
		NewEmailUserRestoreWorker(deps),
		NewEmailGrantAccessWorker(deps),

		NewBookingConsultantChanged(deps),
		NewBookingRescheduleAdmin(deps),
		NewBookingRescheduleUser(deps),

		NewBookingCancelAdmin(deps),
		NewBookingCancelUser(deps),
		NewBookingCreatedAdmin(deps),
		NewBookingCreatedUser(deps),

		NewBookingReminderAdmin(deps),
		NewBookingReminderUser(deps),

		NewFailedJobDigestEmail(deps),
		NewFailedJobCriticalEmail(deps),
	}
}

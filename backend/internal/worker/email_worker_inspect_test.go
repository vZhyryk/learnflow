package worker

// Accessors the registration tests use to inspect how a worker is configured; production code never needs them.

// notificationKind returns the notifications.kind this worker records, or "" when it records nothing.
func (w *EmailWorker[T]) notificationKind() string {
	return w.cfg.NotificationKind
}

// optOut reports whether the recipient can turn this email off, i.e. whether a preference flag is checked before sending.
func (w *EmailWorker[T]) optOut() bool {
	return w.cfg.PrefField != nil
}

// meta returns the Redis list key the worker consumes and its unique config name.
func (w *EmailWorker[T]) meta() (eventType, name string) {
	return w.cfg.EventType, w.cfg.Name
}

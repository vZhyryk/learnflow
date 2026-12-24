package notifications

import (
	"net/http"

	"learnflow_backend/internal/infrastructure/logger"
	notificationsdomain "learnflow_backend/internal/notifications/domain"
	notificationshttp "learnflow_backend/internal/notifications/transport/http"

	"github.com/justinas/alice"
)

// RegisterNotificationsRoutes registers the notifications routes behind authChain.
func RegisterNotificationsRoutes(mux *http.ServeMux, svc notificationsdomain.Service, authChain alice.Chain, jsonLogger *logger.Logger) {
	notificationshttp.NewHTTPHandler(svc, jsonLogger).RegisterRoutes(mux, authChain)
}

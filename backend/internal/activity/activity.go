package activity

import (
	"net/http"

	activitydomain "learnflow_backend/internal/activity/domain"
	activityhttp "learnflow_backend/internal/activity/transport/http"
	"learnflow_backend/internal/infrastructure/logger"

	"github.com/justinas/alice"
)

// RegisterActivityRoutes registers the activity routes behind authChain.
func RegisterActivityRoutes(mux *http.ServeMux, svc activitydomain.Service, authChain alice.Chain, jsonLogger *logger.Logger) {
	activityhttp.NewHTTPHandler(svc, jsonLogger).RegisterRoutes(mux, authChain)
}

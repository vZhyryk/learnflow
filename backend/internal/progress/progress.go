package progress

import (
	"net/http"

	"learnflow_backend/internal/infrastructure/logger"
	progressdomain "learnflow_backend/internal/progress/domain"
	progresshttp "learnflow_backend/internal/progress/transport/http"

	"github.com/justinas/alice"
)

// RegisterProgressRoutes registers the progress routes: userChain for the signed-in user, adminChain for admins and subadmins.
func RegisterProgressRoutes(mux *http.ServeMux, svc progressdomain.Service, userChain, adminChain alice.Chain, jsonLogger *logger.Logger) {
	progresshttp.NewHTTPHandler(svc, jsonLogger).RegisterRoutes(mux, userChain, adminChain)
}

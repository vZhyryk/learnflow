// Package support wires the support chat module.
package support

import (
	"net/http"

	"learnflow_backend/internal/infrastructure/logger"
	"learnflow_backend/internal/infrastructure/metrics"
	"learnflow_backend/internal/infrastructure/ws"
	supportdomain "learnflow_backend/internal/support/domain"
	supporthttp "learnflow_backend/internal/support/transport/http"
	supportws "learnflow_backend/internal/support/transport/ws"

	"github.com/justinas/alice"
)

// Service is everything the support routes call.
type Service interface {
	supportdomain.Service
	supportdomain.SocketService
}

// RegisterSupportRoutes registers the REST and WebSocket routes, each group behind its own chain.
func RegisterSupportRoutes(mux *http.ServeMux, svc Service, hub *ws.Hub, userChain, adminChain, userSocketChain, staffSocketChain alice.Chain, jsonLogger *logger.Logger, socketMetrics *metrics.SocketMetrics) {
	supporthttp.NewHTTPHandler(svc, jsonLogger).RegisterRoutes(mux, userChain, adminChain)
	supportws.NewHandler(svc, hub, jsonLogger).WithMetrics(socketMetrics).RegisterRoutes(mux, userSocketChain, staffSocketChain)
}

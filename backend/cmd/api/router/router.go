// Package router wires all HTTP routes to their handlers.
package router

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"learnflow_backend/cmd/api/app"
	"learnflow_backend/internal/access"
	"learnflow_backend/internal/activity"
	activityrepository "learnflow_backend/internal/activity/repository"
	activityservice "learnflow_backend/internal/activity/service"
	"learnflow_backend/internal/admin"
	adminrepository "learnflow_backend/internal/admin/repository"
	adminservice "learnflow_backend/internal/admin/service"
	"learnflow_backend/internal/article"
	articlerepository "learnflow_backend/internal/article/repository"
	articleservice "learnflow_backend/internal/article/service"
	auditrepository "learnflow_backend/internal/audit/repository"
	"learnflow_backend/internal/auth"
	authdomain "learnflow_backend/internal/auth/domain"
	authrepository "learnflow_backend/internal/auth/repository"
	authservice "learnflow_backend/internal/auth/service"
	authhttp "learnflow_backend/internal/auth/transport/http"
	"learnflow_backend/internal/consultations"
	consultationsdomain "learnflow_backend/internal/consultations/domain"
	consultationsrepository "learnflow_backend/internal/consultations/repository"
	consultationsservice "learnflow_backend/internal/consultations/service"
	"learnflow_backend/internal/content"
	contentrepository "learnflow_backend/internal/content/repository"
	contentservice "learnflow_backend/internal/content/service"
	"learnflow_backend/internal/courses"
	courserepository "learnflow_backend/internal/courses/repository"
	courseservice "learnflow_backend/internal/courses/service"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/infrastructure/helpers"
	"learnflow_backend/internal/infrastructure/ws"
	"learnflow_backend/internal/notes"
	notesrepository "learnflow_backend/internal/notes/repository"
	notesservice "learnflow_backend/internal/notes/service"
	"learnflow_backend/internal/notifications"
	notificationsrepository "learnflow_backend/internal/notifications/repository"
	notificationsservice "learnflow_backend/internal/notifications/service"
	"learnflow_backend/internal/progress"
	progressrepository "learnflow_backend/internal/progress/repository"
	progressservice "learnflow_backend/internal/progress/service"
	"learnflow_backend/internal/review"
	reviewrepository "learnflow_backend/internal/review/repository"
	reviewservice "learnflow_backend/internal/review/service"
	appcontext "learnflow_backend/internal/shared/context"
	"learnflow_backend/internal/shared/tokens"
	"learnflow_backend/internal/support"
	supportrepository "learnflow_backend/internal/support/repository"
	supportservice "learnflow_backend/internal/support/service"
	supportws "learnflow_backend/internal/support/transport/ws"
	"learnflow_backend/internal/users"
	usersrepository "learnflow_backend/internal/users/repository"
	usersservice "learnflow_backend/internal/users/service"

	"github.com/justinas/alice"
)

// RouteHandler holds the compiled ServeMux and a reference to the shared App container.
type RouteHandler struct {
	Router http.Handler
	App    *app.App
	// Hub holds the open sockets; the server closes them on shutdown.
	Hub *ws.Hub
	// Relay links Hub with the other replicas; the server runs it.
	Relay *ws.Relay
	token *tokens.Tokens
}

// NewRouter registers all routes and returns a RouteHandler ready to serve.
func NewRouter(a *app.App) (*RouteHandler, error) {
	router := http.NewServeMux()
	route := &RouteHandler{
		Router: router,
		App:    a,
		token:  tokens.NewTokens(a.Config.Secret.JWTSecret, a.Config.Secret.JWTSecretPrev, a.Config.Secret.JWTIssuer, a.Config.Secret.JWTAudience),
	}

	adminAction := auditrepository.New(a.DB)
	activityRepo := activityrepository.NewRepository(a.DB)

	transactor := db.NewTransactor(a.DB)
	outbox := events.NewOutboxWriter(a.DB)

	chains, sockets := route.buildChains()
	adminStaticWithAuth := chains.StaticWithAuth.Append(route.RequireRole(staffRoles...))
	onlyAdminStaticWithAuth := chains.StaticWithAuth.Append(route.RequireRole(authdomain.RoleAdmin))

	// Auth Routes
	authRepo := authrepository.NewRepository(a.DB)

	authSvc, err := authservice.New(
		authservice.Repos{
			UserRepo:    authRepo,
			SessionRepo: authRepo,
			TokenRepo:   authRepo,
			Transactor:  transactor,
		},
		authservice.Utils{
			Outbox:    outbox,
			Token:     route.token,
			Blocklist: a.Redis,
			Audit:     adminAction,
		},
		authservice.Options{})
	if err != nil {
		return nil, fmt.Errorf("router: NewRouter: %w", err)
	}
	auth.RegisterAuthRoutes(router, authSvc, chains, a.Logger)

	// User Routes
	usersrepo := usersrepository.NewRepository(a.DB)
	userSvc := usersservice.New(usersrepo, usersrepo)
	users.RegisterUsersRoutes(router, userSvc, chains.StaticWithAuth, a.Logger)

	courseRepo, contentRepo := route.registerCatalogRoutes(router, chains, adminStaticWithAuth, adminAction, transactor)

	// Review Routes
	reviewRepo := reviewrepository.NewRepository(a.DB)
	accessChecker := access.New(a.DB)
	reviewSvc := reviewservice.New(reviewRepo, reviewRepo, reviewRepo, transactor, accessChecker, adminAction)
	review.RegisterReviewRoutes(router, reviewSvc, chains.Static, chains.StaticWithAuth, adminStaticWithAuth, a.Logger)

	// Notes Routes
	notesRepo := notesrepository.NewRepository(a.DB)
	notesSvc := notesservice.New(notesRepo, courseRepo, contentRepo, transactor)
	notes.RegisterNotesRoutes(router, notesSvc, chains.StaticWithAuth, a.Logger)

	route.registerUserDataRoutes(router, chains.StaticWithAuth, activityRepo)

	route.registerSupportRoutes(router, adminAction, transactor, chains.StaticWithAuth, adminStaticWithAuth, sockets)

	progressSvc := route.registerProgressRoutes(router, contentRepo, accessChecker, activityRepo, transactor, chains.StaticWithAuth, adminStaticWithAuth)

	consultationSvc, err := route.registerConsultationRoutes(router, adminAction, activityRepo, transactor, outbox, chains.StaticWithAuth, adminStaticWithAuth, onlyAdminStaticWithAuth)
	if err != nil {
		return nil, fmt.Errorf("router: NewRouter: %w", err)
	}

	route.registerAdminRoutes(router, adminservice.Repos{
		ActionRepo:      adminAction,
		SessionRepo:     authRepo,
		CourseRepo:      courseRepo,
		ContentItemRepo: contentRepo,
	}, adminservice.Utils{
		Transactor: transactor,
		Outbox:     outbox,
		Blocklist:  a.Redis,
		Bookings:   consultationSvc,
		Progress:   progressSvc,
	}, adminStaticWithAuth, chains.StaticWithAuth)

	route.registerHelperRoutes(router, chains.Static)

	return route, nil
}

// registerAdminRoutes wires the admin module; repos carries everything but its own repository.
func (route *RouteHandler) registerAdminRoutes(router *http.ServeMux, repos adminservice.Repos, utils adminservice.Utils, adminChain, userChain alice.Chain) {
	adminRepo := adminrepository.NewRepository(route.App.DB)
	repos.AnnounRepo, repos.UserRepo = adminRepo, adminRepo
	admin.RegisterAdminRoutes(router, adminservice.New(repos, utils), adminChain, userChain, route.App.Logger)
}

// registerCatalogRoutes wires the courses, content and articles modules and returns the repositories other modules reuse.
func (route *RouteHandler) registerCatalogRoutes(router *http.ServeMux, chains authhttp.AuthRouteChains, adminChain alice.Chain, adminAction *auditrepository.Audit, transactor *db.PgxTransactor) (courseRepo *courserepository.Repository, contentRepo *contentrepository.Repository) {
	courseRepo = courserepository.NewRepository(route.App.DB)
	courseSvc := courseservice.New(courseRepo, adminAction, transactor)
	courses.RegisterCourseRoutes(router, courseSvc, chains.Static, adminChain, route.App.Logger)

	contentRepo = contentrepository.NewRepository(route.App.DB)
	contentSvc := contentservice.New(contentRepo, adminAction, transactor)
	content.RegisterContentRoutes(router, contentSvc, chains.Static, adminChain, route.App.Logger)

	articleRepo := articlerepository.NewRepository(route.App.DB)
	articleSvc := articleservice.New(articleRepo, adminAction, transactor)
	article.RegisterArticleRoutes(router, articleSvc, chains.Static, adminChain, route.App.Logger)

	return courseRepo, contentRepo
}

// registerUserDataRoutes wires the per-user read modules: the activity history and the in-app notification inbox.
func (route *RouteHandler) registerUserDataRoutes(router *http.ServeMux, authChain alice.Chain, activityRepo *activityrepository.Repository) {
	activity.RegisterActivityRoutes(router, activityservice.New(activityRepo), authChain, route.App.Logger)

	notificationsSvc := notificationsservice.New(notificationsrepository.NewRepository(route.App.DB))
	notifications.RegisterNotificationsRoutes(router, notificationsSvc, authChain, route.App.Logger)
}

// registerSupportRoutes wires the support chat: userChain for the signed-in user, adminChain for admins and subadmins.
func (route *RouteHandler) registerSupportRoutes(router *http.ServeMux, adminAction *auditrepository.Audit, transactor *db.PgxTransactor, userChain, adminChain alice.Chain, sockets socketChains) {
	route.Hub = ws.NewHub()
	route.Relay = ws.NewRelay(route.Hub, route.App.Redis, route.App.Logger, route.App.SocketMetrics)
	svc := supportservice.New(supportrepository.NewRepository(route.App.DB), adminAction, transactor, supportws.NewBroadcaster(route.Relay, route.App.Logger, route.App.SocketMetrics), route.App.Config.SupportReopenWindow)
	support.RegisterSupportRoutes(router, svc, route.Hub, userChain, adminChain, sockets.user, sockets.staff, route.App.Logger, route.App.SocketMetrics)
}

// registerProgressRoutes wires the progress module: userChain for the signed-in user, adminChain for admins and subadmins.
func (route *RouteHandler) registerProgressRoutes(router *http.ServeMux, contentRepo *contentrepository.Repository, accessChecker *access.Checker, activityRepo *activityrepository.Repository, transactor *db.PgxTransactor, userChain, adminChain alice.Chain) *progressservice.Service {
	svc := progressservice.New(progressrepository.NewRepository(route.App.DB), contentRepo, accessChecker, activityRepo, transactor)
	progress.RegisterProgressRoutes(router, svc, userChain, adminChain, route.App.Logger)

	return svc
}

// registerConsultationRoutes wires the consultations module: userChain for clients, adminChain for admins and subadmins, onlyAdminChain for admin-only actions.
func (route *RouteHandler) registerConsultationRoutes(router *http.ServeMux, adminAction consultationsdomain.AdminActionRepository, activityRecorder consultationsdomain.ActivityRecorder, transactor consultationsdomain.Transactor, outbox *events.OutboxWriter, userChain, adminChain, onlyAdminChain alice.Chain) (*consultationsservice.Service, error) {
	slotSchedule, err := consultations.LoadSlotSchedule()
	if err != nil {
		return nil, fmt.Errorf("registerConsultationRoutes: %w", err)
	}

	repo := consultationsrepository.NewRepository(route.App.DB)
	svc := consultationsservice.New(
		consultationsservice.Repos{
			SlotRepo:    repo,
			BriefRepo:   repo,
			BookingRepo: repo,
			ActionRepo:  adminAction,
			ActivityLog: activityRecorder,
		},
		transactor, slotSchedule, outbox)
	consultations.RegisterConsultationsRoutes(router, svc, userChain, adminChain, onlyAdminChain, route.App.Logger)

	return svc, nil
}

// registerHelperRoutes registers the JSON 404 fallback (behind the standard chain) and the health and readiness
// endpoints. Probes get panic recovery and request ids but no request logger; /readiness, which hits the database and
// Redis, also has a per-IP limiter. /metrics is not served here: it has its own listener (see cmd/api/main.go).
func (route *RouteHandler) registerHelperRoutes(router *http.ServeMux, notFoundChain alice.Chain) {
	router.Handle("/", notFoundChain.ThenFunc(func(w http.ResponseWriter, r *http.Request) {
		helpers.LogRespondError(route.App.Logger, r, "not_found_response_write", nil, func() error {
			return helpers.NotFoundResponse(w)
		})
	}))

	probes := alice.New(route.SetIPAddress, route.SetRequestID, route.RecoverPanic)
	readiness := probes.Append(route.NewRouteRateLimiter("readiness", 1, time.Second, 5, ipKey))

	router.Handle("GET /health", probes.ThenFunc(func(w http.ResponseWriter, r *http.Request) {
		helpers.LogRespondError(route.App.Logger, r, "health_response_write", map[string]any{"method": r.Method}, func() error {
			return helpers.WriteJSON(w, http.StatusOK, helpers.Envelope{"status": "ok"}, nil)
		})
	}))

	router.Handle("GET /readiness", readiness.ThenFunc(route.Readiness))
}

const rateLimitBodyLimit = 4_096

// bodyRateLimitKey reads a bounded body via extractField to key the limiter, then resets
// r.Body for downstream handlers. Do NOT add body-reading middleware after this call.
func (route *RouteHandler) bodyRateLimitKey(r *http.Request, extractField func(bodyBytes []byte) (value string, ok bool)) string {
	bodyBytes, err := io.ReadAll(io.LimitReader(r.Body, rateLimitBodyLimit))
	if err != nil {
		return ""
	}

	if err := r.Body.Close(); err != nil {
		route.App.Logger.Error(err, nil)
	}

	if len(bodyBytes) >= rateLimitBodyLimit {
		return "oversized-body"
	}

	r.Body = io.NopCloser(bytes.NewReader(bodyBytes))

	value, ok := extractField(bodyBytes)
	if !ok || value == "" {
		return appcontext.IPAddressFromContext(r.Context())
	}

	return route.rateLimitDigest(value)
}

// rateLimitDigest keys a limiter bucket by an HMAC of value, so a leaked key cannot be reversed by a dictionary of emails.
func (route *RouteHandler) rateLimitDigest(value string) string {
	mac := hmac.New(sha256.New, []byte(route.App.Config.Secret.JWTSecret))
	mac.Write([]byte("ratelimit-key:" + value))

	return hex.EncodeToString(mac.Sum(nil))
}

func (route *RouteHandler) getEmailFromBody(r *http.Request) string {
	return route.bodyRateLimitKey(r, func(bodyBytes []byte) (string, bool) {
		var req authdomain.RequestPasswordResetRequest
		if err := json.Unmarshal(bodyBytes, &req); err != nil {
			return "", false
		}
		return strings.ToLower(strings.TrimSpace(req.Email)), true
	})
}

func (route *RouteHandler) getTokenFromBody(r *http.Request) string {
	return route.bodyRateLimitKey(r, func(bodyBytes []byte) (string, bool) {
		var req authdomain.VerifyEmailRequest
		if err := json.Unmarshal(bodyBytes, &req); err != nil {
			return "", false
		}
		return req.Token, true
	})
}

func ipKey(r *http.Request) string {
	return appcontext.IPAddressFromContext(r.Context())
}

func (route *RouteHandler) ipEmailKey(r *http.Request) string {
	return ipKey(r) + ":" + route.getEmailFromBody(r)
}

func (route *RouteHandler) ipTokenKey(r *http.Request) string {
	return ipKey(r) + ":" + route.getTokenFromBody(r)
}

// socketChains are the middleware chains of the WebSocket upgrades.
type socketChains struct{ user, staff alice.Chain }

// buildChains sets up the auth route limits; login and password reset also have a looser per-IP limit,
// so one IP cannot try endless different emails.
func (route *RouteHandler) buildChains() (authhttp.AuthRouteChains, socketChains) {
	cfg := route.App.Config.Limiter

	static := route.NewRouteRateLimiter("static", cfg.Rps, time.Second, cfg.Burst, ipKey)
	register := route.NewRouteRateLimiter("register", 3, time.Hour, 3, ipKey)
	emailVerify := route.NewRouteRateLimiter("email_verify", 3, time.Hour, 3, route.ipTokenKey)

	loginPerIP := route.NewRouteRateLimiter("login_ip", 20, time.Minute, 20, ipKey)
	loginPerEmail := route.NewRouteRateLimiter("login", 5, time.Minute, 5, route.ipEmailKey)

	resetPerIP := route.NewRouteRateLimiter("password_reset_ip", 10, time.Hour, 10, ipKey)
	resetPerEmail := route.NewRouteRateLimiter("password_reset", 2, time.Hour, 2, route.ipEmailKey)

	sockets := socketChains{
		user:  route.SetSocketChain(static).Append(route.AuthenticateUserSocket),
		staff: route.SetSocketChain(static).Append(route.AuthenticateStaffSocket),
	}

	return authhttp.AuthRouteChains{
		Static:         route.SetChain(static),
		Login:          route.SetChain(loginPerIP, loginPerEmail),
		Register:       route.SetChain(register),
		PassReset:      route.SetChain(resetPerIP, resetPerEmail),
		EmailVerify:    route.SetChain(emailVerify),
		StaticWithAuth: route.SetChain(static).Append(route.AuthenticateUser),
	}, sockets
}

// Readiness checks DB and Redis connectivity and returns 200 if the service is ready to handle traffic.
func (route *RouteHandler) Readiness(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	if err := route.App.DB.Ping(ctx); err != nil {
		route.writeReadiness(w, http.StatusServiceUnavailable, helpers.Envelope{"status": "unavailable", "reason": "database"})
		return
	}
	if err := route.App.Redis.Raw().Ping(ctx).Err(); err != nil {
		route.writeReadiness(w, http.StatusServiceUnavailable, helpers.Envelope{"status": "unavailable", "reason": "redis"})
		return
	}

	route.writeReadiness(w, http.StatusOK, helpers.Envelope{"status": "ready"})
}

func (route *RouteHandler) writeReadiness(w http.ResponseWriter, status int, envelope helpers.Envelope) {
	if err := helpers.WriteJSON(w, status, envelope, nil); err != nil {
		route.App.Logger.Error(err, map[string]any{"status": status, "envelope": envelope})
	}
}

// SetChain builds the standard middleware chain, inserting the limiters (in order) for rate limiting.
// RecoverPanic sits right after the request-scoped setup so a recovered panic carries the request ID and IP,
// and RequestMetrics and RequestLogger still see the resulting 500. CORS precedes the limiters so a 429 is readable.
func (route *RouteHandler) SetChain(limiters ...alice.Constructor) alice.Chain {
	return alice.New(route.SetIPAddress, route.SetRequestID, route.RequestMetrics, route.RequestLogger, route.RecoverPanic).
		Append(route.EnableCORS, route.RejectNULBytes).
		Append(limiters...).
		Append(route.Timeout, route.SetSecurityHeaders)
}

// SetSocketChain is SetChain without what a hijacked connection cannot use: CORS, timeout, headers and metrics.
func (route *RouteHandler) SetSocketChain(limiters ...alice.Constructor) alice.Chain {
	return alice.New(route.SetIPAddress, route.SetRequestID, route.RequestLogger, route.RecoverPanic).
		Append(limiters...)
}

package router

import (
	"context"
	"errors"
	"fmt"
	authdomain "learnflow_backend/internal/auth/domain"
	"learnflow_backend/internal/infrastructure/helpers"
	"learnflow_backend/internal/infrastructure/ws"
	appcontext "learnflow_backend/internal/shared/context"
	"learnflow_backend/internal/shared/rediskeys"
	"maps"
	"net"
	"net/http"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/golang-jwt/jwt/v5"
)

const blocklistKeys = rediskeys.UserBlockedPrefix + "|" + rediskeys.JTIBlockedPrefix + "|" + rediskeys.TokensRevokedBeforePrefix

// RecoverPanic recovers from panics, logs the error, and returns a 500 response.
// It must run after SetIPAddress and SetRequestID so the log entry can carry both.
func (routes *RouteHandler) RecoverPanic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if err := recover(); err != nil {
				w.Header().Set("Connection", "close")
				routes.App.Logger.Error(fmt.Errorf("panic: %v", err), map[string]any{
					"method":     r.Method,
					"url":        r.URL.Path,
					"ip":         appcontext.IPAddressFromContext(r.Context()),
					"request_id": appcontext.RequestIDFromContext(r.Context()),
					"stack":      string(debug.Stack()),
				})

				helpers.LogRespondError(routes.App.Logger, r, "panic_response_write", map[string]any{"method": r.Method, "url": r.URL.Path}, func() error {
					return helpers.WriteJSON(w, http.StatusInternalServerError, helpers.Envelope{"error": "internal server error"}, nil)
				})
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// EnableCORS sets CORS headers for trusted origins and handles preflight requests.
func (routes *RouteHandler) EnableCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Origin")
		w.Header().Add("Vary", "Cookie")
		w.Header().Add("Vary", "Access-Control-Request-Method")
		w.Header().Add("Vary", "Access-Control-Request-Headers")
		w.Header().Add("Vary", "Accept-Encoding")

		origin := r.Header.Get("Origin")

		if origin != "" {
			if _, ok := routes.App.Config.Cors.TrustedOrigins[origin]; ok {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Allow-Credentials", "true")

				if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
					w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
					w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
					w.Header().Set("Access-Control-Max-Age", "86400")
					w.WriteHeader(http.StatusOK)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// SetSecurityHeaders sets basic HTTP security headers on every response.
func (routes *RouteHandler) SetSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; script-src 'self' 'wasm-unsafe-eval'")
		w.Header().Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains; preload")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Pragma", "no-store")
		next.ServeHTTP(w, r)
	})
}

// NewRouteRateLimiter creates a Redis-backed token-bucket rate limiter middleware that allows `requests` per
// `duration` on average, with up to `burst` requests accepted back to back. name keeps its buckets apart from other limiters.
func (route *RouteHandler) NewRouteRateLimiter(name string, requests float64, duration time.Duration, burst int, getKeyFunc func(*http.Request) string) func(next http.Handler) http.Handler {
	rate := refillRate(requests, duration)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !route.App.Config.Limiter.Enabled {
				next.ServeHTTP(w, r)
				return
			}

			key := rediskeys.RateLimit(name, getKeyFunc(r))
			allowed, err := route.redisRateLimit(r.Context(), key, rate, burst, duration)
			if err != nil {
				route.respondRateLimiterError(w, r, err)
				return
			}
			if !allowed {
				route.respondRateLimitExceeded(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// respondRateLimiterError logs the underlying Redis/rate-limiter failure and writes a 500.
// The bucket key is deliberately not logged: it embeds a digest of the client's email or token.
func (route *RouteHandler) respondRateLimiterError(w http.ResponseWriter, r *http.Request, err error) {
	route.App.Logger.Error(fmt.Errorf("rate limiter: %w", err), map[string]any{
		"method":     r.Method,
		"path":       r.URL.Path,
		"ip":         appcontext.IPAddressFromContext(r.Context()),
		"request_id": appcontext.RequestIDFromContext(r.Context()),
	})
	helpers.LogRespondError(route.App.Logger, r, "rate_limiter_error_response_write", map[string]any{"method": r.Method}, func() error {
		return helpers.ServerErrorResponse(w)
	})
}

// respondRateLimitExceeded writes a 429 for a request that exhausted its rate-limit bucket.
func (route *RouteHandler) respondRateLimitExceeded(w http.ResponseWriter, r *http.Request) {
	helpers.LogRespondError(route.App.Logger, r, "rate_limit_exceeded_response_write", map[string]any{"method": r.Method}, func() error {
		return helpers.RateLimitExceededResponse(w)
	})
}

// Timeout enforces Config.Timeouts.RequestTimeout by wrapping the request context.
func (route *RouteHandler) Timeout(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), route.App.Config.Timeouts.RequestTimeout)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// statusResponseWriter remembers the status the client got: the first one, as net/http ignores later WriteHeader calls.
type statusResponseWriter struct {
	http.ResponseWriter
	status int
	wrote  bool
}

// wrapStatus returns w when an outer middleware already wraps it, so one writer serves the metrics and the logger.
func wrapStatus(w http.ResponseWriter) *statusResponseWriter {
	if sw, ok := w.(*statusResponseWriter); ok {
		return sw
	}

	return &statusResponseWriter{ResponseWriter: w, status: http.StatusOK}
}

func (sw *statusResponseWriter) WriteHeader(code int) {
	if !sw.wrote {
		sw.status, sw.wrote = code, true
	}
	sw.ResponseWriter.WriteHeader(code)
}

func (sw *statusResponseWriter) Write(b []byte) (int, error) {
	sw.wrote = true
	return sw.ResponseWriter.Write(b)
}

func (sw *statusResponseWriter) Unwrap() http.ResponseWriter {
	return sw.ResponseWriter
}

// RequestMetrics counts every request by method, route pattern and status, and times it. It runs outside RecoverPanic,
// so a recovered panic is counted as the 500 it became; the route pattern is set by the mux before the chain starts.
func (routes *RouteHandler) RequestMetrics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		end := routes.App.Metrics.Begin()
		sw := wrapStatus(w)
		defer func() { end(r.Method, r.Pattern, sw.status) }()

		next.ServeHTTP(sw, r)
	})
}

// RequestLogger logs completed HTTP requests with method, path, status, elapsed time, IP, and request ID.
func (routes *RouteHandler) RequestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now().UTC()
		sw := wrapStatus(w)

		next.ServeHTTP(sw, r)

		routes.App.Logger.Info("request", map[string]any{
			"method":     r.Method,
			"path":       r.URL.Path,
			"status":     sw.status,
			"elapsed_ms": time.Since(start).Milliseconds(),
			"ip":         appcontext.IPAddressFromContext(r.Context()),
			"request_id": appcontext.RequestIDFromContext(r.Context()),
		})
	})
}

// AuthenticateUser validates the JWT token from Authorization header and sets user in context.
func (route *RouteHandler) AuthenticateUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.SplitN(r.Header.Get("Authorization"), " ", 2)
		authProps := map[string]any{"method": r.Method, "ip": appcontext.IPAddressFromContext(r.Context())}

		if len(parts) != 2 || parts[0] != "Bearer" {
			helpers.LogRespondError(route.App.Logger, r, "auth_missing_bearer_response_write", authProps, func() error {
				return helpers.InvalidCredentialsResponse(w)
			})
			return
		}

		id, blocked, err := route.VerifyToken(r.Context(), parts[1])
		if errors.Is(err, authdomain.ErrInvalidToken) {
			helpers.LogRespondError(route.App.Logger, r, "auth_invalid_token_response_write", authProps, func() error {
				return helpers.InvalidCredentialsResponse(w)
			})
			return
		}

		answered := route.authUserRedis(w, r, map[string]any{"user_id": id.User.ID, "jti": id.JTI},
			func() (bool, string, error) { return blocked, blocklistKeys, err })
		if answered {
			return
		}

		ctx := r.Context()
		ctx = appcontext.WithUser(ctx, id.User)
		ctx = appcontext.WithJTI(ctx, id.JTI)
		ctx = appcontext.WithAccessTokenExpiresAt(ctx, id.ExpiresAt)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// AuthenticateUserSocket upgrades the request and puts an authenticated ws.Session into the context.
func (route *RouteHandler) AuthenticateUserSocket(next http.Handler) http.Handler {
	return route.authenticateSocket(route.VerifyToken, next)
}

// AuthenticateStaffSocket is AuthenticateUserSocket for admins and subadmins whose role is not revoked.
func (route *RouteHandler) AuthenticateStaffSocket(next http.Handler) http.Handler {
	return route.authenticateSocket(route.verifyStaffToken, next)
}

// socketOptions lets the CORS trusted origins open a socket besides the API's own host.
func (route *RouteHandler) socketOptions() *websocket.AcceptOptions {
	return &websocket.AcceptOptions{OriginPatterns: slices.Collect(maps.Keys(route.App.Config.Cors.TrustedOrigins))}
}

// verifyStaffToken reports a non-staff or revoked role as blocked, so the connection closes as unauthorized.
func (route *RouteHandler) verifyStaffToken(ctx context.Context, token string) (authdomain.Identity, bool, error) {
	id, blocked, err := route.VerifyToken(ctx, token)
	if err != nil || blocked {
		return id, blocked, err
	}
	revoked, err := route.checkRole(ctx, id.User, staffRoles)
	if errors.Is(err, errRoleForbidden) {
		return id, true, nil
	}

	return id, revoked, err
}

func (route *RouteHandler) authenticateSocket(verify ws.VerifyFunc, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, route.socketOptions())
		if err != nil {
			route.App.Logger.Error(fmt.Errorf("auth_socket_accept_failed: %w", err), map[string]any{
				"method":     r.Method,
				"path":       r.URL.Path,
				"ip":         appcontext.IPAddressFromContext(r.Context()),
				"request_id": appcontext.RequestIDFromContext(r.Context()),
				"err":        err,
			})
			return
		}
		defer ws.CloseNow(conn, route.App.Logger, r)

		// Cancelling stops the session's token recheck when the handler returns.
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()

		session, err := ws.Authenticate(ctx, conn, route.App.Logger, r, verify)
		if err != nil {
			if !errors.Is(err, ws.ErrClient) {
				route.App.Logger.Error(err, map[string]any{
					"path":       r.URL.Path,
					"ip":         appcontext.IPAddressFromContext(ctx),
					"request_id": appcontext.RequestIDFromContext(ctx),
				})
			}
			return
		}

		next.ServeHTTP(w, r.WithContext(ws.WithSession(ctx, session)))
	})
}

// authRejectProps builds the log properties for a request rejected by the Redis checks; subject carries user_id/jti.
func authRejectProps(r *http.Request, subject map[string]any, key string) map[string]any {
	props := map[string]any{
		"method":        r.Method,
		"path":          r.URL.Path,
		"ip":            appcontext.IPAddressFromContext(r.Context()),
		"request_id":    appcontext.RequestIDFromContext(r.Context()),
		"blocklist_key": key,
	}
	for k, v := range subject {
		props[k] = v
	}

	return props
}

// authUserRedis runs one Redis check and answers 401 (blocked) or 500 (check failed, fail closed); true means the
// request was already answered. A 401 is not logged (4xx rule); subject (user_id/jti) goes into the 500 log.
func (route *RouteHandler) authUserRedis(w http.ResponseWriter, r *http.Request, subject map[string]any, fn func() (bool, string, error)) (answered bool) {
	blocked, key, err := fn()
	if err != nil {
		route.App.Logger.Error(fmt.Errorf("router.authUserRedis: %s: %w", key, err), authRejectProps(r, subject, key))
		helpers.LogRespondError(route.App.Logger, r, "auth_redis_error_response_write", map[string]any{
			"method":     r.Method,
			"request_id": appcontext.RequestIDFromContext(r.Context()),
		}, func() error {
			return helpers.ServerErrorResponse(w)
		})
		return true
	}
	if blocked {
		helpers.LogRespondError(route.App.Logger, r, "auth_blocked_response_write", map[string]any{"method": r.Method}, func() error {
			return helpers.InvalidCredentialsResponse(w)
		})
		return true
	}

	return false
}

// SetIPAddress extracts the client IP from headers and stores it in context.
func (routes *RouteHandler) SetIPAddress(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := realClientIP(r, routes.App.Config.TrustedProxies)
		ctx := appcontext.WithIPAddress(r.Context(), ip)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func realClientIP(r *http.Request, trustedProxies []net.IPNet) string {
	remoteIP, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	ip := net.ParseIP(remoteIP)

	for _, cidr := range trustedProxies {
		if cidr.Contains(ip) {
			if client := ipFromProxyHeaders(r); client != "" {
				return client
			}
			break
		}
	}
	return remoteIP
}

// ipFromProxyHeaders takes the leftmost X-Forwarded-For entry, so the trusted proxy must overwrite the header rather
// than append to it: otherwise the leftmost value is whatever the client sent.
func ipFromProxyHeaders(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if ip := parseIP(strings.Split(xff, ",")[0]); ip != "" {
			return ip
		}
	}
	if xri := r.Header.Get("X-Real-Ip"); xri != "" {
		return parseIP(xri)
	}
	return ""
}

func parseIP(s string) string {
	if parsed := net.ParseIP(strings.TrimSpace(s)); parsed != nil {
		return parsed.String()
	}
	return ""
}

const requestIDHeader = "X-Request-ID"

// SetRequestID generates a fresh request ID and stores it in context and response headers.
// An incoming X-Request-ID is deliberately ignored: it is client-controlled and would reach logs unvalidated.
func (routes *RouteHandler) SetRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := appcontext.NewRequestID()
		w.Header().Set(requestIDHeader, requestID)
		ctx := appcontext.WithRequestID(r.Context(), requestID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// RequireRole returns middleware that rejects requests unless the authenticated user's
// role is one of allowed. Must run after AuthenticateUser.
func (route *RouteHandler) RequireRole(allowed ...authdomain.UserRole) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, ok := appcontext.UserFromContext(r.Context())
			if !ok {
				helpers.LogRespondError(route.App.Logger, r, "require_role_no_user", nil, func() error {
					return helpers.InvalidCredentialsResponse(w)
				})
				return
			}

			if !route.roleAllowed(w, r, user, allowed) {
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// staffRoles are the roles of the admin routes and the staff socket.
var staffRoles = []authdomain.UserRole{authdomain.RoleAdmin, authdomain.RoleSubAdmin}

var errRoleForbidden = errors.New("role is not allowed")

// checkRole is the role rule shared by REST and sockets: errRoleForbidden for a role outside allowed, otherwise
// whether the role has been revoked.
func (route *RouteHandler) checkRole(ctx context.Context, user *authdomain.User, allowed []authdomain.UserRole) (revoked bool, err error) {
	if !slices.Contains(allowed, user.Role) {
		return false, errRoleForbidden
	}

	return route.App.Redis.IsUserRoleRevoked(ctx, user.ID)
}

// roleAllowed reports whether the user's role is allowed and not revoked; otherwise it has already answered the request.
func (route *RouteHandler) roleAllowed(w http.ResponseWriter, r *http.Request, user *authdomain.User, allowed []authdomain.UserRole) bool {
	revoked, err := route.checkRole(r.Context(), user, allowed)
	if errors.Is(err, errRoleForbidden) {
		helpers.LogRespondError(route.App.Logger, r, "require_role_forbidden", map[string]any{"user_id": user.ID, "role": user.Role}, func() error {
			return helpers.ForbiddenResponse(w, helpers.Envelope{"error": "forbidden", "code": "forbidden"})
		})

		return false
	}

	answered := route.authUserRedis(w, r, map[string]any{"user_id": user.ID},
		func() (bool, string, error) { return revoked, rediskeys.UserRoleRevokedPrefix, err })

	return !answered
}

// RejectNULBytes answers 400 to a path or query holding %00, which Postgres text cannot store and would turn into a 500.
func (route *RouteHandler) RejectNULBytes(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.ContainsRune(r.URL.Path, 0) || strings.Contains(r.URL.RawQuery, "%00") {
			helpers.LogRespondError(route.App.Logger, r, "nul_byte_response_write", map[string]any{"method": r.Method}, func() error {
				return helpers.WriteJSON(w, http.StatusBadRequest, helpers.Envelope{"error": "request must not contain null characters"}, nil)
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// VerifyToken checks the signature and the blocklist and answers nobody, so REST and sockets share it.
func (route *RouteHandler) VerifyToken(ctx context.Context, token string) (id authdomain.Identity, blocked bool, err error) {
	claims, err := route.token.ValidateToken(token)
	if errors.Is(err, jwt.ErrTokenExpired) {
		return authdomain.Identity{}, false, fmt.Errorf("%w: %w", authdomain.ErrInvalidToken, authdomain.ErrTokenExpired)
	}
	if err != nil {
		return authdomain.Identity{}, false, authdomain.ErrInvalidToken
	}

	id = authdomain.Identity{
		User:      &authdomain.User{ID: claims.Subject, Role: authdomain.UserRole(claims.Role)},
		JTI:       claims.ID,
		ExpiresAt: claims.ExpiresAt.Time,
	}
	blocked, err = route.App.Redis.IsBlocked(ctx, claims.Subject, claims.ID, claims.IssuedAt.Time)

	return id, blocked, err
}

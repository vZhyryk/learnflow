package authservice

import (
	"fmt"
	"time"

	authdomain "learnflow_backend/internal/auth/domain"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/shared/tokens"

	"golang.org/x/crypto/bcrypt"
)

// refreshTokenTTL drives refresh-token expiry (access tokens use tokens.AccessTokenTTL); the rest bound
// single-use action tokens (verify/reset/change/recover) emailed to the user before they expire.
const (
	refreshTokenTTL           = 7 * 24 * time.Hour
	emailVerificationTokenTTL = 24 * time.Hour
	passwordResetTokenTTL     = 1 * time.Hour
	emailChangeTokenTTL       = 1 * time.Hour
	emailChangeCooldown       = time.Minute
	accountRecoverTokenTTL    = 24 * time.Hour

	hashDefaultCost = 12
)

// Service implements the auth domain Service interface.
type Service struct {
	userRepo          authdomain.UserRepository
	sessionRepo       authdomain.SessionRepository
	tokenRepo         authdomain.TokenRepository
	transactor        authdomain.Transactor
	outbox            *events.OutboxWriter
	dummyPasswordHash []byte
	// compareHash is bcrypt.CompareHashAndPassword; a field so tests can spy on it without touching package state.
	compareHash func(hashedPassword, password []byte) error
	cost        int
	token       *tokens.Tokens
	blocklist   authdomain.TokenBlocklist
	audit       authdomain.Audit
}

// Repos groups the repository dependencies required by the auth Service.
type Repos struct {
	UserRepo    authdomain.UserRepository
	SessionRepo authdomain.SessionRepository
	TokenRepo   authdomain.TokenRepository
	Transactor  authdomain.Transactor
}

// Utils groups the infrastructure utilities required by the auth Service.
type Utils struct {
	Outbox    *events.OutboxWriter
	Token     *tokens.Tokens
	Blocklist authdomain.TokenBlocklist
	Audit     authdomain.Audit
}

// New returns a new auth Service with the given repositories and configuration.
func New(
	repos Repos,
	utils Utils,
	opts Options,
) (*Service, error) {
	cost := opts.BcryptCost
	if cost == 0 {
		cost = hashDefaultCost
	}
	// "dummy" is a placeholder, not a credential — only used so Login's user-not-found
	// path still runs a real bcrypt comparison, keeping timing indistinguishable.
	dummyPasswordHash, err := bcrypt.GenerateFromPassword([]byte("dummy"), cost)
	if err != nil {
		return nil, fmt.Errorf("authservice.New: generate dummy hash: %w", err)
	}

	service := &Service{
		userRepo:          repos.UserRepo,
		sessionRepo:       repos.SessionRepo,
		tokenRepo:         repos.TokenRepo,
		transactor:        repos.Transactor,
		outbox:            utils.Outbox,
		token:             utils.Token,
		blocklist:         utils.Blocklist,
		cost:              cost,
		dummyPasswordHash: dummyPasswordHash,
		compareHash:       bcrypt.CompareHashAndPassword,
		audit:             utils.Audit,
	}

	return service, nil
}

// Options configures optional parameters for the auth Service.
type Options struct {
	BcryptCost int // default hashDefaultCost (12), bcrypt.MinCost (4) in tests
}

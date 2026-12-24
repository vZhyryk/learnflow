package authservice

import (
	"context"
	"errors"
	"fmt"
	authdomain "learnflow_backend/internal/auth/domain"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/shared/tokens"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// InitiatePasswordReset sends a password reset token to the user's email.
func (s *Service) InitiatePasswordReset(ctx context.Context, req authdomain.RequestPasswordResetRequest) error {
	return s.transactor.InTransaction(ctx, func(ctx context.Context) error {
		user, err := s.userRepo.GetUserByEmail(ctx, req.Email)
		if err != nil && !errors.Is(err, authdomain.ErrUserNotFound) {
			return fmt.Errorf("init_password_reset: get user: %w", err)
		}

		if errors.Is(err, authdomain.ErrUserNotFound) {
			return nil
		}

		userProfile, err := s.userRepo.GetUserProfileByUserID(ctx, user.ID)
		if err != nil && !errors.Is(err, authdomain.ErrUserNotFound) {
			return fmt.Errorf("init_password_reset: get user profile: %w", err)
		}

		// A missing profile must not stop the reset; the email payload requires a name.
		firstName := "User"
		if userProfile != nil {
			firstName = userProfile.FirstName
		}

		return s.emitTokenEvent(ctx, user.ID, passwordResetTokenTTL, events.AggregationTypePassword, events.EventPasswordReset,
			func(ctx context.Context, rawToken, hashToken string, expiresAt time.Time) (any, error) {
				token := &authdomain.PasswordResetToken{
					TokenBase: authdomain.TokenBase{
						UserID:    user.ID,
						TokenHash: hashToken,
						ExpiresAt: expiresAt,
					},
				}

				_, err := s.tokenRepo.CreatePasswordResetToken(ctx, token)
				if err != nil {
					return nil, fmt.Errorf("init_password_reset: create token: %w", err)
				}

				return newTokenPayload(user.ID, user.Email, firstName, rawToken, expiresAt), nil
			},
		)
	})
}

// ResetPassword sets a new password using the provided reset token.
func (s *Service) ResetPassword(ctx context.Context, req authdomain.ResetPasswordRequest) error {
	tokenHash := tokens.MakeHash(req.Token)

	return s.transactor.InTransaction(ctx, func(ctx context.Context) error {
		token, err := s.tokenRepo.GetPasswordResetToken(ctx, tokenHash)
		if err != nil {
			return fmt.Errorf("reset_password: get token: %w", err)
		}

		if token.IsExpired() {
			return authdomain.ErrTokenExpired
		}

		user, err := s.userRepo.GetUserByID(ctx, token.UserID)
		if err != nil {
			return fmt.Errorf("reset_password: get user: %w", err)
		}

		passwordHash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), s.cost)
		if err != nil {
			return fmt.Errorf("reset_password: hash password: %w", err)
		}

		if err := s.applyNewPassword(ctx, user.ID, string(passwordHash), tokenHash); err != nil {
			return err
		}

		revokeErr := s.sessionRepo.RevokeAllUserSessions(ctx, user.ID, nil, authdomain.RevokeReasonPasswordReset)
		if revokeErr != nil {
			return fmt.Errorf("reset_password: revoke sessions: %w", revokeErr)
		}

		return s.revokeAllUserTokens(ctx, "reset_password", user.ID)
	})
}

// applyNewPassword stores the hash, consumes the token and lifts any login lock: the owner proved control of the mailbox.
func (s *Service) applyNewPassword(ctx context.Context, userID, passwordHash, tokenHash string) error {
	if err := s.userRepo.UpdatePasswordHash(ctx, userID, passwordHash); err != nil {
		return fmt.Errorf("reset_password: update hash: %w", err)
	}

	if err := s.tokenRepo.MarkPasswordResetTokenUsed(ctx, tokenHash); err != nil {
		return fmt.Errorf("reset_password: mark token used: %w", err)
	}

	if err := s.userRepo.ResetFailedLogin(ctx, userID); err != nil {
		return fmt.Errorf("reset_password: reset failed logins: %w", err)
	}

	return nil
}

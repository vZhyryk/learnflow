package authservice

import (
	"context"
	"errors"
	authdomain "learnflow_backend/internal/auth/domain"
	"learnflow_backend/internal/shared/testutil"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	. "github.com/smartystreets/goconvey/convey"
)

func registerExistingUser() *authdomain.User {
	return &authdomain.User{ID: TestUserID, Email: "user@example.com"}
}

func fakeRegisterRequest() authdomain.RegisterRequest {
	return authdomain.RegisterRequest{Email: "user@example.com", Password: "password123"}
}

func createEmailVerificationToken(_ context.Context, t *authdomain.EmailVerificationToken) (*authdomain.EmailVerificationToken, error) {
	return t, nil
}

func TestRegisterExistingEmailLookupFailures(t *testing.T) {
	Convey("Given an auth service", t, func() {
		Convey("When checking for an existing user fails unexpectedly", func() {
			uRepo := &mockUserRepo{
				getDeletedUserByEmail: noDeletedUser,
				getUserByEmail: func(_ context.Context, _ string) (*authdomain.User, error) {
					return nil, testutil.ErrDBUnexpected
				},
			}
			srv := newTestService(uRepo, nil, nil, nil, nil)

			_, err := srv.Register(context.Background(), fakeRegisterRequest())

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "get user by email")
		})

		Convey("When the email is already registered and the profile lookup fails", func() {
			uRepo := &mockUserRepo{
				getDeletedUserByEmail: noDeletedUser,
				getUserByEmail: func(_ context.Context, _ string) (*authdomain.User, error) {
					return registerExistingUser(), nil
				},
				getUserProfileByUserID: func(_ context.Context, _ string) (*authdomain.UserProfile, error) {
					return nil, testutil.ErrDBUnexpected
				},
			}
			srv := newTestService(uRepo, nil, nil, nil, nil)

			_, err := srv.Register(context.Background(), fakeRegisterRequest())

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "get user profile")
		})
	})
}

func TestRegisterExistingEmailNotifyGuard(t *testing.T) {
	Convey("Given an auth service", t, func() {
		Convey("When the email is already registered and notifying the user fails", func() {
			uRepo := &mockUserRepo{
				getDeletedUserByEmail: noDeletedUser,
				getUserByEmail: func(_ context.Context, _ string) (*authdomain.User, error) {
					return registerExistingUser(), nil
				},
				getUserProfileByUserID: func(_ context.Context, _ string) (*authdomain.UserProfile, error) {
					return &authdomain.UserProfile{UserID: TestUserID}, nil
				},
			}
			srv := newTestService(uRepo, nil, nil, testutil.NewFailingOutbox(testutil.ErrDBUnexpected), nil)

			_, err := srv.Register(context.Background(), fakeRegisterRequest())

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "inform user")
		})

		Convey("When the email is already registered (email-enumeration guard)", func() {
			var captured []any
			uRepo := &mockUserRepo{
				getDeletedUserByEmail: noDeletedUser,
				getUserByEmail: func(_ context.Context, _ string) (*authdomain.User, error) {
					return registerExistingUser(), nil
				},
				getUserProfileByUserID: func(_ context.Context, _ string) (*authdomain.UserProfile, error) {
					aliceName := "Alice"
					return &authdomain.UserProfile{UserID: TestUserID, FirstName: aliceName}, nil
				},
			}
			srv := newTestService(uRepo, nil, nil, testutil.NewCapturingOutbox(&captured), nil)

			id, err := srv.Register(context.Background(), fakeRegisterRequest())

			So(errors.Is(err, authdomain.ErrUserAlreadyExists), ShouldBeTrue)
			So(id, ShouldBeEmpty)
			So(captured, ShouldNotBeEmpty)
			So(captured[0], ShouldEqual, "user")
			So(captured[1], ShouldEqual, TestUserID)
			So(captured[3], ShouldContainSubstring, `"user_name":"Alice"`)
		})
	})
}

// TestRegisterConstantTimeUserEnumeration covers the timing mitigation on Register: an already
// registered email must still pay for a bcrypt comparison, so the 202 response time does not reveal
// whether the email exists. It spies on the service compareHash field instead of timing.
func TestRegisterConstantTimeUserEnumeration(t *testing.T) {
	Convey("Given an auth service", t, func() {
		var calls int
		var lastHash, lastPassword []byte
		spy := func(hashedPassword, password []byte) error {
			calls++
			lastHash, lastPassword = hashedPassword, password
			return bcrypt.CompareHashAndPassword(hashedPassword, password)
		}

		Convey("When the email is already registered, the dummy bcrypt comparison still runs", func() {
			uRepo := &mockUserRepo{
				getDeletedUserByEmail: noDeletedUser,
				getUserByEmail: func(_ context.Context, _ string) (*authdomain.User, error) {
					return registerExistingUser(), nil
				},
				getUserProfileByUserID: func(_ context.Context, _ string) (*authdomain.UserProfile, error) {
					return &authdomain.UserProfile{UserID: TestUserID}, nil
				},
			}
			srv := newTestService(uRepo, nil, nil, testutil.NewNoopOutbox(), nil)
			srv.compareHash = spy
			req := fakeRegisterRequest()

			_, err := srv.Register(context.Background(), req)

			So(errors.Is(err, authdomain.ErrUserAlreadyExists), ShouldBeTrue)
			So(calls, ShouldEqual, 1)
			So(lastHash, ShouldResemble, srv.dummyPasswordHash)
			So(string(lastPassword), ShouldEqual, req.Password)
		})

		Convey("When the email is new, the dummy comparison is not used (the real hashing pays the cost)", func() {
			uRepo := newRegisterNewUserRepo()
			uRepo.createUser = func(_ context.Context, _ *authdomain.User) (string, error) {
				return "", testutil.ErrDBUnexpected
			}
			srv := newTestService(uRepo, nil, nil, nil, nil)
			srv.compareHash = spy

			_, err := srv.Register(context.Background(), fakeRegisterRequest())

			So(err, ShouldNotBeNil)
			So(calls, ShouldEqual, 0)
		})
	})
}

func newRegisterNewUserRepo() *mockUserRepo {
	return &mockUserRepo{
		getDeletedUserByEmail: noDeletedUser,
		getUserByEmail: func(_ context.Context, _ string) (*authdomain.User, error) {
			return nil, authdomain.ErrUserNotFound
		},
	}
}

func TestRegisterCreateUserFailures(t *testing.T) {
	Convey("Given an auth service", t, func() {
		Convey("When creating the user fails", func() {
			uRepo := newRegisterNewUserRepo()
			uRepo.createUser = func(_ context.Context, _ *authdomain.User) (string, error) {
				return "", testutil.ErrDBUnexpected
			}
			srv := newTestService(uRepo, nil, nil, nil, nil)

			_, err := srv.Register(context.Background(), fakeRegisterRequest())

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "create user")
		})

		Convey("When creating the user profile fails", func() {
			uRepo := newRegisterNewUserRepo()
			uRepo.createUser = func(_ context.Context, _ *authdomain.User) (string, error) { return TestUserID, nil }
			uRepo.createUserProfile = func(_ context.Context, _ *authdomain.UserProfile) error {
				return testutil.ErrDBUnexpected
			}
			uRepo.createNotificationPreferences = func(_ context.Context, _ string) error { return nil }
			srv := newTestService(uRepo, nil, nil, nil, nil)

			_, err := srv.Register(context.Background(), fakeRegisterRequest())

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "create user profile")
		})
	})
}

func TestRegisterCreateNotificationPreferencesFails(t *testing.T) {
	Convey("Given an auth service", t, func() {
		Convey("When creating notification preferences fails", func() {
			uRepo := newRegisterNewUserRepo()
			uRepo.createUser = func(_ context.Context, _ *authdomain.User) (string, error) { return TestUserID, nil }
			uRepo.createUserProfile = func(_ context.Context, _ *authdomain.UserProfile) error { return nil }
			uRepo.createNotificationPreferences = func(_ context.Context, _ string) error {
				return testutil.ErrDBUnexpected
			}
			srv := newTestService(uRepo, nil, nil, nil, nil)

			_, err := srv.Register(context.Background(), fakeRegisterRequest())

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "create notification preferences")
		})
	})
}

func TestRegisterCreateVerificationTokenFails(t *testing.T) {
	Convey("Given an auth service", t, func() {
		Convey("When creating the verification token fails", func() {
			uRepo := newRegisterNewUserRepo()
			uRepo.createUser = func(_ context.Context, _ *authdomain.User) (string, error) { return TestUserID, nil }
			uRepo.createUserProfile = func(_ context.Context, _ *authdomain.UserProfile) error { return nil }
			uRepo.createNotificationPreferences = func(_ context.Context, _ string) error { return nil }
			tRepo := &mockTokenRepo{
				createEmailVerificationToken: func(_ context.Context, _ *authdomain.EmailVerificationToken) (*authdomain.EmailVerificationToken, error) {
					return nil, testutil.ErrDBUnexpected
				},
			}
			srv := newTestService(uRepo, nil, tRepo, testutil.NewNoopOutbox(), nil)

			_, err := srv.Register(context.Background(), fakeRegisterRequest())

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "create verification token")
		})
	})
}

func TestRegisterSuccess(t *testing.T) {
	Convey("Given an auth service", t, func() {
		Convey("When registration succeeds", func() {
			var capturedProfile *authdomain.UserProfile
			var captured []any
			uRepo := newRegisterNewUserRepo()
			uRepo.createUser = func(_ context.Context, _ *authdomain.User) (string, error) { return TestUserID, nil }
			uRepo.createUserProfile = func(_ context.Context, p *authdomain.UserProfile) error {
				capturedProfile = p
				return nil
			}
			uRepo.createNotificationPreferences = func(_ context.Context, _ string) error { return nil }
			tRepo := &mockTokenRepo{
				createEmailVerificationToken: createEmailVerificationToken,
			}
			srv := newTestService(uRepo, nil, tRepo, testutil.NewCapturingOutbox(&captured), nil)

			id, err := srv.Register(context.Background(), authdomain.RegisterRequest{
				Email: "user@example.com", Password: "password123", FirstName: "Alice",
			})

			So(err, ShouldBeNil)
			So(id, ShouldEqual, TestUserID)
			So(capturedProfile.UserID, ShouldEqual, TestUserID)
			So(capturedProfile.FirstName, ShouldEqual, "Alice")
			So(captured, ShouldNotBeEmpty)
			So(captured[0], ShouldEqual, "user")
			So(captured[1], ShouldEqual, TestUserID)
		})
	})
}

func TestRegisterMaxLengthPasswordHashing(t *testing.T) {
	Convey("Given an auth service", t, func() {
		Convey("When the password is exactly 72 bytes of multi-byte runes (Validate's own limit)", func() {
			uRepo := newRegisterNewUserRepo()
			uRepo.createUser = func(_ context.Context, _ *authdomain.User) (string, error) { return TestUserID, nil }
			uRepo.createUserProfile = func(_ context.Context, _ *authdomain.UserProfile) error { return nil }
			uRepo.createNotificationPreferences = func(_ context.Context, _ string) error { return nil }
			tRepo := &mockTokenRepo{
				createEmailVerificationToken: createEmailVerificationToken,
			}
			srv := newTestService(uRepo, nil, tRepo, testutil.NewNoopOutbox(), nil)

			// 36 Cyrillic runes * 2 bytes = 72 bytes, at bcrypt's own byte limit,
			// so GenerateFromPassword must not return bcrypt.ErrPasswordTooLong.
			password := strings.Repeat("я", 36)
			id, err := srv.Register(context.Background(), authdomain.RegisterRequest{
				Email: "user@example.com", Password: password,
			})

			So(err, ShouldBeNil)
			So(id, ShouldEqual, TestUserID)
		})
	})
}

func TestNewUserProfileFromRegisterRequest(t *testing.T) {
	Convey("newUserProfileFromRegisterRequest", t, func() {
		Convey("When optional fields are empty", func() {
			req := authdomain.RegisterRequest{Email: "user@example.com", Password: "password123"}

			p := newUserProfileFromRegisterRequest(TestUserID, req)

			So(p.UserID, ShouldEqual, TestUserID)
			So(p.FirstName, ShouldBeEmpty)
			So(p.LastName, ShouldBeNil)
			So(p.PhoneNumber, ShouldBeNil)
			So(p.Country, ShouldBeNil)
			So(p.City, ShouldBeNil)
			So(p.Gender, ShouldBeNil)
			So(p.DateOfBirth, ShouldBeNil)
			So(p.AvatarURL, ShouldBeNil)
			So(p.Timezone, ShouldBeNil)
			So(p.Bio, ShouldBeNil)
			So(p.UILanguage, ShouldEqual, defaultUILanguage)
		})

		Convey("When optional fields are provided", func() {
			dob := "1990-01-01"
			req := authdomain.RegisterRequest{
				Email:       "user@example.com",
				Password:    "password123",
				FirstName:   "Alice",
				LastName:    "Doe",
				PhoneNumber: "+48123456789",
				Country:     "PL",
				City:        "Warsaw",
				Gender:      "female",
				DateOfBirth: &dob,
				UILanguage:  "pl",
				AvatarURL:   "https://example.com/avatar.png",
				Timezone:    "Europe/Warsaw",
				Bio:         "hello",
			}

			p := newUserProfileFromRegisterRequest("user-456", req)

			So(p.UserID, ShouldEqual, "user-456")
			So(p.FirstName, ShouldEqual, "Alice")
			So(*p.LastName, ShouldEqual, "Doe")
			So(*p.PhoneNumber, ShouldEqual, "+48123456789")
			So(*p.Country, ShouldEqual, "PL")
			So(*p.City, ShouldEqual, "Warsaw")
			So(*p.Gender, ShouldEqual, "female")
			So(p.DateOfBirth, ShouldEqual, &dob)
			So(*p.AvatarURL, ShouldEqual, "https://example.com/avatar.png")
			So(*p.Timezone, ShouldEqual, "Europe/Warsaw")
			So(*p.Bio, ShouldEqual, "hello")
			So(p.UILanguage, ShouldEqual, "pl")
		})
	})
}

func TestRegisterDeletedEmail(t *testing.T) {
	Convey("Given an email that belongs to a deleted account", t, func() {
		var captured []any
		uRepo := newRegisterNewUserRepo()
		uRepo.getDeletedUserByEmail = deletedUser
		srv := newTestService(uRepo, nil, &mockTokenRepo{}, testutil.NewCapturingOutbox(&captured), nil)
		req := authdomain.RegisterRequest{Email: "user@example.com", Password: "password123", FirstName: "Alice"}

		Convey("When registering, it answers like an existing account and creates and sends nothing", func() {
			id, err := srv.Register(context.Background(), req)

			So(errors.Is(err, authdomain.ErrUserAlreadyExists), ShouldBeTrue)
			So(id, ShouldBeEmpty)
			So(captured, ShouldBeEmpty)
		})

		Convey("When the lookup fails", func() {
			uRepo.getDeletedUserByEmail = func(_ context.Context, _ string) (*authdomain.User, error) {
				return nil, testutil.ErrDB
			}

			_, err := srv.Register(context.Background(), req)

			So(errors.Is(err, testutil.ErrDB), ShouldBeTrue)
		})
	})
}

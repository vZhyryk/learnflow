package main

import (
	"sync"
	"testing"
	"time"

	"learnflow_backend/internal/shared/testutil"

	. "github.com/smartystreets/goconvey/convey"
)

func setValidSMTPEnv(t *testing.T) {
	t.Helper()
	t.Setenv("SMTP_HOST", "smtp.example.com")
	t.Setenv("SMTP_USERNAME", "user")
	t.Setenv("SMTP_PASSWORD", "pass")
	t.Setenv("SMTP_SENDER", "noreply@example.com")
}

func TestGetMailerConfig(t *testing.T) {
	Convey("getMailerConfig", t, func() {
		Convey("When all SMTP env vars are set, it succeeds", func() {
			setValidSMTPEnv(t)
			cfg := &Config{}

			err := getMailerConfig(cfg, "production")

			So(err, ShouldBeNil)
			So(cfg.SMTP.Host, ShouldEqual, "smtp.example.com")
			So(cfg.SMTP.Port, ShouldEqual, 587)
		})

		Convey("When SMTP_HOST is unset in production, it errors", func() {
			t.Setenv("SMTP_HOST", "")
			cfg := &Config{}

			err := getMailerConfig(cfg, "production")

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "SMTP_HOST")
		})

		Convey("When the stub host is used outside production, no SMTP credentials are required", func() {
			t.Setenv("SMTP_HOST", "stub")
			t.Setenv("SMTP_USERNAME", "")
			t.Setenv("SMTP_PASSWORD", "")
			t.Setenv("SMTP_SENDER", "")
			cfg := &Config{}

			So(getMailerConfig(cfg, "development"), ShouldBeNil)
		})

		Convey("When SMTP_HOST is unset outside production, it falls back to the stub host", func() {
			t.Setenv("SMTP_HOST", "")
			t.Setenv("SMTP_USERNAME", "user")
			t.Setenv("SMTP_PASSWORD", "pass")
			t.Setenv("SMTP_SENDER", "noreply@example.com")
			cfg := &Config{}

			err := getMailerConfig(cfg, "development")

			So(err, ShouldBeNil)
			So(cfg.SMTP.Host, ShouldEqual, "stub")
		})

		Convey("When SMTP_USERNAME is missing, it errors", func() {
			setValidSMTPEnv(t)
			t.Setenv("SMTP_USERNAME", "")
			cfg := &Config{}

			err := getMailerConfig(cfg, "production")

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "SMTP_USERNAME")
		})

		Convey("When SMTP_PASSWORD is missing, it errors", func() {
			setValidSMTPEnv(t)
			t.Setenv("SMTP_PASSWORD", "")
			cfg := &Config{}

			err := getMailerConfig(cfg, "production")

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "SMTP_PASSWORD")
		})

		Convey("When SMTP_SENDER is missing, it errors", func() {
			setValidSMTPEnv(t)
			t.Setenv("SMTP_SENDER", "")
			cfg := &Config{}

			err := getMailerConfig(cfg, "production")

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "SMTP_SENDER")
		})
	})
}

func setValidRedisEnv(t *testing.T) {
	t.Helper()
	t.Setenv("REDIS_PASSWORD", "redis-secret")
	t.Setenv("REDIS_TLS", "false")
}

func TestGetAppConfig(t *testing.T) {
	Convey("getAppConfig", t, func() {
		Convey("When DB and SMTP env vars are all valid, it succeeds", func() {
			testutil.SetRequiredDBEnv(t)
			setValidSMTPEnv(t)
			setValidRedisEnv(t)

			cfg, err := getAppConfig("production")

			So(err, ShouldBeNil)
			So(cfg.Env, ShouldEqual, "production")
			So(cfg.Database.DSN, ShouldContainSubstring, "testdb")
		})

		Convey("When DB config is invalid (missing DB_NAME), it errors before touching SMTP", func() {
			t.Setenv("DB_NAME", "")
			t.Setenv("DB_USER", "learnflow")
			t.Setenv("DB_HOST", "localhost")
			t.Setenv("DB_PASSWORD", "secret")

			_, err := getAppConfig("production")

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "DB_NAME")
		})

		Convey("When DB config is valid but SMTP is invalid, it errors", func() {
			testutil.SetRequiredDBEnv(t)
			setValidRedisEnv(t)
			t.Setenv("SMTP_HOST", "")

			_, err := getAppConfig("production")

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "SMTP_")
		})

		Convey("When Redis has no password in production, it errors", func() {
			testutil.SetRequiredDBEnv(t)
			setValidSMTPEnv(t)
			t.Setenv("REDIS_PASSWORD", "")
			t.Setenv("REDIS_TLS", "false")

			_, err := getAppConfig("production")

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "REDIS_PASSWORD")
		})
	})
}

func TestValidateBaseURL(t *testing.T) {
	cases := []struct {
		name, baseURL, environment string
		wantErr                    string
	}{
		{"an https URL is valid in production", "https://learnflow.example.com", "production", ""},
		{"an http URL is valid outside production", "http://localhost:3000", "development", ""},
		{"an empty value is rejected", "", "development", "BASE_URL env var is required"},
		{"a value without a scheme and host is rejected", "learnflow.example.com", "development", "absolute http(s) URL"},
		{"another scheme is rejected", "ftp://learnflow.example.com", "development", "absolute http(s) URL"},
		{"a trailing slash is rejected, since paths are appended", "https://learnflow.example.com/", "production", "end with a slash"},
		{"http is rejected in production", "http://learnflow.example.com", "production", "https in production"},
	}

	Convey("validateBaseURL", t, func() {
		for _, tc := range cases {
			Convey(tc.name, func() {
				err := validateBaseURL(tc.baseURL, tc.environment)

				if tc.wantErr == "" {
					So(err, ShouldBeNil)
					return
				}
				So(err, ShouldNotBeNil)
				So(err.Error(), ShouldContainSubstring, tc.wantErr)
			})
		}
	})
}

func TestWaitForWorkers(t *testing.T) {
	Convey("waitForWorkers", t, func() {
		Convey("returns true once the group is done", func() {
			var wg sync.WaitGroup
			wg.Add(1)
			go wg.Done()

			So(waitForWorkers(&wg, time.Second), ShouldBeTrue)
		})

		Convey("returns false when a worker is still running at the timeout", func() {
			var wg sync.WaitGroup
			wg.Add(1)
			t.Cleanup(wg.Done)

			So(waitForWorkers(&wg, 20*time.Millisecond), ShouldBeFalse)
		})
	})
}

//go:build integration

package migrations

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"learnflow_backend/internal/infrastructure/db"

	"github.com/golang-migrate/migrate/v4"
	// Registers the pgx/v5 database driver with golang-migrate's driver registry.
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5/pgxpool"

	. "github.com/smartystreets/goconvey/convey"
)

// newThrowawayDatabase creates a uniquely named database next to the shared test DB and returns its DSN plus a cleanup
// that drops it. The up/down cycles create and drop every table, so they must not run on the shared database.
func newThrowawayDatabase(t *testing.T) (dsn string, cleanup func()) {
	t.Helper()

	adminDSN, err := db.BuildDSNFromEnv()
	if err != nil {
		t.Fatalf("newThrowawayDatabase: %v", err)
	}

	adminPool, err := pgxpool.New(context.Background(), adminDSN)
	if err != nil {
		t.Fatalf("newThrowawayDatabase: connect: %v", err)
	}
	defer adminPool.Close()

	buf := make([]byte, 4)
	if _, err := rand.Read(buf); err != nil {
		t.Fatalf("newThrowawayDatabase: %v", err)
	}
	// dbName is random hex, never external input; CREATE/DROP DATABASE take no parameterized identifiers.
	dbName := "migrate_rollback_test_" + hex.EncodeToString(buf)

	ctx := context.Background()
	if _, err := adminPool.Exec(ctx, fmt.Sprintf(`CREATE DATABASE %s`, dbName)); err != nil {
		t.Fatalf("newThrowawayDatabase: create database: %v", err)
	}

	u, err := url.Parse(adminDSN)
	if err != nil {
		t.Fatalf("newThrowawayDatabase: parse dsn: %v", err)
	}
	u.Path = "/" + dbName
	dsn = u.String()

	cleanup = func() {
		dropPool, err := pgxpool.New(context.Background(), adminDSN)
		if err != nil {
			t.Logf("newThrowawayDatabase cleanup: connect: %v", err)
			return
		}
		defer dropPool.Close()
		// WITH (FORCE) disconnects any lingering sessions (e.g. migrate's own pool, if
		// its Close() hasn't fully released connections yet) so DROP DATABASE can't hang.
		if _, err := dropPool.Exec(context.Background(), fmt.Sprintf(`DROP DATABASE IF EXISTS %s WITH (FORCE)`, dbName)); err != nil {
			t.Logf("newThrowawayDatabase cleanup: drop database: %v", err)
		}
	}

	return dsn, cleanup
}

// stepDownToBottom steps m down one migration at a time until ErrNilVersion / ErrNotExist (fails after 100 steps)
// and returns the number of steps taken.
func stepDownToBottom(t *testing.T, m *migrate.Migrate) int {
	t.Helper()

	steps := 0
	for {
		err := m.Steps(-1)
		if errors.Is(err, migrate.ErrNilVersion) || errors.Is(err, os.ErrNotExist) {
			return steps
		}
		So(err, ShouldBeNil)
		steps++
		if steps > 100 {
			t.Fatal("stepDownToBottom: down loop did not terminate")
		}
	}
}

func newMigrator(t *testing.T, dsn string) *migrate.Migrate {
	t.Helper()

	d, err := iofs.New(FS, ".")
	if err != nil {
		t.Fatalf("newMigrator: iofs source: %v", err)
	}

	migrateDSN := strings.Replace(dsn, "postgres://", "pgx5://", 1)
	m, err := migrate.NewWithSourceInstance("iofs", d, migrateDSN)
	if err != nil {
		t.Fatalf("newMigrator: %v", err)
	}
	return m
}

func TestMigrationsUpDownUp_Integration(t *testing.T) {
	Convey("Given a fresh, empty throwaway database", t, func() {
		dsn, cleanup := newThrowawayDatabase(t)
		defer cleanup()

		m := newMigrator(t, dsn)
		defer func() { _, _ = m.Close() }()

		Convey("When applying all migrations up", func() {
			err := m.Up()
			So(err, ShouldBeNil)

			version, dirty, err := m.Version()
			So(err, ShouldBeNil)
			So(dirty, ShouldBeFalse)
			So(version, ShouldBeGreaterThan, uint(0))

			Convey("When rolling all migrations back down", func() {
				err := m.Down()
				So(err, ShouldBeNil)

				_, dirty, err := m.Version()
				So(errors.Is(err, migrate.ErrNilVersion), ShouldBeTrue)
				So(dirty, ShouldBeFalse)

				Convey("When re-applying all migrations up again", func() {
					err := m.Up()
					So(err, ShouldBeNil)

					version, dirty, err := m.Version()
					So(err, ShouldBeNil)
					So(dirty, ShouldBeFalse)
					So(version, ShouldBeGreaterThan, uint(0))
				})
			})
		})
	})
}

func TestMigrationsStepDownUpOneAtATime_Integration(t *testing.T) {
	Convey("Given a database with every migration applied", t, func() {
		dsn, cleanup := newThrowawayDatabase(t)
		defer cleanup()

		m := newMigrator(t, dsn)
		defer func() { _, _ = m.Close() }()

		So(m.Up(), ShouldBeNil)
		topVersion, _, err := m.Version()
		So(err, ShouldBeNil)

		Convey("When stepping down one migration at a time to the bottom", func() {
			steps := stepDownToBottom(t, m)
			So(steps, ShouldBeGreaterThan, 0)

			Convey("When stepping back up one migration at a time to the top", func() {
				for i := 0; i < steps; i++ {
					So(m.Steps(1), ShouldBeNil)
				}

				version, dirty, err := m.Version()
				So(err, ShouldBeNil)
				So(dirty, ShouldBeFalse)
				So(version, ShouldEqual, topVersion)
			})
		})
	})
}

// Rows the newer schema allows and the older one does not must not stop the rollback.
func TestMigrationsDownWithData_Integration(t *testing.T) {
	Convey("Given consultation data only the newest schema allows", t, func() {
		dsn, cleanup := newThrowawayDatabase(t)
		defer cleanup()

		m := newMigrator(t, dsn)
		defer func() { _, _ = m.Close() }()
		So(m.Up(), ShouldBeNil)

		ctx := context.Background()
		conn, err := pgx.Connect(ctx, dsn)
		So(err, ShouldBeNil)
		defer func() { _ = conn.Close(ctx) }()

		_, err = conn.Exec(ctx, `
			WITH u AS (INSERT INTO users (email, password_hash, role, status) VALUES ('down@example.com', 'x', 'admin', 'active') RETURNING id),
			s AS (INSERT INTO consultation_slots (consultant_id, date, start_time, duration_minutes)
				SELECT id, '2041-01-01', '10:00', 60 FROM u RETURNING id),
			b AS (INSERT INTO consultation_briefs (user_id, slot_id, goal_type, goal, context)
				SELECT u.id, s.id, 'analyze_situation', 'goal', 'context' FROM u, s, generate_series(1, 2) RETURNING id, user_id, slot_id),
			n AS (SELECT *, row_number() OVER () AS rn FROM b)
			INSERT INTO consultation_bookings (brief_id, user_id, slot_id, scheduled_at, status)
			SELECT id, user_id, slot_id, now(), CASE rn WHEN 1 THEN 'cancelled' ELSE 'no_show' END FROM n`)
		So(err, ShouldBeNil)

		Convey("The schema rolls back past the booking flow and applies again", func() {
			So(m.Migrate(18), ShouldBeNil)
			So(m.Up(), ShouldBeNil)
		})
	})
}

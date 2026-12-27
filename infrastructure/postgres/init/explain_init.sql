-- LearnFlow database initialization — annotated version
-- PostgreSQL 17+; run once on empty volume via /docker-entrypoint-initdb.d/
-- Synced through: migration 000025
--
-- GLOBAL DESIGN DECISIONS
-- ───────────────────────
-- UUID PKs          — non-sequential, globally unique, safe to generate in app before INSERT.
--                     No sequential ID enumeration attacks (GET /courses/1, /2, /3 …).
-- text vs varchar   — in PostgreSQL text and varchar are identical on disk; text avoids
--                     arbitrary length decisions and is idiomatic with database/sql.
-- timestamptz       — always stored as UTC, session-displayed in configured timezone.
--                     timestamp (no tz) silently loses location context on DST shifts.
-- bigint for money  — amounts stored as smallest unit (cents/grosze). Avoids IEEE 754
--                     float errors: 0.1 + 0.2 = 0.30000000000000004 in FLOAT.
-- ON DELETE RESTRICT — everywhere. Prevents silent cascading deletes. Explicit deletion
--                     required at the application level. Matches project rule: "never
--                     silently delete production data".
-- CHECK enums       — text + CHECK IN (...) preferred over CREATE TYPE ENUM.
--                     Adding a new value: ALTER TABLE ... ADD CHECK (new_val) vs
--                     ALTER TYPE ... ADD VALUE which cannot be rolled back inside a tx.
-- Soft delete       — deleted_at column instead of physical DELETE. Preserves FK
--                     integrity and full audit trail. Rows excluded by WHERE deleted_at IS NULL.
-- jsonb not json    — binary storage: indexable via GIN, faster read operators,
--                     deduplicates keys. json preserves whitespace/key order (rarely needed).
-- No ORM            — project rule: "raw SQL via database/sql with prepared statements only".
--                     No string concatenation in queries — $1/$2 placeholders only.
-- Named constraints — all CHECK and UNIQUE constraints have explicit names. Unnamed
--                     constraints get auto-generated names (e.g. users_role_check1) that
--                     are unpredictable and fragile in migrations (ALTER TABLE ... DROP
--                     CONSTRAINT requires knowing the exact name).

-- [pg_stat_statements]: Tracks execution statistics for every SQL statement.
-- Enables queries like: "which 10 queries consume the most total time?".
-- Required for query performance analysis in development and production.
-- Pairs with postgres_exporter → Prometheus → Grafana dashboard.
CREATE EXTENSION IF NOT EXISTS pg_stat_statements;

-- ---------------------------------------------------------------------------
-- 1. USERS
-- ---------------------------------------------------------------------------

CREATE TABLE users (
    -- [gen_random_uuid()]: PostgreSQL 13+ built-in (no pgcrypto needed). Generates
    -- a cryptographically random UUID v4. Non-sequential → no ID enumeration.
    id                  uuid        PRIMARY KEY DEFAULT gen_random_uuid(),

    email               varchar(254)    NOT NULL,

    -- [password_hash]: CLAUDE.md rule: "Passwords — bcrypt only." Raw passwords are
    -- never stored. The app hashes with bcrypt before INSERT/UPDATE.
    password_hash   varchar(60)        NOT NULL,

    -- [role CHECK]: Only 'user', 'subadmin', and 'admin' exist in this platform. DB-level
    -- CHECK prevents a bug in the auth service from inserting an invalid role that would
    -- bypass the permission system silently.
    role                text        NOT NULL CONSTRAINT users_role_check   CHECK (role IN ('user', 'subadmin', 'admin')),

    -- [status vs deleted_at]: status = business state (active/blocked/pending_verification).
    -- deleted_at = logical deletion. A blocked user still exists and can log in
    -- to see an "account blocked" message. A deleted user is invisible to queries.
    -- 'pending_verification' — registered but email not yet confirmed; access restricted
    -- until the user completes the email_verification_tokens flow.
    -- ['deleted' status coexists with deleted_at]: status='deleted' triggers immediate
    -- access revocation (checked on every request). deleted_at enables timeline queries
    -- and partial index compatibility (WHERE deleted_at IS NULL). Both are set together.
    status              text        NOT NULL DEFAULT 'pending_verification' CONSTRAINT users_status_check CHECK (status IN ('active', 'blocked', 'pending_verification', 'deleted')),

    -- [nullable email_verified_at]: NULL = not verified; non-NULL = verified at
    -- that exact timestamp. More informative than a boolean is_verified flag:
    -- gives the verification time for support/audit without an extra column.
    email_verified_at   timestamptz,
    last_login_at       timestamptz,

    -- [deleted_at timestamp over is_deleted boolean]: You get both the deletion
    -- flag and the deletion time in one column. Queries: WHERE deleted_at IS NULL.
    deleted_at          timestamptz,

    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),

    -- [password_changed_at / email_changed_at]: Track the last credential change.
    -- Used to invalidate sessions issued before the change — any session with
    -- created_at < password_changed_at is considered stale and should be revoked.
    -- NULL = credential never changed since account creation.
    password_changed_at    timestamptz,
    email_changed_at       timestamptz,

    -- [failed_login_count + login_locked_until]: Account-level brute-force protection.
    -- Covers all login vectors (web, mobile, API). Application MUST reset
    -- failed_login_count = 0 atomically on successful login in the same UPDATE as last_login_at.
    -- Complements user_sessions.failed_attempt_count which is per-device/session.
    -- login_locked_until uses timestamptz — time-zone-aware DST-safe lock expiry.
    failed_login_count     integer     NOT NULL DEFAULT 0,
    last_failed_login_at   timestamptz,
    login_locked_until     timestamptz,

    CONSTRAINT users_email_nonempty                        CHECK (btrim(email) <> ''),
    CONSTRAINT users_email_verified_at_after_created       CHECK (email_verified_at IS NULL OR email_verified_at >= created_at),
    CONSTRAINT users_last_login_at_after_created           CHECK (last_login_at IS NULL OR last_login_at >= created_at),
    CONSTRAINT users_deleted_at_after_created              CHECK (deleted_at IS NULL OR deleted_at >= created_at),
    CONSTRAINT users_failed_login_count_non_negative       CHECK (failed_login_count >= 0)
);

-- [LOWER(email) unique]: added in migration 000026, which also drops the earlier partial index.
-- LOWER() because emails are case-insensitive by RFC 5321. No WHERE: a soft-deleted account keeps
-- its email, so nobody else can register it.
CREATE UNIQUE INDEX idx_users_email_unique ON users(LOWER(email));

-- [LOWER(email) partial index, deleted side]: Speeds up lookups of soft-deleted users by email.
CREATE INDEX idx_users_email_deleted ON users(LOWER(email)) WHERE deleted_at IS NOT NULL;

-- ---------------------------------------------------------------------------
-- 2. USER PROFILES
-- ---------------------------------------------------------------------------

-- [Separate table]: Profile data (bio, avatar, timezone) is only needed on profile/
-- settings pages. Keeping it separate avoids loading many nullable columns on every
-- auth check, permission guard, or JOIN that only needs id + email + role.
-- 1:1 relation enforced by PRIMARY KEY = FK to users.
CREATE TABLE user_profiles (
    user_id         uuid        PRIMARY KEY REFERENCES users(id) ON DELETE RESTRICT,

    -- [Split full_name into first_name + last_name]: A single full_name column is
    -- convenient to store but painful to consume. The notification service needs
    -- "Dear Vitaliy" (first name only). The admin panel sorts by last name.
    -- Splitting at the source avoids unreliable string parsing later.
    -- last_name stays nullable — a user may leave it out.
    -- [first_name NOT NULL]: added in migration 000020 — every email greets the user by first name;
    -- rows without one were backfilled with 'User'.
    first_name      text        NOT NULL,
    last_name       text,

    -- [phone_number as text]: Phone numbers include country codes, leading zeros,
    -- and formatting characters (+48 500 123 456). Storing as text avoids integer
    -- truncation and normalization headaches. Validation belongs in the app layer.
    phone_number    varchar(20),
    country         text            CONSTRAINT user_profiles_country_check CHECK (country IS NULL OR char_length(country) = 2),
    city            text,

    -- [date type for date_of_birth]: Pure calendar date — no time component needed.
    -- Using timestamptz would add timezone ambiguity (midnight in which zone?).
    -- The 'date' type is exactly the right semantic here.
    date_of_birth   date,

    -- [gender CHECK with 'prefer_not_to_say']: Provides typed values for analytics
    -- and localization while including the privacy-respecting option. NULL = not set
    -- (user hasn't visited the field). 'prefer_not_to_say' = explicit opt-out.
    -- The constraint is named for clean DROP CONSTRAINT in future migrations.
    gender          text        CONSTRAINT user_profiles_gender_check CHECK (gender IN ('male', 'female', 'other', 'prefer_not_to_say')),

    -- [ui_language NOT NULL DEFAULT 'uk']: Controls the Nuxt 3 SSR locale for this
    -- user. NOT NULL with DEFAULT avoids null-checks in every i18n lookup. Default
    -- 'uk' matches the platform's primary audience (Ukrainian speakers).
    ui_language     text        NOT NULL DEFAULT 'uk',

    avatar_url      text,

    -- [timezone as text]: Stored as IANA string (e.g. 'Europe/Warsaw', 'UTC').
    -- No CHECK — the full IANA list (600+ zones) belongs in the app, not a DB constraint.
    timezone        text,
    bio             text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT user_profiles_dob_not_future CHECK (date_of_birth IS NULL OR date_of_birth <= CURRENT_DATE),
    CONSTRAINT user_profiles_dob_min        CHECK (date_of_birth IS NULL OR date_of_birth >= '1900-01-01')
);

-- ---------------------------------------------------------------------------
-- 3. AUTH TOKENS
-- ---------------------------------------------------------------------------

-- [token_hash, not raw token]: If the tokens table is ever leaked or accessed by a
-- compromised read replica, attackers cannot use hashed values directly. The flow:
--   1. App generates a random token (crypto/rand, 32 bytes)
--   2. Sends raw token to user (email link)
--   3. Stores SHA-256(token) in the DB
--   4. On verification: hash the submitted token, look up by hash
-- CLAUDE.md: "JWT secret from env only" — same security-first philosophy.
--
-- [UNIQUE on token_hash]: Enables O(log n) lookup: WHERE token_hash = $1.
-- Without UNIQUE, every verification request is a full sequential scan.
-- Also prevents hash collision persistence (astronomically rare but defensive).
--
-- [Separate tables per token type]: email_verification vs password_reset vs
-- email_change have different expiry policies, different invalidation logic,
-- and different audit needs. A shared 'tokens' table with a 'type' discriminator
-- creates coupling and complicates the partial indexes (every index would need
-- WHERE type = '...').
CREATE TABLE email_verification_tokens (
    id          uuid               PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     uuid               NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    token_hash  varchar(64)        NOT NULL CONSTRAINT email_verification_tokens_token_hash_nonempty CHECK (length(token_hash) > 0),
    expires_at  timestamptz        NOT NULL,

    -- [used_at timestamp over is_used boolean]: Records when the token was consumed.
    -- Useful for support: "when did the user verify their email?".
    -- NULL = unused; non-NULL = used at that time.
    used_at                 timestamptz,
    -- [invalidated_at + invalidated_by_user_id]: Explicit admin/system invalidation
    -- distinct from natural expiry. Who invalidated this token and when?
    -- NULL invalidated_by_user_id = natural expiry; non-NULL = explicit action (admin/system).
    invalidated_at          timestamptz,
    invalidated_by_user_id  uuid        REFERENCES users(id) ON DELETE RESTRICT,
    created_at              timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT email_verification_tokens_token_hash_unique    UNIQUE (token_hash),
    CONSTRAINT email_verification_tokens_expires_after_created CHECK (expires_at > created_at),
    CONSTRAINT email_verification_tokens_used_after_created   CHECK (used_at IS NULL OR used_at >= created_at)
);

-- [Partial index WHERE used_at IS NULL]: The only query by user_id is
-- "find this user's pending tokens" (to invalidate old ones before issuing a new one).
-- Used tokens are never queried by user_id again. Partial index = smaller, faster.
CREATE INDEX idx_email_verification_tokens_user_id_unused
    ON email_verification_tokens(user_id) WHERE used_at IS NULL;

-- [Partial index WHERE used_at IS NULL, on expires_at]: Backs a scheduled cleanup job
-- that prunes expired-but-never-used tokens (SELECT ... WHERE used_at IS NULL AND
-- expires_at < now()). Without this, that scan falls back to a sequential scan as the
-- table grows — every unverified signup leaves one row behind forever otherwise.
CREATE INDEX idx_email_verification_tokens_expires_at_unused
    ON email_verification_tokens(expires_at) WHERE used_at IS NULL;

CREATE TABLE password_reset_tokens (
    id          uuid               PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     uuid               NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    token_hash  varchar(64)        NOT NULL CONSTRAINT password_reset_tokens_token_hash_nonempty CHECK (length(token_hash) > 0),
    expires_at  timestamptz        NOT NULL,
    used_at                 timestamptz,
    invalidated_at          timestamptz,
    invalidated_by_user_id  uuid        REFERENCES users(id) ON DELETE RESTRICT,
    created_at              timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT password_reset_tokens_token_hash_unique    UNIQUE (token_hash),
    CONSTRAINT password_reset_tokens_expires_after_created CHECK (expires_at > created_at),
    CONSTRAINT password_reset_tokens_used_after_created   CHECK (used_at IS NULL OR used_at >= created_at)
);

CREATE INDEX idx_password_reset_tokens_user_id_unused
    ON password_reset_tokens(user_id) WHERE used_at IS NULL;

-- [Partial index WHERE used_at IS NULL, on expires_at]: Same cleanup-job rationale as
-- email_verification_tokens above — backs pruning of expired, never-consumed tokens.
CREATE INDEX idx_password_reset_tokens_expires_at_unused
    ON password_reset_tokens(expires_at) WHERE used_at IS NULL;

-- [email_change_tokens — dedicated table for email change flow]:
-- Email change is security-sensitive: the user must confirm both old and new email.
-- Storing new_email in the token row (not in users) avoids a race condition:
-- if the user starts two change requests simultaneously, only the one with the
-- matching token_hash succeeds. The users.email column stays unchanged until
-- the token is consumed and validated.
CREATE TABLE email_change_tokens (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,

    -- [new_email stored in token row]: The pending new address lives here, not in
    -- users. This avoids partial state: users.email is authoritative and only
    -- updated atomically when the token is consumed.
    new_email   varchar(254)    NOT NULL,
    token_hash  varchar(64)     NOT NULL CONSTRAINT email_change_tokens_token_hash_nonempty CHECK (length(token_hash) > 0),
    expires_at  timestamptz        NOT NULL,
    used_at                 timestamptz,
    invalidated_at          timestamptz,
    invalidated_by_user_id  uuid        REFERENCES users(id) ON DELETE RESTRICT,
    created_at              timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT email_change_tokens_token_hash_unique    UNIQUE (token_hash),
    CONSTRAINT email_change_tokens_expires_after_created CHECK (expires_at > created_at),
    CONSTRAINT email_change_tokens_used_after_created   CHECK (used_at IS NULL OR used_at >= created_at)
);

-- [Partial index WHERE used_at IS NULL]: Same rationale as other auth token tables —
-- only pending (unused) tokens are ever looked up by user_id.
CREATE INDEX idx_email_change_tokens_user_id_unused
    ON email_change_tokens(user_id) WHERE used_at IS NULL;

-- [Partial index WHERE used_at IS NULL, on expires_at]: Same cleanup-job rationale as
-- the other auth token tables — backs pruning of expired, never-consumed tokens.
CREATE INDEX idx_email_change_tokens_expires_at_unused
    ON email_change_tokens(expires_at) WHERE used_at IS NULL;

-- ---------------------------------------------------------------------------
-- 4. COURSES
-- ---------------------------------------------------------------------------

-- CLAUDE.md domain: "courses/ — Courses, landing pages, SEO metadata"
-- The SEO columns (seo_title, og_image_url, canonical_url, is_indexable) support
-- the landing page module. All are nullable — not every course needs custom SEO.
CREATE TABLE courses (
    id                  uuid        PRIMARY KEY DEFAULT gen_random_uuid(),

    -- [slug table-level UNIQUE constraint]: Course URLs are /courses/{slug}.
    -- Named constraint enables clean ALTER TABLE ... DROP CONSTRAINT in migrations.
    -- The UNIQUE constraint creates the B-tree index needed for O(log n) slug lookup.
    slug                text        NOT NULL,
    title               text        NOT NULL,
    description         text,
    thumbnail_url       text,
    preview_video_url   text,

    -- [status CHECK, not ENUM type]: Adding 'suspended' later:
    --   ENUM: ALTER TYPE course_status ADD VALUE 'suspended' — cannot be rolled back
    --         inside a transaction if other migrations follow.
    --   text+CHECK: ALTER TABLE courses ADD CONSTRAINT ... CHECK (..., 'suspended')
    --         — fully transactional, rollback-safe.
    -- [DEFAULT 'draft']: added in migration 000007 — new courses default to draft
    -- without the API having to send an explicit status on create.
    status              text        NOT NULL DEFAULT 'draft' CONSTRAINT courses_status_check CHECK (status IN ('draft', 'published', 'archived')),

    -- [CHECK estimated_minutes > 0]: A course advertised as "0 minutes" or negative is a
    -- data entry error. NULL is allowed — not all courses have a duration estimate.
    estimated_minutes   integer     CONSTRAINT courses_estimated_minutes_positive CHECK (estimated_minutes IS NULL OR estimated_minutes > 0),
    seo_title           text,
    seo_description     text,
    og_image_url        text,
    canonical_url       text,
    is_indexable        boolean     NOT NULL DEFAULT true,
    created_by_user_id  uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    created_at          timestamptz NOT NULL DEFAULT now(),

    -- [updated_at nullable, no DEFAULT — migration 000012]: previously NOT NULL DEFAULT
    -- now(), which made the pairing CHECK below unsatisfiable (updated_at always set,
    -- updated_by_user_id never set on INSERT). Now stays NULL until the first explicit
    -- UpdateCourse call, which sets both columns together.
    updated_at          timestamptz,
    updated_by_user_id  uuid        REFERENCES users(id) ON DELETE RESTRICT,

    -- [nullable published_at]: Set when status transitions to 'published'.
    -- Used in SEO (sitemap lastmod), analytics (time-to-publish), and feeds.
    published_at        timestamptz,
    published_by_user_id uuid       REFERENCES users(id) ON DELETE RESTRICT,

    -- [deleted_at on courses]: Soft delete mirrors the users pattern. Allows a course
    -- to be "removed" without breaking FK references from payments, access records,
    -- and progress rows that depend on it. WHERE deleted_at IS NULL in all listing queries.
    deleted_at          timestamptz,
    deleted_by_user_id  uuid        REFERENCES users(id) ON DELETE RESTRICT,

    -- [archived_at/archived_by_user_id — migration 000012]: distinct from deleted_at —
    -- archiving is a lifecycle transition (still visible to admins, listed via
    -- GetAllArchivedCourses), soft-delete is removal. A course can be archived without
    -- being deleted.
    archived_at         timestamptz,
    archived_by_user_id uuid        REFERENCES users(id) ON DELETE RESTRICT,

    -- [announcement/announcement_expires_at removed — migration 000012]: superseded by
    -- the unified `announcements` table (entity_type/entity_id polymorphic link), which
    -- supports both platform-wide and per-course/content/article announcements with a
    -- draft→approve workflow and multi-channel delivery. See REQUIREMENTS.md NOTI-11.
    CONSTRAINT courses_slug_unique UNIQUE (slug),
    CONSTRAINT courses_title_nonempty CHECK (btrim(title) <> ''),
    CONSTRAINT courses_slug_nonempty CHECK (btrim(slug) <> ''),
    CONSTRAINT courses_published_at_after_created CHECK (published_at IS NULL OR published_at >= created_at),
    CONSTRAINT courses_deleted_at_after_created CHECK (deleted_at IS NULL OR deleted_at >= created_at),
    CONSTRAINT courses_published_requires_published_at CHECK (status != 'published' OR published_at IS NOT NULL),
    CONSTRAINT courses_description_nonempty CHECK (description IS NULL OR btrim(description) <> ''),
    CONSTRAINT courses_published_by_user_id_and_published_at CHECK ((published_at IS NULL) = (published_by_user_id IS NULL)),
    CONSTRAINT courses_deleted_by_user_id_and_deleted_at CHECK ((deleted_at IS NULL) = (deleted_by_user_id IS NULL)),
    CONSTRAINT courses_updated_by_user_id_and_updated_at CHECK ((updated_at IS NULL) = (updated_by_user_id IS NULL)),
    CONSTRAINT courses_archived_by_user_id_and_archived_at CHECK ((archived_at IS NULL) = (archived_by_user_id IS NULL))
);

-- [status index]: Most common listing query: WHERE status = 'published'.
-- Without this, every course listing is a full table scan.
-- [Partial WHERE deleted_at IS NULL]: Soft-delete tables have almost all rows non-deleted.
-- Partial index covers only non-deleted courses — much smaller and faster than a full index.
-- Migration 000004 dropped the original full index and recreated it as partial.
CREATE INDEX idx_courses_status ON courses(status) WHERE deleted_at IS NULL;

-- ---------------------------------------------------------------------------
-- 5. CONTENT ITEMS
-- ---------------------------------------------------------------------------

-- CLAUDE.md domain: "content/ — Learning content items (video, book, presentation)"
-- content_type is the discriminator for which fields are meaningful:
--   video       → video_url, estimated_minutes, (engagement tracked in user_video_engagement)
--   book        → file_url, estimated_pages, (engagement tracked in user_document_engagement)
--   presentation → file_url, estimated_pages
--
-- [SEO fields — same set as courses]: Content items have their own landing pages
-- (/content/{slug}), so they need the same SEO surface as courses:
--   thumbnail_url   — cover image shown in listings and link previews
--   seo_title       — custom <title> tag; falls back to title if NULL
--   seo_description — <meta name="description">
--   og_image_url    — Open Graph image for social sharing
--   canonical_url   — explicit canonical to prevent duplicate-content penalties
--                     (e.g., same content accessible via /courses/{slug}/content/{slug})
--   is_indexable    — false for draft/preview pages; robots noindex
CREATE TABLE content_items (
    id                  uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    slug                text        NOT NULL,
    title               text        NOT NULL,
    content_type        text        NOT NULL CONSTRAINT content_items_content_type_check CHECK (content_type IN ('video', 'book', 'presentation')),

    -- [description, not summary]: Name follows the platform-wide convention used on courses
    -- and articles — 'description' is the short editorial intro; 'body' is the full content.
    description         text,

    -- [body text]: Markdown/rich text stored directly. Acceptable at this scale.
    -- For very large content, migrate to object storage (Cloudflare R2 in prod,
    -- MinIO locally — see infrastructure/storage in CLAUDE.md).
    body                text,
    video_url           text,
    file_url            text,
    -- [CHECK > 0 on estimates]: A video with 0 or negative estimated minutes is a bug.
    -- NULL is allowed — not all items have a duration/page estimate yet.
    estimated_minutes   integer     CONSTRAINT content_items_estimated_minutes_positive CHECK (estimated_minutes IS NULL OR estimated_minutes > 0),
    estimated_pages     integer     CONSTRAINT content_items_estimated_pages_positive   CHECK (estimated_pages IS NULL OR estimated_pages > 0),
    thumbnail_url       text,
    seo_title           text,
    seo_description     text,
    og_image_url        text,
    canonical_url       text,
    is_indexable        boolean     NOT NULL DEFAULT true,
    -- [DEFAULT 'draft']: added in migration 000009 — new content items default to draft
    status              text        NOT NULL DEFAULT 'draft' CONSTRAINT content_items_status_check CHECK (status IN ('draft', 'published', 'archived')),
    created_by_user_id  uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    created_at          timestamptz NOT NULL DEFAULT now(),

    -- [updated_at nullable, no DEFAULT — migration 000012]: same fix as courses above —
    -- stays NULL until the first explicit UpdateContentItem call.
    updated_at          timestamptz,
    updated_by_user_id  uuid        REFERENCES users(id) ON DELETE RESTRICT,
    published_at        timestamptz,
    published_by_user_id uuid       REFERENCES users(id) ON DELETE RESTRICT,

    -- [deleted_at on content_items]: Same rationale as courses. Content items may be
    -- referenced by user_content_progress, user_video_engagement, course_content_items,
    -- and user_content_access. Physical delete would violate all these FKs.
    deleted_at          timestamptz,
    deleted_by_user_id  uuid        REFERENCES users(id) ON DELETE RESTRICT,

    -- [archived_at/archived_by_user_id — migration 000012]: same rationale as courses —
    -- archiving is a lifecycle transition, distinct from soft-delete.
    archived_at         timestamptz,
    archived_by_user_id uuid        REFERENCES users(id) ON DELETE RESTRICT,

    -- [announcement/announcement_expires_at removed — migration 000012]: same rationale
    -- as courses above — superseded by the unified `announcements` table.
    CONSTRAINT content_items_slug_unique UNIQUE (slug),
    CONSTRAINT content_items_title_nonempty CHECK (btrim(title) <> ''),
    CONSTRAINT content_items_slug_nonempty CHECK (btrim(slug) <> ''),
    CONSTRAINT content_items_published_at_after_created CHECK (published_at IS NULL OR published_at >= created_at),
    CONSTRAINT content_items_deleted_at_after_created CHECK (deleted_at IS NULL OR deleted_at >= created_at),
    CONSTRAINT content_items_published_requires_published_at CHECK (status != 'published' OR published_at IS NOT NULL),
    CONSTRAINT content_items_description_nonempty CHECK (description IS NULL OR btrim(description) <> ''),
    CONSTRAINT content_items_published_by_user_id_and_published_at CHECK ((published_at IS NULL) = (published_by_user_id IS NULL)),
    CONSTRAINT content_items_deleted_by_user_id_and_deleted_at CHECK ((deleted_at IS NULL) = (deleted_by_user_id IS NULL)),
    CONSTRAINT content_items_updated_by_user_id_and_updated_at CHECK ((updated_at IS NULL) = (updated_by_user_id IS NULL)),
    CONSTRAINT content_items_archived_by_user_id_and_archived_at CHECK ((archived_at IS NULL) = (archived_by_user_id IS NULL))
);

-- [Composite (content_type, status)]: Covers two query patterns with one index:
--   1. "Show all published videos"          → content_type='video' AND status='published'
--   2. "Show all items of a type"           → content_type='book' (leftmost prefix)
-- ORDER matters: content_type first because it has lower cardinality (3 values vs 3),
-- making it a better filter for the first step of index scan.
-- Partial WHERE deleted_at IS NULL: same rationale as idx_courses_status.
CREATE INDEX idx_content_items_content_type_status ON content_items(content_type, status) WHERE deleted_at IS NULL;

-- ---------------------------------------------------------------------------
-- 6. COURSE ↔ CONTENT ITEMS (junction)
-- ---------------------------------------------------------------------------

CREATE TABLE course_content_items (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    course_id       uuid        NOT NULL REFERENCES courses(id) ON DELETE RESTRICT,
    content_item_id uuid        NOT NULL REFERENCES content_items(id) ON DELETE RESTRICT,

    -- [position integer]: Explicit sort order. Allows reordering without touching
    -- sibling rows (gaps are fine: 10, 20, 30 → insert at 15 without renumbering).
    -- [CHECK > 0]: Position 0 would be ambiguous (is it "first" or "unset"?).
    -- Positions start at 1. Enforced here so no content ordering bug can persist.
    position        integer     NOT NULL CONSTRAINT course_content_items_position_positive CHECK (position > 0),
    is_required     boolean     NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT course_content_items_unique_pair     UNIQUE (course_id, content_item_id),

    -- [DEFERRABLE INITIALLY DEFERRED on position]: Without DEFERRABLE, swapping
    -- positions 1 and 2 in a single transaction fails:
    --   UPDATE SET position=2 WHERE position=1  ← violates unique (2 already exists)
    --   UPDATE SET position=1 WHERE position=2  ← never reached
    -- With DEFERRABLE, the uniqueness check runs at COMMIT, not per-statement,
    -- so intermediate states are allowed. The transaction either fully succeeds or
    -- fully rolls back.
    CONSTRAINT course_content_items_unique_position UNIQUE (course_id, position) DEFERRABLE INITIALLY DEFERRED
);

-- [content_item_id index]: UNIQUE (course_id, content_item_id) covers forward lookup
-- (items in a course) but NOT the reverse: "which courses contain this item?".
-- Needed for: content impact analysis, content deletion safety checks.
-- PostgreSQL does NOT auto-create FK indexes — explicit index required.
CREATE INDEX idx_course_content_items_content_item_id ON course_content_items(content_item_id);

-- ---------------------------------------------------------------------------
-- 7. COURSE REVIEWS
-- ---------------------------------------------------------------------------

-- [course_reviews — separate table from courses]: Ratings are an aggregate of user
-- submissions, not a property of the course itself. Storing avg_rating on courses
-- would require update triggers or app-level synchronization. Instead, the courses
-- service computes AVG(rating) via query when needed, and can cache it as needed.
-- Separating also gives full history: who rated what and when.
--
-- [deleted_at on reviews]: Soft delete allows admins to hide inappropriate or
-- fraudulent reviews without physical deletion. Preserves FK integrity and audit trail.
-- WHERE deleted_at IS NULL in all public-facing review queries.
CREATE TABLE course_reviews (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    course_id   uuid        NOT NULL REFERENCES courses(id) ON DELETE RESTRICT,
    user_id     uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,

    -- [CHECK BETWEEN 1 AND 5]: Standard 5-star scale. Enforced at DB level so
    -- a bug in the frontend (submitting rating=0 or rating=6) cannot corrupt
    -- the computed average. BETWEEN is inclusive on both ends.
    rating      integer     NOT NULL CONSTRAINT course_reviews_rating_check CHECK (rating BETWEEN 1 AND 5),
    comment     text,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    deleted_at  timestamptz,

    -- [deleted_by_user_id]: added in migration 000011 — records WHO deleted a review,
    -- distinct from deleted_at (WHEN). Needed because delete can be self (owner deletes
    -- own review, REVW-03) or admin (moderation, any review) — deleted_by_user_id is the
    -- only way to tell them apart, since admin-delete-review isn't currently covered by
    -- ADMN-10's admin_actions audit trail. Nullable, not backfilled for pre-migration
    -- deletes (unknown). Not yet read back via any API — DB-only audit trail for now.
    deleted_by_user_id uuid REFERENCES users(id),
    CONSTRAINT course_reviews_deleted_at_after_created CHECK (deleted_at IS NULL OR deleted_at >= created_at),
    -- [comment_length CHECK]: added in migration 000010 — prevents comment spam.
    -- Limits review comments to 2000 characters. NULL is allowed (rating-only reviews).
    CONSTRAINT course_reviews_comment_length_check CHECK (comment IS NULL OR char_length(comment) <= 2000)
);

-- [Partial unique WHERE deleted_at IS NULL]: One active review per user per course.
-- A hard UNIQUE (user_id, course_id) would block re-reviews after soft-delete:
--   user deletes review (deleted_at set) → tries to re-submit → INSERT fails because
--   the deleted row still occupies the unique slot.
-- Partial unique excludes deleted rows, allowing a new review after soft-delete.
CREATE UNIQUE INDEX idx_course_reviews_user_id_course_id_active_unique ON course_reviews(user_id, course_id) WHERE deleted_at IS NULL;

-- [Partial index WHERE deleted_at IS NULL]: Public queries only need active reviews.
-- Soft-deleted reviews are excluded from rating aggregations and display.
CREATE INDEX idx_course_reviews_course_id_active ON course_reviews(course_id) WHERE deleted_at IS NULL;

-- ---------------------------------------------------------------------------
-- 8. CONTENT REVIEWS
-- ---------------------------------------------------------------------------

-- [content_reviews — mirrors course_reviews for individual content items]:
-- Content items (videos, books, presentations) can be purchased and consumed
-- independently of a course. User feedback on individual items is valuable for:
--   1. Content quality signals — which videos/books users find most useful
--   2. Purchase decisions — buyers see ratings before buying standalone content
--   3. Creator feedback — content authors see per-item ratings separately from course ratings
-- Structure intentionally mirrors course_reviews for consistency.
CREATE TABLE content_reviews (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    content_item_id uuid        NOT NULL REFERENCES content_items(id) ON DELETE RESTRICT,
    user_id         uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    rating          integer     NOT NULL CONSTRAINT content_reviews_rating_check CHECK (rating BETWEEN 1 AND 5),
    comment         text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    deleted_at      timestamptz,

    -- [deleted_by_user_id]: added in migration 000011 — same rationale as
    -- course_reviews.deleted_by_user_id above (see that comment).
    deleted_by_user_id uuid REFERENCES users(id),
    CONSTRAINT content_reviews_deleted_at_after_created CHECK (deleted_at IS NULL OR deleted_at >= created_at),
    -- [comment_length CHECK]: added in migration 000010 — prevents comment spam.
    -- Limits review comments to 2000 characters. NULL is allowed (rating-only reviews).
    CONSTRAINT content_reviews_comment_length_check CHECK (comment IS NULL OR char_length(comment) <= 2000)
);

-- [Partial unique WHERE deleted_at IS NULL]: Same rationale as course_reviews —
-- allows re-review after soft-delete without hard unique blocking the INSERT.
CREATE UNIQUE INDEX idx_content_reviews_user_id_content_item_id_active_unique ON content_reviews(user_id, content_item_id) WHERE deleted_at IS NULL;

-- [Partial index WHERE deleted_at IS NULL]: Same rationale as idx_course_reviews_course_id_active.
CREATE INDEX idx_content_reviews_content_item_id_active ON content_reviews(content_item_id) WHERE deleted_at IS NULL;

-- ---------------------------------------------------------------------------
-- 9. PAYMENTS
-- (created before user_course_access, user_content_access, and consultation_bookings — all ref it)
-- ---------------------------------------------------------------------------

-- CLAUDE.md domain: "payments/ — Payments, Stripe, Przelewy24, refunds"
CREATE TABLE payments (
    id                  uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id             uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,

    -- [bigint for amount]: Stores smallest currency unit (1 PLN = 100 units).
    -- IEEE 754 float: 0.1 + 0.2 = 0.30000000000000004. A PLN 1999.99 payment
    -- stored as FLOAT would drift after arithmetic. bigint = exact always.
    -- [CHECK amount > 0]: A zero or negative payment is a bug. Mirrors the same
    -- constraint on refunds and expenses — all financial amounts are positive.
    amount              bigint      NOT NULL CONSTRAINT payments_amount_positive CHECK (amount > 0),

    -- [currency column]: Platform supports PLN (Przelewy24) and potentially USD/EUR
    -- (Stripe). Required for correct P&L grouping — see monthly_revenue view.
    -- Without this, SUM(amount) across currencies produces nonsense.
    -- [DEFAULT 'PLN']: Primary market is Poland. Avoids requiring the app to always
    -- pass currency explicitly for the common case. EUR/USD flows set it explicitly.
    currency            text        NOT NULL DEFAULT 'PLN',

    status              text        NOT NULL CONSTRAINT payments_status_check         CHECK (status IN ('pending', 'completed', 'failed')),

    -- ['manual' in payment_method]: Admins can record offline bank transfers and
    -- manual payments. Matches admin_actions 'record_expense' pattern.
    payment_method      text        NOT NULL CONSTRAINT payments_payment_method_check CHECK (payment_method IN ('card', 'bank_transfer', 'manual')),

    -- [nullable provider_reference]: Set by Stripe/P24 webhook after confirmation.
    -- NULL during 'pending'. Webhook handlers look up by this reference.
    provider_reference  text        CONSTRAINT payments_provider_reference_check CHECK (provider_reference IS NULL OR length(btrim(provider_reference)) > 0),

    -- [UTM fields denormalized here]: Captured at payment moment for conversion
    -- attribution. Denormalizing onto the payment avoids a JOIN to a sessions table
    -- on every P&L/attribution query. Trade-off: slight duplication vs query simplicity.
    utm_source          text,
    utm_medium          text,
    utm_campaign        text,
    utm_content         text,
    utm_term            text,

    -- [gclid separate from UTMs]: Google Click ID is a separate Google Ads attribution
    -- identifier, not part of the standard UTM parameter set.
    gclid               text,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT payments_currency_length CHECK (char_length(currency) = 3)
);

CREATE INDEX idx_payments_user_id_created_at ON payments(user_id, created_at DESC);
CREATE INDEX idx_payments_status_created_at ON payments(status, created_at);
CREATE INDEX idx_payments_utm_campaign ON payments(utm_campaign) WHERE utm_campaign IS NOT NULL;

-- [provider_reference partial index]: Stripe/P24 webhook handlers look up:
--   SELECT * FROM payments WHERE provider_reference = $1
-- Partial (WHERE NOT NULL) excludes all manual payments — keeps the index small
-- and only covers rows that webhooks will ever query.
CREATE INDEX idx_payments_provider_reference ON payments(provider_reference) WHERE provider_reference IS NOT NULL;

-- [Polymorphic resource_id, no FK]: A line item can be a course or a consultation.
-- PostgreSQL cannot enforce a FK to multiple tables simultaneously. Application
-- logic in the payments service validates resource existence before INSERT.
-- resource_type acts as a discriminator for which table to join.
CREATE TABLE payment_line_items (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    payment_id      uuid        NOT NULL REFERENCES payments(id) ON DELETE RESTRICT,
    -- ['content_item' included]: Users can purchase individual content items (PYMT-07).
    -- Three resource types map to three separate access tables:
    --   course        → user_course_access
    --   consultation  → consultation_bookings
    --   content_item  → user_content_access
    resource_type   text        NOT NULL CONSTRAINT payment_line_items_resource_type_check CHECK (resource_type IN ('course', 'consultation', 'content_item')),
    resource_id     uuid        NOT NULL,

    -- [CHECK amount > 0]: A line item amount of zero or negative is a billing bug.
    -- Mirrors the same constraint on payments.amount and refunds.amount.
    amount          bigint      NOT NULL CONSTRAINT payment_line_items_amount_positive CHECK (amount > 0),
    description     text,
    created_at      timestamptz NOT NULL DEFAULT now()
);

-- [FK index — critical]: PostgreSQL does NOT auto-create indexes for FK columns.
-- Every query "get line items for payment X" would be a full seq scan without this.
-- Also required for the JOIN in revenue reports.
CREATE INDEX idx_payment_line_items_payment_id ON payment_line_items(payment_id);

-- [resource_type + resource_id index]: "Which payment covers this resource?"
-- (e.g. find payment for a given course purchase). Polymorphic FK lookup.
CREATE INDEX idx_payment_line_items_resource_type_resource_id ON payment_line_items(resource_type, resource_id);

CREATE TABLE refunds (
    id                  uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    payment_id          uuid        NOT NULL REFERENCES payments(id) ON DELETE RESTRICT,

    -- [CHECK amount > 0]: A zero or negative refund is a bug. Catching it at the
    -- DB level prevents incorrect financial records regardless of what the refund
    -- service calculates.
    amount              bigint      NOT NULL CONSTRAINT refunds_amount_positive CHECK (amount > 0),
    reason              text,
    created_by_user_id  uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    refunded_at         timestamptz NOT NULL,
    created_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT refunds_refunded_at_after_created CHECK (refunded_at >= created_at)
);

-- [FK index]: monthly_revenue view JOINs refunds → payments per payment_id.
-- Without this index, the P&L view would scan all refunds for each payment.
CREATE INDEX idx_refunds_payment_id ON refunds(payment_id);

-- ---------------------------------------------------------------------------
-- 10. USER COURSE ACCESS & PROGRESS
-- ---------------------------------------------------------------------------

CREATE TABLE user_course_access (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    course_id   uuid        NOT NULL REFERENCES courses(id) ON DELETE RESTRICT,

    -- [nullable payment_id]: Admin-granted and gift-coupon access have no payment.
    -- access_type = 'admin_granted' → payment_id NULL.
    -- access_type = 'gift_coupon'   → payment_id NULL.
    -- access_type = 'purchased'     → payment_id NOT NULL (enforced at app level).
    payment_id  uuid        REFERENCES payments(id) ON DELETE RESTRICT,

    -- ['gift_coupon' access_type]: Users can redeem a gift coupon (gift_coupons table)
    -- to gain course access without a payment. Treated the same as 'admin_granted'
    -- for access control but tracked separately for reporting and coupon audit.
    -- 'granted' (generic free tier) removed — not in scope for this platform.
    access_type text        NOT NULL CONSTRAINT user_course_access_access_type_check CHECK (access_type IN ('purchased', 'admin_granted', 'gift_coupon')),
    status      text        NOT NULL CONSTRAINT user_course_access_status_check      CHECK (status IN ('active', 'revoked', 'refunded')),
    granted_at  timestamptz NOT NULL,
    expires_at  timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT user_course_access_granted_at_after_created CHECK (granted_at >= created_at),
    CONSTRAINT user_course_access_expires_after_granted   CHECK (expires_at IS NULL OR expires_at > granted_at)
);

-- [Partial unique, NOT table-level UNIQUE]: A table-level UNIQUE (user_id, course_id)
-- would prevent re-purchase after refund:
--   1. User buys course  → row inserted (status='active')
--   2. User gets refund  → row updated (status='refunded')
--   3. User buys again   → INSERT fails! (user_id, course_id) pair already exists
-- Partial unique WHERE status='active' enforces "only one active access per course"
-- while allowing multiple historical rows (refunded, revoked).
CREATE UNIQUE INDEX idx_user_course_access_user_id_course_id_active_unique
    ON user_course_access(user_id, course_id) WHERE status = 'active';

CREATE INDEX idx_user_course_access_course_id_active
    ON user_course_access(course_id) WHERE status = 'active';

CREATE TABLE user_course_progress (
    id                  uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id             uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    course_id           uuid        NOT NULL REFERENCES courses(id) ON DELETE RESTRICT,
    status              text        NOT NULL CONSTRAINT user_course_progress_status_check  CHECK (status IN ('not_started', 'in_progress', 'completed')),

    -- [CHECK 0-100]: Catches calculation bugs in the progress service before they
    -- persist. A progress_percent of 101 or -5 indicates a logic error.
    progress_percent    integer     NOT NULL DEFAULT 0 CONSTRAINT user_course_progress_percent_check CHECK (progress_percent BETWEEN 0 AND 100),
    started_at          timestamptz,
    last_interacted_at  timestamptz,
    completed_at        timestamptz,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    -- [UNIQUE (user_id, course_id)]: One progress row per user per course.
    -- UPSERT pattern: INSERT ... ON CONFLICT (user_id, course_id) DO UPDATE SET ...
    -- The UNIQUE constraint also creates the index needed for those UPSERTs.
    CONSTRAINT user_course_progress_unique                       UNIQUE (user_id, course_id),
    CONSTRAINT user_course_progress_started_at_after_created     CHECK (started_at IS NULL OR started_at >= created_at),
    CONSTRAINT user_course_progress_last_interacted_after_created CHECK (last_interacted_at IS NULL OR last_interacted_at >= created_at),
    CONSTRAINT user_course_progress_completed_at_after_created   CHECK (completed_at IS NULL OR completed_at >= created_at),
    CONSTRAINT user_course_progress_started_when_active          CHECK (status = 'not_started' OR started_at IS NOT NULL),
    CONSTRAINT user_course_progress_completed_at_100             CHECK (status != 'completed' OR progress_percent = 100)
);

CREATE TABLE user_content_progress (
    id                  uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id             uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    content_item_id     uuid        NOT NULL REFERENCES content_items(id) ON DELETE RESTRICT,
    status              text        NOT NULL CONSTRAINT user_content_progress_status_check  CHECK (status IN ('not_started', 'in_progress', 'completed')),
    progress_percent    integer     NOT NULL DEFAULT 0 CONSTRAINT user_content_progress_percent_check CHECK (progress_percent BETWEEN 0 AND 100),
    time_spent_minutes  integer,
    started_at          timestamptz,
    last_interacted_at  timestamptz,
    completed_at        timestamptz,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT user_content_progress_unique                       UNIQUE (user_id, content_item_id),
    CONSTRAINT user_content_progress_time_spent_non_negative      CHECK (time_spent_minutes IS NULL OR time_spent_minutes >= 0),
    CONSTRAINT user_content_progress_started_at_after_created     CHECK (started_at IS NULL OR started_at >= created_at),
    CONSTRAINT user_content_progress_last_interacted_after_created CHECK (last_interacted_at IS NULL OR last_interacted_at >= created_at),
    CONSTRAINT user_content_progress_completed_at_after_created   CHECK (completed_at IS NULL OR completed_at >= created_at),
    CONSTRAINT user_content_progress_started_when_active          CHECK (status = 'not_started' OR started_at IS NOT NULL),
    CONSTRAINT user_content_progress_completed_at_100             CHECK (status != 'completed' OR progress_percent = 100)
);

-- [Separate video/document engagement tables]: Video and document engagement have
-- fundamentally different metrics:
--   video    → seconds watched, playhead position (watched_seconds, last_position_seconds)
--   document → pages viewed, last page (viewed_pages, last_page)
-- A single engagement table with nullable columns for each type would be sparse,
-- ambiguous (is NULL "not applicable" or "not recorded"?), and harder to index.
CREATE TABLE user_video_engagement (
    id                      uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id                 uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    content_item_id         uuid        NOT NULL REFERENCES content_items(id) ON DELETE RESTRICT,

    -- [CHECK >= 0]: Watched seconds cannot be negative. Defensive against clock
    -- drift bugs or subtraction errors in the frontend tracking code.
    watched_seconds         integer     NOT NULL DEFAULT 0 CONSTRAINT user_video_engagement_watched_seconds_check CHECK (watched_seconds >= 0),
    last_position_seconds   integer,
    started_at              timestamptz,
    last_watched_at         timestamptz,
    completed_at            timestamptz,
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT user_video_engagement_unique UNIQUE (user_id, content_item_id)
);

CREATE TABLE user_document_engagement (
    id                  uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id             uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    content_item_id     uuid        NOT NULL REFERENCES content_items(id) ON DELETE RESTRICT,
    viewed_pages        integer,
    last_page           integer,
    time_spent_minutes  integer,
    started_at          timestamptz,
    last_viewed_at      timestamptz,
    completed_at        timestamptz,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT user_document_engagement_unique UNIQUE (user_id, content_item_id)
);

-- ---------------------------------------------------------------------------
-- 11. USER CONTENT ACCESS
-- (individual content item purchases, separate from course-level access)
-- ---------------------------------------------------------------------------

-- [user_content_access vs user_course_access]: A user can purchase a single
-- content item (video, book) without buying the full course. This is a separate
-- access model — course access grants access to all course_content_items,
-- while content access is per-item. The content/ module checks both tables
-- before returning a content item.
--
-- [access_type]: 'purchased' (via payment), 'admin_granted' (manual override),
-- 'gift_coupon' (coupon redemption). No generic 'granted' free tier for content items.
-- Keeping the set tight prevents unintended access type creep.
CREATE TABLE user_content_access (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    content_item_id uuid        NOT NULL REFERENCES content_items(id) ON DELETE RESTRICT,

    -- [nullable payment_id]: admin_granted and gift_coupon access have no payment.
    payment_id      uuid        REFERENCES payments(id) ON DELETE RESTRICT,
    access_type     text        NOT NULL CONSTRAINT user_content_access_access_type_check CHECK (access_type IN ('purchased', 'admin_granted', 'gift_coupon')),
    status          text        NOT NULL CONSTRAINT user_content_access_status_check CHECK (status IN ('active', 'revoked', 'refunded')),
    granted_at      timestamptz NOT NULL,

    -- [expires_at nullable]: Content access can be time-limited (e.g., promotional coupon).
    -- NULL = permanent.
    expires_at      timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);

-- [Partial unique WHERE status='active']: Same pattern as user_course_access.
-- Allows re-purchase after refund while enforcing one active access at a time.
CREATE UNIQUE INDEX idx_user_content_access_user_id_content_item_id_active_unique
    ON user_content_access(user_id, content_item_id) WHERE status = 'active';

-- [Partial WHERE status='active']: added in migration 000004 — admin query "who has access to this item?"
-- The unique index above leads with user_id, so it cannot serve lookups by content_item_id alone.
CREATE INDEX idx_user_content_access_content_item_id_active
    ON user_content_access(content_item_id) WHERE status = 'active';

-- ---------------------------------------------------------------------------
-- 12. USER NOTES
-- ---------------------------------------------------------------------------

-- [user_notes — personal note-taking attached to learning content]:
-- Users can annotate their learning experience at three levels:
--   1. Course-level note   → resource_type='course',        resource_id=course.id
--   2. Content-level note  → resource_type='content_item',  resource_id=content_item.id
--   3. Standalone note     → resource_type=NULL,            resource_id=NULL
-- A single table handles all three cases. The CHECK constraint enforces that
-- resource_type and resource_id are either both NULL (standalone) or both set (attached).
--
-- [No FK on resource_id — polymorphic]: resource_id may point to courses or
-- content_items. PostgreSQL cannot enforce a FK to multiple tables simultaneously.
-- The app validates resource existence based on resource_type before INSERT.
--
-- [deleted_at]: Soft delete — notes are personal data. Physical deletion would
-- break any future "restore deleted notes" feature and loses audit history.
CREATE TABLE user_notes (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    resource_type text        CONSTRAINT user_notes_resource_type_check CHECK (resource_type IN ('course', 'content_item')),
    resource_id   uuid,

    -- [title NOT NULL]: Required for note listings, search results, and any UI preview
    -- that shows notes without loading the full body. A note without a title is
    -- unusable in a list context.
    title         text        NOT NULL,

    -- [description nullable]: Optional short preview or subtitle. Useful for showing
    -- a note summary in cards without rendering the full markdown body.
    description   text,

    body          text        NOT NULL,
    deleted_at    timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),

    -- [Paired nullability constraint]: Prevents half-set state where resource_type
    -- is set but resource_id is NULL (or vice versa). Either both are present
    -- (note attached to a resource) or both are NULL (standalone note).
    CONSTRAINT user_notes_resource_check CHECK (
        (resource_type IS NULL AND resource_id IS NULL) OR
        (resource_type IS NOT NULL AND resource_id IS NOT NULL)
    )
);

-- [user_id partial index]: "Give me all active notes for user X" — primary query.
-- Partial index excludes deleted notes from the working set.
CREATE INDEX idx_user_notes_user_id_active ON user_notes(user_id) WHERE deleted_at IS NULL;

-- [resource index]: "Give me all active notes for course Y" or "for content item Z".
-- Enables the resource-attached note display in course/content pages.
CREATE INDEX idx_user_notes_resource_type_resource_id_active ON user_notes(resource_type, resource_id) WHERE resource_type IS NOT NULL AND deleted_at IS NULL;

-- ---------------------------------------------------------------------------
-- 13. CONSULTATIONS
-- ---------------------------------------------------------------------------

-- CLAUDE.md domain: "consultations/ — 1:1 consultation sessions, availability slots"
--
-- [consultation_slots — admin-managed availability calendar]:
-- The admin creates slots (date + start_time + duration) in advance. Users pick
-- from available slots when submitting a brief. This separates scheduling supply
-- (admin creates slots) from demand (users request bookings). This enables
-- future auto-booking without manual coordination.
CREATE TABLE consultation_slots (
    id                 uuid        PRIMARY KEY DEFAULT gen_random_uuid(),

    -- [consultant_id]: The consultant (an admin/subadmin user) who conducts this slot. Each
    -- consultant has their own slots, so several consultants can work at the same time.
    -- Added in migration 000018.
    consultant_id      uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    date               date        NOT NULL,

    -- [time type for start_time]: Pure wall-clock time without date. The slot's
    -- full datetime is reconstructed as (date + start_time) in the app, cast to
    -- the admin's configured timezone. Storing as a separate date+time pair
    -- allows querying "all slots on date X" and "all slots starting at 10:00"
    -- independently.
    start_time         time        NOT NULL,

    -- [CHECK duration_minutes > 0]: Zero-duration or negative-duration slots are
    -- nonsensical. Prevents a data entry mistake from creating unbookable slots.
    -- The actual length (120 min) comes from configuration, not from the schema.
    -- [constraint name]: renamed from consultation_slots_duration_positive in migration 000019 to follow <table>_<column>_check.
    duration_minutes   integer     NOT NULL CONSTRAINT consultation_slots_duration_minutes_check CHECK (duration_minutes > 0),

    -- [DEFAULT 'available']: New slots are immediately available. Status transitions:
    -- available → booked (as soon as a booking is created for this slot)
    -- available → blocked (admin blocks the slot, e.g., holiday)
    -- booked → available would happen on cancellation (handled in app).
    status             text        NOT NULL DEFAULT 'available' CONSTRAINT consultation_slots_status_check CHECK (status IN ('available', 'booked', 'blocked')),
    -- [nullable updated_by]: slots are generated by the system, so they have no author;
    -- replaces created_by_user_id in migration 000018 and holds the admin who last
    -- blocked/unblocked the slot (NULL for untouched generated slots).
    updated_by         uuid        REFERENCES users(id) ON DELETE RESTRICT,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),

    -- [UNIQUE (consultant_id, date, start_time)]: A consultant cannot have two slots starting at
    -- the same time on the same day, while different consultants can. Also makes slot generation
    -- idempotent (INSERT ... ON CONFLICT DO NOTHING). Replaced (date, start_time) in migration 000018.
    CONSTRAINT consultation_slots_consultant_date_time_unique UNIQUE (consultant_id, date, start_time)
);

-- [Partial index WHERE status='available']: The primary query on this table is:
--   SELECT * FROM consultation_slots WHERE status='available' ORDER BY date, start_time
-- Partial index excludes booked and blocked slots — the relevant working set shrinks
-- significantly over time as slots fill up.
CREATE INDEX idx_consultation_slots_date_start_time_available
    ON consultation_slots(date, start_time) WHERE status = 'available';

-- Admin calendar: view booked slots; also used for bulk-blocking date ranges (e.g. vacation)
CREATE INDEX idx_consultation_slots_date_start_time_booked
    ON consultation_slots(date, start_time) WHERE status = 'booked';

-- Booking flow: the brief and the booking are written in one transaction; emails go through event_outbox.
--
-- [Separate brief and booking tables]: A brief is the user's request (goal, context).
-- A booking is the scheduled session that results from processing the brief.
-- They have different lifecycles:
--   brief   → submitted once, transitions: submitted → processing → booked/failed
--   booking → may be rescheduled (each reschedule = new row, not mutation)
CREATE TABLE consultation_briefs (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,

    -- [slot_id NOT NULL]: Brief submission requires a slot selection (SLOT-03).
    -- The user picks a slot from available slots before submitting. The worker
    -- atomically marks the slot as 'booked' when processing the brief.
    -- NOT NULL enforces this at the DB level — a brief without a slot cannot exist.
    slot_id       uuid        NOT NULL REFERENCES consultation_slots(id) ON DELETE RESTRICT,

    -- [goal_type — typed consultation category]: Structured field for analytics
    -- and admin routing. Enables: "how many 'recover_after_breakup' consultations
    -- this month?" without parsing free-text. NOT NULL since migration 000019 — the brief
    -- form requires it; new categories require only a migration, not code changes.
    -- The free-text 'goal' field below captures the personal details.
    goal_type     text        NOT NULL CONSTRAINT consultation_briefs_goal_type_check CHECK (goal_type IN ('bring_partner_back', 'recover_after_breakup', 'improve_good_relationship', 'recover_problematic_relationship', 'improve_meeting_skills', 'find_good_partner_skills', 'analyze_situation', 'check_partner')),

    goal          text        NOT NULL,
    context       text        NOT NULL,

    -- [review_notes — admin preparation notes]: Private field visible only to
    -- admin/subadmin. Used to jot down preparation notes before the consultation:
    -- key concerns, prior history, approach. NOT visible to the user.
    -- Stored on the brief (not a separate table) since there is one set of notes
    -- per brief and no history tracking is required for now.
    review_notes  text,

    -- [no status column]: dropped in migration 000019 — the brief has no lifecycle of its own;
    -- the consultation state lives on consultation_bookings.status.
    -- [no metadata_json / submitted_at]: dropped in migration 000019 — nothing read metadata_json,
    -- and with no draft state submitted_at only duplicated created_at.
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

-- [user_id index]: User's consultation history:
--   SELECT * FROM consultation_briefs WHERE user_id = $1 ORDER BY created_at DESC
CREATE INDEX idx_consultation_briefs_user_id ON consultation_briefs(user_id);

-- [no unique index on slot_id]: dropped in migration 000019 together with the status-based one. A brief is
-- always stored with its booking, so double booking is prevented by idx_consultation_bookings_slot_id_active_unique;
-- a brief-level index would also block booking a slot again after a cancellation.

CREATE TABLE consultation_bookings (
    id                          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    brief_id                    uuid        NOT NULL REFERENCES consultation_briefs(id) ON DELETE RESTRICT,
    user_id                     uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,

    -- [slot_id NOT NULL on booking]: The slot the booking currently occupies. A reschedule
    -- (migration 000019) updates slot_id and scheduled_at of the same booking in one
    -- transaction: the new slot becomes 'booked', the old one 'available'. No admin
    -- confirmation and no new row, so the history lives in admin_actions and events.
    slot_id                     uuid        NOT NULL REFERENCES consultation_slots(id) ON DELETE RESTRICT,

    -- [nullable payment_id]: Admin-booked or free consultations have no payment.
    payment_id                  uuid        REFERENCES payments(id) ON DELETE RESTRICT,
    -- [DEFAULT 'created']: added in migration 000019 — a new booking always starts as 'created',
    -- so the insert does not have to set it.
    status                      text        NOT NULL DEFAULT 'created' CONSTRAINT consultation_bookings_status_check CHECK (status IN ('created', 'confirmed', 'cancelled', 'completed', 'no_show')),
    scheduled_at                timestamptz NOT NULL,
    confirmed_at                timestamptz,
    cancelled_at                timestamptz,
    completed_at                timestamptz,

    -- [no rescheduled_from_booking_id, no 'rescheduled' status]: dropped in migration 000019.
    handled_by_user_id          uuid        REFERENCES users(id) ON DELETE RESTRICT,
    notes                       text,
    created_at                  timestamptz NOT NULL DEFAULT now(),
    updated_at                  timestamptz NOT NULL DEFAULT now()
);

-- [brief_id unique index]: one booking per brief, since a reschedule moves the same booking
-- (migration 000019). It also serves brief_id lookups, so the plain brief_id index is gone.
CREATE UNIQUE INDEX idx_consultation_bookings_brief_id_unique
    ON consultation_bookings(brief_id);

-- [slot_id active unique index]: added in migration 000019 — a slot holds at most one live
-- booking (SLOT-03 guard after a reschedule). The slot row lock and status stay the first guard.
-- Cancelled/completed bookings do not hold the slot. The admin calendar joins slots to bookings here.
CREATE UNIQUE INDEX idx_consultation_bookings_slot_id_active_unique
    ON consultation_bookings(slot_id) WHERE status IN ('created', 'confirmed');

CREATE INDEX idx_consultation_bookings_slot_id ON consultation_bookings(slot_id);

-- [handled_by_user_id index]: added in migration 000019 — the admin list filters and the confirm/complete/no-show guards
-- match this column, and the FK check scans the table when a user is deleted.
CREATE INDEX idx_consultation_bookings_handled_by_user_id ON consultation_bookings(handled_by_user_id);
CREATE INDEX idx_consultation_bookings_user_id_status ON consultation_bookings(user_id, status);

-- [scheduled_at index]: Admin dashboard "upcoming sessions" query:
--   SELECT * FROM consultation_bookings WHERE scheduled_at > now() ORDER BY scheduled_at ASC
-- The partial predicate is kept from the time scheduled_at was nullable; it is set on every booking now.
CREATE INDEX idx_consultation_bookings_scheduled_at
    ON consultation_bookings(scheduled_at) WHERE scheduled_at IS NOT NULL;

-- [booking_reminders]: added in migration 000023 — the reminders of NOTI-05. A booking create or reschedule plans
-- up to 2 reminders (24 h and 3 h before) for each of the 2 recipients; the reminder poller publishes the due ones.
-- Pending rows of a booking are deleted on cancel and replaced on reschedule, sent/failed rows stay as history.
CREATE TABLE booking_reminders (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    booking_id      uuid        NOT NULL REFERENCES consultation_bookings(id) ON DELETE RESTRICT,

    -- [recipient_id + recipient_role]: planned with the row, so the poller needs no role lookup; the role picks the
    -- event type and the template (client or consultant wording).
    recipient_id    uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    recipient_role  text        NOT NULL CONSTRAINT booking_reminders_recipient_role_check CHECK (recipient_role IN ('client', 'consultant')),
    hours_before    integer     NOT NULL CONSTRAINT booking_reminders_hours_before_check CHECK (hours_before > 0),

    -- [remind_at / send_until]: the reminder is sent from remind_at on and dropped after send_until, so a worker that was
    -- down still sends a late reminder, but not one that no longer makes sense.
    remind_at       timestamptz NOT NULL,
    send_until      timestamptz NOT NULL,
    status          text        NOT NULL DEFAULT 'pending' CONSTRAINT booking_reminders_status_check CHECK (status IN ('pending', 'sent', 'failed')),
    attempt_count   integer     NOT NULL DEFAULT 0 CONSTRAINT booking_reminders_attempt_count_check CHECK (attempt_count >= 0),
    last_error      text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),

    -- [unique_reminder]: planning the same reminder twice (or back to an already sent time) is a no-op via ON CONFLICT.
    CONSTRAINT booking_reminders_unique_reminder UNIQUE (booking_id, recipient_role, hours_before, remind_at),
    CONSTRAINT booking_reminders_send_until_after_remind_at CHECK (send_until > remind_at)
);

-- [remind_at index]: the poller reads the due pending rows ordered by remind_at; the partial index skips sent/failed history.
CREATE INDEX idx_booking_reminders_remind_at_pending
    ON booking_reminders(remind_at) WHERE status = 'pending';

-- ---------------------------------------------------------------------------
-- 14. CONSULTATION OUTCOMES
-- ---------------------------------------------------------------------------

-- [consultation_outcomes — post-consultation results for the user]:
-- Separated from consultation_briefs because outcomes represent a different lifecycle
-- phase: briefs are pre-consultation (request + preparation), outcomes are
-- post-consultation (what was learned and recommended).
-- Mixing pre- and post-consultation data in one table makes the brief's lifecycle
-- ambiguous — a brief with NULL recommendation could mean "not consulted yet" or
-- "consulted but admin forgot to fill in". A separate table makes the state explicit:
-- no row = consultation not yet completed; row exists = outcomes recorded.
--
-- [UNIQUE (brief_id)]: One outcome per brief. Enforced at DB level so the
-- consultation service cannot accidentally create duplicate outcome rows.
--
-- [recommendation — visible to user after consultation]: Personal recommendations
-- written by the admin/consultant. The user can return to read them anytime
-- from their consultation history.
--
-- [knowledge — private insights gained during consultation]: Personal notes the
-- user received (strategies, frameworks, action steps). Stored permanently so
-- the user never loses access to what they learned, even months later.
CREATE TABLE consultation_outcomes (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    brief_id        uuid        NOT NULL REFERENCES consultation_briefs(id) ON DELETE RESTRICT,
    recommendation  text,
    knowledge       text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT consultation_outcomes_brief_unique UNIQUE (brief_id)
);

-- ---------------------------------------------------------------------------
-- 15. CAMPAIGNS
-- ---------------------------------------------------------------------------

-- [campaigns table — 3NF normalization of expenses]:
-- campaign_name is functionally dependent on campaign_id, not on the expense itself
-- (a 3NF violation: transitive dependency). Separating into a campaigns table ensures:
--   1. Campaign names are consistent across all expenses for the same campaign
--   2. Renaming a campaign requires one UPDATE, not N UPDATEs across all expense rows
--   3. campaign_id FK enforces referential integrity — no typos in campaign IDs
--
-- [text PRIMARY KEY]: campaign_id is an external identifier (Google Ads campaign ID,
-- Meta campaign ID, etc.). Using the external ID as PK avoids a surrogate UUID
-- and makes joins from expenses readable without an extra lookup.
CREATE TABLE campaigns (
    id          text        PRIMARY KEY,
    name        text        NOT NULL CONSTRAINT campaigns_name_nonempty CHECK (btrim(name) <> ''),

    -- [platform CHECK]: Which ad platform this campaign runs on. Typed for analytics
    -- (ROAS per platform, budget allocation). DEFAULT 'google' — the primary ad channel.
    -- New platforms (e.g. linkedin) require only a migration, not code changes.
    platform    text        NOT NULL DEFAULT 'google' CONSTRAINT campaigns_platform_check CHECK (platform IN ('google', 'meta', 'tiktok', 'other')),

    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

-- ---------------------------------------------------------------------------
-- 16. EXPENSES
-- ---------------------------------------------------------------------------

-- CLAUDE.md domain: "pnl/ — P&L reporting, expenses, campaign costs"
-- Expenses feed the monthly_pnl view: profit = revenue - expenses.
-- Stored in DB (not a spreadsheet) to make them queryable and auditable.
CREATE TABLE expenses (
    id                  uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    category            text        NOT NULL CONSTRAINT expenses_category_check CHECK (category IN ('hosting', 'tooling', 'contractor', 'marketing', 'other')),

    -- [CHECK amount > 0]: An expense of zero or negative amount is nonsensical.
    amount              bigint      NOT NULL CONSTRAINT expenses_amount_positive CHECK (amount > 0),

    -- [DEFAULT 'PLN']: Same rationale as payments.currency — primary market is Poland.
    currency            text        NOT NULL DEFAULT 'PLN',
    description         text,
    occurred_at         timestamptz NOT NULL,
    vendor              text,

    -- [campaign_id FK → campaigns]: Links expense to a campaign record.
    -- campaign_name removed — now derived via JOIN to campaigns table (3NF).
    campaign_id         text        REFERENCES campaigns(id) ON DELETE RESTRICT,

    -- [nullable course_id FK]: Marketing/hosting expenses can be attributed to a
    -- specific course for per-course P&L. NULL = platform-wide expense.
    course_id           uuid        REFERENCES courses(id) ON DELETE RESTRICT,

    -- [nullable content_item_id FK]: Expenses can also be attributed to an individual
    -- content item (e.g., production cost for a specific video). Mutually exclusive
    -- with course_id — an expense targets either a course, a content item, or neither
    -- (platform-wide). The CHECK constraint enforces this at the DB level.
    content_item_id     uuid        REFERENCES content_items(id) ON DELETE RESTRICT,

    external_reference  text,
    metadata_json       jsonb,
    created_by_user_id  uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    created_at          timestamptz NOT NULL DEFAULT now(),

    -- [updated_at]: Expenses may be corrected after entry (wrong amount, category).
    -- updated_at lets dependent caches detect stale P&L calculations.
    updated_at          timestamptz NOT NULL DEFAULT now(),

    -- [expenses_resource_exclusive]: An expense belongs to at most one resource.
    -- course_id and content_item_id cannot both be set simultaneously. Both can be
    -- NULL (platform-wide expense). This prevents ambiguous attribution in P&L reports.
    CONSTRAINT expenses_resource_exclusive CHECK (course_id IS NULL OR content_item_id IS NULL)
);

CREATE INDEX idx_expenses_occurred_at ON expenses(occurred_at);
CREATE INDEX idx_expenses_campaign_id ON expenses(campaign_id) WHERE campaign_id IS NOT NULL;
CREATE INDEX idx_expenses_course_id ON expenses(course_id) WHERE course_id IS NOT NULL;
CREATE INDEX idx_expenses_content_item_id ON expenses(content_item_id) WHERE content_item_id IS NOT NULL;

-- ---------------------------------------------------------------------------
-- 17. NOTIFICATION PREFERENCES
-- ---------------------------------------------------------------------------

-- [notification_preferences — separate table from users]:
-- Preferences are a settings concern, not an identity concern. Keeping them in a
-- separate table avoids adding many boolean columns to the users table, which is
-- loaded on every auth check. Rows are created lazily (first time user visits settings)
-- or eagerly (on registration). The notification worker reads this table before
-- deciding whether to enqueue an email delivery.
--
-- [PRIMARY KEY = user_id]: 1:1 relation — one preferences row per user. Using
-- user_id as PK (not a surrogate UUID) removes a JOIN step: SELECT directly by
-- user_id, no need to look up a separate id first.
--
-- [boolean NOT NULL DEFAULT true]: All notification types default to opt-in.
-- This is the safest default for a new platform — users expect to receive relevant
-- notifications. They can opt out explicitly in settings.
CREATE TABLE notification_preferences (
    user_id                      uuid        PRIMARY KEY REFERENCES users(id) ON DELETE RESTRICT,

    -- [only opt-out emails have a flag]: migration 000021 (email policy of 2026-12-21) dropped
    -- email_on_booking_confirmed/_rescheduled/_cancelled, email_on_consultation_booked, email_on_reminder,
    -- email_on_failed_job and email_on_new_content. Emails about a booking, reminders, failed-job alerts and
    -- course/content announcements are mandatory, so a flag for them would be a switch that does nothing.

    -- [email_on_support_reply — user-facing]: Notifies the user when admin/subadmin replies to their
    -- support message; sent only if the message is still unread 3 h later (Phase 4.1).
    email_on_support_reply       boolean     NOT NULL DEFAULT true,

    -- [email_on_support_message — admin-facing]: Same 3 h rule for a new message in any chat.
    email_on_support_message     boolean     NOT NULL DEFAULT true,

    -- [email_on_announcement — user-facing]: Platform-wide and article announcements by email; course and
    -- content announcements are mandatory. Announcements are always visible in the platform feed.
    email_on_announcement        boolean     NOT NULL DEFAULT true,

    created_at                   timestamptz NOT NULL DEFAULT now(),
    updated_at                   timestamptz NOT NULL DEFAULT now()
);

-- ---------------------------------------------------------------------------
-- 18. NOTIFICATIONS
-- ---------------------------------------------------------------------------

-- CLAUDE.md domain: "notifications/ — Notification delivery"
-- CLAUDE.md event flow: NotificationWorker: Send email → Emit "notification_sent"
CREATE TABLE notifications (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,

    -- [kind CHECK]: Typed notification kinds let the frontend render kind-specific UI.
    -- e.g. booking_created → show "View your booking" CTA with booking_id from payload_json.
    -- 'consultation_booked_admin' and 'support_message_admin' are admin-targeted.
    -- 'failed_job_alert' — DLQ alert to admin when an event exhausts retries.
    -- Migration 000021 dropped the kinds nothing writes: booking_confirmed, admin_message, new_content,
    -- re_engagement (function removed) and announcement_sent (announcements have their own delivery table).
    kind            text        NOT NULL CONSTRAINT notifications_kind_check            CHECK (kind IN ('booking_created', 'consultation_booked_admin', 'booking_rescheduled', 'booking_cancelled', 'reminder', 'failed_job_alert', 'support_message_admin', 'payment_confirmed', 'refund_processed', 'support_reply')),
    channel         text        NOT NULL CONSTRAINT notifications_channel_check         CHECK (channel IN ('email', 'in_app')),
    title           text,
    body            text,

    -- ['skipped' instead of 'stubbed']: In local dev, the email module is a no-op stub
    -- (CLAUDE.md infrastructure: "email/ — Email sending — Resend (prod), stub (local dev)").
    -- 'skipped' is an implementation-neutral term — the delivery was intentionally bypassed.
    -- 'stubbed' would leak that there's a stub implementation in the schema.
    delivery_status text        NOT NULL CONSTRAINT notifications_delivery_status_check CHECK (delivery_status IN ('pending', 'skipped', 'sent', 'failed')),

    -- [jsonb payload_json]: Notification workers need context to render emails:
    -- booking ID, course title, scheduled time, etc. JSONB stores this without a
    -- separate notification_data table. Queryable if needed: payload_json->>'booking_id'.
    payload_json    jsonb,
    scheduled_for   timestamptz,

    -- [read_at]: In-app notification read tracking. NULL = unread. Not meaningful for
    -- email channel (would require open-pixel tracking — out of scope here).
    read_at         timestamptz,
    sent_at         timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now()
);

-- [Partial on channel = 'in_app']: replaced the unfiltered (user_id, created_at DESC) index in migration 000022 -
-- the bell feed reads only in-app rows, email rows (the bulk of the table) stay out of the index.
CREATE INDEX idx_notifications_user_id_created_at_in_app
    ON notifications(user_id, created_at DESC) WHERE channel = 'in_app';

-- [Partial index for scheduled+pending]: Workers query:
--   SELECT * FROM notifications WHERE delivery_status='pending' AND scheduled_for <= now()
-- Partial index excludes: already sent, failed, and non-scheduled rows.
-- Much smaller and faster than a full index on (scheduled_for).
CREATE INDEX idx_notifications_scheduled_for_pending
    ON notifications(scheduled_for) WHERE delivery_status = 'pending' AND scheduled_for IS NOT NULL;

-- [Unread count query]: SELECT COUNT(*) FROM notifications WHERE user_id = $1 AND channel = 'in_app' AND read_at IS NULL
-- Replaced the index without the channel filter in migration 000022, for the same reason as above.
CREATE INDEX idx_notifications_user_id_unread_in_app
    ON notifications(user_id) WHERE channel = 'in_app' AND read_at IS NULL;

-- ---------------------------------------------------------------------------
-- 19. ANNOUNCEMENTS
-- ---------------------------------------------------------------------------

-- [announcements — platform-wide broadcasts from admin]:
-- CLAUDE.md domain: "admin/ — User management, announcements, audit trail".
-- Announcements are different from notifications: they are not per-user events
-- but platform-wide messages (new features, scheduled maintenance, promotions).
-- They are read by the frontend at page load (visible banner or modal),
-- filtered by expires_at to show only current ones.
--
-- [expires_at nullable]: A NULL expires_at means the announcement is permanent
-- (e.g., a persistent welcome banner). Non-NULL means it auto-expires at that time.
-- The partial index below leverages this to only index active announcements.
--
-- [entity_type/entity_id, channels, approved_at — migration 000012]: unified this table
-- to also carry entity-scoped announcements (course/content_item/article), replacing the
-- per-table announcement/announcement_expires_at columns that used to live on courses,
-- content_items, and articles directly. entity_type/entity_id is a deliberate polymorphic
-- FK (no actual foreign key — documented exception to the project's "always FK" rule in
-- db-conventions.md, since a single column can't reference three different tables).
-- channels is text[] (not an enum) for the same rollback-safety reason as status CHECKs
-- elsewhere. approved_at/approved_by_user_id implement a draft→approve workflow: an
-- announcement with approved_at IS NULL is inert — no email/banner/inapp delivery fires
-- until an admin approves it. See REQUIREMENTS.md NOTI-11 / PLAT-01/02/03.
CREATE TABLE announcements (
    id                   uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    title                text        NOT NULL,
    body                 text        NOT NULL,
    created_by_user_id   uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    expires_at           timestamptz,
    created_at           timestamptz NOT NULL DEFAULT now(),

    -- [updated_at nullable, no DEFAULT — migration 000012]: same rationale as courses —
    -- pairs with updated_by_user_id via the CHECK below.
    updated_at           timestamptz,
    updated_by_user_id   uuid        REFERENCES users(id) ON DELETE RESTRICT,

    -- [entity_type/entity_id polymorphic pair]: both NULL = platform-wide announcement;
    -- both set = scoped to that course/content_item/article. Never one without the other.
    entity_type          text,
    entity_id            uuid,

    -- [channels text[] DEFAULT '{}']: NOT NULL with an empty-array default rather than
    -- nullable — an announcement with no channels is valid (draft, not yet configured),
    -- but "no channels" should read as an empty set, not a missing value.
    channels             text[]      NOT NULL DEFAULT '{}',

    -- [approved_at/approved_by_user_id]: draft→approve gate — see table comment above.
    approved_at          timestamptz,
    approved_by_user_id  uuid        REFERENCES users(id) ON DELETE RESTRICT,
    CONSTRAINT announcements_entity_type_check CHECK (entity_type IS NULL OR entity_type IN ('course', 'content_item', 'article')),
    CONSTRAINT announcements_entity_pairing_check CHECK ((entity_type IS NULL) = (entity_id IS NULL)),
    CONSTRAINT announcements_channels_valid CHECK (channels <@ ARRAY['email','banner','inapp']::text[]),
    CONSTRAINT announcements_approved_by_user_id_and_approved_at CHECK ((approved_at IS NULL) = (approved_by_user_id IS NULL)),
    CONSTRAINT announcements_updated_by_user_id_and_updated_at CHECK ((updated_at IS NULL) = (updated_by_user_id IS NULL))
);

-- [Two indexes, not one partial with now()]:
-- The original design considered a partial index with `expires_at > now()` in the
-- predicate, but PostgreSQL requires IMMUTABLE functions in partial index predicates.
-- now() is STABLE (same value per transaction, not per index build) — PostgreSQL
-- rejects such a CREATE INDEX with "functions in index predicate must be marked IMMUTABLE".
--
-- Solution: two plain indexes; the WHERE clause stays in the query, not the index.
--   idx_announcements_created_at  — covers ORDER BY created_at DESC for all announcements
--   idx_announcements_expires_at  — covers range filtering on expires_at for non-NULL rows
-- The frontend query: SELECT ... WHERE expires_at IS NULL OR expires_at > now()
-- ORDER BY created_at DESC — uses both indexes via bitmap scan or index scan.
CREATE INDEX idx_announcements_created_at ON announcements(created_at DESC);
CREATE INDEX idx_announcements_expires_at ON announcements(expires_at) WHERE expires_at IS NOT NULL;

-- [migration 000013]: durable checkpoint between the fan-out worker (Worker A, which
-- resolves the recipient list once and bulk-inserts one row per recipient here) and the
-- delivery worker (Worker Б, which reads status='pending' rows, denormalizes them for
-- Redis, and marks them sent/failed) — see NOTIFICATION_FLOW.md for the full pipeline.
-- Kept as its own table rather than reusing event_outbox purely for schema hygiene: a
-- single announcement can fan out to thousands of rows, which would dwarf the low-volume
-- generic event_outbox table.
CREATE TABLE announcement_email_deliveries (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    announcement_id uuid        NOT NULL REFERENCES announcements(id) ON DELETE RESTRICT,
    status          text        NOT NULL DEFAULT 'pending' CONSTRAINT announcement_email_deliveries_status_check CHECK (status IN ('pending', 'sent', 'failed')),
    last_error      text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    -- [attempt_count]: added in migration 000017 — failed publishes retry (status stays 'pending') until
    -- the poller's max attempts, then status becomes 'failed'; no available_at, retry is on the next tick.
    attempt_count   integer     NOT NULL DEFAULT 0 CONSTRAINT announcement_email_deliveries_attempt_count_check CHECK (attempt_count >= 0)
);

-- [Partial index WHERE status='pending']: the delivery poller only ever queries pending
-- rows — same rationale as idx_event_outbox_status_available_at_pending above.
CREATE INDEX idx_announcement_email_deliveries_pending
    ON announcement_email_deliveries(status) WHERE status = 'pending';

-- [UNIQUE(user_id, announcement_id)]: the fan-out worker retries its whole bulk-insert
-- (batches of 500) via retry.Do on transient failure — without this constraint, a batch
-- that partially succeeded before the failure gets re-inserted on retry, duplicating rows.
CREATE UNIQUE INDEX idx_announcement_email_deliveries_user_id_announcement_id_unique
    ON announcement_email_deliveries(user_id, announcement_id);

-- ---------------------------------------------------------------------------
-- 20. ACTIVITY LOG
-- ---------------------------------------------------------------------------

-- CLAUDE.md domain: "analytics/ — UTM attribution, activity tracking"
-- activity_log ≠ notifications: this records ALL user actions for analytics/audit
-- (lesson starts, video watches, page views). Notifications are a communication channel.
-- Different consumers: analytics/ reads activity_log; notifications/ reads notifications.
CREATE TABLE activity_log (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),

    -- [nullable user_id]: Anonymous events (unauthenticated page views, bot crawls)
    -- have no user. The FK is still enforced for non-NULL user_id values.
    user_id         uuid        REFERENCES users(id) ON DELETE RESTRICT,
    -- [CHECK event_type / resource_type]: added in migration 000021 — closed lists mirrored by
    -- activitydomain.EventType / ResourceType, so a typo in a writer fails at the DB, not silently.
    event_type      text        NOT NULL CONSTRAINT activity_log_event_type_check    CHECK (event_type IN ('create', 'cancel', 'complete', 'update')),
    resource_type   text        NOT NULL CONSTRAINT activity_log_resource_type_check CHECK (resource_type IN ('booking', 'payment', 'article', 'content', 'course')),
    resource_id     uuid        NOT NULL,
    metadata_json   jsonb,
    created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_activity_log_user_id_created_at ON activity_log(user_id, created_at DESC);

-- [resource index]: Enables queries like "all events on booking #X" or "all activity
-- for course #Y". Without this, resource history scans the entire log table.
CREATE INDEX idx_activity_log_resource_type_resource_id ON activity_log(resource_type, resource_id);

-- ---------------------------------------------------------------------------
-- 21. EVENT RELIABILITY
-- ---------------------------------------------------------------------------

-- CLAUDE.md event system: "Workers use BRPop (blocking pop, 5s timeout).
-- On failure: retry 3× with exponential backoff, then → DLQ."
--
-- [Transactional Outbox Pattern — event_outbox]:
-- Problem without outbox: service saves a brief → crashes before emitting to Redis
--   → brief exists in DB but no worker ever processes it → silent data loss.
-- Solution: write the event to event_outbox in the SAME database transaction as
--   the business object. A separate relay process reads pending events and publishes
--   to Redis. If the relay crashes, events remain in 'pending' state and are retried.
--   At-least-once delivery guaranteed: DB commit = both business data and event saved atomically.
CREATE TABLE event_outbox (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    aggregate_type  text        NOT NULL,
    aggregate_id    uuid        NOT NULL,
    event_type      text        NOT NULL,

    -- [NOT NULL payload_json]: An event without a payload cannot be processed correctly.
    -- NULL payload would cause silent failures or panics in the worker. DB rejects it.
    payload_json    jsonb       NOT NULL,
    status          text        NOT NULL DEFAULT 'pending' CONSTRAINT event_outbox_status_check CHECK (status IN ('pending', 'processing', 'published', 'failed', 'dead_letter')),

    -- [CHECK >= 0 attempt_count]: Starts at 0, increments on each attempt.
    -- A negative count indicates a bug in worker increment logic — rejected at DB level.
    attempt_count   integer     NOT NULL DEFAULT 0 CONSTRAINT event_outbox_attempt_count_check CHECK (attempt_count >= 0),

    -- [available_at for exponential backoff]: After a failed attempt, the worker sets:
    --   available_at = now() + interval '1 second' * power(2, attempt_count)
    -- Workers only pick up events WHERE available_at <= now(), implementing backoff
    -- without a separate scheduler process.
    available_at    timestamptz NOT NULL DEFAULT now(),

    published_at    timestamptz,
    last_error      text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);

-- [Partial index WHERE status='pending']: Workers ONLY query pending events.
-- Published and failed events are never polled. Partial index = fraction of total rows.
CREATE INDEX idx_event_outbox_status_available_at_pending
    ON event_outbox(status, available_at) WHERE status = 'pending';

-- [migration 000013]: locked_until dropped — dead column, never written by any
-- query (FOR UPDATE SKIP LOCKED already handles concurrent-poller safety).
-- [migration 000008]: OutboxCleanupWorker deletes published rows older than 7 days
-- (internal/worker/outbox_cleanup.go) — without this index that DELETE is a full seq
-- scan, growing more expensive the larger the table gets (i.e. exactly the scenario
-- retention exists to prevent).
CREATE INDEX idx_event_outbox_published_at_published
    ON event_outbox(published_at) WHERE status = 'published';

-- [Dead Letter Queue — failed_jobs]:
-- CLAUDE.md: "On failure: retry 3× with exponential backoff, then → DLQ".
-- Events that exhausted retries move here. Stored in PostgreSQL (not Redis) for:
--   1. Durability — persists across Redis restarts
--   2. Queryability — admins can inspect, filter, replay failed jobs
--   3. Auditability — resolution_note records what was done with each failure
CREATE TABLE failed_jobs (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    event_type      text        NOT NULL,
    queue_name      text        NOT NULL,

    -- [payload_json NOT NULL]: made NOT NULL in migration 000006 — a DLQ entry without
    -- its original payload can't be inspected or replayed.
    payload_json    jsonb       NOT NULL,
    attempt_count   integer     NOT NULL DEFAULT 0 CONSTRAINT failed_jobs_attempt_count_check CHECK (attempt_count >= 0 AND attempt_count <= 10),
    error_message   text,
    failed_at       timestamptz NOT NULL DEFAULT now(),

    -- [resolved_at + resolution_note]: Admin resolves a DLQ entry by either:
    --   1. Replaying it (re-inserting into event_outbox)
    --   2. Skipping it (marking resolved with a reason)
    -- These fields track resolution for compliance and post-mortems.
    resolved_at     timestamptz,
    resolution_note text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),

    -- [alerted_at]: added in migration 000024 — set when the failed-job digest (NOTI-10) reports the row to the admins.
    -- NULL = not reported yet; the digest takes those rows and marks them in one UPDATE, so each row is reported once.
    alerted_at      timestamptz
);

-- [Partial index WHERE resolved_at IS NULL]: DLQ management query:
--   SELECT * FROM failed_jobs WHERE resolved_at IS NULL ORDER BY failed_at DESC
-- Partial index covers only unresolved jobs — the active working set.
-- Resolved jobs are archived state and never queried this way again.
CREATE INDEX idx_failed_jobs_failed_at_unresolved
    ON failed_jobs(failed_at DESC) WHERE resolved_at IS NULL;

-- [Partial index WHERE alerted_at IS NULL]: added in migration 000024 (with the column) — the digest reads and marks the not yet reported rows
-- (UPDATE ... WHERE alerted_at IS NULL) and the burst check counts recent ones; reported rows are history.
CREATE INDEX idx_failed_jobs_failed_at_unalerted
    ON failed_jobs(failed_at) WHERE alerted_at IS NULL;

-- ---------------------------------------------------------------------------
-- 22. ADMIN ACTIONS
-- ---------------------------------------------------------------------------

-- CLAUDE.md domain: "admin/ — Admin operations"
-- Every admin operation is recorded here. High-impact operations (confirming bookings,
-- granting course access, issuing refunds, blocking users) need a paper trail for:
--   1. Compliance and accountability
--   2. Debugging unexpected state ("who granted this access?")
--   3. Reversal context ("what did the admin intend?")
CREATE TABLE admin_actions (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    admin_user_id   uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,

    -- [Extended action_type list]: Covers all admin operations in scope.
    -- 'unblock_user' / 'restore_user' — added in migration 000014 (reverse of block/delete);
    -- 'deactivate_user' dropped in 000014 — redundant with 'block_user', never written.
    -- 'create_gift_coupon' / 'revoke_gift_coupon' — gift coupon lifecycle management.
    -- 'create_item' / 'update_item' / 'publish_item' / 'archive_item' / 'delete_item' / 'approve_item' —
    -- generic entity lifecycle actions (courses, content items, articles, reviews, announcements),
    -- discriminated by target_type; replace 'publish_article' / 'delete_article' in migration 000014.
    -- 'grant_course_access' renamed to 'grant_item_access' in 000014 (covers content items too).
    -- admin_user_id references users.role which includes 'subadmin' — so subadmin
    -- actions are also captured here using the same table.
    action_type     text        NOT NULL CONSTRAINT admin_actions_action_type_check CHECK (action_type IN ('confirm_booking', 'cancel_booking', 'complete_booking', 'grant_item_access', 'issue_refund', 'record_expense', 'block_user', 'unblock_user', 'reschedule_booking', 'close_support_chat', 'assign_subadmin', 'revoke_subadmin', 'delete_user', 'create_gift_coupon', 'revoke_gift_coupon', 'publish_item', 'delete_item', 'archive_item', 'create_item', 'update_item', 'approve_item', 'restore_user', 'add_notes', 'set_no_show', 'reopen_support_chat')),

    -- [Extended target_type list]: 'review' and 'announcement' cover course_reviews/
    -- content_reviews and announcements. 'article' and 'gift_coupon' added for
    -- the new editorial and coupon management flows. 'content_item' and 'expense'
    -- added in migration 000014 (content admin actions, P&L expense recording).
    -- The polymorphic pattern (no FK, discriminated by target_type) is the same
    -- as payment_line_items.resource_id.
    -- [content_item] / [expense]: 000025 restores them on databases built with the first version of 000018.
    -- [consultation_slot]: added in migration 000018 (bulk block/unblock of slots is audited).
    -- [brief] / 'add_notes': added in migration 000019 (admin review notes on a brief are audited).
    target_type     text        NOT NULL CONSTRAINT admin_actions_target_type_check CHECK (target_type IN ('user', 'booking', 'brief', 'course', 'failed_job', 'payment', 'support_chat', 'review', 'announcement', 'article', 'gift_coupon', 'content_item', 'expense', 'consultation_slot')),

    -- [no FK on target_id — polymorphic reference]:
    -- target_id may reference users, bookings, courses, failed_jobs, payments, etc.
    -- PostgreSQL cannot enforce a FK to multiple tables. Validated in the admin service
    -- based on target_type.
    target_id       uuid        NOT NULL,
    details_json    jsonb,
    created_at      timestamptz NOT NULL DEFAULT now()
);

-- [admin_user_id + created_at DESC]: Standard audit query: "show all actions by admin X".
-- Descending order in the index avoids a filesort on ORDER BY created_at DESC.
CREATE INDEX idx_admin_actions_admin_user_id_created_at ON admin_actions(admin_user_id, created_at DESC);

-- [target_type + target_id]: "Show all admin actions on booking #X" — per-resource audit.
CREATE INDEX idx_admin_actions_target_type_target_id ON admin_actions(target_type, target_id);

-- [idx_admin_actions_created_at_id]: added in migration 000016 — serves the unfiltered audit journal ORDER BY created_at DESC, id DESC.
CREATE INDEX idx_admin_actions_created_at_id ON admin_actions(created_at DESC, id DESC);

-- [append-only trigger]: added in migration 000015 — ADMN-10 requires an immutable audit trail.
-- A trigger (not REVOKE) so it also binds the table owner the app connects as; rows can only be INSERTed (UPDATE/DELETE per row, TRUNCATE per statement via admin_actions_no_truncate, 000016).

CREATE FUNCTION admin_actions_reject_modification() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'admin_actions is append-only: % is not allowed', TG_OP
        USING ERRCODE = 'restrict_violation';
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER admin_actions_append_only
    BEFORE UPDATE OR DELETE ON admin_actions
    FOR EACH ROW EXECUTE FUNCTION admin_actions_reject_modification();

CREATE TRIGGER admin_actions_no_truncate
    BEFORE TRUNCATE ON admin_actions
    FOR EACH STATEMENT EXECUTE FUNCTION admin_actions_reject_modification();

-- ---------------------------------------------------------------------------
-- 23. SUPPORT CHAT
-- ---------------------------------------------------------------------------

-- CLAUDE.md domain: "notifications/ — reminder scheduling" (support replies trigger notifications)
-- Support chat is not a general messaging system — it is a 1:1 channel between a user
-- and the support team. Only one OPEN chat per user is allowed at any time; however,
-- a user may have multiple CLOSED (archived) chats over time (e.g., previous support sessions).
-- This is enforced via a partial unique index rather than a table-level UNIQUE:
--
-- [WHY partial unique instead of UNIQUE (user_id)]:
-- A table-level UNIQUE (user_id) would prevent a user from ever opening a second
-- support chat after closing the first. With a partial index WHERE status='open',
-- only one open chat per user is enforced, while closed chats can accumulate as history.
-- This is the correct business model: chat history is preserved, not overwritten.
CREATE TABLE support_chats (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    status      text        NOT NULL DEFAULT 'open'
        CONSTRAINT support_chats_status_check CHECK (status IN ('open', 'closed')),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    -- [closed_at]: added in migration 000027 — bounds the 30-day reopen window.
    closed_at   timestamptz,
    -- [support_chats_closed_at_check]: added in migration 000027 — a chat is closed exactly when it has closed_at.
    CONSTRAINT support_chats_closed_at_check CHECK ((status = 'closed') = (closed_at IS NOT NULL))
);

-- [Partial unique WHERE status='open']: Allows one open chat per user at a time.
-- Closed chats are excluded — a user can open a new chat after their previous one is closed.
CREATE UNIQUE INDEX idx_support_chats_user_id_open_unique
    ON support_chats(user_id) WHERE status = 'open';

CREATE INDEX idx_support_chats_status_open ON support_chats(status) WHERE status = 'open';

CREATE INDEX idx_support_chats_user_id
    ON support_chats(user_id);

-- [support_messages.sender_id]: Identifies who sent each message — user or admin/subadmin.
-- JOIN to users on sender_id + users.role distinguishes user messages from staff replies.
-- No separate 'response_sender_id' needed: sender_id already captures this information,
-- and multiple staff members can reply in the same chat over time.
CREATE TABLE support_messages (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    chat_id     uuid        NOT NULL REFERENCES support_chats(id) ON DELETE RESTRICT,
    sender_id   uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    body        text        NOT NULL,
    read_at     timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    -- [reply_to_message_id, email_queued_at]: added in migration 000027 — quoted reply within the same chat;
    -- email_queued_at marks a message already covered by an unread email.
    reply_to_message_id uuid,
    email_queued_at     timestamptz,
    -- [client_message_id]: added in migration 000029 — the sender's own id of the message, so a resend stores nothing.
    client_message_id uuid,
    CONSTRAINT support_messages_chat_id_id_unique UNIQUE (chat_id, id),
    CONSTRAINT support_messages_reply_to_fkey FOREIGN KEY (chat_id, reply_to_message_id)
        REFERENCES support_messages (chat_id, id) ON DELETE RESTRICT
);

CREATE INDEX idx_support_messages_chat_id_created_at ON support_messages(chat_id, created_at ASC);
CREATE INDEX idx_support_messages_chat_id_unread ON support_messages(chat_id) WHERE read_at IS NULL;

CREATE UNIQUE INDEX idx_support_messages_sender_id_client_message_id_unique
    ON support_messages(sender_id, client_message_id) WHERE client_message_id IS NOT NULL;

-- ---------------------------------------------------------------------------
-- 24. P&L VIEWS
-- ---------------------------------------------------------------------------

-- [Regular VIEWs, not MATERIALIZED VIEWs]: P&L data must be current (no staleness).
-- Regular views compute on read. At expected volume (SaaS learning platform, thousands
-- of payments/month) the query is fast enough. Upgrade to MATERIALIZED VIEW + refresh
-- job (pg_cron or app-level) if query time becomes unacceptable.
--
-- [GROUP BY period AND currency]: Platform supports PLN + potentially EUR/USD.
-- Without currency in GROUP BY, SUM(amount) mixes PLN and USD — the resulting
-- "revenue" number would be financially meaningless.

CREATE VIEW monthly_revenue AS
SELECT
    date_trunc('month', p.created_at)                           AS period,
    p.currency,
    SUM(p.amount)                                               AS gross_revenue_cents,
    COALESCE(SUM(r.total_refunded), 0)                          AS refunded_cents,
    SUM(p.amount) - COALESCE(SUM(r.total_refunded), 0)         AS net_revenue_cents
FROM payments p
LEFT JOIN (
    SELECT payment_id, SUM(amount) AS total_refunded
    FROM refunds
    GROUP BY payment_id
) r ON r.payment_id = p.id
WHERE p.status = 'completed'
GROUP BY 1, 2;

-- [FULL OUTER JOIN, not LEFT JOIN]:
-- LEFT JOIN monthly_revenue → expenses would silently drop months that have expenses
-- but NO revenue (e.g., a month where the platform paid hosting but earned nothing).
-- Those months would show profit = NULL instead of being recorded as a loss.
-- FULL OUTER JOIN ensures both directions are captured:
--   revenue month with no expenses  → profit = net_revenue (expenses COALESCE to 0)
--   expense month with no revenue   → profit = -total_expenses (revenue COALESCE to 0)
-- This is the correct P&L representation for a platform with ongoing fixed costs.
--
-- [CTE instead of view-on-view]: Inlining monthly_revenue logic here (rather than
-- joining the monthly_revenue view) avoids double-planning and makes the FULL OUTER
-- JOIN semantics explicit and reviewable in one place.
CREATE VIEW monthly_pnl AS
WITH revenue AS (
    SELECT
        date_trunc('month', p.created_at)                       AS period,
        p.currency,
        SUM(p.amount) - COALESCE(SUM(r.total_refunded), 0)     AS net_revenue_cents
    FROM payments p
    LEFT JOIN (
        SELECT payment_id, SUM(amount) AS total_refunded
        FROM refunds
        GROUP BY payment_id
    ) r ON r.payment_id = p.id
    WHERE p.status = 'completed'
    GROUP BY 1, 2
),
expense_totals AS (
    SELECT
        date_trunc('month', occurred_at)    AS period,
        currency,
        SUM(amount)                         AS total_expenses_cents
    FROM expenses
    GROUP BY 1, 2
)
SELECT
    COALESCE(rev.period, exp.period)                AS period,
    COALESCE(rev.currency, exp.currency)            AS currency,
    COALESCE(rev.net_revenue_cents, 0)              AS net_revenue_cents,
    COALESCE(exp.total_expenses_cents, 0)           AS total_expenses_cents,
    COALESCE(rev.net_revenue_cents, 0) - COALESCE(exp.total_expenses_cents, 0) AS profit_cents
FROM revenue rev
FULL OUTER JOIN expense_totals exp
    ON exp.period = rev.period AND exp.currency = rev.currency;

-- ---------------------------------------------------------------------------
-- 25. ACCOUNT RECOVERY TOKENS
-- ---------------------------------------------------------------------------

-- [account_recovery_tokens — separate from password_reset_tokens]:
-- Account recovery targets soft-deleted users who want to reclaim their account.
-- This is a fundamentally different flow from password reset:
--   password_reset: user exists, is active, has forgotten their password
--   account_recovery: user's account has deleted_at set, they want it restored
-- Separate table keeps each flow's logic and expiry policy independent.
-- Recovery sets users.deleted_at = NULL atomically on token consumption.
--
-- [ON DELETE RESTRICT on user_id]: Prevents deleting a user who has an active recovery
-- token. Race condition: admin deletes user mid-recovery flow → token becomes orphan,
-- user loses their only way back. RESTRICT forces explicit cleanup of token table first.
-- Migration 000004 changed this from CASCADE to RESTRICT for this safety reason.
CREATE TABLE account_recovery_tokens (
    id                      uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id                 uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    token_hash              varchar(64) NOT NULL,
    expires_at              timestamptz NOT NULL,
    used_at                 timestamptz,
    -- [invalidated_at + invalidated_by_user_id]: Same audit pattern as other token tables.
    -- Captures who explicitly invalidated this token (admin, system) vs natural expiry.
    invalidated_at          timestamptz,
    invalidated_by_user_id  uuid        REFERENCES users(id) ON DELETE RESTRICT,
    created_at              timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT account_recovery_tokens_token_hash_unique     UNIQUE (token_hash),

    -- [length > 0]: Guards against storing an empty string hash.
    -- The app generates tokens via crypto/rand — this check is a last-resort defense.
    CONSTRAINT account_recovery_tokens_token_hash_nonempty   CHECK (length(token_hash) > 0),

    -- [expires_at > created_at]: A token that expires before or at creation time is
    -- immediately invalid. Catches misconfigured token TTL in the auth service.
    CONSTRAINT account_recovery_tokens_expires_after_created CHECK (expires_at > created_at),

    -- [used_at >= created_at]: A token cannot have been used before it was created.
    -- Defensive against clock skew bugs or incorrect field assignment.
    CONSTRAINT account_recovery_tokens_used_after_created    CHECK (used_at IS NULL OR used_at >= created_at)
);

-- [Partial index WHERE used_at IS NULL]: Only unused tokens are ever looked up
-- by user_id (to validate a recovery request). Used tokens are archived state.
CREATE INDEX idx_account_recovery_tokens_user_id_unused
    ON account_recovery_tokens(user_id) WHERE used_at IS NULL;

-- [Partial index WHERE used_at IS NULL, on expires_at]: Same cleanup-job rationale as
-- the other auth token tables — backs pruning of expired, never-consumed tokens.
CREATE INDEX idx_account_recovery_tokens_expires_at_unused
    ON account_recovery_tokens(expires_at) WHERE used_at IS NULL;

-- ---------------------------------------------------------------------------
-- 26. ARTICLES
-- ---------------------------------------------------------------------------

-- [articles — admin-managed editorial content]:
-- CLAUDE.md domain: "articles/ — Admin-managed articles (draft/published), SEO metadata,
-- soft delete, public SSR pages". Articles are long-form content authored by admin/subadmin.
-- Unlike courses and content items, articles do NOT have a user access model —
-- they are publicly readable (gated by status=published AND deleted_at IS NULL).
--
-- [Two-state status, not three]: Articles have 'draft' and 'published' only.
-- No 'archived' — articles are either visible or soft-deleted. Archiving a published
-- article (making it temporarily invisible without deleting) can be done by
-- reverting to 'draft' status.
--
-- [articles_published_requires_published_at]: Enforces that a published article
-- always has a published_at timestamp. Without this, a status='published' row with
-- NULL published_at would break sitemap generation and SEO lastmod logic.
--
-- [deleted_at on articles]: Soft delete preserves SEO history and allows recovery.
-- Hard DELETE would cause 404 on cached/indexed URLs, which search engines penalize.
CREATE TABLE articles (
    id                  uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    slug                text        NOT NULL,
    title               text        NOT NULL,

    -- [description, not excerpt]: renamed from `excerpt` in migration 000011 — unified
    -- naming with courses/content_items, which both use `description` for the same
    -- "short editorial intro" concept. Existing excerpt values were backfilled into
    -- description before the excerpt column was dropped (data-preserving rename, not
    -- a plain drop+recreate). Optional short summary shown in article listings and OG
    -- tags; if NULL, the frontend falls back to the first N characters of body.
    description         text,

    body                text        NOT NULL,
    seo_title           text,
    seo_description     text,
    og_image_url        text,
    is_indexable        boolean     NOT NULL DEFAULT true,

    -- [DEFAULT 'draft']: New articles start as drafts. Explicit admin action required
    -- to publish. Prevents accidentally exposing unfinished content.
    status              text        NOT NULL DEFAULT 'draft',
    published_at        timestamptz,
    published_by_user_id uuid       REFERENCES users(id) ON DELETE RESTRICT,
    created_by_user_id  uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    deleted_at          timestamptz,
    deleted_by_user_id  uuid        REFERENCES users(id) ON DELETE RESTRICT,

    -- [archived_at/archived_by_user_id — migration 000012]: same rationale as courses —
    -- archiving ('archived' status) is a lifecycle transition distinct from soft-delete.
    archived_at         timestamptz,
    archived_by_user_id uuid        REFERENCES users(id) ON DELETE RESTRICT,

    created_at          timestamptz NOT NULL DEFAULT now(),

    -- [updated_at nullable, no DEFAULT — migration 000012]: same rationale as courses —
    -- pairs with updated_by_user_id via the CHECK below.
    updated_at          timestamptz,
    updated_by_user_id  uuid        REFERENCES users(id) ON DELETE RESTRICT,

    -- [announcement/announcement_expires_at removed — migration 000012]: superseded by
    -- the unified `announcements` table — see the comment on that table.

    CONSTRAINT articles_slug_unique                     UNIQUE (slug),

    -- [CHECK: draft | published | archived]: 'archived' added in migration
    -- 000009 to match the courses/content_items status lifecycle.
    CONSTRAINT articles_status_check                    CHECK (status IN ('draft', 'published', 'archived')),

    -- [nonempty CHECKs]: Guards against inserting whitespace-only values.
    -- btrim() strips leading/trailing whitespace before the empty-string comparison.
    CONSTRAINT articles_title_nonempty                  CHECK (btrim(title) <> ''),
    CONSTRAINT articles_slug_nonempty                   CHECK (btrim(slug) <> ''),
    CONSTRAINT articles_body_nonempty                   CHECK (btrim(body) <> ''),
    CONSTRAINT articles_description_nonempty            CHECK (description IS NULL OR btrim(description) <> ''),

    -- [Chronological ordering constraints]: Prevents impossible timestamp combinations
    -- caused by clock bugs or incorrect field assignments.
    CONSTRAINT articles_published_at_after_created      CHECK (published_at IS NULL OR published_at >= created_at),
    CONSTRAINT articles_deleted_at_after_created        CHECK (deleted_at IS NULL OR deleted_at >= created_at),

    -- [published_requires_published_at]: A published article without published_at would
    -- break sitemap lastmod and SEO tooling. This constraint closes the gap.
    CONSTRAINT articles_published_requires_published_at CHECK (status != 'published' OR published_at IS NOT NULL),

    -- [audit-column pairing CHECKs — migration 000012]: same "who did it" pattern as
    -- courses/content_items — a timestamp and its by_user_id column are always set or
    -- unset together.
    CONSTRAINT articles_published_by_user_id_and_published_at CHECK ((published_at IS NULL) = (published_by_user_id IS NULL)),
    CONSTRAINT articles_deleted_by_user_id_and_deleted_at CHECK ((deleted_at IS NULL) = (deleted_by_user_id IS NULL)),
    CONSTRAINT articles_archived_by_user_id_and_archived_at CHECK ((archived_at IS NULL) = (archived_by_user_id IS NULL)),
    CONSTRAINT articles_updated_by_user_id_and_updated_at CHECK ((updated_at IS NULL) = (updated_by_user_id IS NULL))
);

-- [created_at DESC]: Default article listing order — newest first.
CREATE INDEX idx_articles_created_at ON articles(created_at DESC);

-- [Partial index for public listings]: Only published and non-deleted articles appear
-- on the public SSR site. Partial index excludes drafts and deleted rows from the
-- working set, matching the exact WHERE clause used by Nuxt SSR pages.
CREATE INDEX idx_articles_published_at
    ON articles(published_at DESC) WHERE status = 'published' AND deleted_at IS NULL;

-- ---------------------------------------------------------------------------
-- 26a. ARTICLE REVIEWS
-- ---------------------------------------------------------------------------

-- [article_reviews — migration 000012]: mirrors course_reviews/content_reviews exactly
-- (see the comment on course_reviews above for the full rationale — separate table for
-- rating history, soft delete for moderation). Added when article reviews (REVW-01/02/03
-- extended to articles) were introduced alongside the audit-column work in this migration.
CREATE TABLE article_reviews (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    article_id      uuid        NOT NULL REFERENCES articles(id) ON DELETE RESTRICT,
    user_id         uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    rating          integer     NOT NULL CONSTRAINT article_reviews_rating_check CHECK (rating BETWEEN 1 AND 5),
    comment         text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    deleted_at      timestamptz,

    -- [deleted_by_user_id]: same REVW-07 audit trail as course_reviews/content_reviews
    -- (migration 000011) — no pairing CHECK by design, consistent with those two tables;
    -- the app layer (DeleteArticleReview) always sets both columns together.
    deleted_by_user_id uuid REFERENCES users(id),
    CONSTRAINT article_reviews_deleted_at_after_created CHECK (deleted_at IS NULL OR deleted_at >= created_at),
    CONSTRAINT article_reviews_comment_length_check CHECK (comment IS NULL OR char_length(comment) <= 2000)
);

CREATE UNIQUE INDEX idx_article_reviews_user_id_article_id_active_unique
    ON article_reviews(user_id, article_id) WHERE deleted_at IS NULL;

CREATE INDEX idx_article_reviews_article_id_active ON article_reviews(article_id) WHERE deleted_at IS NULL;

-- ---------------------------------------------------------------------------
-- 27. GIFT COUPONS
-- ---------------------------------------------------------------------------

-- [gift_coupons — admin-created single-use access codes]:
-- CLAUDE.md domain: "payments/ — gift coupons".
-- A gift coupon grants course access (access_type='gift_coupon') without a payment.
-- The admin creates a coupon with a unique code; the user redeems it via a separate
-- endpoint that atomically marks the coupon as redeemed and inserts user_course_access.
--
-- [course_id nullable]: A coupon can be course-specific (most common) or
-- platform-general (redeemable for any course — resolved at redemption time).
-- Nullable FK is the simplest model: NULL = generic, non-NULL = course-specific.
--
-- [redemption_consistency CHECK]: Prevents half-set redemption state:
-- redeemed_by_user_id and redeemed_at must both be NULL (not yet redeemed) or
-- both be NOT NULL (redeemed). A row with one field set and the other NULL indicates
-- a bug in the redemption transaction — this constraint catches it at the DB level.
--
-- [No deleted_at]: Gift coupons are operational records. Admins revoke them by
-- recording a 'revoke_gift_coupon' admin_actions row and marking the coupon as
-- redeemed (with admin as the redeemed_by_user_id). Physical deletion is not needed —
-- the coupon code's uniqueness must be preserved in history.
CREATE TABLE gift_coupons (
    id                  uuid        PRIMARY KEY DEFAULT gen_random_uuid(),

    -- [code text]: Human-readable redemption code (e.g., 'GIFT-ABC123').
    -- Case-insensitive uniqueness enforced by UNIQUE INDEX on LOWER(code) below —
    -- prevents 'SAVE10' and 'save10' from being different coupons.
    -- Migration 000003 dropped the original UNIQUE CONSTRAINT (case-sensitive) and
    -- replaced it with a function-based unique index.
    code                text        NOT NULL,

    -- [nullable course_id]: NULL = generic coupon (any course). Non-NULL = locked to one course.
    course_id           uuid        REFERENCES courses(id) ON DELETE RESTRICT,
    expires_at          timestamptz,
    redeemed_by_user_id uuid        REFERENCES users(id) ON DELETE RESTRICT,
    redeemed_at         timestamptz,
    created_by_user_id  uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),

    -- [code_nonempty]: Prevents whitespace-only codes that would be invisible in URLs.
    CONSTRAINT gift_coupons_code_nonempty             CHECK (btrim(code) <> ''),

    -- [expires_after_created]: A coupon that expired before it was created is immediately
    -- invalid — catches misconfigured expiry settings in the admin panel.
    CONSTRAINT gift_coupons_expires_after_created     CHECK (expires_at IS NULL OR expires_at > created_at),

    -- [redeemed_at_after_created]: Cannot be redeemed before it was created.
    CONSTRAINT gift_coupons_redeemed_at_after_created CHECK (redeemed_at IS NULL OR redeemed_at >= created_at),

    -- [redemption_consistency]: See design note above. Both fields NULL or both NOT NULL.
    -- Prevents partial redemption state (redeemed_by_user_id set but redeemed_at NULL, or vice versa).
    CONSTRAINT gift_coupons_redemption_consistency    CHECK (
        (redeemed_by_user_id IS NULL AND redeemed_at IS NULL) OR
        (redeemed_by_user_id IS NOT NULL AND redeemed_at IS NOT NULL)
    )
);

-- [Partial index WHERE redeemed_at IS NULL]: The redemption endpoint queries:
--   SELECT * FROM gift_coupons WHERE code = $1 AND redeemed_at IS NULL
-- Partial index covers only unredeemed coupons — the active working set.
-- Redeemed coupons are never queried this way again.
CREATE INDEX idx_gift_coupons_unredeemed
    ON gift_coupons(created_at DESC) WHERE redeemed_at IS NULL;

-- [course_id index]: Admin query "which coupons are for this course?".
-- Partial (WHERE NOT NULL) skips generic (course-unspecific) coupons.
CREATE INDEX idx_gift_coupons_course_id
    ON gift_coupons(course_id) WHERE course_id IS NOT NULL;

-- [Function-based unique index]: Enforces case-insensitive code uniqueness.
-- UNIQUE CONSTRAINT on (code) would allow 'SAVE10' ≠ 'save10'. LOWER() collapses them.
CREATE UNIQUE INDEX gift_coupons_code_lower_unique ON gift_coupons (LOWER(code));

-- ---------------------------------------------------------------------------
-- 28. USER SESSIONS  (migrations 000002_add_user_sessions, 000003_add_user_sessions)
-- ---------------------------------------------------------------------------

-- [user_sessions — refresh token storage for JWT authentication]:
-- This project uses a two-token JWT scheme:
--   Access token  — short-lived (15 min), stateless, never stored in DB.
--                   Contains user_id and role, verified by signature only.
--   Refresh token — long-lived (7–30 days), stateful, hash stored here.
--                   Used solely to obtain a new access token.
--
-- [Why store refresh tokens in DB instead of relying on stateless JWT]:
-- Stateless JWTs cannot be revoked without a denylist. If a refresh token is
-- compromised (e.g., cookie leak), it must be invalidatable.
-- user_sessions enables:
--   1. Revoking a specific session (logout from one device)
--   2. Revoking all sessions (logout everywhere, password change)
--   3. Showing the user their active sessions ("where am I logged in")
--   4. Detecting suspicious activity (unfamiliar IP or user_agent)
--
-- [Hash, not the raw token]: POST /auth/refresh sends the raw token in a cookie.
-- The DB stores SHA-256(token) — if the DB leaks, the attacker cannot use
-- hashes directly as tokens (would require a SHA-256 preimage attack).

CREATE TABLE user_sessions (
    -- [gen_random_uuid()]: UUID v4 generated by PostgreSQL. Project rule
    -- (db-conventions.md): UUIDs are generated in the DB, not in Go.
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),

    -- [REFERENCES users(id) ON DELETE RESTRICT]: A user row cannot be physically
    -- deleted while their sessions exist. RESTRICT forces explicit session revocation
    -- before user deletion. (ON DELETE CASCADE would silently remove sessions on
    -- user delete, but the project uses soft-delete on users, making RESTRICT safer.)
    user_id         uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,

    -- [SHA-256 hash of the refresh token]: The raw token is never stored — only its hash.
    -- Verification flow: client sends raw token → hash(token) → look up
    --   WHERE refresh_hash = hash(token) AND revoked_at IS NULL.
    -- text instead of varchar — hash length depends on the algorithm; text is flexible.
    -- Covered by UNIQUE constraint below — O(log n) lookup, no full scan.
    refresh_hash    varchar(64)        NOT NULL,

    -- [HTTP User-Agent string]:
    -- Examples: "Mozilla/5.0 (Macintosh; ...)", "Dart/3.0 (dart:io)", "curl/8.1"
    -- Nullable — some clients (curl, API integrations) omit this header.
    -- Used only for the "active sessions" UI display — not for security decisions.
    -- (Easily spoofed by the client, so not a reliable identifier.)
    user_agent      varchar(255),

    -- [Client IP address, varchar(45)]:
    -- Length 45 = maximum possible IP address representation:
    --   IPv4:             max 15 chars  (255.255.255.255)
    --   IPv6:             max 39 chars  (2001:0db8:85a3:0000:0000:8a2e:0370:7334)
    --   IPv6-mapped IPv4: max 45 chars  (::ffff:255.255.255.255)
    -- varchar(45) instead of text — the length cap rejects clearly malformed values.
    -- Nullable — may be absent behind a proxy or in tests without a real request.
    ip              varchar(45),

    -- [Session expiry]:
    -- NOT NULL — sessions always have a bounded lifetime. Indefinite sessions are a
    -- security risk. timestamptz — stored as UTC, compared without timezone ambiguity.
    -- The CHECK expires_at > created_at (below) ensures the token is not already
    -- expired at creation time (e.g., due to a misconfigured TTL setting).
    expires_at      timestamptz NOT NULL,

    -- [Explicit revocation timestamp]:
    -- NULL     = session is active (token accepted if not expired).
    -- NOT NULL = session revoked; refresh token is no longer accepted.
    -- Revocation occurs on: logout, /auth/revoke-all, password change,
    -- admin blocking the user.
    -- The row is kept after revocation for audit and statistics
    -- (e.g., "how many sessions did a password change revoke?"). A cleanup job
    -- eventually purges old rows. CHECK revoked_at >= created_at (below) prevents
    -- impossible state where revocation precedes creation.
    revoked_at      timestamptz,

    -- [Row creation timestamp]:
    -- DEFAULT now() — set automatically by PostgreSQL on INSERT.
    -- NOT NULL — always present, no need to pass it explicitly from Go.
    -- Used in CHECK constraints (expires_at > created_at), in the cleanup job
    -- index, and for audit ("when did the user log in?").
    created_at      timestamptz NOT NULL DEFAULT now(),

    -- [CONSTRAINT: unique hash]:
    -- No two rows can share the same refresh_hash. Protects against:
    --   1. Hash collisions (astronomically rare, but defensive)
    --   2. Duplicate rows from concurrent INSERTs (race condition in auth service)
    -- Also creates a B-tree index used for the primary lookup:
    --   WHERE refresh_hash = $1  (O(log n) instead of O(n) full scan)
    CONSTRAINT user_sessions_refresh_hash_unique        UNIQUE (refresh_hash),

    -- [CONSTRAINT: expires_at > created_at]:
    -- Token must expire AFTER creation. Strict > (not >=):
    -- expires_at = created_at means the token is already expired at birth — rejected.
    -- Catches: zero-second TTL, arithmetic errors in the auth service.
    CONSTRAINT user_sessions_expires_after_created      CHECK (expires_at > created_at),

    -- [CONSTRAINT: revoked_at >= created_at]:
    -- A session cannot be revoked before it was created.
    -- OR revoked_at IS NULL — constraint allows NULL (not yet revoked).
    -- Catches: clock skew bugs, incorrect field assignment in the service layer.
    CONSTRAINT user_sessions_revoked_after_created      CHECK (revoked_at IS NULL OR revoked_at >= created_at),

    -- [token_version]: Rotated on every successful refresh. The client's stored version
    -- is compared on the next refresh — mismatch indicates a stale or replayed token.
    -- NOT NULL DEFAULT 1 — every session starts at version 1.
    token_version          integer     NOT NULL DEFAULT 1,

    -- [previous_refresh_hash]: Solves concurrent refresh race condition.
    -- During token rotation two simultaneous requests may both arrive with the old token.
    -- Without this field the second request is rejected (old token already replaced),
    -- forcing re-login. With previous_refresh_hash: accept the old hash briefly as fallback.
    -- Cleared when the new token is first used or when the session expires.
    previous_refresh_hash  varchar(64),

    -- [failed_attempt_count / locked_until]: Brute-force protection for the refresh endpoint.
    -- After N consecutive failures, locked_until is set. Requests are rejected until
    -- locked_until < now(). Resets to 0 on a successful refresh.
    failed_attempt_count   integer     NOT NULL DEFAULT 0,
    locked_until           timestamptz,

    -- [last_attempt_at]: Timestamp of the most recent refresh attempt (success or failure).
    -- Enables sliding-window rate limiting and activity audit.
    last_attempt_at        timestamptz,

    -- [revoke_reason]: Typed cause of revocation. NULL = session still active.
    -- Enables targeted session management — e.g., password_changed → revoke all other
    -- sessions while preserving the current one.
    revoke_reason           varchar(30),

    -- [revoked_by_user_id ON DELETE RESTRICT]: Audit trail — who revoked this session.
    -- RESTRICT: cannot delete the revoking user while they are recorded as having revoked
    -- another user's session (e.g., admin action). Preserves audit integrity.
    revoked_by_user_id      uuid        REFERENCES users(id) ON DELETE RESTRICT,

    -- [last_seen_ip + last_seen_at]: Security audit — where and when session was last active.
    -- Supports geolocation anomaly detection. Updated on each authenticated request.
    last_seen_ip            varchar(45),
    last_seen_at            timestamptz,

    CONSTRAINT user_sessions_revoke_reason_check
        CHECK (revoke_reason IN ('logout', 'password_changed', 'admin', 'suspicious_activity', 'token_expired', 'password_reset', 'email_change')),
    CONSTRAINT user_sessions_token_version_positive CHECK (token_version > 0),
    CONSTRAINT user_sessions_failed_attempts_non_negative CHECK (failed_attempt_count >= 0)
);

-- ---------------------------------------------------------------------------
-- INDEXES — user_sessions
-- ---------------------------------------------------------------------------

-- [idx_user_sessions_refresh_hash_active — primary lookup]:
-- Query: POST /auth/refresh → WHERE refresh_hash = $1 AND revoked_at IS NULL
-- Partial index (WHERE revoked_at IS NULL):
--   - Covers only active sessions — exactly what this query needs.
--   - Revoked sessions are excluded from the index → index stays small and fast.
--   - Over time revoked sessions accumulate, but the index does not grow with them.
-- The UNIQUE constraint already created a B-tree on refresh_hash, but that is a
-- full index. This partial index is smaller and more efficient for active-only lookups.
CREATE INDEX idx_user_sessions_refresh_hash_active
    ON user_sessions(refresh_hash)
    WHERE revoked_at IS NULL;

-- [idx_user_sessions_user_id_active — sessions per user]:
-- Queries:
--   GET /users/me/sessions → WHERE user_id = $1 AND revoked_at IS NULL
--   POST /auth/revoke-all  → UPDATE ... WHERE user_id = $1 AND revoked_at IS NULL
-- Partial index (WHERE revoked_at IS NULL):
--   An active user typically has 1–5 active sessions (phone, laptop, tablet).
--   But may have hundreds of revoked sessions over the years. Partial index covers
--   only the active subset — the working set stays small regardless of history size.
CREATE INDEX idx_user_sessions_user_id_active
    ON user_sessions(user_id)
    WHERE revoked_at IS NULL;

-- [idx_user_sessions_expires_at — cleanup job]:
-- Query (cron worker or scheduled job):
--   DELETE FROM user_sessions WHERE expires_at < now() AND revoked_at IS NULL
-- Or for soft cleanup:
--   SELECT id FROM user_sessions WHERE expires_at < now() - interval '30 days'
-- Partial index (WHERE revoked_at IS NULL):
--   Already-revoked sessions do not need cleanup — they are historical records.
--   Partial index covers only rows that the cleanup job will ever touch.
-- Without this index, the cleanup job requires a full table scan (O(n)).
CREATE INDEX idx_user_sessions_expires_at
    ON user_sessions(expires_at)
    WHERE revoked_at IS NULL;

-- [Partial WHERE previous_refresh_hash IS NOT NULL]: Only set during token rotation
-- window (brief). Partial index = only rows where this lookup is actually needed.
CREATE INDEX idx_user_sessions_previous_refresh_hash
    ON user_sessions(previous_refresh_hash)
    WHERE previous_refresh_hash IS NOT NULL;

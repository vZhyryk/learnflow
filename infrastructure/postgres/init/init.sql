-- LearnFlow database initialization
-- PostgreSQL 17+; run once on empty volume via /docker-entrypoint-initdb.d/
-- Reference snapshot only — canonical schema lives in backend/migrations/
-- Tables: users, user_profiles, email_verification_tokens, password_reset_tokens,
--         email_change_tokens, courses, content_items, course_content_items,
--         course_reviews, content_reviews, payments, payment_line_items, refunds,
--         user_course_access, user_course_progress, user_content_progress,
--         user_video_engagement, user_document_engagement, user_content_access,
--         user_notes, consultation_slots, consultation_briefs, consultation_bookings,
--         consultation_outcomes, campaigns, expenses, notification_preferences,
--         notifications, announcements, activity_log, event_outbox, failed_jobs,
--         admin_actions, support_chats, support_messages,
--         account_recovery_tokens, articles, gift_coupons, user_sessions
-- Synced through: migration 000025

-- Index naming convention: idx_{table}_{col1}_{col2}[_{qualifier}]
--   qualifier = domain condition key: active, available, booked, pending, open, unread, unresolved, unused

CREATE EXTENSION IF NOT EXISTS pg_stat_statements;

-- ---------------------------------------------------------------------------
-- 1. USERS
-- ---------------------------------------------------------------------------

CREATE TABLE users (
    id                  uuid            PRIMARY KEY DEFAULT gen_random_uuid(),
    email               varchar(254)    NOT NULL,
    password_hash       varchar(60)     NOT NULL,
    role                text            NOT NULL CONSTRAINT users_role_check   CHECK (role IN ('user', 'subadmin', 'admin')),
    status              text            NOT NULL DEFAULT 'pending_verification' CONSTRAINT users_status_check CHECK (status IN ('active', 'blocked', 'pending_verification', 'deleted')),
    email_verified_at   timestamptz,
    last_login_at       timestamptz,
    deleted_at          timestamptz,
    created_at          timestamptz     NOT NULL DEFAULT now(),
    updated_at          timestamptz     NOT NULL DEFAULT now(),
    password_changed_at    timestamptz,
    email_changed_at       timestamptz,
    failed_login_count     integer     NOT NULL DEFAULT 0,
    last_failed_login_at   timestamptz,
    login_locked_until     timestamptz,

    CONSTRAINT users_email_nonempty                        CHECK (btrim(email) <> ''),
    CONSTRAINT users_email_verified_at_after_created       CHECK (email_verified_at IS NULL OR email_verified_at >= created_at),
    CONSTRAINT users_last_login_at_after_created           CHECK (last_login_at IS NULL OR last_login_at >= created_at),
    CONSTRAINT users_deleted_at_after_created              CHECK (deleted_at IS NULL OR deleted_at >= created_at),
    CONSTRAINT users_failed_login_count_non_negative       CHECK (failed_login_count >= 0)
);

-- Unique email (case-insensitive); a deleted account keeps its email.
CREATE UNIQUE INDEX idx_users_email_unique ON users(LOWER(email));

-- Non-unique lookup index for soft-deleted users by email (case-insensitive).
CREATE INDEX idx_users_email_deleted ON users(LOWER(email)) WHERE deleted_at IS NOT NULL;

-- ---------------------------------------------------------------------------
-- 2. USER PROFILES
-- ---------------------------------------------------------------------------

CREATE TABLE user_profiles (
    user_id         uuid            PRIMARY KEY REFERENCES users(id) ON DELETE RESTRICT,
    first_name      text            NOT NULL,
    last_name       text,
    phone_number    varchar(20),
    -- ISO 3166-1 alpha-2; exact 2-char code enforced by CHECK
    country         text            CONSTRAINT user_profiles_country_check CHECK (country IS NULL OR char_length(country) = 2),
    city            text,
    date_of_birth   date,
    gender          text            CONSTRAINT user_profiles_gender_check CHECK (gender IN ('male', 'female', 'other', 'prefer_not_to_say')),
    ui_language     text            NOT NULL DEFAULT 'uk',
    avatar_url      text,
    timezone        text,
    bio             text,
    created_at      timestamptz     NOT NULL DEFAULT now(),
    updated_at      timestamptz     NOT NULL DEFAULT now(),
    CONSTRAINT user_profiles_dob_not_future CHECK (date_of_birth IS NULL OR date_of_birth <= CURRENT_DATE),
    CONSTRAINT user_profiles_dob_min        CHECK (date_of_birth IS NULL OR date_of_birth >= '1900-01-01')
);

-- ---------------------------------------------------------------------------
-- 3. AUTH TOKENS
-- ---------------------------------------------------------------------------

CREATE TABLE email_verification_tokens (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    token_hash  varchar(64)        NOT NULL CONSTRAINT email_verification_tokens_token_hash_nonempty CHECK (length(token_hash) > 0),
    expires_at              timestamptz NOT NULL,
    used_at                 timestamptz,
    invalidated_at          timestamptz,
    invalidated_by_user_id  uuid        REFERENCES users(id) ON DELETE RESTRICT,
    created_at              timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT email_verification_tokens_token_hash_unique    UNIQUE (token_hash),
    CONSTRAINT email_verification_tokens_expires_after_created CHECK (expires_at > created_at),
    CONSTRAINT email_verification_tokens_used_after_created   CHECK (used_at IS NULL OR used_at >= created_at)
);

CREATE INDEX idx_email_verification_tokens_user_id_unused
    ON email_verification_tokens(user_id) WHERE used_at IS NULL;

-- Cleanup job: find expired-but-unused tokens for pruning
CREATE INDEX idx_email_verification_tokens_expires_at_unused
    ON email_verification_tokens(expires_at) WHERE used_at IS NULL;

CREATE TABLE password_reset_tokens (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    token_hash  varchar(64)        NOT NULL CONSTRAINT password_reset_tokens_token_hash_nonempty CHECK (length(token_hash) > 0),
    expires_at              timestamptz NOT NULL,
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

-- Cleanup job: find expired-but-unused tokens for pruning
CREATE INDEX idx_password_reset_tokens_expires_at_unused
    ON password_reset_tokens(expires_at) WHERE used_at IS NULL;

CREATE TABLE email_change_tokens (
    id          uuid            PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     uuid            NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    new_email   varchar(254)    NOT NULL,
    token_hash  varchar(64)     NOT NULL CONSTRAINT email_change_tokens_token_hash_nonempty CHECK (length(token_hash) > 0),
    expires_at              timestamptz     NOT NULL,
    used_at                 timestamptz,
    invalidated_at          timestamptz,
    invalidated_by_user_id  uuid            REFERENCES users(id) ON DELETE RESTRICT,
    created_at              timestamptz     NOT NULL DEFAULT now(),
    CONSTRAINT email_change_tokens_token_hash_unique    UNIQUE (token_hash),
    CONSTRAINT email_change_tokens_expires_after_created CHECK (expires_at > created_at),
    CONSTRAINT email_change_tokens_used_after_created   CHECK (used_at IS NULL OR used_at >= created_at)
);

CREATE INDEX idx_email_change_tokens_user_id_unused
    ON email_change_tokens(user_id) WHERE used_at IS NULL;

-- Cleanup job: find expired-but-unused tokens for pruning
CREATE INDEX idx_email_change_tokens_expires_at_unused
    ON email_change_tokens(expires_at) WHERE used_at IS NULL;

-- ---------------------------------------------------------------------------
-- 4. COURSES
-- ---------------------------------------------------------------------------

CREATE TABLE courses (
    id                  uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    slug                text        NOT NULL,
    title               text        NOT NULL,
    description         text,
    thumbnail_url       text,
    preview_video_url   text,
    status              text        NOT NULL DEFAULT 'draft' CONSTRAINT courses_status_check CHECK (status IN ('draft', 'published', 'archived')),
    estimated_minutes   integer     CONSTRAINT courses_estimated_minutes_positive CHECK (estimated_minutes IS NULL OR estimated_minutes > 0),
    seo_title           text,
    seo_description     text,
    og_image_url        text,
    canonical_url       text,
    is_indexable        boolean     NOT NULL DEFAULT true,
    created_by_user_id  uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz,
    updated_by_user_id  uuid        REFERENCES users(id) ON DELETE RESTRICT,
    published_at        timestamptz,
    published_by_user_id uuid       REFERENCES users(id) ON DELETE RESTRICT,
    deleted_at          timestamptz,
    deleted_by_user_id  uuid        REFERENCES users(id) ON DELETE RESTRICT,
    archived_at         timestamptz,
    archived_by_user_id uuid        REFERENCES users(id) ON DELETE RESTRICT,
    CONSTRAINT courses_slug_unique                     UNIQUE (slug),
    CONSTRAINT courses_title_nonempty                  CHECK (btrim(title) <> ''),
    CONSTRAINT courses_slug_nonempty                   CHECK (btrim(slug) <> ''),
    CONSTRAINT courses_published_at_after_created      CHECK (published_at IS NULL OR published_at >= created_at),
    CONSTRAINT courses_deleted_at_after_created        CHECK (deleted_at IS NULL OR deleted_at >= created_at),
    CONSTRAINT courses_published_requires_published_at CHECK (status != 'published' OR published_at IS NOT NULL),
    CONSTRAINT courses_description_nonempty             CHECK (description IS NULL OR btrim(description) <> ''),
    CONSTRAINT courses_published_by_user_id_and_published_at CHECK ((published_at IS NULL) = (published_by_user_id IS NULL)),
    CONSTRAINT courses_deleted_by_user_id_and_deleted_at CHECK ((deleted_at IS NULL) = (deleted_by_user_id IS NULL)),
    CONSTRAINT courses_updated_by_user_id_and_updated_at CHECK ((updated_at IS NULL) = (updated_by_user_id IS NULL)),
    CONSTRAINT courses_archived_by_user_id_and_archived_at CHECK ((archived_at IS NULL) = (archived_by_user_id IS NULL))
);

CREATE INDEX idx_courses_status ON courses(status) WHERE deleted_at IS NULL;

-- ---------------------------------------------------------------------------
-- 5. CONTENT ITEMS
-- ---------------------------------------------------------------------------

CREATE TABLE content_items (
    id                  uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    slug                text        NOT NULL,
    title               text        NOT NULL,
    content_type        text        NOT NULL CONSTRAINT content_items_content_type_check CHECK (content_type IN ('video', 'book', 'presentation')),
    description         text,
    body                text,
    video_url           text,
    file_url            text,
    estimated_minutes   integer     CONSTRAINT content_items_estimated_minutes_positive CHECK (estimated_minutes IS NULL OR estimated_minutes > 0),
    estimated_pages     integer     CONSTRAINT content_items_estimated_pages_positive   CHECK (estimated_pages IS NULL OR estimated_pages > 0),
    thumbnail_url       text,
    seo_title           text,
    seo_description     text,
    og_image_url        text,
    canonical_url       text,
    is_indexable        boolean     NOT NULL DEFAULT true,
    status              text        NOT NULL DEFAULT 'draft' CONSTRAINT content_items_status_check CHECK (status IN ('draft', 'published', 'archived')),
    created_by_user_id  uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz,
    updated_by_user_id  uuid        REFERENCES users(id) ON DELETE RESTRICT,
    published_at        timestamptz,
    published_by_user_id uuid       REFERENCES users(id) ON DELETE RESTRICT,
    deleted_at          timestamptz,
    deleted_by_user_id  uuid        REFERENCES users(id) ON DELETE RESTRICT,
    archived_at         timestamptz,
    archived_by_user_id uuid        REFERENCES users(id) ON DELETE RESTRICT,
    CONSTRAINT content_items_slug_unique                     UNIQUE (slug),
    CONSTRAINT content_items_title_nonempty                  CHECK (btrim(title) <> ''),
    CONSTRAINT content_items_slug_nonempty                   CHECK (btrim(slug) <> ''),
    CONSTRAINT content_items_published_at_after_created      CHECK (published_at IS NULL OR published_at >= created_at),
    CONSTRAINT content_items_deleted_at_after_created        CHECK (deleted_at IS NULL OR deleted_at >= created_at),
    CONSTRAINT content_items_published_requires_published_at CHECK (status != 'published' OR published_at IS NOT NULL),
    CONSTRAINT content_items_description_nonempty             CHECK (description IS NULL OR btrim(description) <> ''),
    CONSTRAINT content_items_published_by_user_id_and_published_at CHECK ((published_at IS NULL) = (published_by_user_id IS NULL)),
    CONSTRAINT content_items_deleted_by_user_id_and_deleted_at CHECK ((deleted_at IS NULL) = (deleted_by_user_id IS NULL)),
    CONSTRAINT content_items_updated_by_user_id_and_updated_at CHECK ((updated_at IS NULL) = (updated_by_user_id IS NULL)),
    CONSTRAINT content_items_archived_by_user_id_and_archived_at CHECK ((archived_at IS NULL) = (archived_by_user_id IS NULL))
);

CREATE INDEX idx_content_items_content_type_status ON content_items(content_type, status) WHERE deleted_at IS NULL;

-- ---------------------------------------------------------------------------
-- 6. COURSE ↔ CONTENT ITEMS (junction)
-- ---------------------------------------------------------------------------

CREATE TABLE course_content_items (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    course_id       uuid        NOT NULL REFERENCES courses(id) ON DELETE RESTRICT,
    content_item_id uuid        NOT NULL REFERENCES content_items(id) ON DELETE RESTRICT,
    position        integer     NOT NULL CONSTRAINT course_content_items_position_positive CHECK (position > 0),
    is_required     boolean     NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT course_content_items_unique_pair     UNIQUE (course_id, content_item_id),
    CONSTRAINT course_content_items_unique_position UNIQUE (course_id, position) DEFERRABLE INITIALLY DEFERRED
);

CREATE INDEX idx_course_content_items_content_item_id ON course_content_items(content_item_id);

-- ---------------------------------------------------------------------------
-- 7. COURSE REVIEWS
-- ---------------------------------------------------------------------------

CREATE TABLE course_reviews (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    course_id   uuid        NOT NULL REFERENCES courses(id) ON DELETE RESTRICT,
    user_id     uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    rating      integer     NOT NULL CONSTRAINT course_reviews_rating_check CHECK (rating BETWEEN 1 AND 5),
    comment     text,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    deleted_at  timestamptz,
    deleted_by_user_id uuid REFERENCES users(id),
    CONSTRAINT course_reviews_deleted_at_after_created CHECK (deleted_at IS NULL OR deleted_at >= created_at),
    CONSTRAINT course_reviews_comment_length_check CHECK (comment IS NULL OR char_length(comment) <= 2000)
);

CREATE UNIQUE INDEX idx_course_reviews_user_id_course_id_active_unique
    ON course_reviews(user_id, course_id) WHERE deleted_at IS NULL;

CREATE INDEX idx_course_reviews_course_id_active ON course_reviews(course_id) WHERE deleted_at IS NULL;

-- ---------------------------------------------------------------------------
-- 8. CONTENT REVIEWS
-- ---------------------------------------------------------------------------

CREATE TABLE content_reviews (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    content_item_id uuid        NOT NULL REFERENCES content_items(id) ON DELETE RESTRICT,
    user_id         uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    rating          integer     NOT NULL CONSTRAINT content_reviews_rating_check CHECK (rating BETWEEN 1 AND 5),
    comment         text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    deleted_at      timestamptz,
    deleted_by_user_id uuid REFERENCES users(id),
    CONSTRAINT content_reviews_deleted_at_after_created CHECK (deleted_at IS NULL OR deleted_at >= created_at),
    CONSTRAINT content_reviews_comment_length_check CHECK (comment IS NULL OR char_length(comment) <= 2000)
);

CREATE UNIQUE INDEX idx_content_reviews_user_id_content_item_id_active_unique
    ON content_reviews(user_id, content_item_id) WHERE deleted_at IS NULL;

CREATE INDEX idx_content_reviews_content_item_id_active ON content_reviews(content_item_id) WHERE deleted_at IS NULL;

-- ---------------------------------------------------------------------------
-- 9. PAYMENTS
-- (created before user_course_access, user_content_access, and consultation_bookings — all ref it)
-- ---------------------------------------------------------------------------

CREATE TABLE payments (
    id                  uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id             uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    amount              bigint      NOT NULL CONSTRAINT payments_amount_positive CHECK (amount > 0),
    currency            text        NOT NULL DEFAULT 'PLN',
    status              text        NOT NULL CONSTRAINT payments_status_check         CHECK (status IN ('pending', 'completed', 'failed')),
    payment_method      text        NOT NULL CONSTRAINT payments_payment_method_check CHECK (payment_method IN ('card', 'bank_transfer', 'manual')),
    provider_reference  text        CONSTRAINT payments_provider_reference_check CHECK (provider_reference IS NULL OR length(btrim(provider_reference)) > 0),
    utm_source          text,
    utm_medium          text,
    utm_campaign        text,
    utm_content         text,
    utm_term            text,
    gclid               text,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT payments_currency_length CHECK (char_length(currency) = 3)
);

CREATE INDEX idx_payments_user_id_created_at ON payments(user_id, created_at DESC);
CREATE INDEX idx_payments_status_created_at  ON payments(status, created_at);
CREATE INDEX idx_payments_utm_campaign       ON payments(utm_campaign)       WHERE utm_campaign IS NOT NULL;
CREATE INDEX idx_payments_provider_reference ON payments(provider_reference) WHERE provider_reference IS NOT NULL;

CREATE TABLE payment_line_items (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    payment_id      uuid        NOT NULL REFERENCES payments(id) ON DELETE RESTRICT,
    resource_type   text        NOT NULL CONSTRAINT payment_line_items_resource_type_check CHECK (resource_type IN ('course', 'consultation', 'content_item')),
    resource_id     uuid        NOT NULL,
    amount          bigint      NOT NULL CONSTRAINT payment_line_items_amount_positive CHECK (amount > 0),
    description     text,
    created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_payment_line_items_payment_id              ON payment_line_items(payment_id);
-- Lookup: "which payment covers this resource?" (e.g. find payment for a given course purchase)
CREATE INDEX idx_payment_line_items_resource_type_resource_id ON payment_line_items(resource_type, resource_id);

CREATE TABLE refunds (
    id                  uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    payment_id          uuid        NOT NULL REFERENCES payments(id) ON DELETE RESTRICT,
    amount              bigint      NOT NULL CONSTRAINT refunds_amount_positive CHECK (amount > 0),
    reason              text,
    created_by_user_id  uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    refunded_at         timestamptz NOT NULL,
    created_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT refunds_refunded_at_after_created CHECK (refunded_at >= created_at)
);

CREATE INDEX idx_refunds_payment_id ON refunds(payment_id);

-- ---------------------------------------------------------------------------
-- 10. USER COURSE ACCESS & PROGRESS
-- ---------------------------------------------------------------------------

CREATE TABLE user_course_access (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    course_id   uuid        NOT NULL REFERENCES courses(id) ON DELETE RESTRICT,
    payment_id  uuid        REFERENCES payments(id) ON DELETE RESTRICT,
    access_type text        NOT NULL CONSTRAINT user_course_access_access_type_check CHECK (access_type IN ('purchased', 'admin_granted', 'gift_coupon')),
    status      text        NOT NULL CONSTRAINT user_course_access_status_check      CHECK (status IN ('active', 'revoked', 'refunded')),
    granted_at  timestamptz NOT NULL,
    expires_at  timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT user_course_access_granted_at_after_created CHECK (granted_at >= created_at),
    CONSTRAINT user_course_access_expires_after_granted   CHECK (expires_at IS NULL OR expires_at > granted_at)
);

-- Partial unique: allows re-purchase after refund, only one active access per course
CREATE UNIQUE INDEX idx_user_course_access_user_id_course_id_active_unique
    ON user_course_access(user_id, course_id) WHERE status = 'active';

-- Admin query: "who has access to this course?"
CREATE INDEX idx_user_course_access_course_id_active
    ON user_course_access(course_id) WHERE status = 'active';

CREATE TABLE user_course_progress (
    id                  uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id             uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    course_id           uuid        NOT NULL REFERENCES courses(id) ON DELETE RESTRICT,
    status              text        NOT NULL CONSTRAINT user_course_progress_status_check  CHECK (status IN ('not_started', 'in_progress', 'completed')),
    progress_percent    integer     NOT NULL DEFAULT 0 CONSTRAINT user_course_progress_percent_check CHECK (progress_percent BETWEEN 0 AND 100),
    started_at          timestamptz,
    last_interacted_at  timestamptz,
    completed_at        timestamptz,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT user_course_progress_unique                   UNIQUE (user_id, course_id),
    CONSTRAINT user_course_progress_started_at_after_created CHECK (started_at IS NULL OR started_at >= created_at),
    CONSTRAINT user_course_progress_last_interacted_after_created CHECK (last_interacted_at IS NULL OR last_interacted_at >= created_at),
    CONSTRAINT user_course_progress_completed_at_after_created CHECK (completed_at IS NULL OR completed_at >= created_at),
    CONSTRAINT user_course_progress_started_when_active      CHECK (status = 'not_started' OR started_at IS NOT NULL),
    CONSTRAINT user_course_progress_completed_at_100         CHECK (status != 'completed' OR progress_percent = 100)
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
    CONSTRAINT user_content_progress_unique                      UNIQUE (user_id, content_item_id),
    CONSTRAINT user_content_progress_time_spent_non_negative     CHECK (time_spent_minutes IS NULL OR time_spent_minutes >= 0),
    CONSTRAINT user_content_progress_started_at_after_created    CHECK (started_at IS NULL OR started_at >= created_at),
    CONSTRAINT user_content_progress_last_interacted_after_created CHECK (last_interacted_at IS NULL OR last_interacted_at >= created_at),
    CONSTRAINT user_content_progress_completed_at_after_created  CHECK (completed_at IS NULL OR completed_at >= created_at),
    CONSTRAINT user_content_progress_started_when_active         CHECK (status = 'not_started' OR started_at IS NOT NULL),
    CONSTRAINT user_content_progress_completed_at_100            CHECK (status != 'completed' OR progress_percent = 100)
);

CREATE TABLE user_video_engagement (
    id                      uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id                 uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    content_item_id         uuid        NOT NULL REFERENCES content_items(id) ON DELETE RESTRICT,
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

CREATE TABLE user_content_access (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    content_item_id uuid        NOT NULL REFERENCES content_items(id) ON DELETE RESTRICT,
    payment_id      uuid        REFERENCES payments(id) ON DELETE RESTRICT,
    access_type     text        NOT NULL CONSTRAINT user_content_access_access_type_check CHECK (access_type IN ('purchased', 'admin_granted', 'gift_coupon')),
    status          text        NOT NULL CONSTRAINT user_content_access_status_check      CHECK (status IN ('active', 'revoked', 'refunded')),
    granted_at      timestamptz NOT NULL,
    expires_at      timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX idx_user_content_access_user_id_content_item_id_active_unique
    ON user_content_access(user_id, content_item_id) WHERE status = 'active';

CREATE INDEX idx_user_content_access_content_item_id_active
    ON user_content_access(content_item_id) WHERE status = 'active';

-- ---------------------------------------------------------------------------
-- 12. USER NOTES
-- ---------------------------------------------------------------------------

CREATE TABLE user_notes (
    user_id       uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    -- Optional short label shown in note list; full content is in body
    resource_type text        CONSTRAINT user_notes_resource_type_check CHECK (resource_type IN ('course', 'content_item')),
    resource_id   uuid,
    title         text        NOT NULL,
    description   text,
    body          text        NOT NULL,
    deleted_at    timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT user_notes_resource_check CHECK (
        (resource_type IS NULL AND resource_id IS NULL) OR
        (resource_type IS NOT NULL AND resource_id IS NOT NULL)
    )
);

CREATE INDEX idx_user_notes_user_id_active
    ON user_notes(user_id) WHERE deleted_at IS NULL;
CREATE INDEX idx_user_notes_resource_type_resource_id_active
    ON user_notes(resource_type, resource_id) WHERE resource_type IS NOT NULL AND deleted_at IS NULL;

-- ---------------------------------------------------------------------------
-- 13. CONSULTATIONS
-- ---------------------------------------------------------------------------

-- date + start_time are stored in the platform's local timezone (Europe/Warsaw).
-- Application layer is responsible for timezone-aware display and DST handling.
CREATE TABLE consultation_slots (
    id                 uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    consultant_id      uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    date               date        NOT NULL,
    start_time         time        NOT NULL,
    duration_minutes   integer     NOT NULL CONSTRAINT consultation_slots_duration_minutes_check CHECK (duration_minutes > 0),
    status             text        NOT NULL DEFAULT 'available' CONSTRAINT consultation_slots_status_check CHECK (status IN ('available', 'booked', 'blocked')),
    updated_by         uuid        REFERENCES users(id) ON DELETE RESTRICT,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT consultation_slots_consultant_date_time_unique UNIQUE (consultant_id, date, start_time)
);

CREATE INDEX idx_consultation_slots_date_start_time_available
    ON consultation_slots(date, start_time) WHERE status = 'available';

-- Admin calendar: view booked slots; also used for bulk-blocking date ranges (e.g. vacation)
CREATE INDEX idx_consultation_slots_date_start_time_booked
    ON consultation_slots(date, start_time) WHERE status = 'booked';

CREATE TABLE consultation_briefs (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    slot_id       uuid        NOT NULL REFERENCES consultation_slots(id) ON DELETE RESTRICT,
    goal_type     text        NOT NULL CONSTRAINT consultation_briefs_goal_type_check CHECK (goal_type IN ('bring_partner_back', 'recover_after_breakup', 'improve_good_relationship', 'recover_problematic_relationship', 'improve_meeting_skills', 'find_good_partner_skills', 'analyze_situation', 'check_partner')),
    goal          text        NOT NULL,
    context       text        NOT NULL,
    review_notes  text,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_consultation_briefs_user_id ON consultation_briefs(user_id);

CREATE TABLE consultation_bookings (
    id                          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    brief_id                    uuid        NOT NULL REFERENCES consultation_briefs(id) ON DELETE RESTRICT,
    user_id                     uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    slot_id                     uuid        NOT NULL REFERENCES consultation_slots(id) ON DELETE RESTRICT,
    payment_id                  uuid        REFERENCES payments(id) ON DELETE RESTRICT,
    status                      text        NOT NULL DEFAULT 'created' CONSTRAINT consultation_bookings_status_check CHECK (status IN ('created', 'confirmed', 'cancelled', 'completed', 'no_show')),
    -- Snapshot of the slot datetime; overwritten when the booking is moved to another slot
    scheduled_at                timestamptz NOT NULL,
    confirmed_at                timestamptz,
    cancelled_at                timestamptz,
    completed_at                timestamptz,
    handled_by_user_id          uuid        REFERENCES users(id) ON DELETE RESTRICT,
    notes                       text,
    created_at                  timestamptz NOT NULL DEFAULT now(),
    updated_at                  timestamptz NOT NULL DEFAULT now()
);

-- One booking per brief; a reschedule moves the same booking to another slot
CREATE UNIQUE INDEX idx_consultation_bookings_brief_id_unique
    ON consultation_bookings(brief_id);

-- A slot holds at most one live booking
CREATE UNIQUE INDEX idx_consultation_bookings_slot_id_active_unique
    ON consultation_bookings(slot_id) WHERE status IN ('created', 'confirmed');

CREATE INDEX idx_consultation_bookings_slot_id        ON consultation_bookings(slot_id);
CREATE INDEX idx_consultation_bookings_handled_by_user_id ON consultation_bookings(handled_by_user_id);
CREATE INDEX idx_consultation_bookings_user_id_status ON consultation_bookings(user_id, status);
CREATE INDEX idx_consultation_bookings_scheduled_at
    ON consultation_bookings(scheduled_at) WHERE scheduled_at IS NOT NULL;

CREATE TABLE booking_reminders (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    booking_id      uuid        NOT NULL REFERENCES consultation_bookings(id) ON DELETE RESTRICT,
    recipient_id    uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    recipient_role  text        NOT NULL CONSTRAINT booking_reminders_recipient_role_check CHECK (recipient_role IN ('client', 'consultant')),
    hours_before    integer     NOT NULL CONSTRAINT booking_reminders_hours_before_check CHECK (hours_before > 0),
    remind_at       timestamptz NOT NULL,
    send_until      timestamptz NOT NULL,
    status          text        NOT NULL DEFAULT 'pending' CONSTRAINT booking_reminders_status_check CHECK (status IN ('pending', 'sent', 'failed')),
    attempt_count   integer     NOT NULL DEFAULT 0 CONSTRAINT booking_reminders_attempt_count_check CHECK (attempt_count >= 0),
    last_error      text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT booking_reminders_unique_reminder UNIQUE (booking_id, recipient_role, hours_before, remind_at),
    CONSTRAINT booking_reminders_send_until_after_remind_at CHECK (send_until > remind_at)
);

CREATE INDEX idx_booking_reminders_remind_at_pending
    ON booking_reminders(remind_at) WHERE status = 'pending';

-- ---------------------------------------------------------------------------
-- 14. CONSULTATION OUTCOMES
-- ---------------------------------------------------------------------------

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

-- id is the external campaign ID from the ad platform (e.g. Google Ads campaign ID),
-- stored as text because external IDs are not UUIDs.
CREATE TABLE campaigns (
    id          text        PRIMARY KEY,
    name        text        NOT NULL CONSTRAINT campaigns_name_nonempty CHECK (btrim(name) <> ''),
    platform    text        NOT NULL DEFAULT 'google' CONSTRAINT campaigns_platform_check CHECK (platform IN ('google', 'meta', 'tiktok', 'other')),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

-- ---------------------------------------------------------------------------
-- 16. EXPENSES
-- ---------------------------------------------------------------------------

CREATE TABLE expenses (
    id                  uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    category            text        NOT NULL CONSTRAINT expenses_category_check CHECK (category IN ('hosting', 'tooling', 'contractor', 'marketing', 'other')),
    amount              bigint      NOT NULL CONSTRAINT expenses_amount_positive CHECK (amount > 0),
    currency            text        NOT NULL DEFAULT 'PLN',
    description         text,
    occurred_at         timestamptz NOT NULL,
    vendor              text,
    campaign_id         text        REFERENCES campaigns(id) ON DELETE RESTRICT,
    course_id           uuid        REFERENCES courses(id) ON DELETE RESTRICT,
    content_item_id     uuid        REFERENCES content_items(id) ON DELETE RESTRICT,
    external_reference  text,
    metadata_json       jsonb,
    created_by_user_id  uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT expenses_resource_exclusive CHECK (course_id IS NULL OR content_item_id IS NULL)
);

CREATE INDEX idx_expenses_occurred_at     ON expenses(occurred_at);
CREATE INDEX idx_expenses_campaign_id     ON expenses(campaign_id)     WHERE campaign_id IS NOT NULL;
CREATE INDEX idx_expenses_course_id       ON expenses(course_id)       WHERE course_id IS NOT NULL;
CREATE INDEX idx_expenses_content_item_id ON expenses(content_item_id) WHERE content_item_id IS NOT NULL;

-- ---------------------------------------------------------------------------
-- 17. NOTIFICATION PREFERENCES
-- ---------------------------------------------------------------------------

CREATE TABLE notification_preferences (
    user_id                      uuid        PRIMARY KEY REFERENCES users(id) ON DELETE RESTRICT,
    email_on_support_reply       boolean     NOT NULL DEFAULT true,
    email_on_support_message     boolean     NOT NULL DEFAULT true,
    email_on_announcement        boolean     NOT NULL DEFAULT true,
    created_at                   timestamptz NOT NULL DEFAULT now(),
    updated_at                   timestamptz NOT NULL DEFAULT now()
);

-- ---------------------------------------------------------------------------
-- 18. NOTIFICATIONS
-- ---------------------------------------------------------------------------

CREATE TABLE notifications (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    kind            text        NOT NULL CONSTRAINT notifications_kind_check            CHECK (kind IN ('booking_created', 'consultation_booked_admin', 'booking_rescheduled', 'booking_cancelled', 'reminder', 'failed_job_alert', 'support_message_admin', 'payment_confirmed', 'refund_processed', 'support_reply')),
    channel         text        NOT NULL CONSTRAINT notifications_channel_check         CHECK (channel IN ('email', 'in_app')),
    title           text,
    body            text,
    delivery_status text        NOT NULL CONSTRAINT notifications_delivery_status_check CHECK (delivery_status IN ('pending', 'skipped', 'sent', 'failed')),
    payload_json    jsonb,
    scheduled_for   timestamptz,
    read_at         timestamptz,
    sent_at         timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_notifications_user_id_created_at_in_app
    ON notifications(user_id, created_at DESC) WHERE channel = 'in_app';
CREATE INDEX idx_notifications_scheduled_for_pending
    ON notifications(scheduled_for) WHERE delivery_status = 'pending' AND scheduled_for IS NOT NULL;
-- Unread count query: SELECT COUNT(*) FROM notifications WHERE user_id = $1 AND channel = 'in_app' AND read_at IS NULL
CREATE INDEX idx_notifications_user_id_unread_in_app
    ON notifications(user_id) WHERE channel = 'in_app' AND read_at IS NULL;

-- ---------------------------------------------------------------------------
-- 19. ANNOUNCEMENTS
-- ---------------------------------------------------------------------------

CREATE TABLE announcements (
    id                   uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    title                text        NOT NULL,
    body                 text        NOT NULL,
    created_by_user_id   uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    expires_at           timestamptz,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz,
    updated_by_user_id   uuid        REFERENCES users(id) ON DELETE RESTRICT,
    entity_type          text,
    entity_id            uuid,
    channels             text[]      NOT NULL DEFAULT '{}',
    approved_at          timestamptz,
    approved_by_user_id  uuid        REFERENCES users(id) ON DELETE RESTRICT,
    CONSTRAINT announcements_entity_type_check CHECK (entity_type IS NULL OR entity_type IN ('course', 'content_item', 'article')),
    CONSTRAINT announcements_entity_pairing_check CHECK ((entity_type IS NULL) = (entity_id IS NULL)),
    CONSTRAINT announcements_channels_valid CHECK (channels <@ ARRAY['email','banner','inapp']::text[]),
    CONSTRAINT announcements_approved_by_user_id_and_approved_at CHECK ((approved_at IS NULL) = (approved_by_user_id IS NULL)),
    CONSTRAINT announcements_updated_by_user_id_and_updated_at CHECK ((updated_at IS NULL) = (updated_by_user_id IS NULL))
);

CREATE INDEX idx_announcements_created_at ON announcements(created_at DESC);
CREATE INDEX idx_announcements_expires_at ON announcements(expires_at) WHERE expires_at IS NOT NULL;

CREATE TABLE announcement_email_deliveries (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    announcement_id uuid        NOT NULL REFERENCES announcements(id) ON DELETE RESTRICT,
    status          text        NOT NULL DEFAULT 'pending' CONSTRAINT announcement_email_deliveries_status_check CHECK (status IN ('pending', 'sent', 'failed')),
    last_error      text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    attempt_count   integer     NOT NULL DEFAULT 0 CONSTRAINT announcement_email_deliveries_attempt_count_check CHECK (attempt_count >= 0)
);

CREATE INDEX idx_announcement_email_deliveries_pending
    ON announcement_email_deliveries(status) WHERE status = 'pending';

CREATE UNIQUE INDEX idx_announcement_email_deliveries_user_id_announcement_id_unique
    ON announcement_email_deliveries(user_id, announcement_id);

-- ---------------------------------------------------------------------------
-- 20. ACTIVITY LOG
-- ---------------------------------------------------------------------------

CREATE TABLE activity_log (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         uuid        REFERENCES users(id) ON DELETE RESTRICT,
    event_type      text        NOT NULL CONSTRAINT activity_log_event_type_check    CHECK (event_type IN ('create', 'cancel', 'complete', 'update')),
    resource_type   text        NOT NULL CONSTRAINT activity_log_resource_type_check CHECK (resource_type IN ('booking', 'payment', 'article', 'content', 'course')),
    resource_id     uuid        NOT NULL,
    metadata_json   jsonb,
    created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_activity_log_user_id_created_at        ON activity_log(user_id, created_at DESC);
CREATE INDEX idx_activity_log_resource_type_resource_id ON activity_log(resource_type, resource_id);

-- ---------------------------------------------------------------------------
-- 21. EVENT RELIABILITY
-- ---------------------------------------------------------------------------

CREATE TABLE event_outbox (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    aggregate_type  text        NOT NULL,
    aggregate_id    uuid        NOT NULL,
    event_type      text        NOT NULL,
    payload_json    jsonb       NOT NULL,
    status          text        NOT NULL DEFAULT 'pending' CONSTRAINT event_outbox_status_check CHECK (status IN ('pending', 'processing', 'published', 'failed', 'dead_letter')),
    attempt_count   integer     NOT NULL DEFAULT 0 CONSTRAINT event_outbox_attempt_count_check CHECK (attempt_count >= 0),
    available_at    timestamptz NOT NULL DEFAULT now(),
    published_at    timestamptz,
    last_error      text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_event_outbox_status_available_at_pending
    ON event_outbox(status, available_at) WHERE status = 'pending';
CREATE INDEX idx_event_outbox_published_at_published
    ON event_outbox(published_at) WHERE status = 'published';

CREATE TABLE failed_jobs (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    event_type      text        NOT NULL,
    queue_name      text        NOT NULL,
    payload_json    jsonb       NOT NULL,
    attempt_count   integer     NOT NULL DEFAULT 0 CONSTRAINT failed_jobs_attempt_count_check CHECK (attempt_count >= 0 AND attempt_count <= 10),
    error_message   text,
    failed_at       timestamptz NOT NULL DEFAULT now(),
    resolved_at     timestamptz,
    resolution_note text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    alerted_at      timestamptz
);

CREATE INDEX idx_failed_jobs_failed_at_unresolved
    ON failed_jobs(failed_at DESC) WHERE resolved_at IS NULL;

CREATE INDEX idx_failed_jobs_failed_at_unalerted
    ON failed_jobs(failed_at) WHERE alerted_at IS NULL;

-- ---------------------------------------------------------------------------
-- 22. ADMIN ACTIONS
-- ---------------------------------------------------------------------------

CREATE TABLE admin_actions (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    admin_user_id   uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    action_type     text        NOT NULL CONSTRAINT admin_actions_action_type_check CHECK (action_type IN ('confirm_booking', 'cancel_booking', 'complete_booking', 'grant_item_access', 'issue_refund', 'record_expense', 'block_user', 'unblock_user', 'reschedule_booking', 'close_support_chat', 'assign_subadmin', 'revoke_subadmin', 'delete_user', 'create_gift_coupon', 'revoke_gift_coupon', 'publish_item', 'delete_item', 'archive_item', 'create_item', 'update_item', 'approve_item', 'restore_user', 'add_notes', 'set_no_show', 'reopen_support_chat')),
    target_type     text        NOT NULL CONSTRAINT admin_actions_target_type_check CHECK (target_type IN ('user', 'booking', 'brief', 'course', 'failed_job', 'payment', 'support_chat', 'review', 'announcement', 'article', 'gift_coupon', 'content_item', 'expense', 'consultation_slot')),
    target_id       uuid        NOT NULL,
    details_json    jsonb,
    created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_admin_actions_admin_user_id_created_at ON admin_actions(admin_user_id, created_at DESC);
CREATE INDEX idx_admin_actions_target_type_target_id    ON admin_actions(target_type, target_id);
CREATE INDEX idx_admin_actions_created_at_id            ON admin_actions(created_at DESC, id DESC);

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

CREATE TABLE support_chats (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    status      text        NOT NULL DEFAULT 'open'
        CONSTRAINT support_chats_status_check CHECK (status IN ('open', 'closed')),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    closed_at   timestamptz,
    CONSTRAINT support_chats_closed_at_check CHECK ((status = 'closed') = (closed_at IS NOT NULL))
);

-- One active (open) chat per user at a time; closed chats are retained for history
CREATE UNIQUE INDEX idx_support_chats_user_id_open_unique
    ON support_chats(user_id) WHERE status = 'open';

CREATE INDEX idx_support_chats_status_open ON support_chats(status) WHERE status = 'open';

CREATE INDEX idx_support_chats_user_id
    ON support_chats(user_id);

CREATE TABLE support_messages (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    chat_id     uuid        NOT NULL REFERENCES support_chats(id) ON DELETE RESTRICT,
    sender_id   uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    body        text        NOT NULL,
    read_at     timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    reply_to_message_id uuid,
    email_queued_at     timestamptz,
    client_message_id   uuid,
    CONSTRAINT support_messages_chat_id_id_unique UNIQUE (chat_id, id),
    CONSTRAINT support_messages_reply_to_fkey FOREIGN KEY (chat_id, reply_to_message_id)
        REFERENCES support_messages (chat_id, id) ON DELETE RESTRICT
);

CREATE INDEX idx_support_messages_chat_id_created_at ON support_messages(chat_id, created_at ASC);
CREATE INDEX idx_support_messages_chat_id_unread      ON support_messages(chat_id) WHERE read_at IS NULL;

CREATE UNIQUE INDEX idx_support_messages_sender_id_client_message_id_unique
    ON support_messages(sender_id, client_message_id) WHERE client_message_id IS NOT NULL;

-- ---------------------------------------------------------------------------
-- 24. P&L VIEWS
-- ---------------------------------------------------------------------------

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

-- FULL OUTER JOIN ensures months with expenses but zero revenue appear as losses (not hidden)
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
    COALESCE(rev.period,   exp.period)   AS period,
    COALESCE(rev.currency, exp.currency) AS currency,
    COALESCE(rev.net_revenue_cents,       0) AS net_revenue_cents,
    COALESCE(exp.total_expenses_cents,    0) AS total_expenses_cents,
    COALESCE(rev.net_revenue_cents, 0) - COALESCE(exp.total_expenses_cents, 0) AS profit_cents
FROM revenue rev
FULL OUTER JOIN expense_totals exp ON exp.period = rev.period AND exp.currency = rev.currency;

-- ---------------------------------------------------------------------------
-- 25. ACCOUNT RECOVERY TOKENS
-- ---------------------------------------------------------------------------

CREATE TABLE account_recovery_tokens (
    id                      uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id                 uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    token_hash              varchar(64)        NOT NULL,
    expires_at              timestamptz NOT NULL,
    used_at                 timestamptz,
    invalidated_at          timestamptz,
    invalidated_by_user_id  uuid        REFERENCES users(id) ON DELETE RESTRICT,
    created_at              timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT account_recovery_tokens_token_hash_unique     UNIQUE (token_hash),
    CONSTRAINT account_recovery_tokens_token_hash_nonempty   CHECK (length(token_hash) > 0),
    CONSTRAINT account_recovery_tokens_expires_after_created CHECK (expires_at > created_at),
    CONSTRAINT account_recovery_tokens_used_after_created    CHECK (used_at IS NULL OR used_at >= created_at)
);

CREATE INDEX idx_account_recovery_tokens_user_id_unused
    ON account_recovery_tokens(user_id) WHERE used_at IS NULL;

-- Cleanup job: find expired-but-unused tokens for pruning
CREATE INDEX idx_account_recovery_tokens_expires_at_unused
    ON account_recovery_tokens(expires_at) WHERE used_at IS NULL;

-- ---------------------------------------------------------------------------
-- 26. ARTICLES
-- ---------------------------------------------------------------------------

CREATE TABLE articles (
    id                  uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    slug                text        NOT NULL,
    title               text        NOT NULL,
    description         text,
    body                text        NOT NULL,
    seo_title           text,
    seo_description     text,
    og_image_url        text,
    is_indexable        boolean     NOT NULL DEFAULT true,
    status              text        NOT NULL DEFAULT 'draft',
    published_at        timestamptz,
    published_by_user_id uuid       REFERENCES users(id) ON DELETE RESTRICT,
    created_by_user_id  uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    deleted_at          timestamptz,
    deleted_by_user_id  uuid        REFERENCES users(id) ON DELETE RESTRICT,
    archived_at         timestamptz,
    archived_by_user_id uuid        REFERENCES users(id) ON DELETE RESTRICT,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz,
    updated_by_user_id  uuid        REFERENCES users(id) ON DELETE RESTRICT,
    CONSTRAINT articles_slug_unique                     UNIQUE (slug),
    CONSTRAINT articles_status_check                    CHECK (status IN ('draft', 'published', 'archived')),
    CONSTRAINT articles_title_nonempty                  CHECK (btrim(title) <> ''),
    CONSTRAINT articles_slug_nonempty                   CHECK (btrim(slug) <> ''),
    CONSTRAINT articles_body_nonempty                   CHECK (btrim(body) <> ''),
    CONSTRAINT articles_description_nonempty            CHECK (description IS NULL OR btrim(description) <> ''),
    CONSTRAINT articles_published_at_after_created      CHECK (published_at IS NULL OR published_at >= created_at),
    CONSTRAINT articles_deleted_at_after_created        CHECK (deleted_at IS NULL OR deleted_at >= created_at),
    CONSTRAINT articles_published_requires_published_at CHECK (status != 'published' OR published_at IS NOT NULL),
    CONSTRAINT articles_published_by_user_id_and_published_at CHECK ((published_at IS NULL) = (published_by_user_id IS NULL)),
    CONSTRAINT articles_deleted_by_user_id_and_deleted_at CHECK ((deleted_at IS NULL) = (deleted_by_user_id IS NULL)),
    CONSTRAINT articles_archived_by_user_id_and_archived_at CHECK ((archived_at IS NULL) = (archived_by_user_id IS NULL)),
    CONSTRAINT articles_updated_by_user_id_and_updated_at CHECK ((updated_at IS NULL) = (updated_by_user_id IS NULL))
);

CREATE INDEX idx_articles_created_at ON articles(created_at DESC);
CREATE INDEX idx_articles_published_at
    ON articles(published_at DESC) WHERE status = 'published' AND deleted_at IS NULL;

CREATE TABLE article_reviews (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    article_id      uuid        NOT NULL REFERENCES articles(id) ON DELETE RESTRICT,
    user_id         uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    rating          integer     NOT NULL CONSTRAINT article_reviews_rating_check CHECK (rating BETWEEN 1 AND 5),
    comment         text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    deleted_at      timestamptz,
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

CREATE TABLE gift_coupons (
    id                  uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    code                text        NOT NULL,
    course_id           uuid        REFERENCES courses(id) ON DELETE RESTRICT,
    expires_at          timestamptz,
    redeemed_by_user_id uuid        REFERENCES users(id) ON DELETE RESTRICT,
    redeemed_at         timestamptz,
    created_by_user_id  uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT gift_coupons_code_nonempty             CHECK (btrim(code) <> ''),
    CONSTRAINT gift_coupons_expires_after_created     CHECK (expires_at IS NULL OR expires_at > created_at),
    CONSTRAINT gift_coupons_redeemed_at_after_created CHECK (redeemed_at IS NULL OR redeemed_at >= created_at),
    CONSTRAINT gift_coupons_redemption_consistency    CHECK (
        (redeemed_by_user_id IS NULL AND redeemed_at IS NULL) OR
        (redeemed_by_user_id IS NOT NULL AND redeemed_at IS NOT NULL)
    )
);

CREATE INDEX idx_gift_coupons_unredeemed
    ON gift_coupons(created_at DESC) WHERE redeemed_at IS NULL;
CREATE INDEX idx_gift_coupons_course_id
    ON gift_coupons(course_id) WHERE course_id IS NOT NULL;

-- Case-insensitive uniqueness: prevents 'SAVE10' and 'save10' from being different codes
CREATE UNIQUE INDEX gift_coupons_code_lower_unique
    ON gift_coupons (LOWER(code));


-- ---------------------------------------------------------------------------
-- 28. USER SESSIONS
-- --------------------------------------------------------------------------- for JWT refresh token storage.
CREATE TABLE user_sessions (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         uuid        NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    refresh_hash    varchar(64)        NOT NULL,
    user_agent      varchar(255),
    ip              varchar(45),
    expires_at      timestamptz NOT NULL,
    revoked_at      timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now(),
    token_version          integer NOT NULL DEFAULT 1,
    previous_refresh_hash  varchar(64),
    failed_attempt_count integer NOT NULL DEFAULT 0,
    locked_until timestamptz,
    last_attempt_at         timestamptz,
    revoke_reason           varchar(30),
    revoked_by_user_id      uuid        REFERENCES users(id) ON DELETE RESTRICT,
    last_seen_ip            varchar(45),
    last_seen_at            timestamptz,
    CONSTRAINT user_sessions_refresh_hash_unique        UNIQUE (refresh_hash),
    CONSTRAINT user_sessions_expires_after_created      CHECK (expires_at > created_at),
    CONSTRAINT user_sessions_revoked_after_created      CHECK (revoked_at IS NULL OR revoked_at >= created_at),
    CONSTRAINT user_sessions_revoke_reason_check
        CHECK (revoke_reason IN ('logout', 'password_changed', 'admin', 'suspicious_activity', 'token_expired', 'password_reset', 'email_change')),
    CONSTRAINT user_sessions_token_version_positive CHECK (token_version > 0),
    CONSTRAINT user_sessions_failed_attempts_non_negative CHECK (failed_attempt_count >= 0)
);

-- Primary lookup: validate refresh token
CREATE INDEX idx_user_sessions_refresh_hash_active
    ON user_sessions(refresh_hash)
    WHERE revoked_at IS NULL;

-- Admin/user: list active sessions per user + RevokeAllForUser
CREATE INDEX idx_user_sessions_user_id_active
    ON user_sessions(user_id)
    WHERE revoked_at IS NULL;

-- Cleanup job: expired sessions
CREATE INDEX idx_user_sessions_expires_at
    ON user_sessions(expires_at)
    WHERE revoked_at IS NULL;

-- Sliding window refresh: look up previous token hash during rotation
CREATE INDEX idx_user_sessions_previous_refresh_hash
    ON user_sessions(previous_refresh_hash)
    WHERE previous_refresh_hash IS NOT NULL;
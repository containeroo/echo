-- Consolidated PostgreSQL schema and seed data.
-- echo:replaces-through=16

SET LOCAL check_function_bodies = off;
CREATE FUNCTION "check_ping_revision"() RETURNS "trigger"
    LANGUAGE "plpgsql"
    AS $$
BEGIN
    IF NEW.ping_revision IS NULL OR NEW.ping_revision <= OLD.ping_revision THEN
        RAISE EXCEPTION 'Changing ping history capacity requires a higher ping history revision';
    END IF;
    RETURN NEW;
END;
$$;



CREATE FUNCTION "clear_identity_requests"() RETURNS "trigger"
    LANGUAGE "plpgsql"
    AS $$
BEGIN
    DELETE FROM pending_identities
    WHERE issuer = NEW.issuer AND subject = NEW.subject;
    DELETE FROM revoked_identities
    WHERE issuer = NEW.issuer AND subject = NEW.subject;
    RETURN NEW;
END;
$$;



CREATE FUNCTION "enforce_receiver_identity"() RETURNS "trigger"
    LANGUAGE "plpgsql"
    AS $$
BEGIN
    IF NEW.id <> OLD.id OR NEW.group_id IS DISTINCT FROM OLD.group_id THEN
        RAISE EXCEPTION 'receiver identity and scope are immutable' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$;



CREATE FUNCTION "enforce_receiver_scope"() RETURNS "trigger"
    LANGUAGE "plpgsql"
    AS $$
BEGIN
    -- Serialize direct SQL assignments with a concurrent signal transfer.
    PERFORM 1
    FROM signals
    WHERE id = NEW.signal_id
    FOR UPDATE;

    IF NOT EXISTS (
        SELECT 1
        FROM signals s
        JOIN receivers r ON r.id = NEW.receiver_id
        WHERE s.id = NEW.signal_id AND (r.group_id IS NULL OR r.group_id = s.group_id)
    ) THEN
        RAISE EXCEPTION 'receiver is outside signal group' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$;



CREATE FUNCTION "enforce_receiver_secret_scope"() RETURNS "trigger"
    LANGUAGE "plpgsql"
    AS $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM receivers r
        JOIN secrets s ON r.group_id IS NOT DISTINCT FROM s.group_id
        WHERE r.id = NEW.receiver_id AND s.id = NEW.secret_id
    ) THEN
        RAISE EXCEPTION 'receiver and secret scopes differ';
    END IF;
    RETURN NEW;
END;
$$;



CREATE FUNCTION "enforce_signal_move"() RETURNS "trigger"
    LANGUAGE "plpgsql"
    AS $$
BEGIN
    IF NEW.id <> OLD.id THEN
        RAISE EXCEPTION 'ping slug is immutable' USING ERRCODE = '23514';
    END IF;
    IF NEW.group_id <> OLD.group_id AND EXISTS (
        SELECT 1
        FROM signal_receivers sr
        JOIN receivers r ON r.id = sr.receiver_id
        WHERE sr.signal_id = OLD.id AND r.group_id IS NOT NULL AND r.group_id <> NEW.group_id
    ) THEN
        RAISE EXCEPTION 'detach previous group receivers before transfer' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$;



CREATE FUNCTION "initialize_signal_history"() RETURNS "trigger"
    LANGUAGE "plpgsql"
    AS $$
BEGIN
    IF NEW.history_since IS NULL AND (NEW.last_ping IS NOT NULL OR NEW.armed_at IS NOT NULL) THEN
        NEW.history_since := coalesce(NEW.last_ping, NEW.armed_at);
    END IF;
    RETURN NEW;
END;
$$;



CREATE FUNCTION "maintain_signal_check"() RETURNS "trigger"
    LANGUAGE "plpgsql"
    AS $$
DECLARE
    exact_deadline timestamptz;
BEGIN
    IF NEW.alerting OR NEW.pause_mode <> '' THEN
        NEW.next_check_at := NULL;
        RETURN NEW;
    END IF;

    exact_deadline := (
        CASE
            WHEN NEW.schedule_every_ns = 0 THEN NEW.cron_due AT TIME ZONE 'UTC'
            ELSE (coalesce(NEW.schedule_anchor, NEW.last_ping, NEW.armed_at) AT TIME ZONE 'UTC')
                + (NEW.schedule_every_ns::float8 / 1000) * interval '1 microsecond'
        END
        + (NEW.schedule_grace_ns::float8 / 1000) * interval '1 microsecond'
    ) AT TIME ZONE 'UTC';

    IF exact_deadline IS NULL THEN
        NEW.next_check_at := NULL;
        RETURN NEW;
    END IF;

    -- LEAST ignores NULL in PostgreSQL, so a newly armed signal gets its exact
    -- deadline. Ordinary reports preserve an existing earlier check; a scheduler
    -- refresh explicitly supplies the new check time while holding the parent lock.
    NEW.next_check_at := least(NEW.next_check_at, exact_deadline);
    RETURN NEW;
END;
$$;



CREATE FUNCTION "reconcile_signal_metrics"() RETURNS "trigger"
    LANGUAGE "plpgsql"
    AS $$
BEGIN
    DELETE FROM signal_metric_state s
    WHERE s.signal_id = NEW.id AND NOT EXISTS (
        SELECT FROM jsonb_array_elements(NEW.metrics) m
        WHERE m->>'name' = s.name
    );

    UPDATE signal_metric_state s SET streaks = '{}'
    FROM jsonb_array_elements(NEW.metrics) n
    JOIN jsonb_array_elements(OLD.metrics) o ON n->>'name' = o->>'name'
    WHERE s.signal_id = NEW.id AND s.name = n->>'name'
      AND n->'conditions' IS DISTINCT FROM o->'conditions';
    RETURN NEW;
END;
$$;



CREATE FUNCTION "record_monitoring_start"() RETURNS "trigger"
    LANGUAGE "plpgsql"
    AS $$
BEGIN
    INSERT INTO signal_events (signal_id, kind, occurred_at, reason)
    VALUES (NEW.id, 'started', NEW.history_since,
        CASE WHEN NEW.alerting THEN 'First failure'
             WHEN NEW.last_ping IS NOT NULL THEN 'First ping'
             WHEN NEW.schedule_anchor IS NOT NULL THEN 'First execution start'
             ELSE 'Start immediately' END);
    RETURN NEW;
END;
$$;



CREATE FUNCTION "record_notification_admission"() RETURNS "trigger"
    LANGUAGE "plpgsql"
    AS $$
BEGIN
    INSERT INTO notification_deliveries (event_id, receiver_id, receiver_name, receiver_group_id, receiver_kind)
    SELECT NEW.event_id, r.id, r.name, r.group_id, r.kind FROM receivers r WHERE r.id = NEW.receiver_id
    ON CONFLICT (event_id, receiver_id) DO NOTHING;
    RETURN NULL;
END;
$$;



CREATE FUNCTION "record_notification_cancellation"() RETURNS "trigger"
    LANGUAGE "plpgsql"
    AS $$
BEGIN
    UPDATE notification_deliveries
    SET status = 'cancelled', finished_at = clock_timestamp(), updated_at = clock_timestamp(),
        last_error = CASE WHEN EXISTS (
            SELECT 1 FROM signal_events e JOIN signal_state s ON s.id = e.signal_id
            WHERE e.id = OLD.event_id AND s.pause_mode <> ''
        ) THEN 'Signal paused' ELSE 'Receiver muted, removed or no longer in scope' END
    WHERE event_id = OLD.event_id AND receiver_id = OLD.receiver_id
      AND status IN ('pending', 'retrying');
    RETURN NULL;
END;
$$;



CREATE FUNCTION "reset_signal_degradation"() RETURNS "trigger"
    LANGUAGE "plpgsql"
    AS $$
BEGIN
    DELETE FROM signal_degradation WHERE signal_id = NEW.id;
    RETURN NEW;
END;
$$;



CREATE FUNCTION "revoke_moved_publication"() RETURNS "trigger"
    LANGUAGE "plpgsql"
    AS $$
BEGIN
    DELETE FROM status_publications WHERE signal_id = OLD.id;
    RETURN NEW;
END;
$$;



CREATE FUNCTION "set_notification_signal"() RETURNS "trigger"
    LANGUAGE "plpgsql"
    AS $$
BEGIN
    SELECT signal_id INTO NEW.signal_id FROM signal_events WHERE id = NEW.event_id;
    RETURN NEW;
END;
$$;



CREATE FUNCTION "sync_signal_schedule_inputs"() RETURNS "trigger"
    LANGUAGE "plpgsql"
    AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        INSERT INTO signal_state (id, schedule_every_ns, schedule_grace_ns)
        VALUES (NEW.id, NEW.expected_every_ns, NEW.grace_period_ns);
    ELSIF (NEW.expected_every_ns, NEW.grace_period_ns) IS DISTINCT FROM
          (OLD.expected_every_ns, OLD.grace_period_ns) THEN
        UPDATE signal_state
        SET schedule_every_ns = NEW.expected_every_ns,
            schedule_grace_ns = NEW.grace_period_ns
        WHERE id = NEW.id;
    END IF;
    RETURN NULL;
END;
$$;



CREATE FUNCTION "wake_echo_run_schedule"() RETURNS "trigger"
    LANGUAGE "plpgsql"
    AS $$
DECLARE
    old_deadline timestamptz;
    new_deadline timestamptz;
BEGIN
    IF NEW.outcome <> 'running' THEN
        RETURN NULL;
    END IF;

    new_deadline := least(NEW.deadline, NEW.heartbeat_deadline, NEW.progress_deadline,
        CASE WHEN NEW.warned_at IS NULL THEN NEW.warning_deadline END);
    IF new_deadline IS NULL THEN
        RETURN NULL;
    END IF;

    IF TG_OP = 'UPDATE' THEN
        IF OLD.outcome = 'running' AND OLD.signal_id = NEW.signal_id THEN
            old_deadline := least(OLD.deadline, OLD.heartbeat_deadline, OLD.progress_deadline,
                CASE WHEN OLD.warned_at IS NULL THEN OLD.warning_deadline END);
        END IF;
    END IF;

    IF old_deadline IS NULL OR new_deadline < old_deadline THEN
        PERFORM pg_notify('echo_schedule', '');
    END IF;
    RETURN NULL;
END;
$$;



CREATE FUNCTION "wake_echo_signal_schedule"() RETURNS "trigger"
    LANGUAGE "plpgsql"
    AS $$
DECLARE
    old_deadline timestamptz;
    new_deadline timestamptz;
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF OLD.pause_mode <> '' AND NEW.pause_mode = '' THEN
            PERFORM pg_notify('echo_schedule', '');
            RETURN NULL;
        END IF;
        old_deadline := CASE
            WHEN OLD.pause_mode = 'timed' THEN OLD.pause_until
            ELSE OLD.next_check_at
        END;
    END IF;

    new_deadline := CASE
        WHEN NEW.pause_mode = 'timed' THEN NEW.pause_until
        ELSE NEW.next_check_at
    END;

    IF new_deadline IS NOT NULL AND (old_deadline IS NULL OR new_deadline < old_deadline) THEN
        PERFORM pg_notify('echo_schedule', '');
    END IF;
    RETURN NULL;
END;
$$;



CREATE FUNCTION "wake_echo_worker"() RETURNS "trigger"
    LANGUAGE "plpgsql"
    AS $$
BEGIN
    PERFORM pg_notify(TG_ARGV[0], '');
    RETURN NULL;
END;
$$;





CREATE TABLE "api_token_groups" (
    "token_id" "text" NOT NULL,
    "group_id" "text" NOT NULL
);



CREATE TABLE "api_tokens" (
    "id" "text" DEFAULT ("gen_random_uuid"())::"text" NOT NULL,
    "owner_type" "text" NOT NULL,
    "user_id" bigint,
    "group_id" "text",
    "name" "text" NOT NULL,
    "description" "text" DEFAULT ''::"text" NOT NULL,
    "token_hash" "bytea" NOT NULL,
    "read_only" boolean DEFAULT true NOT NULL,
    "all_groups" boolean DEFAULT false NOT NULL,
    "created_by" bigint,
    "created_at" timestamp with time zone DEFAULT "now"() NOT NULL,
    "expires_at" timestamp with time zone,
    "last_used_at" timestamp with time zone,
    CONSTRAINT "api_tokens_check" CHECK (((("owner_type" = 'user'::"text") AND ("user_id" IS NOT NULL) AND ("group_id" IS NULL)) OR (("owner_type" = 'group'::"text") AND ("user_id" IS NULL) AND ("group_id" IS NOT NULL) AND (NOT "all_groups")) OR (("owner_type" = 'instance'::"text") AND ("user_id" IS NULL) AND ("group_id" IS NULL) AND (NOT "all_groups")))),
    CONSTRAINT "api_tokens_description_check" CHECK (("length"("description") <= 512)),
    CONSTRAINT "api_tokens_name_check" CHECK ((("length"(TRIM(BOTH FROM "name")) >= 1) AND ("length"(TRIM(BOTH FROM "name")) <= 128))),
    CONSTRAINT "api_tokens_token_hash_check" CHECK (("octet_length"("token_hash") = 32))
);



CREATE TABLE "deliveries" (
    "event_id" bigint NOT NULL,
    "receiver_id" "text" NOT NULL,
    "next_attempt" timestamp with time zone DEFAULT "now"() NOT NULL,
    "lease_token" "uuid",
    "lease_expires_at" timestamp with time zone,
    CONSTRAINT "deliveries_check" CHECK ((("lease_token" IS NULL) = ("lease_expires_at" IS NULL)))
);



CREATE TABLE "delivery_attempts" (
    "delivery_id" bigint NOT NULL,
    "number" integer NOT NULL,
    "finished_at" timestamp with time zone NOT NULL,
    "duration_ms" bigint NOT NULL,
    "outcome" "text" NOT NULL,
    "error" "text" DEFAULT ''::"text" NOT NULL,
    "next_attempt" timestamp with time zone,
    CONSTRAINT "delivery_attempts_duration_ms_check" CHECK (("duration_ms" >= 0)),
    CONSTRAINT "delivery_attempts_number_check" CHECK (("number" > 0)),
    CONSTRAINT "delivery_attempts_outcome_check" CHECK (("outcome" = ANY (ARRAY['delivered'::"text", 'retrying'::"text", 'exhausted'::"text"])))
);



CREATE TABLE "group_members" (
    "group_id" "text" NOT NULL,
    "user_id" bigint NOT NULL,
    "role" "text" NOT NULL,
    CONSTRAINT "group_members_role_check" CHECK (("role" = ANY (ARRAY['viewer'::"text", 'member'::"text", 'manager'::"text"])))
);



CREATE TABLE "group_report_limits" (
    "id" "text" NOT NULL,
    "started_at" timestamp with time zone NOT NULL,
    "used" integer NOT NULL
);



CREATE TABLE "groups" (
    "id" "text" DEFAULT ("gen_random_uuid"())::"text" NOT NULL,
    "name" "text" NOT NULL,
    "slug" "text" NOT NULL,
    "config_key" "text",
    "config_digest" "bytea",
    "config_revision" bigint,
    "status_key" "uuid" DEFAULT "gen_random_uuid"() NOT NULL,
    CONSTRAINT "groups_check" CHECK ((("config_key" IS NULL) = ("config_digest" IS NULL))),
    CONSTRAINT "groups_check1" CHECK ((("config_revision" IS NULL) OR (("config_revision" > 0) AND ("config_key" IS NOT NULL)))),
    CONSTRAINT "groups_name_check" CHECK ((("length"(TRIM(BOTH FROM "name")) >= 1) AND ("length"(TRIM(BOTH FROM "name")) <= 128))),
    CONSTRAINT "groups_slug_format" CHECK ((("length"("slug") >= 1) AND ("length"("slug") <= 32) AND (("slug" COLLATE "C") ~ '^[a-z0-9]([a-z0-9-]*[a-z0-9])?$'::"text")))
);



CREATE TABLE "history_cursors" (
    "category" "text" NOT NULL,
    "last_signal" "uuid"
);



CREATE TABLE "identity_links" (
    "issuer" "text" NOT NULL,
    "subject" "text" NOT NULL,
    "username" "text" NOT NULL
);



CREATE TABLE "local_credentials" (
    "username" "text" NOT NULL,
    "password_hash" "text" NOT NULL
);



CREATE TABLE "local_users" (
    "id" bigint NOT NULL,
    "username" "text" NOT NULL,
    "enabled" boolean DEFAULT true NOT NULL,
    "is_admin" boolean DEFAULT false NOT NULL,
    "email" "text" DEFAULT ''::"text" NOT NULL,
    "display_name" "text" DEFAULT ''::"text" NOT NULL,
    "display_name_override" "text" DEFAULT ''::"text" NOT NULL,
    CONSTRAINT "local_users_check" CHECK ((("id" <> 1) OR ("enabled" AND "is_admin")))
);



ALTER TABLE "local_users" ALTER COLUMN "id" ADD GENERATED BY DEFAULT AS IDENTITY (
    SEQUENCE NAME "local_users_id_seq"
    START WITH 2
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);



CREATE TABLE "maintenance_status" (
    "singleton" boolean DEFAULT true NOT NULL,
    "state" "text" DEFAULT 'scheduled'::"text" NOT NULL,
    "next_run" timestamp with time zone DEFAULT ("now"() + '24:00:00'::interval) NOT NULL,
    "started_at" timestamp with time zone,
    "finished_at" timestamp with time zone,
    "deleted_events" bigint DEFAULT 0 NOT NULL,
    "deleted_sessions" bigint DEFAULT 0 NOT NULL,
    "deleted_deliveries" bigint DEFAULT 0 NOT NULL,
    "requested" boolean DEFAULT false NOT NULL,
    "ping_cursor" "text" DEFAULT ''::"text" NOT NULL,
    "history_floor" timestamp with time zone,
    "pruned_ping_events" bigint DEFAULT 0 NOT NULL,
    "next_ping_run" timestamp with time zone,
    "ping_delay_seconds" integer DEFAULT 60 NOT NULL,
    "pending_general" integer DEFAULT 0 NOT NULL,
    "pending_pings" boolean DEFAULT false NOT NULL,
    "last_successful_cleanup" timestamp with time zone,
    "ping_capacity" integer DEFAULT 0 NOT NULL,
    "ping_age_signal" "uuid",
    "ping_age_slot" bigint,
    "ping_revision" integer,
    CONSTRAINT "maintenance_status_ping_capacity_check" CHECK (("ping_capacity" >= 0)),
    CONSTRAINT "maintenance_status_ping_delay_seconds_check" CHECK ((("ping_delay_seconds" >= 1) AND ("ping_delay_seconds" <= 60))),
    CONSTRAINT "maintenance_status_ping_revision_check" CHECK (("ping_revision" >= 0)),
    CONSTRAINT "maintenance_status_singleton_check" CHECK ("singleton")
);



CREATE TABLE "notification_deliveries" (
    "id" bigint NOT NULL,
    "event_id" bigint NOT NULL,
    "receiver_id" "text" NOT NULL,
    "receiver_name" "text" NOT NULL,
    "receiver_group_id" "text",
    "receiver_kind" "text" NOT NULL,
    "queued_at" timestamp with time zone DEFAULT "clock_timestamp"() NOT NULL,
    "updated_at" timestamp with time zone DEFAULT "clock_timestamp"() NOT NULL,
    "status" "text" DEFAULT 'pending'::"text" NOT NULL,
    "finished_at" timestamp with time zone,
    "attempts" integer DEFAULT 0 NOT NULL,
    "budget_used" integer DEFAULT 0 NOT NULL,
    "last_error" "text" DEFAULT ''::"text" NOT NULL,
    "signal_id" "uuid" NOT NULL,
    CONSTRAINT "notification_deliveries_attempts_check" CHECK (("attempts" >= 0)),
    CONSTRAINT "notification_deliveries_budget_used_check" CHECK (("budget_used" >= 0)),
    CONSTRAINT "notification_deliveries_check" CHECK ((("finished_at" IS NULL) = ("status" = ANY (ARRAY['pending'::"text", 'retrying'::"text"])))),
    CONSTRAINT "notification_deliveries_receiver_kind_check" CHECK (("receiver_kind" = ANY (ARRAY['webhook'::"text", 'email'::"text"]))),
    CONSTRAINT "notification_deliveries_status_check" CHECK (("status" = ANY (ARRAY['pending'::"text", 'retrying'::"text", 'delivered'::"text", 'exhausted'::"text", 'cancelled'::"text"])))
);



ALTER TABLE "notification_deliveries" ALTER COLUMN "id" ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME "notification_deliveries_id_seq"
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);



CREATE TABLE "pending_identities" (
    "issuer" "text" NOT NULL,
    "subject" "text" NOT NULL
);



CREATE TABLE "signal_events" (
    "id" bigint NOT NULL,
    "signal_id" "uuid" NOT NULL,
    "kind" "text" NOT NULL,
    "occurred_at" timestamp with time zone NOT NULL,
    "reason" "text" DEFAULT ''::"text" NOT NULL,
    "outage_start" timestamp with time zone,
    "schedule_every_ns" bigint,
    "schedule_grace_ns" bigint,
    "schedule_cron" "text",
    "schedule_timezone" "text",
    "last_ping_at" timestamp with time zone,
    "next_expected_at" timestamp with time zone,
    "failure_message" "text" DEFAULT ''::"text" NOT NULL,
    "execution_summary" "text" DEFAULT ''::"text" NOT NULL,
    CONSTRAINT "signal_events_check" CHECK ((("octet_length"("failure_message") <= 2048) AND (("failure_message" = ''::"text") OR ("kind" = ANY (ARRAY['failure'::"text", 'missing'::"text"]))))),
    CONSTRAINT "signal_events_check1" CHECK ((("octet_length"("execution_summary") <= 2048) AND (("execution_summary" = ''::"text") OR ("kind" = ANY (ARRAY['ping'::"text", 'restored'::"text"]))))),
    CONSTRAINT "signal_events_kind_check" CHECK (("kind" = ANY (ARRAY['ping'::"text", 'missing'::"text", 'restored'::"text", 'started'::"text", 'failure'::"text", 'paused'::"text", 'resumed'::"text", 'runtime_warning'::"text", 'runtime_degraded'::"text", 'runtime_recovered'::"text", 'runtime_baseline_reset'::"text", 'metric_failed'::"text", 'metric_recovered'::"text"])))
);



CREATE TABLE "signal_pauses" (
    "id" bigint NOT NULL,
    "signal_id" "uuid" NOT NULL,
    "started_at" timestamp with time zone NOT NULL,
    "ended_at" timestamp with time zone,
    CONSTRAINT "signal_pauses_check" CHECK ((("ended_at" IS NULL) OR ("ended_at" >= "started_at")))
);



CREATE TABLE "signal_runs" (
    "id" bigint NOT NULL,
    "signal_id" "uuid" NOT NULL,
    "run_id" "uuid",
    "started_at" timestamp with time zone,
    "finished_at" timestamp with time zone,
    "deadline" timestamp with time zone,
    "exit_code" integer,
    "outcome" "text" NOT NULL,
    "failure_message" "text" DEFAULT ''::"text" NOT NULL,
    "warning_deadline" timestamp with time zone,
    "warned_at" timestamp with time zone,
    "heartbeat_timeout_ns" bigint DEFAULT 0 NOT NULL,
    "progress_timeout_ns" bigint DEFAULT 0 NOT NULL,
    "heartbeat_deadline" timestamp with time zone,
    "progress_deadline" timestamp with time zone,
    "last_heartbeat_at" timestamp with time zone,
    "last_progress_at" timestamp with time zone,
    "progress_message" "text" DEFAULT ''::"text" NOT NULL,
    "timeout_reason" "text" DEFAULT ''::"text" NOT NULL,
    "execution_summary" "text" DEFAULT ''::"text" NOT NULL,
    "runtime_baseline_ns" bigint,
    "runtime_anomaly" boolean DEFAULT false NOT NULL,
    CONSTRAINT "signal_runs_check" CHECK ((("finished_at" IS NULL) = ("outcome" = 'running'::"text"))),
    CONSTRAINT "signal_runs_check1" CHECK ((("started_at" IS NOT NULL) OR ("finished_at" IS NOT NULL))),
    CONSTRAINT "signal_runs_check2" CHECK ((("finished_at" IS NULL) OR ("started_at" IS NULL) OR ("finished_at" >= "started_at"))),
    CONSTRAINT "signal_runs_check3" CHECK ((("deadline" IS NULL) OR ("started_at" IS NOT NULL))),
    CONSTRAINT "signal_runs_check4" CHECK ((("outcome" <> 'timed_out'::"text") OR ("deadline" IS NOT NULL))),
    CONSTRAINT "signal_runs_check5" CHECK ((("octet_length"("failure_message") <= 2048) AND (("failure_message" = ''::"text") OR ("outcome" = 'failed'::"text")))),
    CONSTRAINT "signal_runs_check6" CHECK ((("octet_length"("execution_summary") <= 2048) AND (("execution_summary" = ''::"text") OR ("outcome" = 'success'::"text")))),
    CONSTRAINT "signal_runs_exit_code_check" CHECK ((("exit_code" >= 0) AND ("exit_code" <= 255))),
    CONSTRAINT "signal_runs_heartbeat_timeout_ns_check" CHECK (("heartbeat_timeout_ns" >= 0)),
    CONSTRAINT "signal_runs_outcome_check" CHECK (("outcome" = ANY (ARRAY['running'::"text", 'success'::"text", 'failed'::"text", 'timed_out'::"text", 'stalled'::"text"]))),
    CONSTRAINT "signal_runs_progress_message_check" CHECK (("octet_length"("progress_message") <= 2048)),
    CONSTRAINT "signal_runs_progress_timeout_ns_check" CHECK (("progress_timeout_ns" >= 0)),
    CONSTRAINT "signal_runs_runtime_baseline_check" CHECK (((("runtime_baseline_ns" IS NULL) OR (("outcome" = 'success'::"text") AND ("started_at" IS NOT NULL))) AND ((NOT "runtime_anomaly") OR ("runtime_baseline_ns" IS NOT NULL)))),
    CONSTRAINT "signal_runs_runtime_baseline_ns_check" CHECK (("runtime_baseline_ns" >= 0))
);



CREATE TABLE "signal_state" (
    "id" "uuid" NOT NULL,
    "schedule_every_ns" bigint NOT NULL,
    "schedule_grace_ns" bigint NOT NULL,
    "armed_at" timestamp with time zone,
    "cron_due" timestamp with time zone,
    "last_ping" timestamp with time zone,
    "schedule_anchor" timestamp with time zone,
    "alerting" boolean DEFAULT false NOT NULL,
    "history_since" timestamp with time zone,
    "missing_since" timestamp with time zone,
    "last_failure_at" timestamp with time zone,
    "failure_reason" "text" DEFAULT ''::"text" NOT NULL,
    "pause_mode" "text" DEFAULT ''::"text" NOT NULL,
    "paused_at" timestamp with time zone,
    "pause_until" timestamp with time zone,
    "schedule_deadline" timestamp with time zone GENERATED ALWAYS AS (((
CASE
    WHEN ("schedule_every_ns" = 0) THEN ("cron_due" AT TIME ZONE 'UTC'::"text")
    ELSE ((COALESCE("schedule_anchor", "last_ping", "armed_at") AT TIME ZONE 'UTC'::"text") + ((("schedule_every_ns")::double precision / (1000)::double precision) * '00:00:00.000001'::interval))
END + ((("schedule_grace_ns")::double precision / (1000)::double precision) * '00:00:00.000001'::interval)) AT TIME ZONE 'UTC'::"text")) STORED,
    "next_check_at" timestamp with time zone,
    "ping_sequence" bigint DEFAULT 0 NOT NULL,
    CONSTRAINT "signal_state_check" CHECK (((NOT "alerting") OR ("last_ping" IS NOT NULL) OR ("armed_at" IS NOT NULL))),
    CONSTRAINT "signal_state_check1" CHECK (((("pause_mode" = ''::"text") = ("paused_at" IS NULL)) AND (("pause_mode" = 'timed'::"text") = ("pause_until" IS NOT NULL)) AND (("pause_until" IS NULL) OR ("pause_until" > "paused_at")))),
    CONSTRAINT "signal_state_check_eligibility" CHECK ((("next_check_at" IS NOT NULL) = ((NOT "alerting") AND ("pause_mode" = ''::"text") AND ("schedule_deadline" IS NOT NULL)))),
    CONSTRAINT "signal_state_check_not_late" CHECK (("next_check_at" <= "schedule_deadline")),
    CONSTRAINT "signal_state_pause_mode_check" CHECK (("pause_mode" = ANY (ARRAY[''::"text", 'manual'::"text", 'ping'::"text", 'timed'::"text"]))),
    CONSTRAINT "signal_state_schedule_every_ns_check" CHECK (("schedule_every_ns" >= 0)),
    CONSTRAINT "signal_state_schedule_grace_ns_check" CHECK (("schedule_grace_ns" >= 0))
)
WITH ("fillfactor"='70');



CREATE TABLE "status_publications" (
    "signal_id" "uuid" NOT NULL,
    "group_id" "text" NOT NULL,
    "public_key" "uuid" DEFAULT "gen_random_uuid"() NOT NULL,
    "label" "text" NOT NULL,
    "listed" boolean NOT NULL,
    CONSTRAINT "status_publications_label_check" CHECK ((("char_length"("label") >= 1) AND ("char_length"("label") <= 48)))
);



CREATE VIEW "published_availability" WITH ("security_barrier"='true') AS
 SELECT "p"."public_key",
    (100.0 * ((1)::numeric - ("measured"."down" / NULLIF("measured"."covered", (0)::numeric)))) AS "percentage"
   FROM (((("status_publications" "p"
     JOIN "signal_state" "st" ON (("st"."id" = "p"."signal_id")))
     CROSS JOIN LATERAL ( SELECT GREATEST("st"."history_since", ("now"() - '720:00:00'::interval), ( SELECT "maintenance_status"."history_floor"
                   FROM "maintenance_status"
                  WHERE "maintenance_status"."singleton")) AS "since",
                CASE
                    WHEN ("st"."pause_mode" <> ''::"text") THEN NULL::timestamp with time zone
                    WHEN "st"."alerting" THEN "st"."missing_since"
                    ELSE LEAST("st"."schedule_deadline", ( SELECT "min"(LEAST("r"."deadline", "r"."heartbeat_deadline", "r"."progress_deadline")) AS "min"
                       FROM "signal_runs" "r"
                      WHERE (("r"."signal_id" = "p"."signal_id") AND ("r"."outcome" = 'running'::"text"))))
                END AS "outage") "bounds")
     CROSS JOIN LATERAL ( SELECT ("tstzmultirange"("tstzrange"(LEAST("bounds"."since", "now"()), "now"(), '[)'::"text")) - COALESCE(( SELECT "range_agg"("tstzrange"("a"."started_at", "a"."ended_at", '[)'::"text")) AS "range_agg"
                   FROM "signal_pauses" "a"
                  WHERE ("a"."signal_id" = "p"."signal_id")), '{}'::"tstzmultirange")) AS "coverage",
            (COALESCE(( SELECT "range_agg"("tstzrange"("e"."outage_start", "e"."occurred_at", '[)'::"text")) AS "range_agg"
                   FROM "signal_events" "e"
                  WHERE (("e"."signal_id" = "p"."signal_id") AND ("e"."kind" = ANY (ARRAY['restored'::"text", 'paused'::"text"])) AND ("e"."occurred_at" > "bounds"."since") AND ("e"."occurred_at" > "e"."outage_start"))), '{}'::"tstzmultirange") +
                CASE
                    WHEN ("bounds"."outage" < "now"()) THEN "tstzmultirange"("tstzrange"("bounds"."outage", "now"(), '[)'::"text"))
                    ELSE '{}'::"tstzmultirange"
                END) AS "outages") "spans")
     CROSS JOIN LATERAL ( SELECT ( SELECT "sum"(EXTRACT("epoch" FROM ("upper"("s"."s") - "lower"("s"."s")))) AS "sum"
                   FROM "unnest"("spans"."coverage") "s"("s")) AS "covered",
            COALESCE(( SELECT "sum"(EXTRACT("epoch" FROM ("upper"("s"."s") - "lower"("s"."s")))) AS "sum"
                   FROM "unnest"(("spans"."coverage" * "spans"."outages")) "s"("s")), (0)::numeric) AS "down") "measured")
  WHERE ("st"."history_since" IS NOT NULL);



CREATE VIEW "published_status" WITH ("security_barrier"='true') AS
 SELECT "p"."public_key",
    "p"."label",
        CASE
            WHEN "p"."listed" THEN "g"."status_key"
            ELSE NULL::"uuid"
        END AS "group_key",
        CASE
            WHEN ("st"."pause_mode" <> ''::"text") THEN 'paused'::"text"
            WHEN ("st"."alerting" OR ("st"."schedule_deadline" <= "now"()) OR (EXISTS ( SELECT 1
               FROM "signal_runs" "r"
              WHERE (("r"."signal_id" = "p"."signal_id") AND ("r"."outcome" = 'running'::"text") AND (LEAST("r"."deadline", "r"."heartbeat_deadline", "r"."progress_deadline") <= "now"()))))) THEN 'missing'::"text"
            WHEN ("st"."schedule_deadline" IS NULL) THEN 'waiting'::"text"
            ELSE 'active'::"text"
        END AS "state"
   FROM (("status_publications" "p"
     JOIN "groups" "g" ON (("g"."id" = "p"."group_id")))
     JOIN "signal_state" "st" ON (("st"."id" = "p"."signal_id")));



CREATE TABLE "receiver_key" (
    "singleton" boolean NOT NULL,
    "verifier" "bytea" NOT NULL,
    CONSTRAINT "receiver_key_singleton_check" CHECK ("singleton")
);



CREATE TABLE "receiver_secret_refs" (
    "receiver_id" "text" NOT NULL,
    "secret_id" "text" NOT NULL
);



CREATE TABLE "receivers" (
    "id" "text" NOT NULL,
    "kind" "text" NOT NULL,
    "group_id" "text",
    "name" "text" NOT NULL,
    "description" "text" DEFAULT ''::"text" NOT NULL,
    "encrypted_settings" "bytea" NOT NULL,
    "icon" "text" DEFAULT ''::"text" NOT NULL,
    "skip_missing" boolean DEFAULT false NOT NULL,
    "skip_restored" boolean DEFAULT false NOT NULL,
    "icon_content" "bytea",
    "icon_content_type" "text",
    "slug" "text" NOT NULL,
    "config_key" "text",
    "config_digest" "bytea",
    "config_revision" bigint,
    CONSTRAINT "receiver_icon_content" CHECK (((("icon" <> 'custom'::"text") AND ("icon_content" IS NULL) AND ("icon_content_type" IS NULL)) OR (("icon" = 'custom'::"text") AND ("icon_content" IS NOT NULL) AND ("icon_content_type" IS NOT NULL) AND ("icon_content_type" = ANY (ARRAY['image/svg+xml'::"text", 'image/png'::"text"])) AND (("octet_length"("icon_content") >= 1) AND ("octet_length"("icon_content") <= 262144))))),
    CONSTRAINT "receiver_notification_events" CHECK ((NOT ("skip_missing" AND "skip_restored"))),
    CONSTRAINT "receivers_check" CHECK ((("config_key" IS NULL) = ("config_digest" IS NULL))),
    CONSTRAINT "receivers_check1" CHECK ((("config_revision" IS NULL) OR (("config_revision" > 0) AND ("config_key" IS NOT NULL)))),
    CONSTRAINT "receivers_description_check" CHECK (("length"("description") <= 512)),
    CONSTRAINT "receivers_icon_check" CHECK (("length"("icon") <= 64)),
    CONSTRAINT "receivers_kind_check" CHECK (("kind" = ANY (ARRAY['webhook'::"text", 'email'::"text"]))),
    CONSTRAINT "receivers_name_check" CHECK ((("length"(TRIM(BOTH FROM "name")) >= 1) AND ("length"(TRIM(BOTH FROM "name")) <= 128))),
    CONSTRAINT "receivers_slug_format" CHECK ((("length"("slug") >= 1) AND ("length"("slug") <= 32) AND (("slug" COLLATE "C") ~ '^[a-z0-9]([a-z0-9-]*[a-z0-9])?$'::"text") AND ("slug" <> ALL (ARRAY['new'::"text", 'configure'::"text", 'preview'::"text", 'move'::"text", 'delete'::"text"]))))
);



CREATE TABLE "revoked_identities" (
    "issuer" "text" NOT NULL,
    "subject" "text" NOT NULL
);



CREATE TABLE "secrets" (
    "id" "text" DEFAULT ("gen_random_uuid"())::"text" NOT NULL,
    "group_id" "text",
    "name" "text" NOT NULL,
    "source" "text" NOT NULL,
    "encrypted_value" "bytea" NOT NULL,
    "created_at" timestamp with time zone DEFAULT "now"() NOT NULL,
    "updated_at" timestamp with time zone DEFAULT "now"() NOT NULL,
    "config_key" "text",
    "config_digest" "bytea",
    "config_revision" bigint,
    CONSTRAINT "secrets_check" CHECK ((("config_key" IS NULL) = ("config_digest" IS NULL))),
    CONSTRAINT "secrets_check1" CHECK ((("config_revision" IS NULL) OR (("config_revision" > 0) AND ("config_key" IS NOT NULL)))),
    CONSTRAINT "secrets_name_check" CHECK (("name" ~ '^[a-z0-9_-]{1,64}$'::"text")),
    CONSTRAINT "secrets_source_check" CHECK (("source" = ANY (ARRAY['encrypted'::"text", 'env'::"text", 'file'::"text"])))
);



CREATE TABLE "session_links" (
    "token_hash" "text" NOT NULL,
    "issuer" "text" NOT NULL,
    "subject" "text" NOT NULL
);



CREATE TABLE "sessions" (
    "token_hash" "text" NOT NULL,
    "username" "text" NOT NULL,
    "is_local" boolean NOT NULL,
    "expires_at" bigint NOT NULL
);



CREATE TABLE "signal_pings" (
    "signal_id" "uuid" NOT NULL,
    "slot" bigint NOT NULL,
    "sequence" bigint NOT NULL,
    "timestamps" timestamp with time zone[] NOT NULL,
    "event_ids" bigint[] NOT NULL,
    CONSTRAINT "signal_pings_check" CHECK (("cardinality"("event_ids") = "cardinality"("timestamps"))),
    CONSTRAINT "signal_pings_sequence_check" CHECK (("sequence" > 0)),
    CONSTRAINT "signal_pings_slot_check" CHECK (("slot" >= 0)),
    CONSTRAINT "signal_pings_timestamps_check" CHECK ((("cardinality"("timestamps") >= 1) AND ("cardinality"("timestamps") <= 16)))
)
WITH ("fillfactor"='75');



CREATE VIEW "signal_activity" AS
 SELECT "signal_events"."signal_id",
    "signal_events"."id",
    "signal_events"."occurred_at",
    "signal_events"."kind",
    "signal_events"."reason",
    "signal_events"."failure_message",
    "signal_events"."execution_summary",
    "signal_events"."outage_start"
   FROM "signal_events"
UNION ALL
 SELECT "p"."signal_id",
    "item"."id",
    "item"."at" AS "occurred_at",
    'ping'::"text" AS "kind",
    ''::"text" AS "reason",
    ''::"text" AS "failure_message",
    ''::"text" AS "execution_summary",
    NULL::timestamp with time zone AS "outage_start"
   FROM ("signal_pings" "p"
     CROSS JOIN LATERAL UNNEST("p"."event_ids", "p"."timestamps") "item"("id", "at"));



CREATE TABLE "signal_degradation" (
    "signal_id" "uuid" NOT NULL,
    "streak" integer NOT NULL,
    "active" boolean NOT NULL,
    "reference_baseline_ns" bigint NOT NULL,
    CONSTRAINT "signal_degradation_reference_baseline_ns_check" CHECK (("reference_baseline_ns" >= 0)),
    CONSTRAINT "signal_degradation_streak_check" CHECK ((("streak" >= 1) AND ("streak" <= 30)))
);



ALTER TABLE "signal_events" ALTER COLUMN "id" ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME "signal_events_id_seq"
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);



CREATE TABLE "signal_metric_history" (
    "signal_id" "uuid" NOT NULL,
    "name" "text" NOT NULL,
    "slot" integer NOT NULL,
    "sequence" bigint NOT NULL,
    "timestamps" timestamp with time zone[] NOT NULL,
    "samples" double precision[] NOT NULL,
    CONSTRAINT "signal_metric_history_check" CHECK (("cardinality"("samples") = "cardinality"("timestamps"))),
    CONSTRAINT "signal_metric_history_slot_check" CHECK (("slot" >= 0)),
    CONSTRAINT "signal_metric_history_timestamps_check" CHECK ((("cardinality"("timestamps") >= 1) AND ("cardinality"("timestamps") <= 16)))
);



CREATE TABLE "signal_metric_state" (
    "signal_id" "uuid" NOT NULL,
    "name" "text" NOT NULL,
    "sequence" bigint NOT NULL,
    "streaks" integer[] NOT NULL,
    CONSTRAINT "signal_metric_state_sequence_check" CHECK (("sequence" > 0))
);



ALTER TABLE "signal_pauses" ALTER COLUMN "id" ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME "signal_pauses_id_seq"
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);



CREATE TABLE "signal_receivers" (
    "signal_id" "uuid" NOT NULL,
    "receiver_id" "text" NOT NULL,
    "enabled" boolean DEFAULT true NOT NULL
);



CREATE TABLE "signal_report_limits" (
    "id" "uuid" NOT NULL,
    "started_at" timestamp with time zone NOT NULL,
    "used" integer NOT NULL
);



ALTER TABLE "signal_runs" ALTER COLUMN "id" ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME "signal_runs_id_seq"
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);



CREATE TABLE "signals" (
    "id" "uuid" DEFAULT "gen_random_uuid"() NOT NULL,
    "group_id" "text" NOT NULL,
    "title" "text" NOT NULL,
    "expected_every_ns" bigint NOT NULL,
    "cron" "text" DEFAULT ''::"text" NOT NULL,
    "timezone" "text" DEFAULT ''::"text" NOT NULL,
    "ping_token_hash" "bytea",
    "grace_period_ns" bigint DEFAULT 0 NOT NULL,
    "ping_alias" "text",
    "description" "text" DEFAULT ''::"text" NOT NULL,
    "labels" "jsonb" DEFAULT '{}'::"jsonb" NOT NULL,
    "slug" "text" NOT NULL,
    "max_runtime_ns" bigint DEFAULT 0 NOT NULL,
    "failure_messages" boolean DEFAULT false NOT NULL,
    "runtime_warning_ns" bigint DEFAULT 0 NOT NULL,
    "heartbeat_timeout_ns" bigint DEFAULT 0 NOT NULL,
    "progress_timeout_ns" bigint DEFAULT 0 NOT NULL,
    "success_summaries" boolean DEFAULT false NOT NULL,
    "config_key" "text",
    "config_digest" "bytea",
    "config_revision" bigint,
    "degradation_percent" integer DEFAULT 0 NOT NULL,
    "degradation_minimum_ns" bigint DEFAULT 0 NOT NULL,
    "degradation_consecutive" integer DEFAULT 0 NOT NULL,
    "runtime_baseline_reset_after" bigint DEFAULT 0 NOT NULL,
    "metrics" "jsonb" DEFAULT '[]'::"jsonb" NOT NULL,
    CONSTRAINT "signals_check" CHECK (((("cron" = ''::"text") AND ("expected_every_ns" > 0)) OR (("cron" <> ''::"text") AND ("timezone" <> ''::"text") AND ("expected_every_ns" = 0)))),
    CONSTRAINT "signals_check2" CHECK ((("config_key" IS NULL) = ("config_digest" IS NULL))),
    CONSTRAINT "signals_check3" CHECK ((("config_revision" IS NULL) OR (("config_revision" > 0) AND ("config_key" IS NOT NULL)))),
    CONSTRAINT "signals_degradation_consecutive_check" CHECK ((("degradation_consecutive" >= 0) AND ("degradation_consecutive" <= 30))),
    CONSTRAINT "signals_degradation_minimum_ns_check" CHECK (("degradation_minimum_ns" >= 0)),
    CONSTRAINT "signals_degradation_percent_check" CHECK ((("degradation_percent" >= 0) AND ("degradation_percent" <= 10000))),
    CONSTRAINT "signals_grace_period_ns_check" CHECK (("grace_period_ns" >= 0)),
    CONSTRAINT "signals_heartbeat_timeout_ns_check" CHECK (("heartbeat_timeout_ns" >= 0)),
    CONSTRAINT "signals_labels_object" CHECK (("jsonb_typeof"("labels") = 'object'::"text")),
    CONSTRAINT "signals_max_runtime_ns_check" CHECK (("max_runtime_ns" >= 0)),
    CONSTRAINT "signals_metrics_check" CHECK ((("jsonb_typeof"("metrics") = 'array'::"text") AND ("jsonb_array_length"("metrics") <= 10))),
    CONSTRAINT "signals_ping_alias_format" CHECK ((("ping_alias" IS NULL) OR (("length"("ping_alias") >= 1) AND ("length"("ping_alias") <= 32) AND ("ping_alias" ~ '^[a-z0-9]([a-z0-9-]*[a-z0-9])?$'::"text") AND ("ping_alias" !~ '[^a-z0-9-]'::"text")))),
    CONSTRAINT "signals_ping_token_hash_check" CHECK (("octet_length"("ping_token_hash") = 32)),
    CONSTRAINT "signals_progress_timeout_ns_check" CHECK (("progress_timeout_ns" >= 0)),
    CONSTRAINT "signals_runtime_baseline_reset_after_check" CHECK (("runtime_baseline_reset_after" >= 0)),
    CONSTRAINT "signals_runtime_warning_limit" CHECK ((("runtime_warning_ns" = 0) OR ("max_runtime_ns" = 0) OR ("runtime_warning_ns" < "max_runtime_ns"))),
    CONSTRAINT "signals_runtime_warning_ns_check" CHECK (("runtime_warning_ns" >= 0)),
    CONSTRAINT "signals_slug_format" CHECK ((("length"("slug") >= 1) AND ("length"("slug") <= 32) AND (("slug" COLLATE "C") ~ '^[a-z0-9]([a-z0-9-]*[a-z0-9])?$'::"text") AND ("slug" <> ALL (ARRAY['new'::"text", 'configure'::"text", 'preview'::"text", 'move'::"text", 'delete'::"text"])))),
    CONSTRAINT "signals_title_check" CHECK ((("length"(TRIM(BOTH FROM "title")) >= 1) AND ("length"(TRIM(BOTH FROM "title")) <= 256)))
);



CREATE TABLE "storage_samples" (
    "sampled_at" timestamp with time zone NOT NULL,
    "bytes" bigint NOT NULL
);



CREATE TABLE "user_themes" (
    "username" "text" NOT NULL,
    "theme" "text" NOT NULL
);




































INSERT INTO "maintenance_status" VALUES (true, 'scheduled', '2000-01-01 00:00:00+00', NULL, NULL, 0, 0, 0, false, '', NULL, 0, NULL, 60, 0, false, NULL, 0, NULL, NULL, NULL);








































































SELECT pg_catalog.setval('"local_users_id_seq"', 2, false);



SELECT pg_catalog.setval('"notification_deliveries_id_seq"', 1, false);



SELECT pg_catalog.setval('"signal_events_id_seq"', 1, false);



SELECT pg_catalog.setval('"signal_pauses_id_seq"', 1, false);



SELECT pg_catalog.setval('"signal_runs_id_seq"', 1, false);



ALTER TABLE ONLY "api_token_groups"
    ADD CONSTRAINT "api_token_groups_pkey" PRIMARY KEY ("token_id", "group_id");



ALTER TABLE ONLY "api_tokens"
    ADD CONSTRAINT "api_tokens_pkey" PRIMARY KEY ("id");



ALTER TABLE ONLY "api_tokens"
    ADD CONSTRAINT "api_tokens_token_hash_key" UNIQUE ("token_hash");



ALTER TABLE ONLY "deliveries"
    ADD CONSTRAINT "deliveries_pkey" PRIMARY KEY ("event_id", "receiver_id");



ALTER TABLE ONLY "delivery_attempts"
    ADD CONSTRAINT "delivery_attempts_pkey" PRIMARY KEY ("delivery_id", "number");



ALTER TABLE ONLY "group_members"
    ADD CONSTRAINT "group_members_pkey" PRIMARY KEY ("group_id", "user_id");



ALTER TABLE ONLY "group_report_limits"
    ADD CONSTRAINT "group_report_limits_pkey" PRIMARY KEY ("id");



ALTER TABLE ONLY "groups"
    ADD CONSTRAINT "groups_name_key" UNIQUE ("name");



ALTER TABLE ONLY "groups"
    ADD CONSTRAINT "groups_pkey" PRIMARY KEY ("id");



ALTER TABLE ONLY "groups"
    ADD CONSTRAINT "groups_slug_unique" UNIQUE ("slug");



ALTER TABLE ONLY "groups"
    ADD CONSTRAINT "groups_status_key_key" UNIQUE ("status_key");



ALTER TABLE ONLY "history_cursors"
    ADD CONSTRAINT "history_cursors_pkey" PRIMARY KEY ("category");



ALTER TABLE ONLY "identity_links"
    ADD CONSTRAINT "identity_links_pkey" PRIMARY KEY ("issuer", "subject");



ALTER TABLE ONLY "local_credentials"
    ADD CONSTRAINT "local_credentials_pkey" PRIMARY KEY ("username");



ALTER TABLE ONLY "local_users"
    ADD CONSTRAINT "local_users_pkey" PRIMARY KEY ("id");



ALTER TABLE ONLY "local_users"
    ADD CONSTRAINT "local_users_username_key" UNIQUE ("username");



ALTER TABLE ONLY "maintenance_status"
    ADD CONSTRAINT "maintenance_status_pkey" PRIMARY KEY ("singleton");



ALTER TABLE ONLY "notification_deliveries"
    ADD CONSTRAINT "notification_deliveries_event_id_receiver_id_key" UNIQUE ("event_id", "receiver_id");



ALTER TABLE ONLY "notification_deliveries"
    ADD CONSTRAINT "notification_deliveries_pkey" PRIMARY KEY ("id");



ALTER TABLE ONLY "pending_identities"
    ADD CONSTRAINT "pending_identities_pkey" PRIMARY KEY ("issuer", "subject");



ALTER TABLE ONLY "receiver_key"
    ADD CONSTRAINT "receiver_key_pkey" PRIMARY KEY ("singleton");



ALTER TABLE ONLY "receiver_secret_refs"
    ADD CONSTRAINT "receiver_secret_refs_pkey" PRIMARY KEY ("receiver_id", "secret_id");



ALTER TABLE ONLY "receivers"
    ADD CONSTRAINT "receivers_pkey" PRIMARY KEY ("id");



ALTER TABLE ONLY "revoked_identities"
    ADD CONSTRAINT "revoked_identities_pkey" PRIMARY KEY ("issuer", "subject");



ALTER TABLE ONLY "secrets"
    ADD CONSTRAINT "secrets_group_id_name_key" UNIQUE NULLS NOT DISTINCT ("group_id", "name");



ALTER TABLE ONLY "secrets"
    ADD CONSTRAINT "secrets_pkey" PRIMARY KEY ("id");



ALTER TABLE ONLY "session_links"
    ADD CONSTRAINT "session_links_pkey" PRIMARY KEY ("token_hash");



ALTER TABLE ONLY "sessions"
    ADD CONSTRAINT "sessions_pkey" PRIMARY KEY ("token_hash");



ALTER TABLE ONLY "signal_degradation"
    ADD CONSTRAINT "signal_degradation_pkey" PRIMARY KEY ("signal_id");



ALTER TABLE ONLY "signal_events"
    ADD CONSTRAINT "signal_events_pkey" PRIMARY KEY ("id");



ALTER TABLE ONLY "signal_metric_history"
    ADD CONSTRAINT "signal_metric_history_pkey" PRIMARY KEY ("signal_id", "name", "slot");



ALTER TABLE ONLY "signal_metric_state"
    ADD CONSTRAINT "signal_metric_state_pkey" PRIMARY KEY ("signal_id", "name");



ALTER TABLE ONLY "signal_pauses"
    ADD CONSTRAINT "signal_pauses_pkey" PRIMARY KEY ("id");



ALTER TABLE ONLY "signal_pings"
    ADD CONSTRAINT "signal_pings_pkey" PRIMARY KEY ("signal_id", "slot");



ALTER TABLE ONLY "signal_receivers"
    ADD CONSTRAINT "signal_receivers_pkey" PRIMARY KEY ("signal_id", "receiver_id");



ALTER TABLE ONLY "signal_report_limits"
    ADD CONSTRAINT "signal_report_limits_pkey" PRIMARY KEY ("id");



ALTER TABLE ONLY "signal_runs"
    ADD CONSTRAINT "signal_runs_pkey" PRIMARY KEY ("id");



ALTER TABLE ONLY "signal_state"
    ADD CONSTRAINT "signal_state_pkey" PRIMARY KEY ("id");



ALTER TABLE ONLY "signals"
    ADD CONSTRAINT "signals_ping_alias_unique" UNIQUE ("ping_alias");



ALTER TABLE ONLY "signals"
    ADD CONSTRAINT "signals_ping_token_unique" UNIQUE ("ping_token_hash");



ALTER TABLE ONLY "signals"
    ADD CONSTRAINT "signals_pkey" PRIMARY KEY ("id");



ALTER TABLE ONLY "status_publications"
    ADD CONSTRAINT "status_publications_pkey" PRIMARY KEY ("signal_id");



ALTER TABLE ONLY "status_publications"
    ADD CONSTRAINT "status_publications_public_key_key" UNIQUE ("public_key");



ALTER TABLE ONLY "storage_samples"
    ADD CONSTRAINT "storage_samples_pkey" PRIMARY KEY ("sampled_at");



ALTER TABLE ONLY "user_themes"
    ADD CONSTRAINT "user_themes_pkey" PRIMARY KEY ("username");



CREATE INDEX "api_tokens_group_id_idx" ON "api_tokens" USING "btree" ("group_id");



CREATE INDEX "api_tokens_user_id_idx" ON "api_tokens" USING "btree" ("user_id");



CREATE INDEX "deliveries_receiver_event" ON "deliveries" USING "btree" ("receiver_id", "event_id");



CREATE INDEX "deliveries_receiver_lease" ON "deliveries" USING "btree" ("receiver_id", "lease_expires_at") WHERE ("lease_expires_at" IS NOT NULL);



CREATE INDEX "group_members_user_id_idx" ON "group_members" USING "btree" ("user_id");



CREATE UNIQUE INDEX "groups_config_key_unique" ON "groups" USING "btree" ("config_key");



CREATE INDEX "notification_deliveries_activity" ON "notification_deliveries" USING "btree" ("updated_at" DESC, "id" DESC);



CREATE INDEX "notification_deliveries_finished" ON "notification_deliveries" USING "btree" ("signal_id", "finished_at" DESC, "id" DESC) WHERE ("finished_at" IS NOT NULL);



CREATE INDEX "notification_deliveries_retention" ON "notification_deliveries" USING "btree" ("finished_at") WHERE ("finished_at" IS NOT NULL);



CREATE INDEX "receiver_secret_refs_secret_id_idx" ON "receiver_secret_refs" USING "btree" ("secret_id");



CREATE UNIQUE INDEX "receivers_config_key_unique" ON "receivers" USING "btree" ("group_id", "config_key") NULLS NOT DISTINCT WHERE ("config_key" IS NOT NULL);



CREATE UNIQUE INDEX "receivers_global_slug_unique" ON "receivers" USING "btree" ("slug") WHERE ("group_id" IS NULL);



CREATE INDEX "receivers_group_id_idx" ON "receivers" USING "btree" ("group_id");



CREATE UNIQUE INDEX "receivers_group_slug_unique" ON "receivers" USING "btree" ("group_id", "slug") WHERE ("group_id" IS NOT NULL);



CREATE UNIQUE INDEX "secrets_config_key_unique" ON "secrets" USING "btree" ("group_id", "config_key") NULLS NOT DISTINCT WHERE ("config_key" IS NOT NULL);



CREATE INDEX "sessions_expires_at" ON "sessions" USING "btree" ("expires_at");



CREATE INDEX "signal_events_detailed_pings" ON "signal_events" USING "btree" ("signal_id", "occurred_at" DESC, "id" DESC) WHERE ("kind" = 'ping'::"text");



CREATE INDEX "signal_events_retention_brin" ON "signal_events" USING "brin" ("occurred_at") WITH ("pages_per_range"='32', "autosummarize"='on');



CREATE INDEX "signal_events_signal_id_occurred_at_idx" ON "signal_events" USING "btree" ("signal_id", "occurred_at" DESC);



CREATE INDEX "signal_events_transitions" ON "signal_events" USING "btree" ("signal_id", "occurred_at" DESC, "id" DESC) WHERE ("kind" <> 'ping'::"text");



CREATE INDEX "signal_pauses_closed" ON "signal_pauses" USING "btree" ("signal_id", "ended_at" DESC, "id" DESC) WHERE ("ended_at" IS NOT NULL);



CREATE INDEX "signal_pauses_history" ON "signal_pauses" USING "btree" ("signal_id", "started_at");



CREATE UNIQUE INDEX "signal_pauses_open" ON "signal_pauses" USING "btree" ("signal_id") WHERE ("ended_at" IS NULL);



CREATE INDEX "signal_pauses_retention" ON "signal_pauses" USING "btree" ("ended_at") WHERE ("ended_at" IS NOT NULL);



CREATE INDEX "signal_runs_active" ON "signal_runs" USING "btree" ("signal_id", "started_at") WHERE ("outcome" = 'running'::"text");



CREATE UNIQUE INDEX "signal_runs_correlated_unique" ON "signal_runs" USING "btree" ("signal_id", "run_id") WHERE ("run_id" IS NOT NULL);



CREATE INDEX "signal_runs_failure_deadline" ON "signal_runs" USING "btree" (LEAST("deadline", "heartbeat_deadline", "progress_deadline"), "signal_id") WHERE ("outcome" = 'running'::"text");



CREATE INDEX "signal_runs_finished" ON "signal_runs" USING "btree" ("signal_id", "finished_at" DESC, "id" DESC) WHERE ("finished_at" IS NOT NULL);



CREATE INDEX "signal_runs_implicit_latest" ON "signal_runs" USING "btree" ("signal_id", "id" DESC) WHERE ("run_id" IS NULL);



CREATE UNIQUE INDEX "signal_runs_implicit_running" ON "signal_runs" USING "btree" ("signal_id") WHERE (("run_id" IS NULL) AND ("outcome" = 'running'::"text"));



CREATE INDEX "signal_runs_retention" ON "signal_runs" USING "btree" ("finished_at") WHERE ("finished_at" IS NOT NULL);



CREATE INDEX "signal_runs_successful_runtime" ON "signal_runs" USING "btree" ("signal_id", "finished_at" DESC, "id" DESC) WHERE (("outcome" = 'success'::"text") AND ("started_at" IS NOT NULL) AND ("finished_at" IS NOT NULL));



CREATE INDEX "signal_runs_warning_deadline" ON "signal_runs" USING "btree" ("warning_deadline", "signal_id") WHERE (("outcome" = 'running'::"text") AND ("warned_at" IS NULL));



CREATE INDEX "signal_state_next_check" ON "signal_state" USING "btree" ("next_check_at", "id") WHERE ("next_check_at" IS NOT NULL);



CREATE INDEX "signal_state_pause_deadline" ON "signal_state" USING "btree" ("pause_until") WHERE ("pause_mode" = 'timed'::"text");



CREATE UNIQUE INDEX "signals_config_key_unique" ON "signals" USING "btree" ("group_id", "config_key");



CREATE INDEX "signals_group_id_idx" ON "signals" USING "btree" ("group_id");



CREATE UNIQUE INDEX "signals_group_slug_unique" ON "signals" USING "btree" ("group_id", "slug");



CREATE INDEX "status_publications_group" ON "status_publications" USING "btree" ("group_id") WHERE "listed";



CREATE TRIGGER "check_ping_revision" BEFORE UPDATE OF "ping_capacity" ON "maintenance_status" FOR EACH ROW WHEN ((("old"."ping_revision" IS NOT NULL) AND ("new"."ping_capacity" <> "old"."ping_capacity"))) EXECUTE FUNCTION "check_ping_revision"();



CREATE TRIGGER "delivery_queued" AFTER INSERT ON "deliveries" FOR EACH ROW EXECUTE FUNCTION "wake_echo_worker"('echo_delivery');



CREATE TRIGGER "delivery_removed" AFTER DELETE ON "deliveries" FOR EACH ROW EXECUTE FUNCTION "wake_echo_worker"('echo_delivery');



CREATE TRIGGER "delivery_rescheduled" AFTER UPDATE OF "next_attempt" ON "deliveries" FOR EACH ROW EXECUTE FUNCTION "wake_echo_worker"('echo_delivery');



CREATE TRIGGER "initialize_signal_history" BEFORE INSERT OR UPDATE ON "signal_state" FOR EACH ROW WHEN ((("new"."history_since" IS NULL) AND (("new"."last_ping" IS NOT NULL) OR ("new"."armed_at" IS NOT NULL)))) EXECUTE FUNCTION "initialize_signal_history"();



CREATE TRIGGER "link_identity" AFTER INSERT ON "identity_links" FOR EACH ROW EXECUTE FUNCTION "clear_identity_requests"();



CREATE TRIGGER "maintain_signal_check" BEFORE UPDATE ON "signal_state" FOR EACH ROW WHEN ((("new"."schedule_every_ns" = 0) OR ("new"."schedule_every_ns" <> "old"."schedule_every_ns") OR ("new"."schedule_grace_ns" <> "old"."schedule_grace_ns") OR "new"."alerting" OR ("new"."pause_mode" <> ''::"text") OR ("old"."next_check_at" IS NULL) OR ("new"."next_check_at" IS DISTINCT FROM "old"."next_check_at") OR ("old"."schedule_anchor" IS NOT NULL) OR ("new"."schedule_anchor" IS NOT NULL) OR ("old"."last_ping" IS NULL) OR ("new"."last_ping" IS NULL) OR ("new"."last_ping" < "old"."last_ping"))) EXECUTE FUNCTION "maintain_signal_check"();



CREATE TRIGGER "maintain_signal_check_insert" BEFORE INSERT ON "signal_state" FOR EACH ROW EXECUTE FUNCTION "maintain_signal_check"();



CREATE TRIGGER "notification_signal" BEFORE INSERT OR UPDATE OF "event_id" ON "notification_deliveries" FOR EACH ROW EXECUTE FUNCTION "set_notification_signal"();



CREATE TRIGGER "receiver_scope" BEFORE UPDATE ON "receivers" FOR EACH ROW EXECUTE FUNCTION "enforce_receiver_identity"();



CREATE TRIGGER "receiver_secret_scope" BEFORE INSERT OR UPDATE ON "receiver_secret_refs" FOR EACH ROW EXECUTE FUNCTION "enforce_receiver_secret_scope"();



CREATE TRIGGER "reconcile_signal_metrics" AFTER UPDATE OF "metrics" ON "signals" FOR EACH ROW WHEN (("old"."metrics" IS DISTINCT FROM "new"."metrics")) EXECUTE FUNCTION "reconcile_signal_metrics"();



CREATE TRIGGER "record_monitoring_start" BEFORE UPDATE ON "signal_state" FOR EACH ROW WHEN ((("old"."history_since" IS NULL) AND ("new"."history_since" IS NOT NULL))) EXECUTE FUNCTION "record_monitoring_start"();



CREATE TRIGGER "record_monitoring_start_insert" AFTER INSERT ON "signal_state" FOR EACH ROW WHEN (("new"."history_since" IS NOT NULL)) EXECUTE FUNCTION "record_monitoring_start"();



CREATE TRIGGER "record_notification_admission" AFTER INSERT ON "deliveries" FOR EACH ROW EXECUTE FUNCTION "record_notification_admission"();



CREATE TRIGGER "record_notification_cancellation" AFTER DELETE ON "deliveries" FOR EACH ROW EXECUTE FUNCTION "record_notification_cancellation"();



CREATE TRIGGER "revoke_moved_publication" AFTER UPDATE OF "group_id" ON "signals" FOR EACH ROW WHEN (("old"."group_id" IS DISTINCT FROM "new"."group_id")) EXECUTE FUNCTION "revoke_moved_publication"();



CREATE TRIGGER "run_schedule_changed" AFTER INSERT OR UPDATE ON "signal_runs" FOR EACH ROW EXECUTE FUNCTION "wake_echo_run_schedule"();



CREATE TRIGGER "signal_receiver_scope" BEFORE INSERT OR UPDATE ON "signal_receivers" FOR EACH ROW EXECUTE FUNCTION "enforce_receiver_scope"();



CREATE TRIGGER "signal_schedule_changed" AFTER UPDATE ON "signal_state" FOR EACH ROW WHEN ((("old"."next_check_at" IS DISTINCT FROM "new"."next_check_at") OR ("old"."pause_mode" IS DISTINCT FROM "new"."pause_mode") OR ("old"."pause_until" IS DISTINCT FROM "new"."pause_until"))) EXECUTE FUNCTION "wake_echo_signal_schedule"();



CREATE TRIGGER "signal_schedule_changed_insert" AFTER INSERT ON "signal_state" FOR EACH ROW WHEN ((("new"."next_check_at" IS NOT NULL) OR ("new"."pause_until" IS NOT NULL))) EXECUTE FUNCTION "wake_echo_signal_schedule"();



CREATE TRIGGER "signal_scope" BEFORE UPDATE ON "signals" FOR EACH ROW EXECUTE FUNCTION "enforce_signal_move"();



CREATE TRIGGER "signals_reset_degradation" AFTER UPDATE OF "degradation_percent", "degradation_minimum_ns", "degradation_consecutive" ON "signals" FOR EACH ROW WHEN ((("old"."degradation_percent" IS DISTINCT FROM "new"."degradation_percent") OR ("old"."degradation_minimum_ns" IS DISTINCT FROM "new"."degradation_minimum_ns") OR ("old"."degradation_consecutive" IS DISTINCT FROM "new"."degradation_consecutive"))) EXECUTE FUNCTION "reset_signal_degradation"();



CREATE TRIGGER "sync_signal_schedule_inputs" AFTER INSERT OR UPDATE OF "expected_every_ns", "grace_period_ns" ON "signals" FOR EACH ROW EXECUTE FUNCTION "sync_signal_schedule_inputs"();



ALTER TABLE ONLY "api_token_groups"
    ADD CONSTRAINT "api_token_groups_group_id_fkey" FOREIGN KEY ("group_id") REFERENCES "groups"("id") ON DELETE CASCADE;



ALTER TABLE ONLY "api_token_groups"
    ADD CONSTRAINT "api_token_groups_token_id_fkey" FOREIGN KEY ("token_id") REFERENCES "api_tokens"("id") ON DELETE CASCADE;



ALTER TABLE ONLY "api_tokens"
    ADD CONSTRAINT "api_tokens_created_by_fkey" FOREIGN KEY ("created_by") REFERENCES "local_users"("id") ON DELETE SET NULL;



ALTER TABLE ONLY "api_tokens"
    ADD CONSTRAINT "api_tokens_group_id_fkey" FOREIGN KEY ("group_id") REFERENCES "groups"("id") ON DELETE CASCADE;



ALTER TABLE ONLY "api_tokens"
    ADD CONSTRAINT "api_tokens_user_id_fkey" FOREIGN KEY ("user_id") REFERENCES "local_users"("id") ON DELETE CASCADE;



ALTER TABLE ONLY "deliveries"
    ADD CONSTRAINT "deliveries_event_id_fkey" FOREIGN KEY ("event_id") REFERENCES "signal_events"("id") ON DELETE CASCADE;



ALTER TABLE ONLY "deliveries"
    ADD CONSTRAINT "deliveries_receiver_id_fkey" FOREIGN KEY ("receiver_id") REFERENCES "receivers"("id") ON DELETE CASCADE;



ALTER TABLE ONLY "delivery_attempts"
    ADD CONSTRAINT "delivery_attempts_delivery_id_fkey" FOREIGN KEY ("delivery_id") REFERENCES "notification_deliveries"("id") ON DELETE CASCADE;



ALTER TABLE ONLY "group_members"
    ADD CONSTRAINT "group_members_group_id_fkey" FOREIGN KEY ("group_id") REFERENCES "groups"("id") ON DELETE CASCADE;



ALTER TABLE ONLY "group_members"
    ADD CONSTRAINT "group_members_user_id_fkey" FOREIGN KEY ("user_id") REFERENCES "local_users"("id") ON DELETE CASCADE;



ALTER TABLE ONLY "group_report_limits"
    ADD CONSTRAINT "group_report_limits_id_fkey" FOREIGN KEY ("id") REFERENCES "groups"("id") ON DELETE CASCADE;



ALTER TABLE ONLY "identity_links"
    ADD CONSTRAINT "identity_links_username_fkey" FOREIGN KEY ("username") REFERENCES "local_users"("username");



ALTER TABLE ONLY "local_credentials"
    ADD CONSTRAINT "local_credentials_username_fkey" FOREIGN KEY ("username") REFERENCES "local_users"("username") ON DELETE CASCADE;



ALTER TABLE ONLY "notification_deliveries"
    ADD CONSTRAINT "notification_deliveries_event_id_fkey" FOREIGN KEY ("event_id") REFERENCES "signal_events"("id") ON DELETE CASCADE;



ALTER TABLE ONLY "receiver_secret_refs"
    ADD CONSTRAINT "receiver_secret_refs_receiver_id_fkey" FOREIGN KEY ("receiver_id") REFERENCES "receivers"("id") ON DELETE CASCADE;



ALTER TABLE ONLY "receiver_secret_refs"
    ADD CONSTRAINT "receiver_secret_refs_secret_id_fkey" FOREIGN KEY ("secret_id") REFERENCES "secrets"("id") DEFERRABLE INITIALLY DEFERRED;



ALTER TABLE ONLY "receivers"
    ADD CONSTRAINT "receivers_group_id_fkey" FOREIGN KEY ("group_id") REFERENCES "groups"("id") ON DELETE CASCADE;



ALTER TABLE ONLY "secrets"
    ADD CONSTRAINT "secrets_group_id_fkey" FOREIGN KEY ("group_id") REFERENCES "groups"("id") ON DELETE CASCADE;



ALTER TABLE ONLY "session_links"
    ADD CONSTRAINT "session_links_issuer_subject_fkey" FOREIGN KEY ("issuer", "subject") REFERENCES "identity_links"("issuer", "subject") ON DELETE CASCADE;



ALTER TABLE ONLY "session_links"
    ADD CONSTRAINT "session_links_token_hash_fkey" FOREIGN KEY ("token_hash") REFERENCES "sessions"("token_hash") ON DELETE CASCADE;



ALTER TABLE ONLY "signal_degradation"
    ADD CONSTRAINT "signal_degradation_signal_id_fkey" FOREIGN KEY ("signal_id") REFERENCES "signals"("id") ON DELETE CASCADE;



ALTER TABLE ONLY "signal_events"
    ADD CONSTRAINT "signal_events_signal_id_fkey" FOREIGN KEY ("signal_id") REFERENCES "signals"("id") ON DELETE CASCADE;



ALTER TABLE ONLY "signal_metric_history"
    ADD CONSTRAINT "signal_metric_history_signal_id_name_fkey" FOREIGN KEY ("signal_id", "name") REFERENCES "signal_metric_state"("signal_id", "name") ON DELETE CASCADE;



ALTER TABLE ONLY "signal_metric_state"
    ADD CONSTRAINT "signal_metric_state_signal_id_fkey" FOREIGN KEY ("signal_id") REFERENCES "signals"("id") ON DELETE CASCADE;



ALTER TABLE ONLY "signal_pauses"
    ADD CONSTRAINT "signal_pauses_signal_id_fkey" FOREIGN KEY ("signal_id") REFERENCES "signals"("id") ON DELETE CASCADE;



ALTER TABLE ONLY "signal_pings"
    ADD CONSTRAINT "signal_pings_signal_id_fkey" FOREIGN KEY ("signal_id") REFERENCES "signals"("id") ON DELETE CASCADE;



ALTER TABLE ONLY "signal_receivers"
    ADD CONSTRAINT "signal_receivers_receiver_id_fkey" FOREIGN KEY ("receiver_id") REFERENCES "receivers"("id") ON DELETE CASCADE;



ALTER TABLE ONLY "signal_receivers"
    ADD CONSTRAINT "signal_receivers_signal_id_fkey" FOREIGN KEY ("signal_id") REFERENCES "signals"("id") ON DELETE CASCADE;



ALTER TABLE ONLY "signal_report_limits"
    ADD CONSTRAINT "signal_report_limits_id_fkey" FOREIGN KEY ("id") REFERENCES "signals"("id") ON DELETE CASCADE;



ALTER TABLE ONLY "signal_runs"
    ADD CONSTRAINT "signal_runs_signal_id_fkey" FOREIGN KEY ("signal_id") REFERENCES "signals"("id") ON DELETE CASCADE;



ALTER TABLE ONLY "signal_state"
    ADD CONSTRAINT "signal_state_id_fkey" FOREIGN KEY ("id") REFERENCES "signals"("id") ON DELETE CASCADE;



ALTER TABLE ONLY "signals"
    ADD CONSTRAINT "signals_group_id_fkey" FOREIGN KEY ("group_id") REFERENCES "groups"("id") ON DELETE CASCADE;



ALTER TABLE ONLY "signals"
    ADD CONSTRAINT "signals_state_required" FOREIGN KEY ("id") REFERENCES "signal_state"("id") DEFERRABLE INITIALLY DEFERRED;



ALTER TABLE ONLY "status_publications"
    ADD CONSTRAINT "status_publications_group_id_fkey" FOREIGN KEY ("group_id") REFERENCES "groups"("id") ON DELETE CASCADE;



ALTER TABLE ONLY "status_publications"
    ADD CONSTRAINT "status_publications_signal_id_fkey" FOREIGN KEY ("signal_id") REFERENCES "signals"("id") ON DELETE CASCADE;



ALTER TABLE ONLY "user_themes"
    ADD CONSTRAINT "user_themes_username_fkey" FOREIGN KEY ("username") REFERENCES "local_users"("username") ON DELETE CASCADE;
UPDATE maintenance_status SET next_run = DEFAULT WHERE singleton;
SET LOCAL check_function_bodies = on;

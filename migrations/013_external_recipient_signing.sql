BEGIN;

CREATE TABLE IF NOT EXISTS public.recipients (
    id uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
    full_name text NOT NULL CHECK (btrim(full_name) <> ''),
    phone_e164 text NOT NULL CHECK (phone_e164 ~ '^\+[1-9][0-9]{7,14}$'),
    is_active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS recipients_phone_e164_idx
    ON public.recipients (phone_e164)
    WHERE is_active;

CREATE UNIQUE INDEX IF NOT EXISTS recipients_active_phone_name_unique
    ON public.recipients (phone_e164, lower(full_name))
    WHERE is_active;

CREATE TABLE IF NOT EXISTS public.recipient_workplaces (
    id uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
    recipient_id uuid NOT NULL REFERENCES public.recipients(id) ON DELETE RESTRICT,
    warehouse_location_id uuid REFERENCES public.warehouse_locations(id) ON DELETE RESTRICT,
    operational_unit_id uuid REFERENCES public.operational_units(id) ON DELETE RESTRICT,
    role_title text NOT NULL CHECK (btrim(role_title) <> ''),
    is_active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT recipient_workplaces_exactly_one_target
        CHECK ((warehouse_location_id IS NULL) <> (operational_unit_id IS NULL))
);

CREATE UNIQUE INDEX IF NOT EXISTS recipient_workplaces_location_unique
    ON public.recipient_workplaces (recipient_id, warehouse_location_id)
    WHERE warehouse_location_id IS NOT NULL AND is_active;

CREATE UNIQUE INDEX IF NOT EXISTS recipient_workplaces_unit_unique
    ON public.recipient_workplaces (recipient_id, operational_unit_id)
    WHERE operational_unit_id IS NOT NULL AND is_active;

CREATE TABLE IF NOT EXISTS public.recipient_signing_sessions (
    id uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
    transaction_id uuid NOT NULL REFERENCES public.transactions(id) ON DELETE RESTRICT,
    created_by uuid REFERENCES public.users(id) ON DELETE SET NULL,
    token_hash char(64) NOT NULL UNIQUE CHECK (token_hash ~ '^[0-9a-f]{64}$'),
    token_ciphertext bytea NOT NULL,
    recipient_phone_hash char(64) NOT NULL CHECK (recipient_phone_hash ~ '^[0-9a-f]{64}$'),
    otp_hash char(64) CHECK (otp_hash IS NULL OR otp_hash ~ '^[0-9a-f]{64}$'),
    otp_requested_at timestamptz,
    otp_expires_at timestamptz,
    otp_verified_at timestamptz,
    otp_attempt_count smallint NOT NULL DEFAULT 0 CHECK (otp_attempt_count BETWEEN 0 AND 5),
    otp_send_count smallint NOT NULL DEFAULT 0 CHECK (otp_send_count BETWEEN 0 AND 5),
    expires_at timestamptz NOT NULL,
    consumed_at timestamptz,
    revoked_at timestamptz,
    is_active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT recipient_signing_sessions_lifecycle_check
        CHECK (NOT (consumed_at IS NOT NULL AND revoked_at IS NOT NULL)),
    CONSTRAINT recipient_signing_sessions_otp_lifecycle_check
        CHECK (otp_hash IS NULL OR (otp_requested_at IS NOT NULL AND otp_expires_at IS NOT NULL))
);

CREATE UNIQUE INDEX IF NOT EXISTS recipient_signing_sessions_one_active_per_transaction
    ON public.recipient_signing_sessions (transaction_id)
    WHERE is_active;

CREATE INDEX IF NOT EXISTS recipient_signing_sessions_expiry_idx
    ON public.recipient_signing_sessions (expires_at)
    WHERE is_active;

CREATE TABLE IF NOT EXISTS public.transaction_recipient_signatures (
    id uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
    transaction_id uuid NOT NULL REFERENCES public.transactions(id) ON DELETE RESTRICT,
    session_id uuid NOT NULL UNIQUE REFERENCES public.recipient_signing_sessions(id) ON DELETE RESTRICT,
    recipient_id uuid NOT NULL REFERENCES public.recipients(id) ON DELETE RESTRICT,
    recipient_workplace_id uuid NOT NULL REFERENCES public.recipient_workplaces(id) ON DELETE RESTRICT,
    signature_reference text NOT NULL UNIQUE,
    signer_name_snapshot text NOT NULL CHECK (btrim(signer_name_snapshot) <> ''),
    signer_role_title_snapshot text NOT NULL CHECK (btrim(signer_role_title_snapshot) <> ''),
    workplace_name_snapshot text NOT NULL CHECK (btrim(workplace_name_snapshot) <> ''),
    workplace_type text NOT NULL CHECK (workplace_type IN ('WAREHOUSE_LOCATION', 'OPERATIONAL_UNIT')),
    warehouse_location_id uuid REFERENCES public.warehouse_locations(id) ON DELETE RESTRICT,
    operational_unit_id uuid REFERENCES public.operational_units(id) ON DELETE RESTRICT,
    phone_e164_snapshot text NOT NULL CHECK (phone_e164_snapshot ~ '^\+[1-9][0-9]{7,14}$'),
    consent_text_snapshot text NOT NULL CHECK (btrim(consent_text_snapshot) <> ''),
    signed_at timestamptz NOT NULL DEFAULT now(),
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT transaction_recipient_signatures_exactly_one_workplace
        CHECK (
            (workplace_type = 'WAREHOUSE_LOCATION'
             AND warehouse_location_id IS NOT NULL AND operational_unit_id IS NULL)
            OR
            (workplace_type = 'OPERATIONAL_UNIT'
             AND operational_unit_id IS NOT NULL AND warehouse_location_id IS NULL)
        )
);

CREATE INDEX IF NOT EXISTS transaction_recipient_signatures_transaction_idx
    ON public.transaction_recipient_signatures (transaction_id, signed_at DESC);

COMMIT;

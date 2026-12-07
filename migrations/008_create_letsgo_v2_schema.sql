-- Additive target schema for staged migration.
--
-- This does not alter the legacy public schema, existing public RPCs, triggers,
-- Apps Script tables, or data. It is intentionally not wired to API handlers.
-- Apply to an isolated staging database first and compare the schema there.
-- No negative-stock rule is enabled because the owner has not confirmed it.

BEGIN;

CREATE SCHEMA IF NOT EXISTS letsgo_v2;

CREATE TABLE IF NOT EXISTS letsgo_v2.roles (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    role_key text NOT NULL UNIQUE,
    display_name text NOT NULL,
    description text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS letsgo_v2.permissions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    permission_key text NOT NULL UNIQUE,
    description text,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS letsgo_v2.role_permissions (
    role_id uuid NOT NULL REFERENCES letsgo_v2.roles(id) ON DELETE RESTRICT,
    permission_id uuid NOT NULL REFERENCES letsgo_v2.permissions(id) ON DELETE RESTRICT,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (role_id, permission_id)
);

CREATE TABLE IF NOT EXISTS letsgo_v2.warehouses (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    warehouse_type text,
    parent_warehouse_id uuid REFERENCES letsgo_v2.warehouses(id) ON DELETE RESTRICT,
    is_active boolean NOT NULL DEFAULT true,
    source_system text,
    source_key text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (source_system, source_key)
);

CREATE TABLE IF NOT EXISTS letsgo_v2.units (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    warehouse_id uuid REFERENCES letsgo_v2.warehouses(id) ON DELETE RESTRICT,
    unit_name text NOT NULL,
    job_type text,
    function_name text,
    is_active boolean NOT NULL DEFAULT true,
    source_system text,
    source_key text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (source_system, source_key)
);

CREATE TABLE IF NOT EXISTS letsgo_v2.users (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    username text NOT NULL,
    password_hash text,
    full_name text NOT NULL,
    phone_number text,
    is_active boolean NOT NULL DEFAULT false,
    must_change_password boolean NOT NULL DEFAULT true,
    source_system text,
    source_key text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (source_system, source_key)
);

CREATE UNIQUE INDEX IF NOT EXISTS users_username_lower_unique
    ON letsgo_v2.users (lower(username));

CREATE TABLE IF NOT EXISTS letsgo_v2.user_roles (
    user_id uuid NOT NULL REFERENCES letsgo_v2.users(id) ON DELETE RESTRICT,
    role_id uuid NOT NULL REFERENCES letsgo_v2.roles(id) ON DELETE RESTRICT,
    granted_by uuid REFERENCES letsgo_v2.users(id) ON DELETE SET NULL,
    granted_at timestamptz NOT NULL DEFAULT now(),
    revoked_at timestamptz,
    PRIMARY KEY (user_id, role_id),
    CHECK (revoked_at IS NULL OR revoked_at >= granted_at)
);

CREATE TABLE IF NOT EXISTS letsgo_v2.user_warehouse_scopes (
    user_id uuid NOT NULL REFERENCES letsgo_v2.users(id) ON DELETE RESTRICT,
    warehouse_id uuid NOT NULL REFERENCES letsgo_v2.warehouses(id) ON DELETE RESTRICT,
    granted_by uuid REFERENCES letsgo_v2.users(id) ON DELETE SET NULL,
    granted_at timestamptz NOT NULL DEFAULT now(),
    revoked_at timestamptz,
    PRIMARY KEY (user_id, warehouse_id),
    CHECK (revoked_at IS NULL OR revoked_at >= granted_at)
);

CREATE TABLE IF NOT EXISTS letsgo_v2.item_categories (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL UNIQUE,
    is_active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS letsgo_v2.items (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    item_code text NOT NULL UNIQUE,
    name text NOT NULL,
    category_id uuid REFERENCES letsgo_v2.item_categories(id) ON DELETE RESTRICT,
    unit_of_measure text NOT NULL,
    barcode text,
    item_group text,
    manufacturer text,
    standard_price numeric(18, 2),
    last_eval_price numeric(18, 2),
    last_purchase_price numeric(18, 2),
    photo_object_key text,
    is_active boolean NOT NULL DEFAULT true,
    source_system text,
    source_key text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (source_system, source_key)
);

CREATE UNIQUE INDEX IF NOT EXISTS items_barcode_unique
    ON letsgo_v2.items (barcode)
    WHERE barcode IS NOT NULL AND btrim(barcode) <> '';

CREATE TABLE IF NOT EXISTS letsgo_v2.vendors (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    vendor_name text NOT NULL,
    address text,
    contact_person text,
    phone text,
    email text,
    is_active boolean NOT NULL DEFAULT true,
    source_system text,
    source_key text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (source_system, source_key)
);

CREATE UNIQUE INDEX IF NOT EXISTS vendors_name_lower_unique
    ON letsgo_v2.vendors (lower(vendor_name));

CREATE TABLE IF NOT EXISTS letsgo_v2.contracts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    contract_number text NOT NULL,
    contract_type text NOT NULL,
    vendor_id uuid REFERENCES letsgo_v2.vendors(id) ON DELETE RESTRICT,
    warehouse_id uuid REFERENCES letsgo_v2.warehouses(id) ON DELETE RESTRICT,
    area_or_unit text,
    division text,
    contract_category text,
    contract_date date,
    bapp_date date,
    bastp_date date,
    status text,
    payment_status text,
    total_amount numeric(18, 2),
    source_system text,
    source_key text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (contract_type, contract_number),
    UNIQUE (source_system, source_key)
);

CREATE TABLE IF NOT EXISTS letsgo_v2.contract_items (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    contract_id uuid NOT NULL REFERENCES letsgo_v2.contracts(id) ON DELETE RESTRICT,
    item_id uuid REFERENCES letsgo_v2.items(id) ON DELETE RESTRICT,
    source_item_code text,
    item_name_snapshot text,
    unit_of_measure_snapshot text,
    quantity numeric(18, 3),
    unit_price numeric(18, 2),
    total_amount numeric(18, 2),
    need_description text,
    source_system text,
    source_key text,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (contract_id, source_system, source_key)
);

CREATE TABLE IF NOT EXISTS letsgo_v2.warehouse_officers (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    warehouse_id uuid NOT NULL REFERENCES letsgo_v2.warehouses(id) ON DELETE RESTRICT,
    user_id uuid REFERENCES letsgo_v2.users(id) ON DELETE RESTRICT,
    officer_name text NOT NULL,
    role_title text,
    position_type text,
    phone_number text,
    is_active boolean NOT NULL DEFAULT true,
    source_system text,
    source_key text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (source_system, source_key)
);

CREATE TABLE IF NOT EXISTS letsgo_v2.transactions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    doc_type text NOT NULL,
    doc_number text,
    status text NOT NULL DEFAULT 'DRAFT'
        CHECK (status IN (
            'DRAFT', 'SUBMITTED', 'VERIFIED', 'APPROVED', 'COMPLETED',
            'REJECTED', 'NEEDS_CORRECTION', 'CANCELLED'
        )),
    transaction_date date NOT NULL,
    source_warehouse_id uuid REFERENCES letsgo_v2.warehouses(id) ON DELETE RESTRICT,
    target_warehouse_id uuid REFERENCES letsgo_v2.warehouses(id) ON DELETE RESTRICT,
    target_unit_id uuid REFERENCES letsgo_v2.units(id) ON DELETE RESTRICT,
    vendor_id uuid REFERENCES letsgo_v2.vendors(id) ON DELETE RESTRICT,
    contract_id uuid REFERENCES letsgo_v2.contracts(id) ON DELETE RESTRICT,
    request_reference text,
    work_name text,
    function_name text,
    submitted_by uuid REFERENCES letsgo_v2.users(id) ON DELETE SET NULL,
    notes text,
    cancelled_at timestamptz,
    cancelled_by uuid REFERENCES letsgo_v2.users(id) ON DELETE SET NULL,
    cancellation_reason text,
    reverses_transaction_id uuid REFERENCES letsgo_v2.transactions(id) ON DELETE RESTRICT,
    legacy_source_system text,
    legacy_source_key text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (legacy_source_system, legacy_source_key),
    CHECK ((status = 'CANCELLED') = (cancelled_at IS NOT NULL)),
    CHECK (status <> 'CANCELLED' OR length(btrim(coalesce(cancellation_reason, ''))) > 0)
);

CREATE UNIQUE INDEX IF NOT EXISTS transactions_doc_type_number_unique
    ON letsgo_v2.transactions (doc_type, doc_number)
    WHERE doc_number IS NOT NULL;

CREATE INDEX IF NOT EXISTS transactions_source_status_date_idx
    ON letsgo_v2.transactions (source_warehouse_id, status, transaction_date DESC);

CREATE INDEX IF NOT EXISTS transactions_target_status_date_idx
    ON letsgo_v2.transactions (target_warehouse_id, status, transaction_date DESC);

CREATE TABLE IF NOT EXISTS letsgo_v2.transaction_items (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    transaction_id uuid NOT NULL REFERENCES letsgo_v2.transactions(id) ON DELETE RESTRICT,
    item_id uuid REFERENCES letsgo_v2.items(id) ON DELETE RESTRICT,
    item_index integer NOT NULL CHECK (item_index > 0),
    item_code_snapshot text,
    item_name_snapshot text,
    unit_of_measure_snapshot text,
    quantity numeric(18, 3) NOT NULL CHECK (quantity > 0),
    unit_price numeric(18, 2),
    condition text,
    remarks text,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (transaction_id, item_index)
);

CREATE INDEX IF NOT EXISTS transaction_items_item_id_idx
    ON letsgo_v2.transaction_items (item_id);

CREATE TABLE IF NOT EXISTS letsgo_v2.attachments (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    transaction_id uuid REFERENCES letsgo_v2.transactions(id) ON DELETE RESTRICT,
    transaction_item_id uuid REFERENCES letsgo_v2.transaction_items(id) ON DELETE RESTRICT,
    uploaded_by uuid REFERENCES letsgo_v2.users(id) ON DELETE SET NULL,
    attachment_type text NOT NULL,
    object_key text NOT NULL UNIQUE,
    original_filename text,
    content_type text NOT NULL,
    byte_size bigint NOT NULL CHECK (byte_size > 0),
    sha256 char(64) NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    access_policy text NOT NULL DEFAULT 'PRIVATE' CHECK (access_policy = 'PRIVATE'),
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (transaction_id IS NOT NULL OR transaction_item_id IS NOT NULL)
);

CREATE TABLE IF NOT EXISTS letsgo_v2.approvals (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    transaction_id uuid NOT NULL REFERENCES letsgo_v2.transactions(id) ON DELETE RESTRICT,
    stage text NOT NULL,
    required_role_key text NOT NULL,
    approver_user_id uuid REFERENCES letsgo_v2.users(id) ON DELETE SET NULL,
    decision text NOT NULL DEFAULT 'PENDING'
        CHECK (decision IN ('PENDING', 'APPROVED', 'REJECTED', 'REVOKED')),
    token_hash char(64) UNIQUE CHECK (token_hash IS NULL OR token_hash ~ '^[0-9a-f]{64}$'),
    token_expires_at timestamptz,
    token_consumed_at timestamptz,
    signed_at timestamptz,
    attachment_id uuid REFERENCES letsgo_v2.attachments(id) ON DELETE RESTRICT,
    decision_reason text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (token_consumed_at IS NULL OR token_expires_at IS NOT NULL),
    CHECK (decision <> 'PENDING' OR signed_at IS NULL)
);

CREATE INDEX IF NOT EXISTS approvals_transaction_stage_idx
    ON letsgo_v2.approvals (transaction_id, stage, created_at DESC);

CREATE TABLE IF NOT EXISTS letsgo_v2.generated_documents (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    transaction_id uuid NOT NULL REFERENCES letsgo_v2.transactions(id) ON DELETE RESTRICT,
    document_version integer NOT NULL CHECK (document_version > 0),
    document_type text NOT NULL,
    doc_number_snapshot text NOT NULL,
    object_key text NOT NULL UNIQUE,
    sha256 char(64) NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    status text NOT NULL CHECK (status IN ('PENDING', 'ACTIVE', 'REVOKED', 'FAILED')),
    generated_by uuid REFERENCES letsgo_v2.users(id) ON DELETE SET NULL,
    generated_at timestamptz,
    revoked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (transaction_id, document_version),
    CHECK ((status = 'REVOKED') = (revoked_at IS NOT NULL))
);

CREATE UNIQUE INDEX IF NOT EXISTS generated_documents_one_active_per_transaction
    ON letsgo_v2.generated_documents (transaction_id)
    WHERE status = 'ACTIVE';

CREATE TABLE IF NOT EXISTS letsgo_v2.stock_movements (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    warehouse_id uuid NOT NULL REFERENCES letsgo_v2.warehouses(id) ON DELETE RESTRICT,
    item_id uuid NOT NULL REFERENCES letsgo_v2.items(id) ON DELETE RESTRICT,
    transaction_id uuid REFERENCES letsgo_v2.transactions(id) ON DELETE RESTRICT,
    transaction_item_id uuid REFERENCES letsgo_v2.transaction_items(id) ON DELETE RESTRICT,
    movement_type text NOT NULL,
    quantity_delta numeric(18, 3) NOT NULL CHECK (quantity_delta <> 0),
    transfer_group_id uuid,
    reverses_movement_id uuid REFERENCES letsgo_v2.stock_movements(id) ON DELETE RESTRICT,
    idempotency_key text NOT NULL UNIQUE,
    actor_id uuid REFERENCES letsgo_v2.users(id) ON DELETE SET NULL,
    occurred_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (transaction_item_id IS NULL OR transaction_id IS NOT NULL)
);

CREATE INDEX IF NOT EXISTS stock_movements_warehouse_item_time_idx
    ON letsgo_v2.stock_movements (warehouse_id, item_id, occurred_at, id);

CREATE INDEX IF NOT EXISTS stock_movements_transaction_idx
    ON letsgo_v2.stock_movements (transaction_id)
    WHERE transaction_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS letsgo_v2.stock_balances (
    warehouse_id uuid NOT NULL REFERENCES letsgo_v2.warehouses(id) ON DELETE RESTRICT,
    item_id uuid NOT NULL REFERENCES letsgo_v2.items(id) ON DELETE RESTRICT,
    quantity numeric(18, 3) NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (warehouse_id, item_id)
);

CREATE TABLE IF NOT EXISTS letsgo_v2.stock_opnames (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    opname_number text NOT NULL UNIQUE,
    warehouse_id uuid NOT NULL REFERENCES letsgo_v2.warehouses(id) ON DELETE RESTRICT,
    opname_date date NOT NULL,
    auditor_user_id uuid REFERENCES letsgo_v2.users(id) ON DELETE SET NULL,
    status text NOT NULL DEFAULT 'DRAFT'
        CHECK (status IN ('DRAFT', 'SUBMITTED', 'APPROVED', 'COMPLETED', 'CANCELLED')),
    notes text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS letsgo_v2.stock_opname_items (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    stock_opname_id uuid NOT NULL REFERENCES letsgo_v2.stock_opnames(id) ON DELETE RESTRICT,
    item_id uuid NOT NULL REFERENCES letsgo_v2.items(id) ON DELETE RESTRICT,
    system_quantity numeric(18, 3) NOT NULL,
    physical_quantity numeric(18, 3) NOT NULL,
    explanation text,
    evidence_attachment_id uuid REFERENCES letsgo_v2.attachments(id) ON DELETE RESTRICT,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (stock_opname_id, item_id)
);

CREATE TABLE IF NOT EXISTS letsgo_v2.idempotency_keys (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    principal_id uuid REFERENCES letsgo_v2.users(id) ON DELETE SET NULL,
    operation_scope text NOT NULL,
    idempotency_key text NOT NULL,
    request_sha256 char(64) NOT NULL CHECK (request_sha256 ~ '^[0-9a-f]{64}$'),
    state text NOT NULL CHECK (state IN ('IN_PROGRESS', 'COMPLETED', 'FAILED')),
    response_status integer,
    response_reference uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    UNIQUE (principal_id, operation_scope, idempotency_key)
);

CREATE TABLE IF NOT EXISTS letsgo_v2.integration_jobs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    integration_name text NOT NULL,
    job_type text NOT NULL,
    source_key text,
    idempotency_key_id uuid REFERENCES letsgo_v2.idempotency_keys(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'QUEUED'
        CHECK (status IN ('QUEUED', 'RUNNING', 'RETRYABLE', 'FAILED', 'COMPLETED', 'CANCELLED')),
    payload jsonb NOT NULL DEFAULT '{}'::jsonb,
    attempt_count integer NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    available_at timestamptz NOT NULL DEFAULT now(),
    locked_at timestamptz,
    completed_at timestamptz,
    last_error_code text,
    last_error_message text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS integration_jobs_source_key_unique
    ON letsgo_v2.integration_jobs (integration_name, job_type, source_key)
    WHERE source_key IS NOT NULL;

CREATE INDEX IF NOT EXISTS integration_jobs_due_idx
    ON letsgo_v2.integration_jobs (available_at, created_at)
    WHERE status IN ('QUEUED', 'RETRYABLE');

CREATE TABLE IF NOT EXISTS letsgo_v2.audit_logs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    actor_user_id uuid REFERENCES letsgo_v2.users(id) ON DELETE SET NULL,
    action text NOT NULL,
    resource_type text NOT NULL,
    resource_id uuid,
    warehouse_id uuid REFERENCES letsgo_v2.warehouses(id) ON DELETE SET NULL,
    request_id text,
    before_values jsonb,
    after_values jsonb,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS audit_logs_resource_time_idx
    ON letsgo_v2.audit_logs (resource_type, resource_id, created_at DESC);

CREATE INDEX IF NOT EXISTS audit_logs_actor_time_idx
    ON letsgo_v2.audit_logs (actor_user_id, created_at DESC);

COMMIT;

-- Versioned verification records for officially published transaction PDFs.
BEGIN;

CREATE TABLE IF NOT EXISTS public.document_verifications (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    transaction_id uuid NOT NULL
        REFERENCES public.transactions(id) ON DELETE RESTRICT,
    document_version integer NOT NULL CHECK (document_version > 0),
    doc_type text NOT NULL,
    doc_number text NOT NULL,
    token_hash char(64) NOT NULL UNIQUE
        CHECK (token_hash ~ '^[0-9a-f]{64}$'),
    document_sha256 char(64) NOT NULL
        CHECK (document_sha256 ~ '^[0-9a-f]{64}$'),
    pdf_reference text NOT NULL,
    signer_snapshot jsonb NOT NULL
        CHECK (jsonb_typeof(signer_snapshot) = 'array'),
    issued_by uuid
        REFERENCES public.users(id) ON DELETE SET NULL,
    issued_at timestamptz NOT NULL DEFAULT now(),
    status text NOT NULL DEFAULT 'PENDING'
        CHECK (status IN ('PENDING', 'ACTIVE', 'REVOKED')),
    revoked_at timestamptz,
    revoked_by uuid
        REFERENCES public.users(id) ON DELETE SET NULL,
    revocation_reason text,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (transaction_id, document_version),
    CHECK (
        (status = 'REVOKED' AND revoked_at IS NOT NULL)
        OR (status <> 'REVOKED' AND revoked_at IS NULL)
    )
);

CREATE INDEX IF NOT EXISTS idx_document_verifications_transaction_version
    ON public.document_verifications (transaction_id, document_version DESC);

CREATE UNIQUE INDEX IF NOT EXISTS idx_document_verifications_one_active_per_transaction
    ON public.document_verifications (transaction_id)
    WHERE status = 'ACTIVE';

COMMIT;

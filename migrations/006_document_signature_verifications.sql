BEGIN;

CREATE TABLE IF NOT EXISTS public.document_signature_verifications (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    document_verification_id uuid NOT NULL
        REFERENCES public.document_verifications(id) ON DELETE RESTRICT,
    stage text NOT NULL
        CHECK (stage IN ('warehouse_head', 'inspector', 'recipient', 'approval')),
    actor_id uuid
        REFERENCES public.users(id) ON DELETE SET NULL,
    signer_name text NOT NULL CHECK (length(btrim(signer_name)) > 0),
    signer_title text NOT NULL CHECK (length(btrim(signer_title)) > 0),
    signed_at timestamptz NOT NULL,
    token_hash char(64) NOT NULL UNIQUE
        CHECK (token_hash ~ '^[0-9a-f]{64}$'),
    status text NOT NULL DEFAULT 'PENDING'
        CHECK (status IN ('PENDING', 'ACTIVE', 'REVOKED')),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (document_verification_id, stage)
);

CREATE INDEX IF NOT EXISTS idx_document_signature_verifications_document
    ON public.document_signature_verifications (document_verification_id, stage);

COMMIT;

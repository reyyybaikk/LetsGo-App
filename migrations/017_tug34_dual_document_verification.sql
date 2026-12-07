BEGIN;

ALTER TABLE public.document_verifications
    ADD COLUMN IF NOT EXISTS document_kind text NOT NULL DEFAULT 'PRIMARY';

UPDATE public.document_verifications
SET document_kind = CASE
    WHEN doc_type = 'TUG3_4_PENERIMAAN' THEN 'TUG4'
    ELSE 'PRIMARY'
END
WHERE document_kind = 'PRIMARY';

ALTER TABLE public.document_verifications
    DROP CONSTRAINT IF EXISTS document_verifications_transaction_id_document_version_key;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'public.document_verifications'::regclass
          AND conname = 'document_verifications_document_kind_check'
    ) THEN
        ALTER TABLE public.document_verifications
            ADD CONSTRAINT document_verifications_document_kind_check
            CHECK (document_kind IN ('PRIMARY', 'TUG3', 'TUG4'));
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'public.document_verifications'::regclass
          AND conname = 'document_verifications_transaction_kind_version_key'
    ) THEN
        ALTER TABLE public.document_verifications
            ADD CONSTRAINT document_verifications_transaction_kind_version_key
            UNIQUE (transaction_id, document_kind, document_version);
    END IF;
END;
$$;

DROP INDEX IF EXISTS public.idx_document_verifications_one_active_per_transaction;
CREATE UNIQUE INDEX idx_document_verifications_one_active_per_transaction
    ON public.document_verifications (transaction_id, document_kind)
    WHERE status = 'ACTIVE';

CREATE INDEX IF NOT EXISTS idx_document_verifications_transaction_kind_version
    ON public.document_verifications (transaction_id, document_kind, document_version DESC);

COMMIT;

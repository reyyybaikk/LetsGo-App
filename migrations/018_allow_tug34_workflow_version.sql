BEGIN;

ALTER TABLE public.transactions
    DROP CONSTRAINT IF EXISTS transactions_tug9_workflow_document_check;

ALTER TABLE public.transactions
    ADD CONSTRAINT transactions_tug9_workflow_document_check
    CHECK (
        tug9_workflow_version IS NULL
        OR doc_type IN ('TUG9_PEMAKAIAN', 'TUG3_4_PENERIMAAN')
    );

COMMIT;

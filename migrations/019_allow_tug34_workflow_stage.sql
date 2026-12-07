BEGIN;

ALTER TABLE public.transactions
    DROP CONSTRAINT IF EXISTS transactions_tug9_workflow_stage_check;

ALTER TABLE public.transactions
    ADD CONSTRAINT transactions_tug9_workflow_stage_check
    CHECK (
        tug9_workflow_stage IS NULL
        OR (
            doc_type IN ('TUG9_PEMAKAIAN', 'TUG3_4_PENERIMAAN')
            AND tug9_workflow_version = 2
            AND tug9_workflow_stage IN (
                'approval', 'warehouse_head', 'inspector', 'recipient', 'ready'
            )
        )
    );

COMMIT;

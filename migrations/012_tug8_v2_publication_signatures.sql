BEGIN;

CREATE OR REPLACE FUNCTION public.prepare_transaction_publication(payload jsonb)
RETURNS jsonb
LANGUAGE plpgsql
SET search_path TO 'public', 'pg_temp'
AS $function$
DECLARE
    v_transaction_id UUID := NULLIF(payload->>'transaction_id', '')::UUID;
    v_transaction public.transactions%ROWTYPE;
    v_prefix TEXT;
    v_sequence BIGINT;
BEGIN
    SELECT * INTO v_transaction
    FROM public.transactions
    WHERE id = v_transaction_id
    FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'Transaction not found' USING ERRCODE = 'P0001';
    END IF;
    IF v_transaction.status <> 'APPROVED'
       OR v_transaction.sig_inspector_url IS NULL
       OR v_transaction.sig_recipient_url IS NULL
       OR (
           v_transaction.doc_type = 'TUG9_PEMAKAIAN'
           AND v_transaction.tug9_workflow_version = 2
           AND (
               v_transaction.sig_warehouse_head_url IS NULL
               OR v_transaction.tug9_workflow_stage IS DISTINCT FROM 'ready'
           )
       )
       OR (
           v_transaction.doc_type = 'TUG8_MUTASI_KELUAR'
           AND v_transaction.tug8_workflow_version = 2
           AND (
               v_transaction.sig_warehouse_head_url IS NULL
               OR v_transaction.tug8_workflow_stage IS DISTINCT FROM 'ready'
           )
       )
       OR (
           v_transaction.sig_verification_url IS NULL
           AND NOT (
               (
                   v_transaction.doc_type = 'TUG9_PEMAKAIAN'
                   AND v_transaction.tug9_workflow_version = 2
               )
               OR (
                   v_transaction.doc_type = 'TUG8_MUTASI_KELUAR'
                   AND v_transaction.tug8_workflow_version = 2
               )
           )
       )
       OR v_transaction.sig_approval_url IS NULL
    THEN
        RAISE EXCEPTION 'All signatures and approval are required before publication'
            USING ERRCODE = 'P0001';
    END IF;

    IF v_transaction.doc_number IS NULL THEN
        v_prefix := CASE v_transaction.doc_type
            WHEN 'TUG3_4_PENERIMAAN' THEN 'TUG4'
            WHEN 'TUG8_MUTASI_KELUAR' THEN 'TUG8'
            WHEN 'TUG9_PEMAKAIAN' THEN 'TUG9'
            WHEN 'TUG10_RETURN' THEN 'TUG10'
        END;

        INSERT INTO public.transaction_document_counters AS counters (doc_type, last_number)
        SELECT
            v_transaction.doc_type,
            COALESCE(MAX(
                CASE
                    WHEN tx.doc_number ~ ('^' || v_prefix || '-[0-9]{4}-[0-9]+$')
                        THEN split_part(tx.doc_number, '-', 3)::BIGINT
                    WHEN tx.doc_number ~ ('^' || v_prefix || '-[0-9]+$')
                        THEN split_part(tx.doc_number, '-', 2)::BIGINT
                    ELSE 0
                END
            ), 0) + 1
        FROM public.transactions AS tx
        WHERE tx.doc_type = v_transaction.doc_type
        ON CONFLICT (doc_type)
        DO UPDATE SET last_number = GREATEST(
            counters.last_number,
            EXCLUDED.last_number - 1
        ) + 1
        RETURNING last_number INTO v_sequence;

        UPDATE public.transactions
        SET doc_number = v_prefix || '-' ||
            EXTRACT(YEAR FROM CURRENT_DATE)::INTEGER || '-' ||
            LPAD(v_sequence::TEXT, 5, '0')
        WHERE id = v_transaction.id
        RETURNING * INTO v_transaction;
    END IF;

    RETURN to_jsonb(v_transaction);
END;
$function$;

COMMIT;

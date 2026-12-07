BEGIN;

UPDATE public.transactions
SET tug9_workflow_stage = CASE
        WHEN status IN ('APPROVED', 'COMPLETED') THEN 'ready'
        ELSE 'approval'
    END,
    correction_stage = CASE
        WHEN correction_stage = 'recipient' THEN 'approval'
        ELSE correction_stage
    END,
    updated_at = timezone('utc'::text, now())
WHERE doc_type = 'TUG3_4_PENERIMAAN'
  AND tug9_workflow_version = 2
  AND (
      tug9_workflow_stage = 'recipient'
      OR correction_stage = 'recipient'
  );

UPDATE public.recipient_signing_sessions AS recipient_session
SET is_active = false,
    revoked_at = CASE
        WHEN recipient_session.consumed_at IS NULL THEN COALESCE(recipient_session.revoked_at, timezone('utc'::text, now()))
        ELSE recipient_session.revoked_at
    END,
    token_ciphertext = decode('', 'hex'),
    otp_hash = NULL,
    otp_requested_at = NULL,
    otp_expires_at = NULL
FROM public.transactions AS tx
WHERE recipient_session.transaction_id = tx.id
  AND tx.doc_type = 'TUG3_4_PENERIMAAN'
  AND tx.tug9_workflow_version = 2
  AND recipient_session.workflow_stage = 'recipient'
  AND recipient_session.is_active;

ALTER TABLE public.transactions
    DROP CONSTRAINT IF EXISTS transactions_tug9_workflow_stage_check;

ALTER TABLE public.transactions
    ADD CONSTRAINT transactions_tug9_workflow_stage_check
    CHECK (
        tug9_workflow_stage IS NULL
        OR (
            doc_type = 'TUG9_PEMAKAIAN'
            AND tug9_workflow_version = 2
            AND tug9_workflow_stage IN (
                'approval', 'warehouse_head', 'inspector', 'recipient', 'ready'
            )
        )
        OR (
            doc_type = 'TUG3_4_PENERIMAAN'
            AND tug9_workflow_version = 2
            AND tug9_workflow_stage IN (
                'approval', 'warehouse_head', 'inspector', 'ready'
            )
        )
    );

CREATE OR REPLACE FUNCTION public.record_tug34_signature_v2_unrestricted(payload jsonb)
RETURNS jsonb
LANGUAGE plpgsql
SET search_path TO 'public', 'pg_temp'
AS $function$
DECLARE
    v_transaction_id uuid := NULLIF(payload->>'transaction_id', '')::uuid;
    v_actor_id uuid := NULLIF(payload->>'actor_id', '')::uuid;
    v_stage text := payload->>'stage';
    v_reference text := payload->>'signature_reference';
    v_transaction public.transactions%ROWTYPE;
    v_actor_role text;
    v_actor_warehouse_id uuid;
    v_column text;
    v_next_stage text;
    v_next_status public.transaction_status;
BEGIN
    IF v_transaction_id IS NULL
       OR v_actor_id IS NULL
       OR v_stage IS NULL
       OR v_stage NOT IN ('warehouse_head', 'inspector', 'approval')
       OR v_reference IS NULL
       OR v_reference !~ ('^storage://transaction-signatures/' || v_transaction_id::text || '/')
    THEN
        RAISE EXCEPTION 'Signature stage or reference is invalid';
    END IF;

    SELECT * INTO v_transaction
    FROM public.transactions
    WHERE id = v_transaction_id
    FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'Transaction not found' USING ERRCODE = 'P0001';
    END IF;

    IF v_transaction.doc_type <> 'TUG3_4_PENERIMAAN'
       OR v_transaction.tug9_workflow_version <> 2
       OR v_transaction.status NOT IN ('DRAFT', 'NEEDS_CORRECTION')
       OR v_transaction.tug9_workflow_stage IS DISTINCT FROM v_stage
    THEN
        RAISE EXCEPTION 'Signature is not allowed at the current TUG-3/4 workflow stage'
            USING ERRCODE = 'P0001';
    END IF;

    IF v_transaction.status = 'NEEDS_CORRECTION'
       AND v_transaction.correction_stage IS DISTINCT FROM v_stage
    THEN
        RAISE EXCEPTION 'Correction signature does not match the active stage'
            USING ERRCODE = 'P0001';
    END IF;

    IF v_transaction.target_warehouse_id IS NULL THEN
        RAISE EXCEPTION 'TUG-3/4 receiving warehouse is required'
            USING ERRCODE = 'P0001';
    END IF;

    SELECT role.role_key, account.primary_warehouse_id
    INTO v_actor_role, v_actor_warehouse_id
    FROM public.users AS account
    JOIN public.roles AS role ON role.id = account.role_id
    WHERE account.id = v_actor_id
      AND account.is_active;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'Active signer account was not found' USING ERRCODE = 'P0001';
    END IF;

    IF v_stage = 'warehouse_head' AND NOT (
        (
            v_actor_role = 'pic_gudang'
            AND (
                v_actor_warehouse_id IS NOT DISTINCT FROM v_transaction.target_warehouse_id
                OR EXISTS (
                    SELECT 1 FROM public.warehouse_officers AS officer
                    WHERE officer.user_id = v_actor_id
                      AND officer.warehouse_id = v_transaction.target_warehouse_id
                      AND officer.position_type = 'PIC_GUDANG'
                      AND officer.is_active
                )
            )
        )
        OR EXISTS (
            SELECT 1 FROM public.global_warehouse_officer_roles AS global_role
            WHERE global_role.user_id = v_actor_id
              AND global_role.position_type = 'PIC_GUDANG'
              AND global_role.is_active
        )
    ) THEN
        RAISE EXCEPTION 'Account is not an active head of the receiving warehouse' USING ERRCODE = 'P0001';
    ELSIF v_stage = 'inspector' AND NOT (
        v_actor_role = 'pemeriksa'
        AND (
            v_actor_warehouse_id IS NOT DISTINCT FROM v_transaction.target_warehouse_id
            OR EXISTS (
                SELECT 1 FROM public.warehouse_officers AS officer
                WHERE officer.user_id = v_actor_id
                  AND officer.warehouse_id = v_transaction.target_warehouse_id
                  AND officer.position_type = 'PEMERIKSA'
                  AND officer.is_active
            )
            OR EXISTS (
                SELECT 1 FROM public.global_warehouse_officer_roles AS global_role
                WHERE global_role.user_id = v_actor_id
                  AND global_role.position_type = 'PEMERIKSA'
                  AND global_role.is_active
            )
        )
    ) THEN
        RAISE EXCEPTION 'Account is not an active inspector for the receiving warehouse' USING ERRCODE = 'P0001';
    ELSIF v_stage = 'approval' AND NOT (
        v_actor_role = 'manager'
        AND (
            v_actor_warehouse_id IS NOT DISTINCT FROM v_transaction.target_warehouse_id
            OR EXISTS (
                SELECT 1 FROM public.warehouse_officers AS officer
                WHERE officer.user_id = v_actor_id
                  AND officer.warehouse_id = v_transaction.target_warehouse_id
                  AND officer.position_type = 'MANAGER'
                  AND officer.is_active
            )
            OR EXISTS (
                SELECT 1 FROM public.global_warehouse_officer_roles AS global_role
                WHERE global_role.user_id = v_actor_id
                  AND global_role.position_type = 'MANAGER'
                  AND global_role.is_active
            )
        )
    ) THEN
        RAISE EXCEPTION 'Manager is not assigned to the receiving warehouse' USING ERRCODE = 'P0001';
    END IF;

    v_column := CASE v_stage
        WHEN 'warehouse_head' THEN 'sig_warehouse_head_url'
        WHEN 'inspector' THEN 'sig_inspector_url'
        WHEN 'approval' THEN 'sig_approval_url'
    END;
    IF to_jsonb(v_transaction)->>v_column IS NOT NULL THEN
        RAISE EXCEPTION 'This transaction stage has already been signed'
            USING ERRCODE = 'P0001';
    END IF;

    v_next_stage := CASE v_stage
        WHEN 'warehouse_head' THEN 'inspector'
        WHEN 'inspector' THEN 'approval'
        WHEN 'approval' THEN 'ready'
    END;
    v_next_status := CASE
        WHEN v_next_stage = 'ready' THEN 'APPROVED'::public.transaction_status
        WHEN v_transaction.status = 'NEEDS_CORRECTION' THEN 'NEEDS_CORRECTION'::public.transaction_status
        ELSE 'DRAFT'::public.transaction_status
    END;

    EXECUTE format(
        'UPDATE public.transactions
         SET %I = $1, tug9_workflow_stage = $2, status = $3,
             correction_stage = CASE WHEN $3 = ''NEEDS_CORRECTION''::public.transaction_status THEN $2 ELSE NULL END,
             correction_resume_status = CASE WHEN $3 = ''NEEDS_CORRECTION''::public.transaction_status THEN ''DRAFT''::public.transaction_status ELSE NULL END,
             updated_at = timezone(''utc''::text, now())
         WHERE id = $4',
        v_column
    ) USING v_reference, v_next_stage, v_next_status, v_transaction_id;

    INSERT INTO public.transaction_audit_events (
        transaction_id, actor_id, event_type, reason, previous_values, new_values
    )
    VALUES (
        v_transaction_id, v_actor_id, 'SIGNED', v_stage,
        jsonb_build_object('workflow_stage', v_stage, 'status', v_transaction.status),
        jsonb_build_object('signature', v_reference, 'workflow_stage', v_next_stage, 'status', v_next_status)
    );

    RETURN jsonb_build_object('id', v_transaction_id, 'stage', v_stage, 'workflow_stage', v_next_stage, 'status', v_next_status);
END;
$function$;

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
       OR (
           v_transaction.sig_recipient_url IS NULL
           AND NOT (
               v_transaction.doc_type = 'TUG3_4_PENERIMAAN'
               AND v_transaction.tug9_workflow_version = 2
           )
       )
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
           v_transaction.doc_type = 'TUG3_4_PENERIMAAN'
           AND v_transaction.tug9_workflow_version = 2
           AND (
               v_transaction.sig_warehouse_head_url IS NULL
               OR v_transaction.tug9_workflow_stage IS DISTINCT FROM 'ready'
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
               OR (
                   v_transaction.doc_type = 'TUG3_4_PENERIMAAN'
                   AND v_transaction.tug9_workflow_version = 2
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

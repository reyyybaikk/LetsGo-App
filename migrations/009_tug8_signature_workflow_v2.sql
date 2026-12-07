BEGIN;

ALTER TABLE public.transactions
    ADD COLUMN IF NOT EXISTS tug8_workflow_version smallint,
    ADD COLUMN IF NOT EXISTS tug8_workflow_stage text;

DO $block$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'public.transactions'::regclass
          AND conname = 'transactions_tug8_workflow_version_check'
    ) THEN
        ALTER TABLE public.transactions
            ADD CONSTRAINT transactions_tug8_workflow_version_check
            CHECK (tug8_workflow_version IS NULL OR tug8_workflow_version = 2);
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'public.transactions'::regclass
          AND conname = 'transactions_tug8_workflow_stage_check'
    ) THEN
        ALTER TABLE public.transactions
            ADD CONSTRAINT transactions_tug8_workflow_stage_check
            CHECK (tug8_workflow_stage IS NULL OR tug8_workflow_stage IN (
                'warehouse_head', 'inspector', 'recipient', 'approval', 'ready'
            ));
    END IF;
END
$block$;

CREATE OR REPLACE FUNCTION public.initialize_tug8_workflow_v2()
RETURNS trigger
LANGUAGE plpgsql
SET search_path TO 'public', 'pg_temp'
AS $function$
BEGIN
    IF NEW.doc_type = 'TUG8_MUTASI_KELUAR'
       AND NEW.tug8_workflow_version IS NULL
       AND NEW.tug8_workflow_stage IS NULL
    THEN
        NEW.tug8_workflow_version := 2;
        NEW.tug8_workflow_stage := 'warehouse_head';
    END IF;
    RETURN NEW;
END;
$function$;

DROP TRIGGER IF EXISTS trg_initialize_tug8_workflow_v2 ON public.transactions;
CREATE TRIGGER trg_initialize_tug8_workflow_v2
BEFORE INSERT ON public.transactions
FOR EACH ROW
EXECUTE FUNCTION public.initialize_tug8_workflow_v2();

CREATE OR REPLACE FUNCTION public.record_tug8_signature_v2(payload jsonb)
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
       OR v_stage NOT IN ('warehouse_head', 'inspector', 'recipient', 'approval')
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
    IF v_transaction.doc_type <> 'TUG8_MUTASI_KELUAR'
       OR v_transaction.tug8_workflow_version <> 2
       OR v_transaction.status NOT IN ('DRAFT', 'NEEDS_CORRECTION')
       OR v_transaction.tug8_workflow_stage IS DISTINCT FROM v_stage
    THEN
        RAISE EXCEPTION 'Signature is not allowed at the current TUG-8 workflow stage'
            USING ERRCODE = 'P0001';
    END IF;
    IF v_transaction.status = 'NEEDS_CORRECTION'
       AND v_transaction.correction_stage IS DISTINCT FROM v_stage
    THEN
        RAISE EXCEPTION 'Correction signature does not match the active stage'
            USING ERRCODE = 'P0001';
    END IF;
    IF v_transaction.source_warehouse_id IS NULL OR v_transaction.target_warehouse_id IS NULL THEN
        RAISE EXCEPTION 'TUG-8 source and destination warehouses are required'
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

    IF v_stage = 'approval' AND (
        v_actor_role IS DISTINCT FROM 'manager'
        OR NOT (
            v_actor_warehouse_id IS NOT DISTINCT FROM v_transaction.target_warehouse_id
            OR EXISTS (
                SELECT 1 FROM public.warehouse_officers AS officer
                WHERE officer.user_id = v_actor_id
                  AND officer.warehouse_id = v_transaction.target_warehouse_id
                  AND officer.position_type = 'MANAGER'
                  AND officer.is_active
            )
        )
    ) THEN
        RAISE EXCEPTION 'Manager is not assigned to the destination warehouse' USING ERRCODE = 'P0001';
    ELSIF v_stage = 'warehouse_head' AND NOT (
        (
            v_actor_role = 'pic_gudang'
            AND EXISTS (
                SELECT 1 FROM public.warehouse_officers AS officer
                WHERE officer.user_id = v_actor_id
                  AND officer.warehouse_id = v_transaction.source_warehouse_id
                  AND officer.position_type = 'PIC_GUDANG'
                  AND officer.is_active
            )
        )
        OR EXISTS (
            SELECT 1 FROM public.global_warehouse_officer_roles AS global_role
            WHERE global_role.user_id = v_actor_id
              AND global_role.position_type = 'PIC_GUDANG'
              AND global_role.is_active
        )
    ) THEN
        RAISE EXCEPTION 'Account is not an active head of the source warehouse' USING ERRCODE = 'P0001';
    ELSIF v_stage = 'inspector' AND NOT (
        v_actor_role IS NOT DISTINCT FROM 'pemeriksa'
        AND (
            v_actor_warehouse_id IS NOT DISTINCT FROM v_transaction.source_warehouse_id
            OR EXISTS (
                SELECT 1 FROM public.warehouse_officers AS officer
                WHERE officer.user_id = v_actor_id
                  AND officer.warehouse_id = v_transaction.source_warehouse_id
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
        RAISE EXCEPTION 'Account is not an active inspector for the source warehouse' USING ERRCODE = 'P0001';
    ELSIF v_stage = 'recipient' AND (
        v_actor_role IS DISTINCT FROM 'lapangan'
        OR (
            v_actor_warehouse_id IS DISTINCT FROM v_transaction.source_warehouse_id
            AND v_actor_warehouse_id IS DISTINCT FROM v_transaction.target_warehouse_id
        )
    ) THEN
        RAISE EXCEPTION 'Account is not an authorized TUG-8 recipient' USING ERRCODE = 'P0001';
    END IF;

    v_column := CASE v_stage
        WHEN 'approval' THEN 'sig_approval_url'
        WHEN 'warehouse_head' THEN 'sig_warehouse_head_url'
        WHEN 'inspector' THEN 'sig_inspector_url'
        WHEN 'recipient' THEN 'sig_recipient_url'
    END;
    IF to_jsonb(v_transaction)->>v_column IS NOT NULL THEN
        RAISE EXCEPTION 'This transaction stage has already been signed'
            USING ERRCODE = 'P0001';
    END IF;

    v_next_stage := CASE v_stage
        WHEN 'warehouse_head' THEN 'inspector'
        WHEN 'inspector' THEN 'recipient'
        WHEN 'recipient' THEN 'approval'
        WHEN 'approval' THEN 'ready'
    END;
    v_next_status := CASE
        WHEN v_next_stage = 'ready' THEN 'APPROVED'::public.transaction_status
        WHEN v_transaction.status = 'NEEDS_CORRECTION' THEN 'NEEDS_CORRECTION'::public.transaction_status
        ELSE 'DRAFT'::public.transaction_status
    END;

    EXECUTE format(
        'UPDATE public.transactions
         SET %I = $1, tug8_workflow_stage = $2, status = $3,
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

CREATE OR REPLACE FUNCTION public.return_tug8_transaction_for_correction_v2(payload jsonb)
RETURNS jsonb
LANGUAGE plpgsql
SET search_path TO 'public', 'pg_temp'
AS $function$
DECLARE
    v_transaction_id uuid := NULLIF(payload->>'transaction_id', '')::uuid;
    v_actor_id uuid := NULLIF(payload->>'actor_id', '')::uuid;
    v_reason text := NULLIF(btrim(payload->>'reason'), '');
    v_transaction public.transactions%ROWTYPE;
    v_actor_role text;
    v_actor_warehouse_id uuid;
BEGIN
    IF v_transaction_id IS NULL OR v_actor_id IS NULL
       OR v_reason IS NULL OR length(v_reason) < 3 OR length(v_reason) > 1000
    THEN
        RAISE EXCEPTION 'Correction request is invalid';
    END IF;
    SELECT * INTO v_transaction
    FROM public.transactions
    WHERE id = v_transaction_id
    FOR UPDATE;
    IF NOT FOUND OR v_transaction.doc_type <> 'TUG8_MUTASI_KELUAR'
       OR v_transaction.tug8_workflow_version <> 2
       OR v_transaction.status <> 'DRAFT'
       OR v_transaction.source_warehouse_id IS NULL
       OR v_transaction.target_warehouse_id IS NULL
    THEN
        RAISE EXCEPTION 'TUG-8 transaction cannot be returned for correction'
            USING ERRCODE = 'P0001';
    END IF;
    SELECT role.role_key, account.primary_warehouse_id
    INTO v_actor_role, v_actor_warehouse_id
    FROM public.users AS account
    JOIN public.roles AS role ON role.id = account.role_id
    WHERE account.id = v_actor_id AND account.is_active;
    IF NOT FOUND OR v_actor_role IS DISTINCT FROM 'manager'
       OR (
           v_actor_warehouse_id IS DISTINCT FROM v_transaction.target_warehouse_id
           AND NOT EXISTS (
               SELECT 1 FROM public.warehouse_officers AS officer
               WHERE officer.user_id = v_actor_id
                 AND officer.warehouse_id = v_transaction.target_warehouse_id
                 AND officer.position_type = 'MANAGER'
                 AND officer.is_active
           )
       )
    THEN
        RAISE EXCEPTION 'Manager is not authorized to return this TUG-8 transaction'
            USING ERRCODE = 'P0001';
    END IF;

    UPDATE public.transactions
    SET sig_warehouse_head_url = NULL,
        sig_inspector_url = NULL,
        sig_recipient_url = NULL,
        sig_approval_url = NULL,
        tug8_workflow_stage = 'warehouse_head',
        correction_stage = 'warehouse_head',
        correction_resume_status = 'DRAFT',
        status = 'NEEDS_CORRECTION',
        updated_at = timezone('utc'::text, now())
    WHERE id = v_transaction_id;
    INSERT INTO public.transaction_audit_events (
        transaction_id, actor_id, event_type, reason, previous_values, new_values
    )
    VALUES (
        v_transaction_id, v_actor_id, 'RETURN_FOR_CORRECTION', 'RETURN_FOR_CORRECTION: ' || v_reason,
        jsonb_build_object('status', v_transaction.status),
        jsonb_build_object('status', 'NEEDS_CORRECTION', 'workflow_stage', 'warehouse_head')
    );
    RETURN jsonb_build_object('id', v_transaction_id, 'status', 'NEEDS_CORRECTION', 'workflow_stage', 'warehouse_head');
END;
$function$;

REVOKE ALL ON FUNCTION public.initialize_tug8_workflow_v2() FROM PUBLIC;
REVOKE ALL ON FUNCTION public.record_tug8_signature_v2(jsonb) FROM PUBLIC;
REVOKE ALL ON FUNCTION public.return_tug8_transaction_for_correction_v2(jsonb) FROM PUBLIC;

DO $privileges$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'anon') THEN
        EXECUTE 'REVOKE ALL ON FUNCTION public.record_tug8_signature_v2(jsonb) FROM anon';
        EXECUTE 'REVOKE ALL ON FUNCTION public.return_tug8_transaction_for_correction_v2(jsonb) FROM anon';
        EXECUTE 'REVOKE ALL ON FUNCTION public.initialize_tug8_workflow_v2() FROM anon';
    END IF;
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'authenticated') THEN
        EXECUTE 'REVOKE ALL ON FUNCTION public.record_tug8_signature_v2(jsonb) FROM authenticated';
        EXECUTE 'REVOKE ALL ON FUNCTION public.return_tug8_transaction_for_correction_v2(jsonb) FROM authenticated';
        EXECUTE 'REVOKE ALL ON FUNCTION public.initialize_tug8_workflow_v2() FROM authenticated';
    END IF;
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'service_role') THEN
        EXECUTE 'GRANT EXECUTE ON FUNCTION public.record_tug8_signature_v2(jsonb) TO service_role';
        EXECUTE 'GRANT EXECUTE ON FUNCTION public.return_tug8_transaction_for_correction_v2(jsonb) TO service_role';
    END IF;
END
$privileges$;

COMMIT;

BEGIN;

CREATE OR REPLACE FUNCTION public.record_tug9_signature(payload jsonb)
RETURNS jsonb
LANGUAGE plpgsql
SET search_path TO 'public', 'pg_temp'
AS $function$
DECLARE
    v_transaction_id UUID := NULLIF(payload->>'transaction_id', '')::UUID;
    v_actor_id UUID := NULLIF(payload->>'actor_id', '')::UUID;
    v_stage TEXT := payload->>'stage';
    v_reference TEXT := payload->>'signature_reference';
    v_transaction public.transactions%ROWTYPE;
    v_actor_role TEXT;
    v_actor_warehouse_id UUID;
    v_target_warehouse_id UUID;
    v_column TEXT;
    v_next_stage TEXT;
    v_next_correction_stage TEXT;
    v_status public.transaction_status;
BEGIN
    IF v_stage IS NULL
       OR v_stage NOT IN ('approval', 'warehouse_head', 'inspector', 'recipient')
       OR v_reference IS NULL
       OR v_reference !~ ('^storage://transaction-signatures/' || v_transaction_id::TEXT || '/')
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
    IF v_transaction.doc_type <> 'TUG9_PEMAKAIAN'
       OR v_transaction.tug9_workflow_version <> 2
       OR v_transaction.status NOT IN ('DRAFT', 'NEEDS_CORRECTION')
       OR v_transaction.tug9_workflow_stage IS DISTINCT FROM v_stage
    THEN
        RAISE EXCEPTION 'Signature is not allowed at the current workflow stage'
            USING ERRCODE = 'P0001';
    END IF;
    IF v_transaction.status = 'NEEDS_CORRECTION'
       AND v_transaction.correction_stage IS DISTINCT FROM v_stage
    THEN
        RAISE EXCEPTION 'Correction signature does not match the active stage'
            USING ERRCODE = 'P0001';
    END IF;

    SELECT ou.warehouse_id INTO v_target_warehouse_id
    FROM public.operational_units AS ou
    WHERE ou.id = v_transaction.target_unit_id;
    IF v_target_warehouse_id IS NULL THEN
        RAISE EXCEPTION 'Target unit warehouse is unavailable' USING ERRCODE = 'P0001';
    END IF;

    SELECT user_role.role_key, user_account.primary_warehouse_id
    INTO v_actor_role, v_actor_warehouse_id
    FROM public.users AS user_account
    JOIN public.roles AS user_role ON user_role.id = user_account.role_id
    WHERE user_account.id = v_actor_id
      AND user_account.is_active;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'Active signer account was not found' USING ERRCODE = 'P0001';
    END IF;

    IF v_stage = 'approval' AND (
        v_actor_role <> 'manager'
        OR (
            v_actor_warehouse_id IS DISTINCT FROM v_target_warehouse_id
            AND NOT (
                public.manager_has_tug9_work_assignment(
                    v_actor_id,
                    v_target_warehouse_id,
                    v_transaction.work_name
                )
                OR public.manager_has_tug9_work_assignment(
                    v_actor_id,
                    v_transaction.source_warehouse_id,
                    v_transaction.work_name
                )
            )
        )
    ) THEN
        RAISE EXCEPTION 'Manager is not assigned to this target warehouse and work type'
            USING ERRCODE = 'P0001';
    ELSIF v_stage = 'warehouse_head' AND (
        v_actor_role <> 'pic_gudang'
        OR NOT EXISTS (
            SELECT 1
            FROM public.transaction_workflow_approvers AS approver
            WHERE approver.doc_type = 'TUG9_PEMAKAIAN'
              AND approver.stage = 'warehouse_head'
              AND approver.warehouse_id = v_transaction.source_warehouse_id
              AND approver.user_id = v_actor_id
              AND approver.is_active
        )
    ) THEN
        RAISE EXCEPTION 'Account is not assigned as the TUG 9 warehouse head' USING ERRCODE = 'P0001';
    ELSIF v_stage = 'inspector' AND (
        v_actor_role <> 'pemeriksa'
        OR NOT EXISTS (
            SELECT 1
            FROM public.warehouse_officers AS officer
            WHERE officer.warehouse_id = v_transaction.source_warehouse_id
              AND officer.user_id = v_actor_id
              AND officer.position_type = 'PEMERIKSA'
              AND officer.is_active
        )
    ) THEN
        RAISE EXCEPTION 'Account is not an active inspector for the source warehouse' USING ERRCODE = 'P0001';
    ELSIF v_stage = 'recipient' AND (
        v_actor_role <> 'lapangan'
        OR (
            v_actor_warehouse_id IS DISTINCT FROM v_target_warehouse_id
            AND v_actor_warehouse_id IS DISTINCT FROM v_transaction.source_warehouse_id
        )
    ) THEN
        RAISE EXCEPTION 'Account is not an active recipient for the source or target unit warehouse'
            USING ERRCODE = 'P0001';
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
    v_status := CASE WHEN v_next_stage = 'ready'
        THEN 'APPROVED'::public.transaction_status
        ELSE v_transaction.status
    END;
    v_next_correction_stage := CASE WHEN v_status = 'NEEDS_CORRECTION'
        THEN v_next_stage
        ELSE NULL
    END;

    EXECUTE format(
        'UPDATE public.transactions SET %I = $1, tug9_workflow_stage = $2, status = $3, correction_stage = $4, correction_resume_status = CASE WHEN $3 = ''NEEDS_CORRECTION''::public.transaction_status THEN ''DRAFT''::public.transaction_status ELSE NULL END, updated_at = timezone(''utc''::TEXT, now()) WHERE id = $5',
        v_column
    ) USING v_reference, v_next_stage, v_status, v_next_correction_stage, v_transaction_id;

    INSERT INTO public.transaction_audit_events (
        transaction_id, actor_id, event_type, reason, previous_values, new_values
    )
    VALUES (
        v_transaction_id, v_actor_id, 'SIGNED', v_stage,
        jsonb_build_object('workflow_stage', v_stage, 'status', v_transaction.status),
        jsonb_build_object('signature', v_reference, 'workflow_stage', v_next_stage, 'status', v_status)
    );

    RETURN jsonb_build_object(
        'id', v_transaction_id,
        'stage', v_stage,
        'workflow_stage', v_next_stage,
        'status', v_status
    );
END;
$function$;

CREATE OR REPLACE FUNCTION public.initialize_tug9_manager_last_order()
RETURNS trigger
LANGUAGE plpgsql
SET search_path TO 'public', 'pg_temp'
AS $function$
BEGIN
    IF NEW.doc_type = 'TUG9_PEMAKAIAN'
       AND NEW.tug9_workflow_version = 2
       AND NEW.sig_approval_url IS NULL
       AND NEW.sig_warehouse_head_url IS NULL
       AND NEW.sig_inspector_url IS NULL
       AND NEW.sig_recipient_url IS NULL
    THEN
        IF NEW.tug9_workflow_stage = 'approval' THEN
            NEW.tug9_workflow_stage := 'warehouse_head';
        END IF;
        IF NEW.correction_stage = 'approval' THEN
            NEW.correction_stage := 'warehouse_head';
        END IF;
    END IF;
    RETURN NEW;
END;
$function$;

DROP TRIGGER IF EXISTS trg_initialize_tug9_manager_last_order ON public.transactions;
CREATE TRIGGER trg_initialize_tug9_manager_last_order
BEFORE INSERT OR UPDATE OF doc_type, tug9_workflow_version, tug9_workflow_stage, correction_stage,
    sig_approval_url, sig_warehouse_head_url, sig_inspector_url, sig_recipient_url
ON public.transactions
FOR EACH ROW
EXECUTE FUNCTION public.initialize_tug9_manager_last_order();

UPDATE public.transactions
SET tug9_workflow_stage = 'warehouse_head',
    correction_stage = CASE WHEN status = 'NEEDS_CORRECTION' THEN 'warehouse_head' ELSE correction_stage END
WHERE doc_type = 'TUG9_PEMAKAIAN'
  AND tug9_workflow_version = 2
  AND tug9_workflow_stage = 'approval'
  AND sig_approval_url IS NULL
  AND sig_warehouse_head_url IS NULL
  AND sig_inspector_url IS NULL
  AND sig_recipient_url IS NULL;

COMMIT;

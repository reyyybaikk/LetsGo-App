BEGIN;

CREATE OR REPLACE FUNCTION public.record_tug34_signature_v2(payload jsonb)
RETURNS jsonb
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path TO 'public', 'pg_temp'
AS $function$
DECLARE
    v_actor_id uuid := NULLIF(payload->>'actor_id', '')::uuid;
    v_transaction_id uuid := NULLIF(payload->>'transaction_id', '')::uuid;
    v_stage text := payload->>'stage';
    v_username text;
    v_role text;
    v_warehouse_id uuid;
    v_position text;
BEGIN
    SELECT lower(btrim(account.username)), role.role_key, tx.target_warehouse_id
    INTO v_username, v_role, v_warehouse_id
    FROM public.users AS account
    JOIN public.roles AS role ON role.id = account.role_id
    JOIN public.transactions AS tx ON tx.id = v_transaction_id
    WHERE account.id = v_actor_id
      AND account.is_active
      AND tx.doc_type = 'TUG3_4_PENERIMAAN'
      AND tx.tug9_workflow_version = 2;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'Active TUG-3/4 signer account was not found' USING ERRCODE = 'P0001';
    END IF;

    IF v_stage = 'warehouse_head' THEN
        IF v_username IS DISTINCT FROM 'sofyan.hartopo'
           OR v_role IS DISTINCT FROM 'pic_gudang'
           OR NOT (
               v_warehouse_id IS NOT NULL
               AND (
                   EXISTS (
                       SELECT 1 FROM public.users AS account
                       WHERE account.id = v_actor_id
                         AND account.primary_warehouse_id = v_warehouse_id
                   )
                   OR EXISTS (
                       SELECT 1 FROM public.warehouse_officers AS officer
                       WHERE officer.user_id = v_actor_id
                         AND officer.warehouse_id = v_warehouse_id
                         AND officer.position_type = 'PIC_GUDANG'
                         AND officer.is_active
                   )
                   OR EXISTS (
                       SELECT 1 FROM public.global_warehouse_officer_roles AS global_role
                       WHERE global_role.user_id = v_actor_id
                         AND global_role.position_type = 'PIC_GUDANG'
                         AND global_role.is_active
                   )
               )
           )
        THEN
            RAISE EXCEPTION 'TUG-3/4 warehouse head must be assigned Sofyan Hartopo' USING ERRCODE = 'P0001';
        END IF;
    ELSIF v_stage = 'recipient' THEN
        IF v_role IS DISTINCT FROM 'pic_gudang'
           OR NOT EXISTS (
               SELECT 1
               FROM public.users AS account
               WHERE account.id = v_actor_id
                 AND account.is_active
                 AND (
                     account.primary_warehouse_id = v_warehouse_id
                     OR EXISTS (
                         SELECT 1 FROM public.warehouse_officers AS officer
                         WHERE officer.user_id = v_actor_id
                           AND officer.warehouse_id = v_warehouse_id
                           AND officer.position_type = 'PIC_GUDANG'
                           AND officer.is_active
                     )
                     OR EXISTS (
                         SELECT 1 FROM public.global_warehouse_officer_roles AS global_role
                         WHERE global_role.user_id = v_actor_id
                           AND global_role.position_type = 'PIC_GUDANG'
                           AND global_role.is_active
                     )
                 )
           )
        THEN
            RAISE EXCEPTION 'TUG-3/4 recipient must be an assigned PIC Gudang' USING ERRCODE = 'P0001';
        END IF;
    ELSIF v_username = 'norman' THEN
        v_position := CASE v_stage
            WHEN 'inspector' THEN 'PEMERIKSA'
            WHEN 'approval' THEN 'MANAGER'
            ELSE NULL
        END;
        IF v_stage = 'warehouse_head'
           OR (v_stage = 'inspector' AND v_role IS DISTINCT FROM 'pemeriksa')
           OR (v_stage = 'approval' AND v_role IS DISTINCT FROM 'manager')
           OR v_stage NOT IN ('inspector', 'approval')
           OR NOT EXISTS (
               SELECT 1 FROM public.warehouse_officers AS officer
               WHERE officer.user_id = v_actor_id
                 AND officer.warehouse_id = v_warehouse_id
                 AND officer.is_active
                 AND (v_position IS NULL OR officer.position_type = v_position)
           )
        THEN
            RAISE EXCEPTION 'Norman requires an active local TUG-3/4 warehouse assignment' USING ERRCODE = 'P0001';
        END IF;
    END IF;

    RETURN public.record_tug34_signature_v2_unrestricted(payload);
END;
$function$;

COMMIT;

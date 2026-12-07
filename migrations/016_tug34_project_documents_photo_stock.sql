BEGIN;

ALTER TABLE public.transactions
    ADD COLUMN IF NOT EXISTS project_category text,
    ADD COLUMN IF NOT EXISTS tug34_stock_posted_at timestamptz,
    ADD COLUMN IF NOT EXISTS pdf_tug3_url text,
    ADD COLUMN IF NOT EXISTS wa_notification_status text,
    ADD COLUMN IF NOT EXISTS wa_last_sent_at timestamptz;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM pg_constraint
        WHERE conrelid = 'public.transactions'::regclass
          AND conname = 'transactions_tug34_project_category_check'
    ) THEN
        ALTER TABLE public.transactions
            ADD CONSTRAINT transactions_tug34_project_category_check
            CHECK (
                project_category IS NULL
                OR project_category IN ('KIT_AMC', 'DISTRIBUSI', 'GI_GP')
            );
    END IF;
END;
$$;

-- Existing published TUG-3/4 rows were already posted by the status trigger.
-- Do not replay old drafts merely because they already have photographs.
UPDATE public.transactions
SET tug34_stock_posted_at = COALESCE(updated_at, now())
WHERE doc_type = 'TUG3_4_PENERIMAAN'
  AND tug34_stock_posted_at IS NULL
  AND (
      status = 'COMPLETED'
      OR (status = 'APPROVED' AND NOT COALESCE(requires_publication, false))
  );

CREATE OR REPLACE FUNCTION public.update_inventory_on_transaction()
RETURNS trigger
LANGUAGE plpgsql
SET search_path TO 'public', 'pg_temp'
AS $function$
DECLARE
    t_item record;
    v_warehouse_id uuid;
    v_delta numeric(12, 2);
    v_posting_factor numeric(3, 0);
    v_new_posted boolean;
    v_old_posted boolean;
BEGIN
    IF TG_OP <> 'UPDATE' OR NEW.status = OLD.status THEN
        RETURN NEW;
    END IF;

    -- TUG-3/4 is posted by the evidence-photo trigger below, not by status.
    IF NEW.doc_type = 'TUG3_4_PENERIMAAN' THEN
        RETURN NEW;
    END IF;

    IF COALESCE(NEW.requires_publication, false) THEN
        v_new_posted := NEW.status = 'COMPLETED';
        v_old_posted := OLD.status = 'COMPLETED';
    ELSE
        v_new_posted := NEW.status IN ('APPROVED', 'COMPLETED');
        v_old_posted := OLD.status IN ('APPROVED', 'COMPLETED');
    END IF;

    IF v_new_posted AND NOT v_old_posted THEN
        v_posting_factor := 1;
    ELSIF v_old_posted AND NOT v_new_posted THEN
        v_posting_factor := -1;
    ELSE
        RETURN NEW;
    END IF;

    FOR t_item IN
        SELECT item_id, quantity
        FROM public.transaction_items
        WHERE transaction_id = NEW.id
    LOOP
        IF NEW.doc_type IN ('TUG81_MUTASI_MASUK', 'TUG10_RETURN') THEN
            v_warehouse_id := COALESCE(NEW.target_warehouse_id, NEW.source_warehouse_id);
            v_delta := t_item.quantity * v_posting_factor;
        ELSIF NEW.doc_type IN ('TUG8_MUTASI_KELUAR', 'TUG9_PEMAKAIAN') THEN
            v_warehouse_id := NEW.source_warehouse_id;
            v_delta := -t_item.quantity * v_posting_factor;
        ELSE
            CONTINUE;
        END IF;

        IF v_warehouse_id IS NULL THEN
            RAISE EXCEPTION 'Transaksi % tidak memiliki gudang untuk posting stok', NEW.id;
        END IF;

        INSERT INTO public.inventories (warehouse_id, item_id, current_stock, last_updated)
        VALUES (v_warehouse_id, t_item.item_id, v_delta, now())
        ON CONFLICT (warehouse_id, item_id)
        DO UPDATE SET
            current_stock = public.inventories.current_stock + EXCLUDED.current_stock,
            last_updated = now();
    END LOOP;

    RETURN NEW;
END;
$function$;

CREATE OR REPLACE FUNCTION public.post_tug34_inventory_after_photos()
RETURNS trigger
LANGUAGE plpgsql
SET search_path TO 'public', 'pg_temp'
AS $function$
DECLARE
    t_item record;
BEGIN
    IF NEW.doc_type <> 'TUG3_4_PENERIMAAN'
       OR NULLIF(btrim(NEW.photo_item_url), '') IS NULL
       OR NULLIF(btrim(NEW.photo_delivery_order_url), '') IS NULL
       OR NEW.tug34_stock_posted_at IS NOT NULL
    THEN
        RETURN NEW;
    END IF;

    IF NEW.target_warehouse_id IS NULL THEN
        RAISE EXCEPTION 'Gudang penerima diperlukan sebelum stok TUG-3/4 diposting';
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM public.transaction_items WHERE transaction_id = NEW.id
    ) THEN
        RAISE EXCEPTION 'Item penerimaan diperlukan sebelum stok TUG-3/4 diposting';
    END IF;

    FOR t_item IN
        SELECT item_id, quantity
        FROM public.transaction_items
        WHERE transaction_id = NEW.id
    LOOP
        INSERT INTO public.inventories (warehouse_id, item_id, current_stock, last_updated)
        VALUES (NEW.target_warehouse_id, t_item.item_id, t_item.quantity, now())
        ON CONFLICT (warehouse_id, item_id)
        DO UPDATE SET
            current_stock = public.inventories.current_stock + EXCLUDED.current_stock,
            last_updated = now();
    END LOOP;

    UPDATE public.transactions
    SET tug34_stock_posted_at = timezone('utc'::text, now())
    WHERE id = NEW.id
      AND tug34_stock_posted_at IS NULL;

    RETURN NEW;
END;
$function$;

DROP TRIGGER IF EXISTS trg_post_tug34_inventory_after_photos ON public.transactions;
CREATE TRIGGER trg_post_tug34_inventory_after_photos
AFTER UPDATE OF photo_item_url, photo_delivery_order_url ON public.transactions
FOR EACH ROW
EXECUTE FUNCTION public.post_tug34_inventory_after_photos();

CREATE OR REPLACE FUNCTION public.prevent_posted_tug34_item_changes()
RETURNS trigger
LANGUAGE plpgsql
SET search_path TO 'public', 'pg_temp'
AS $function$
DECLARE
    v_transaction_id uuid;
    v_stock_posted_at timestamptz;
BEGIN
    v_transaction_id := CASE WHEN TG_OP = 'DELETE' THEN OLD.transaction_id ELSE NEW.transaction_id END;

    SELECT tug34_stock_posted_at
    INTO v_stock_posted_at
    FROM public.transactions
    WHERE id = v_transaction_id
      AND doc_type = 'TUG3_4_PENERIMAAN';

    IF v_stock_posted_at IS NOT NULL THEN
        RAISE EXCEPTION 'Item TUG-3/4 tidak dapat diubah setelah stok diposting';
    END IF;

    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END;
$function$;

DROP TRIGGER IF EXISTS trg_prevent_posted_tug34_item_changes ON public.transaction_items;
CREATE TRIGGER trg_prevent_posted_tug34_item_changes
BEFORE INSERT OR UPDATE OR DELETE ON public.transaction_items
FOR EACH ROW
EXECUTE FUNCTION public.prevent_posted_tug34_item_changes();

CREATE OR REPLACE FUNCTION public.prevent_posted_tug34_warehouse_change()
RETURNS trigger
LANGUAGE plpgsql
SET search_path TO 'public', 'pg_temp'
AS $function$
BEGIN
    IF OLD.doc_type = 'TUG3_4_PENERIMAAN'
       AND OLD.tug34_stock_posted_at IS NOT NULL
       AND NEW.target_warehouse_id IS DISTINCT FROM OLD.target_warehouse_id
    THEN
        RAISE EXCEPTION 'Gudang penerimaan tidak dapat diubah setelah stok TUG-3/4 diposting';
    END IF;
    RETURN NEW;
END;
$function$;

DROP TRIGGER IF EXISTS trg_prevent_posted_tug34_warehouse_change ON public.transactions;
CREATE TRIGGER trg_prevent_posted_tug34_warehouse_change
BEFORE UPDATE OF target_warehouse_id ON public.transactions
FOR EACH ROW
EXECUTE FUNCTION public.prevent_posted_tug34_warehouse_change();

COMMIT;

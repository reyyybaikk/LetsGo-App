-- ============================================================================
-- LetsGo Backend - Pemulihan trigger posting stok
-- ============================================================================
-- MASALAH YANG DIPERBAIKI
--
-- Fungsi public.update_inventory_on_transaction() sudah ada di database dan
-- badannya benar (memperhitungkan requires_publication), TETAPI trigger yang
-- memanggilnya pada tabel `transactions` tidak pernah terpasang. Akibatnya
-- perpindahan status transaksi ke APPROVED/COMPLETED tidak pernah mengubah
-- stok, dan saldo inventories menjadi tidak konsisten dengan buku transaksi.
--
-- Sebagai gantinya, versi Go sebelumnya menyesuaikan stok secara manual saat
-- transaksi DIBUAT. Itu keliru karena:
--   1. Stok bertambah/berkurang sebelum dokumen disetujui.
--   2. Nilainya di-clamp dengan GREATEST(0, ...) sehingga kehilangan selisih.
--   3. Bila trigger nanti diaktifkan, akan terjadi pencatatan ganda.
--
-- Migrasi ini memasang trigger yang hilang dan membuang trigger keliru pada
-- tabel transaction_items (trigger itu memakai fungsi yang membaca NEW.status,
-- kolom yang tidak ada pada transaction_items).
-- ============================================================================

BEGIN;

-- 1. Buang trigger keliru pada transaction_items bila ada.
DROP TRIGGER IF EXISTS trg_update_inventory ON public.transaction_items;

-- 2. Pastikan fungsi trigger memakai definisi yang benar.
--    Definisi berikut sama dengan yang sudah ada di database namun ditulis
--    ulang agar migrasi ini idempoten dan dapat dijalankan pada database baru.
CREATE OR REPLACE FUNCTION public.update_inventory_on_transaction()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path TO 'public', 'pg_temp'
AS $function$
DECLARE
    t_item RECORD;
    v_warehouse_id UUID;
    v_delta NUMERIC(12, 2);
    v_posting_factor NUMERIC(3, 0);
    v_new_posted BOOLEAN;
    v_old_posted BOOLEAN;
BEGIN
    IF TG_OP <> 'UPDATE' THEN
        RETURN NEW;
    END IF;

    IF NEW.status = OLD.status THEN
        RETURN NEW;
    END IF;

    -- Transaksi yang menunggu publikasi baru memposting stok saat COMPLETED.
    IF COALESCE(NEW.requires_publication, FALSE) THEN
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
        IF NEW.doc_type IN ('TUG3_4_PENERIMAAN', 'TUG81_MUTASI_MASUK', 'TUG10_RETURN') THEN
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

-- 3. Pasang trigger yang hilang.
DROP TRIGGER IF EXISTS trg_update_inventory_on_transaction ON public.transactions;
CREATE TRIGGER trg_update_inventory_on_transaction
AFTER UPDATE OF status ON public.transactions
FOR EACH ROW
WHEN (OLD.status IS DISTINCT FROM NEW.status)
EXECUTE FUNCTION public.update_inventory_on_transaction();

COMMIT;

-- Verifikasi: trigger harus muncul pada tabel transactions.
SELECT c.relname AS tabel, t.tgname AS trigger
FROM pg_trigger t
JOIN pg_class c ON c.oid = t.tgrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = 'public'
  AND c.relname IN ('transactions', 'transaction_items')
  AND NOT t.tgisinternal
ORDER BY 1, 2;

-- ============================================================================
-- LetsGo Backend - Indeks performa
-- ============================================================================
-- Berkas ini hanya berisi pernyataan DDL yang idempoten (aman dijalankan
-- berulang). Versi sebelumnya menunjuk berkas yang tidak ada sehingga perintah
-- `apply-indexes` selalu gagal.
--
-- CATATAN: berkas referensi `database_optimization_ready.sql` sengaja TIDAK
-- dipakai karena memuat query audit (SELECT) dan definisi fungsi yang rusak
-- (INTO STRICT tanpa perhitungan nilai), sehingga tidak dapat dijalankan
-- sebagai satu skrip.
-- ============================================================================

-- ---------------------------------------------------------------------------
-- 1. Pengguna dan pembatasan unit kerja
-- ---------------------------------------------------------------------------
CREATE INDEX IF NOT EXISTS idx_users_role_id ON public.users (role_id);
CREATE INDEX IF NOT EXISTS idx_users_primary_warehouse ON public.users (primary_warehouse_id);
CREATE INDEX IF NOT EXISTS idx_users_active_warehouse ON public.users (is_active, primary_warehouse_id);

-- ---------------------------------------------------------------------------
-- 2. Inventori dan material
-- ---------------------------------------------------------------------------
CREATE INDEX IF NOT EXISTS idx_inventories_warehouse_item ON public.inventories (warehouse_id, item_id);
CREATE INDEX IF NOT EXISTS idx_inventories_current_stock ON public.inventories (current_stock);
CREATE INDEX IF NOT EXISTS idx_inventories_reorder ON public.inventories (warehouse_id, procurement_request DESC);
CREATE INDEX IF NOT EXISTS idx_inventories_safety_stock ON public.inventories (warehouse_id, current_stock, safety_stock);

CREATE INDEX IF NOT EXISTS idx_items_category ON public.items (category_id);
CREATE INDEX IF NOT EXISTS idx_items_active_code ON public.items (is_active, item_code);
CREATE INDEX IF NOT EXISTS idx_items_barcode ON public.items (barcode);

-- Pencarian teks parsial (dipakai fitur pencarian dan pemindai).
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE INDEX IF NOT EXISTS idx_items_name_trgm ON public.items USING gin (name gin_trgm_ops);
CREATE INDEX IF NOT EXISTS idx_items_code_trgm ON public.items USING gin (item_code gin_trgm_ops);

-- ---------------------------------------------------------------------------
-- 3. Transaksi
-- ---------------------------------------------------------------------------
CREATE INDEX IF NOT EXISTS idx_transactions_source_status_date
    ON public.transactions (source_warehouse_id, status, transaction_date DESC);
CREATE INDEX IF NOT EXISTS idx_transactions_target_status_date
    ON public.transactions (target_warehouse_id, status, transaction_date DESC);
CREATE INDEX IF NOT EXISTS idx_transactions_doc_type_status
    ON public.transactions (doc_type, status);
CREATE INDEX IF NOT EXISTS idx_transactions_doc_number ON public.transactions (doc_number);
CREATE INDEX IF NOT EXISTS idx_transactions_created_at ON public.transactions (created_at DESC);

CREATE INDEX IF NOT EXISTS idx_transaction_items_transaction ON public.transaction_items (transaction_id);
CREATE INDEX IF NOT EXISTS idx_transaction_items_item ON public.transaction_items (item_id);

-- ---------------------------------------------------------------------------
-- 4. Stok opname, petugas, dan unit operasional
-- ---------------------------------------------------------------------------
CREATE INDEX IF NOT EXISTS idx_stock_opnames_warehouse_date
    ON public.stock_opnames (warehouse_id, opname_date DESC);
CREATE INDEX IF NOT EXISTS idx_stock_opname_items_header
    ON public.stock_opname_items (stock_opname_id);

CREATE INDEX IF NOT EXISTS idx_warehouse_officers_warehouse
    ON public.warehouse_officers (warehouse_id, is_active);
CREATE INDEX IF NOT EXISTS idx_warehouse_officers_position
    ON public.warehouse_officers (position_type, is_active);

CREATE INDEX IF NOT EXISTS idx_operational_units_warehouse
    ON public.operational_units (warehouse_id);
CREATE INDEX IF NOT EXISTS idx_contracts_type_date
    ON public.contracts (contract_type, contract_date DESC);

-- MANUAL TEST SCRIPT ONLY. Do not run with the ordered migration command.
-- Mengarahkan seluruh nomor telepon default/master dan data penerima aktif
-- ke nomor testing 6283149491190 agar semua pengiriman tidak menghubungi pihak nyata.
-- Jangan jalankan migration ini pada database staging/produksi.

BEGIN;

DO $$
DECLARE
    test_phone text := '6283149491190';
    test_phone_e164 text := '+6283149491190';
BEGIN
    IF to_regclass('public.users') IS NOT NULL THEN
        UPDATE public.users
        SET phone_number = test_phone;
    END IF;

    IF to_regclass('public.vendors') IS NOT NULL THEN
        UPDATE public.vendors
        SET phone = test_phone;
    END IF;

    IF to_regclass('public.warehouse_officers') IS NOT NULL THEN
        UPDATE public.warehouse_officers
        SET phone_number = test_phone;
    END IF;

    IF to_regclass('public.recipients') IS NOT NULL THEN
        UPDATE public.recipients
        SET phone_e164 = test_phone_e164
        WHERE is_active;
    END IF;

    IF to_regclass('public.transactions') IS NOT NULL THEN
        UPDATE public.transactions
        SET recipient_phone = test_phone
        WHERE recipient_phone IS NOT NULL
           OR recipient_name IS NOT NULL;
    END IF;

    -- Tabel kompatibilitas letsgo_v2 bila masih dipakai.
    IF to_regclass('letsgo_v2.users') IS NOT NULL THEN
        UPDATE letsgo_v2.users
        SET phone_number = test_phone;
    END IF;

    IF to_regclass('letsgo_v2.vendors') IS NOT NULL THEN
        UPDATE letsgo_v2.vendors
        SET phone = test_phone;
    END IF;

    IF to_regclass('letsgo_v2.warehouse_officers') IS NOT NULL THEN
        UPDATE letsgo_v2.warehouse_officers
        SET phone_number = test_phone;
    END IF;

    -- Batalkan undangan penerima lama agar undangan lama tidak tertaut ke
    -- nomor lama di recipient_phone_hash; ini mencegah sesi testing dipakai
    -- dengan sesi/OTP yang berasal dari data nyata.
    IF to_regclass('public.recipient_signing_sessions') IS NOT NULL THEN
        UPDATE public.recipient_signing_sessions
        SET is_active = false,
            revoked_at = COALESCE(revoked_at, now())
        WHERE is_active;
    END IF;
END;
$$;

COMMIT;

-- Menambahkan 'RECIPIENT_SIGNING_LINK_CREATED' ke check constraint transaction_audit_events_event_type_check
ALTER TABLE public.transaction_audit_events
    DROP CONSTRAINT IF EXISTS transaction_audit_events_event_type_check;

ALTER TABLE public.transaction_audit_events
    ADD CONSTRAINT transaction_audit_events_event_type_check
    CHECK ((event_type)::text = ANY ((ARRAY[
        'UPDATED'::character varying,
        'CANCELLED'::character varying,
        'SIGNED'::character varying,
        'STATUS_CHANGED'::character varying,
        'PUBLISHED'::character varying,
        'RECIPIENT_SIGNING_LINK_CREATED'::character varying
    ])::text[]));

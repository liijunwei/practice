UPDATE events
SET payload = payload || jsonb_build_object('event_type', event_type)
WHERE NOT (payload ? 'event_type');

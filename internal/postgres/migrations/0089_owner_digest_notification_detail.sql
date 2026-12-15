-- The daily owner digest carries its plain Danish summary in the audit
-- detail, and notification deliveries for that action include it so existing
-- notification destinations can show the summary.
CREATE OR REPLACE FUNCTION queue_notification_deliveries() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  destination record;
  delivery_id uuid;
  delivery_payload jsonb;
BEGIN
  delivery_payload := jsonb_build_object(
    'event_id', NEW.id,
    'action', NEW.action,
    'aggregate_type', NEW.aggregate_type,
    'aggregate_id', NEW.aggregate_id,
    'occurred_at', NEW.occurred_at
  );
  IF NEW.action = 'notice.owner_digest' AND NEW.detail IS NOT NULL THEN
    delivery_payload := delivery_payload || jsonb_build_object('detail', NEW.detail);
  END IF;
  FOR destination IN
    SELECT id FROM notification_destinations
    WHERE enabled AND (events ? NEW.action OR events ? '*')
  LOOP
    delivery_id := gen_random_uuid();
    INSERT INTO notification_deliveries(id,destination_id,audit_event_id,payload,state,created_at)
      VALUES(delivery_id,destination.id,NEW.id,delivery_payload,'pending',NEW.occurred_at)
      ON CONFLICT(destination_id,audit_event_id) DO NOTHING;
    IF FOUND THEN
      INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at)
        VALUES(gen_random_uuid(),'notification_delivery',delivery_id,1,'notification.deliver_requested',jsonb_build_object('delivery_id',delivery_id),NEW.occurred_at,NEW.occurred_at)
        ON CONFLICT DO NOTHING;
    END IF;
  END LOOP;
  RETURN NEW;
END $$;

DROP TRIGGER IF EXISTS no_update_trade_events ON trade_events;
DROP FUNCTION IF EXISTS prevent_event_mutation();
DROP TABLE IF EXISTS trade_events;

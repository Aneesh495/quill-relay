CREATE TABLE sandbox_calls (
    sequence bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    account text NOT NULL,
    delivery_key text NOT NULL,
    body_hash text NOT NULL,
    called_at timestamptz NOT NULL,
    outcome text NOT NULL CHECK (outcome IN ('accepted', 'rate_limited'))
);
CREATE INDEX sandbox_calls_account ON sandbox_calls(account, sequence);
CREATE INDEX outbox_upcoming ON outbox(account, due) WHERE state='queued';
CREATE TRIGGER immutable_row BEFORE UPDATE OR DELETE ON sandbox_calls
FOR EACH ROW EXECUTE FUNCTION quill_immutable();

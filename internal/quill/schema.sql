CREATE TABLE IF NOT EXISTS accounts (
    id text PRIMARY KEY,
    revision integer NOT NULL CHECK (revision >= 1),
    policy jsonb NOT NULL
);
CREATE TABLE IF NOT EXISTS provider_switch (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    paused boolean NOT NULL
);
INSERT INTO provider_switch (paused) VALUES (false) ON CONFLICT DO NOTHING;
CREATE TABLE IF NOT EXISTS consent (
    account text NOT NULL REFERENCES accounts(id),
    actor text NOT NULL,
    allowed boolean NOT NULL,
    at timestamptz NOT NULL,
    PRIMARY KEY (account, actor)
);
CREATE TABLE IF NOT EXISTS interactions (
    account text NOT NULL REFERENCES accounts(id),
    id text NOT NULL,
    actor text NOT NULL,
    invited boolean NOT NULL,
    at timestamptz NOT NULL,
    PRIMARY KEY (account, id)
);
CREATE TABLE IF NOT EXISTS sources (
    account text NOT NULL REFERENCES accounts(id),
    digest text NOT NULL,
    source_id text NOT NULL,
    captured_at timestamptz NOT NULL,
    snapshot jsonb NOT NULL,
    PRIMARY KEY (account, digest)
);
CREATE TABLE IF NOT EXISTS drafts (
    account text NOT NULL REFERENCES accounts(id),
    id text NOT NULL,
    version integer NOT NULL CHECK (version >= 1),
    body jsonb NOT NULL,
    at timestamptz NOT NULL,
    PRIMARY KEY (account, id, version)
);
CREATE TABLE IF NOT EXISTS approvals (
    account text NOT NULL,
    draft text NOT NULL,
    version integer NOT NULL,
    reviewer text NOT NULL,
    at timestamptz NOT NULL,
    PRIMARY KEY (account, draft, version),
    FOREIGN KEY (account, draft, version) REFERENCES drafts(account, id, version)
);
CREATE TABLE IF NOT EXISTS outbox (
    account text NOT NULL,
    id text NOT NULL,
    draft text NOT NULL,
    version integer NOT NULL,
    due timestamptz NOT NULL,
    next_at timestamptz NOT NULL,
    state text NOT NULL CHECK (state IN ('queued', 'unknown', 'sent', 'held', 'cancelled')),
    reason text NOT NULL,
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    delivery_key text NOT NULL UNIQUE,
    receipt text NOT NULL DEFAULT '',
    fence bigint NOT NULL DEFAULT 0,
    attempt_at timestamptz,
    content_key text NOT NULL,
    interaction text NOT NULL,
    PRIMARY KEY (account, id),
    FOREIGN KEY (account, draft, version) REFERENCES drafts(account, id, version)
);
CREATE INDEX IF NOT EXISTS outbox_work ON outbox(account, next_at, id) WHERE state IN ('queued', 'unknown');
CREATE INDEX IF NOT EXISTS outbox_content ON outbox(account, content_key) WHERE state IN ('sent', 'unknown');
CREATE INDEX IF NOT EXISTS outbox_interaction ON outbox(account, interaction) WHERE state IN ('sent', 'unknown') AND interaction <> '';
CREATE INDEX IF NOT EXISTS outbox_sent ON outbox(account, attempt_at) WHERE state IN ('sent', 'unknown');
CREATE TABLE IF NOT EXISTS timeline (
    sequence bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    account text NOT NULL REFERENCES accounts(id),
    action text NOT NULL,
    at timestamptz NOT NULL,
    kind text NOT NULL,
    detail jsonb NOT NULL
);
CREATE INDEX IF NOT EXISTS timeline_account ON timeline(account, sequence);
CREATE TABLE IF NOT EXISTS series (
    account text NOT NULL,
    id text NOT NULL,
    draft text NOT NULL,
    version integer NOT NULL,
    cursor_at timestamptz NOT NULL,
    active boolean NOT NULL DEFAULT true,
    PRIMARY KEY(account, id),
    FOREIGN KEY (account, draft, version) REFERENCES drafts(account, id, version)
);
-- The simulated external system commits independently of the outbox.
CREATE TABLE IF NOT EXISTS sandbox_receipts (
    delivery_key text PRIMARY KEY,
    account text NOT NULL,
    provider_id text NOT NULL UNIQUE,
    body_hash text NOT NULL,
    accepted_at timestamptz NOT NULL
);
CREATE OR REPLACE FUNCTION quill_immutable() RETURNS trigger LANGUAGE plpgsql AS
$$ BEGIN RAISE EXCEPTION 'quill immutable relation: %', TG_TABLE_NAME; END $$;
DO $$
DECLARE relation text;
BEGIN
    FOREACH relation IN ARRAY ARRAY['timeline','drafts','approvals','sources','interactions','sandbox_receipts']
    LOOP
        IF NOT EXISTS (SELECT 1 FROM pg_trigger WHERE tgrelid = relation::regclass AND tgname = 'immutable_row') THEN
            EXECUTE format('CREATE TRIGGER immutable_row BEFORE UPDATE OR DELETE ON %I FOR EACH ROW EXECUTE FUNCTION quill_immutable()', relation);
        END IF;
    END LOOP;
END $$;

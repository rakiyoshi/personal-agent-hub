CREATE TABLE messages (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    sender     text NOT NULL,
    recipient  text NOT NULL,
    body       text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    acked_at   timestamptz
);

CREATE INDEX messages_unacked_idx ON messages (recipient, id) WHERE acked_at IS NULL;

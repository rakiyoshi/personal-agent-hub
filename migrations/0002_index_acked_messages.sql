CREATE INDEX messages_acked_idx ON messages (acked_at) WHERE acked_at IS NOT NULL;

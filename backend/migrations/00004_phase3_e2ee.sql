-- +goose Up
-- +goose StatementBegin

CREATE TABLE user_devices (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    device_label TEXT NOT NULL DEFAULT '' CHECK (char_length(device_label) <= 64),
    identity_pub_key BYTEA NOT NULL CHECK (octet_length(identity_pub_key) BETWEEN 32 AND 4096),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked_at TIMESTAMPTZ
);

CREATE INDEX idx_user_devices_active_user
    ON user_devices (user_id)
    WHERE revoked_at IS NULL;

CREATE TABLE e2ee_key_packages (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    device_id UUID NOT NULL REFERENCES user_devices(id) ON DELETE CASCADE,
    key_package BYTEA NOT NULL CHECK (octet_length(key_package) BETWEEN 32 AND 16384),
    consumed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_e2ee_key_packages_available
    ON e2ee_key_packages (user_id, device_id, created_at ASC)
    WHERE consumed_at IS NULL;

ALTER TABLE conversations
    ADD COLUMN e2ee_epoch BIGINT NOT NULL DEFAULT 0 CHECK (e2ee_epoch >= 0);

CREATE TABLE e2ee_commits (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    conversation_id UUID NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    sender_device_id UUID NOT NULL REFERENCES user_devices(id) ON DELETE RESTRICT,
    epoch BIGINT NOT NULL CHECK (epoch >= 1),
    commit_payload BYTEA NOT NULL CHECK (octet_length(commit_payload) BETWEEN 1 AND 262144),
    welcome_payload BYTEA CHECK (welcome_payload IS NULL OR octet_length(welcome_payload) <= 262144),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (conversation_id, epoch)
);

CREATE INDEX idx_e2ee_commits_conv_epoch
    ON e2ee_commits (conversation_id, epoch ASC);

ALTER TABLE messages
    ADD COLUMN encryption_mode TEXT NOT NULL DEFAULT 'server_managed'
        CHECK (encryption_mode IN ('server_managed', 'e2ee')),
    ADD COLUMN e2ee_epoch BIGINT CHECK (e2ee_epoch IS NULL OR e2ee_epoch >= 1),
    ADD COLUMN sender_device_id UUID REFERENCES user_devices(id) ON DELETE SET NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE messages
    DROP COLUMN IF EXISTS sender_device_id,
    DROP COLUMN IF EXISTS e2ee_epoch,
    DROP COLUMN IF EXISTS encryption_mode;

DROP TABLE IF EXISTS e2ee_commits;

ALTER TABLE conversations
    DROP COLUMN IF EXISTS e2ee_epoch;

DROP TABLE IF EXISTS e2ee_key_packages;
DROP TABLE IF EXISTS user_devices;

-- +goose StatementEnd

-- WebAuthn credentials (Day 6). data is the go-webauthn Credential as jsonb.

-- name: ListPasskeysByUser :many
SELECT * FROM user_passkeys
WHERE user_id = $1;

-- name: GetPasskey :one
SELECT * FROM user_passkeys
WHERE credential_id = $1;

-- name: CreatePasskey :exec
INSERT INTO user_passkeys (credential_id, user_id, data)
VALUES ($1, $2, $3);

-- Updates the stored credential after a login (sign counter, flags).
-- name: UpdatePasskeyData :execrows
UPDATE user_passkeys
SET data = $2
WHERE credential_id = $1;

-- name: DeletePasskey :execrows
DELETE FROM user_passkeys
WHERE user_id = $1 AND credential_id = $2;

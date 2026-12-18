-- name: GetNativeL0Probe :one
SELECT id, created_at FROM users WHERE id = $1;

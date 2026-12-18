-- name: GetNativeL0Probe :one
SELECT id, created_at FROM native_l0_probe WHERE id = $1;

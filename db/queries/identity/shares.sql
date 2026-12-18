-- Public share state. Only agent and document have share tables:
--   * agent_shares (+ agent_share_grants.revoked_at for card shares)
--   * document_shares
-- agentGroup and knowledgeBase have no share table; the loader leaves those
-- shares empty (the pure evaluator answers deny_share_not_supported).
-- Neither share table stores a token hash, expiry, or a revoked flag on the
-- share row itself; see store/README.md for the documented gap.

-- name: GetAgentShareByReference :one
SELECT
    s.id::text AS id,
    s.agent_id,
    s.visibility::text AS visibility,
    CASE
        WHEN sqlc.arg(actor_user_id)::text <> '' THEN EXISTS (
            SELECT 1
            FROM agent_share_grants AS g
            WHERE g.share_id = s.id
              AND g.user_id = sqlc.arg(actor_user_id)::text
              AND g.revoked_at IS NULL
        )
        ELSE false
    END AS card_grant_active
FROM agent_shares AS s
WHERE s.id::text = sqlc.arg(share_reference)::text
   OR lower(COALESCE(s.share_config ->> 'slug', '')) = lower(sqlc.arg(share_reference)::text)
ORDER BY (s.id::text = sqlc.arg(share_reference)::text) DESC
LIMIT 1;

-- name: GetDocumentShareByReference :one
SELECT
    s.id::text AS id,
    s.document_id,
    s.visibility::text AS visibility,
    s.permission::text AS permission
FROM document_shares AS s
WHERE s.id::text = sqlc.arg(share_reference)::text
   OR s.document_id = sqlc.arg(share_reference)::text
ORDER BY (s.id::text = sqlc.arg(share_reference)::text) DESC
LIMIT 1;

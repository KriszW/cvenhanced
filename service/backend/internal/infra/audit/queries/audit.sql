-- name: InsertAuditEntry :one
INSERT INTO audit_log (
    actor_id, actor_roles, action, target_type, target_id,
    before, after, request_id, trace_id, ip, user_agent, env, scope
) VALUES (
    sqlc.narg(actor_id), @actor_roles, @action, @target_type, @target_id,
    sqlc.narg(before), sqlc.narg(after), sqlc.narg(request_id), sqlc.narg(trace_id),
    sqlc.narg(ip), sqlc.narg(user_agent), @env, sqlc.narg(scope)
)
RETURNING id, occurred_at;

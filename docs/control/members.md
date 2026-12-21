# Local membership management

The local API manages existing synthetic members. Sign in as Alice for owner access or Ada for admin access to Atlas. Send the organization UUID in both the path and the X-Organization-ID header. Requests use the same local session, origin and write protections as other [API operations](README.md). Use the [OpenAPI contract](../../services/control/api/openapi.json) for wire types.

| Actor | Directory | Permitted target and new role |
|---|---|---|
| Owner | Yes | Any other member, including another owner |
| Admin | Yes | Engineer, reviewer or viewer in both the old and new role |
| Engineer, reviewer or viewer | No | None |

Nobody can edit their own role. A single owner cannot demote themselves. To transfer ownership an owner must first grant ownership to another member. That second owner can then sign in and change the first owner's role. No request may transfer membership between organizations.

1. Read GET `/v1/organizations/{id}/members`. Each item contains a userId, display name, role and version. Ordering is ascending user UUID. Supply the returned nextCursor as cursor for the next page. The default limit is 50 and the maximum is 100.
2. Confirm the target and role. Send POST `/v1/organizations/{id}/members/role` with the userId, version from the directory and requested role. The result is the updated member. A role change ends the target's existing sessions across organizations. They must sign in again.
3. For a 409, reload the directory and review the current role before deciding whether to retry. An unchanged role, stale version or locked session prevents the entire update. A 403 with code recent_login_required means the acting manager must sign in again. The freshness window is five minutes from sign-in. Idle refresh does not extend it. Sessions predating migration 011 have no sign-in timestamp and require reauthentication for this action.
4. Consult GET `/v1/organizations/{id}/audit` for the actor, target user, timestamp and role transition such as `member.role.viewer.reviewer`. To undo a mistake, review the current member and submit a new role change using the new version. The audit history remains intact.

## Database guarantees and tests

Migration 011 keeps the actor-only membership policy used by other authorization checks. Two owner-rights security-barrier views carry their own organization and actor checks. Only the role column of the editable view permits updates. It requires a fresh session digest scoped to the transaction and applies its check option to the new row. A trigger increments the version, revokes sessions and inserts the audit event in the same transaction. NOWAIT on target session locks avoids reciprocal waits between active managers. A busy session results in a conflict. The runtime API role cannot update the membership table directly.

Run `make test-control restore upgrade` for disposable PostgreSQL integration, backup integrity and old-reader compatibility. TestMembers covers tenant scope, paged listings, access rules, stale logins, session revocation, simultaneous writes, rollback under contention, audit counts and independent database restrictions. Use only a trusted local account. The synthetic login selector provides no identity assurance. Invitations, member removal and hosted identity integration remain separate work.

## Directory ownership and recovery

Migration 012 moves both security-barrier views to `bm_member_directory`. This dedicated role cannot log in, inherit privileges or bypass row security. Neither runtime user can assume it. Explicit policies narrow membership reads to the transaction's organization with an actor present and exclude the acting user from updates. The views still verify the actor's membership and authority. The only column the view owner may update is the role. The trigger continues to revoke sessions and record the event with the caller's privileges.

The disposable bootstrap can create a cluster role and transfer ownership. Migration 012 deliberately refuses to adopt an existing role of the same name. Reapplying verified migrations reuses the migration ledger. A failed upgrade rolls back the new role together with the views' ownership changes. `make upgrade` injects that failure before retrying with two concurrent migrators.

The local restore drill uses a trusted archive in the same disposable cluster. It preserves ownership and checks both view owners, an authorized read, denial without a fresh session and cross-organization denial in the quarantined database. A database dump excludes cluster roles. Before any cross-cluster restore, provision and verify the corresponding restricted roles separately. Never restore these views under a superuser or grant the view owner to an application login. A managed PostgreSQL bootstrap and cross-cluster recovery remain unverified.

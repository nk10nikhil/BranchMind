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

Run `make test-control restore upgrade` for disposable PostgreSQL integration, backup integrity and old-reader compatibility. TestMembers covers tenant scope, paged listings, access rules, stale logins, session revocation, simultaneous writes, rollback under contention, audit counts and independent database restrictions. Use only a trusted local account. The synthetic login selector provides no identity assurance. Hosted identity integration remains separate work.

## Directory ownership and recovery

Migration 012 moves both security-barrier views to `bm_member_directory`. This dedicated role cannot log in, inherit privileges or bypass row security. Neither runtime user can assume it. Explicit policies narrow membership reads to the transaction's organization with an actor present and exclude the acting user from updates. The views still verify the actor's membership and authority. The only column the view owner may update is the role. The trigger continues to revoke sessions and record the event with the caller's privileges.

The disposable bootstrap can create a cluster role and transfer ownership. Migration 012 deliberately refuses to adopt an existing role of the same name. Reapplying verified migrations reuses the migration ledger. A failed upgrade rolls back the new role together with the views' ownership changes. `make upgrade` injects that failure before retrying with two concurrent migrators.

The local restore drill uses a trusted archive in the same disposable cluster. It preserves ownership and checks both view owners, an authorized read, denial without a fresh session and cross-organization denial in the quarantined database. A database dump excludes cluster roles. Before any cross-cluster restore, provision and verify the corresponding restricted roles separately. Never restore these views under a superuser or grant the view owner to an application login. A managed PostgreSQL bootstrap and cross-cluster recovery remain unverified.

## Local invitations and removal

Sign in as Ada or Alice, open **Team access**, expand **Invite a member** and enter `sam`. Choose viewer, reviewer or engineer. Sign in as Sam in a separate browser profile and open the invitation inbox. An invitation belongs to that exact synthetic account and expires after 24 hours. It carries no reusable token and sends no email. A new member can join multiple organizations with separate roles. The organization selector lists only their current memberships.

| Operation | Caller and effect |
| --- | --- |
| GET /v1/invitations | Current recipient sees pending invitations across organizations. |
| GET /v1/organizations/{id}/invitations | Managers see their organization's pending invitations. Both lists return up to 100 items ordered by expiry and ID. |
| POST /v1/organizations/{id}/invitations | A recently authenticated manager supplies the synthetic account name and role. A pending grant for that pair excludes another. |
| POST /v1/invitations/{id}/accept | The recipient joins using their current session. Other sessions for that account end. The organization comes from the grant. |
| POST /v1/invitations/{id}/revoke | A recently authenticated manager revokes a pending grant within the selected organization. |
| POST /v1/organizations/{id}/members/remove | A recently authenticated manager supplies the member ID and version. All existing sessions of the removed account end. |

Managers cannot remove themselves or an owner. Only an owner may remove an admin. A departed manager's outstanding invitations are revoked. Requesting a new invitation is required to rejoin. Rejoining increments the last recorded membership version, so old administrative forms cannot change a new membership. Removing access preserves run and audit history. It does not erase evidence, close the account or remove access to unrelated organizations.

Migration 018 separates enrollment and removal from the original directory owner. The `bm_team_access` role cannot log in. The recovery drill checks ownership and execution privileges, exercises a restored invitation with a prior membership version, rolls the acceptance back, sets the recovery database read-only and verifies the resulting data against the original backup.

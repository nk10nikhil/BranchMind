-- Additional restore fixture after migration 018. Upgrade starts at 005.
BEGIN;
INSERT INTO invitations(org_id,organization,recipient,issuer,role)
SELECT o.id,o.name,u.id,m.user_id,'viewer'
FROM organizations o JOIN memberships m ON m.org_id=o.id CROSS JOIN users u
WHERE o.name='Atlas' AND m.role='owner' AND u.name='sam';
INSERT INTO membership_revisions(org_id,user_id,last_version)
SELECT o.id,u.id,7 FROM organizations o CROSS JOIN users u
WHERE o.name='Atlas' AND u.name='sam';
COMMIT;

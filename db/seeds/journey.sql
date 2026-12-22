-- Synthetic Atlas inventory. No provider access or service identities.
INSERT INTO repository_bindings(org_id,project_id,installation_id,repository_id,enabled)
SELECT p.org_id,p.id,710001,n,n=1 FROM projects p JOIN organizations o ON o.id=p.org_id
CROSS JOIN generate_series(1,3) AS n WHERE o.name='Atlas' AND p.slug='address-demo';

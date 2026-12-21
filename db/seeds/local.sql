INSERT INTO users(name) VALUES ('alice'),('bob'),('vera'),('erin'),('ruth'),('ada'),('sam') ON CONFLICT DO NOTHING;
INSERT INTO identities SELECT 'local',name,id FROM users WHERE name IN ('alice','bob','vera','erin','ruth','ada','sam') ON CONFLICT DO NOTHING;
INSERT INTO organizations(name) VALUES ('Atlas'),('Boreal') ON CONFLICT DO NOTHING;
INSERT INTO memberships SELECT o.id,u.id,CASE u.name
 WHEN 'vera' THEN 'viewer' WHEN 'erin' THEN 'engineer' WHEN 'ruth' THEN 'reviewer'
 WHEN 'ada' THEN 'admin' ELSE 'owner' END
 FROM organizations o JOIN users u ON
 (o.name='Atlas' AND u.name IN ('alice','vera','erin','ruth','ada')) OR (o.name='Boreal' AND u.name='bob')
 ON CONFLICT DO NOTHING;
INSERT INTO projects(org_id,slug,name) SELECT id,'address-demo','Address demo' FROM organizations WHERE name IN ('Atlas','Boreal') ON CONFLICT DO NOTHING;
INSERT INTO policy_versions(org_id,project_id,version) SELECT org_id,id,1 FROM projects WHERE slug='address-demo' ON CONFLICT DO NOTHING;
INSERT INTO quotas(org_id,max_units) SELECT id,10000 FROM organizations WHERE name IN ('Atlas','Boreal') ON CONFLICT DO NOTHING;

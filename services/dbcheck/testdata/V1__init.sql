CREATE TABLE sample(id uuid PRIMARY KEY, organization_id uuid NOT NULL, label text CHECK(label <> ''));
ALTER TABLE sample ENABLE ROW LEVEL SECURITY;
ALTER TABLE sample FORCE ROW LEVEL SECURITY;
CREATE POLICY scoped ON sample USING (organization_id=current_setting('app.organization_id',true)::uuid)
 WITH CHECK (organization_id=current_setting('app.organization_id',true)::uuid);
GRANT SELECT,INSERT ON sample TO collie_app;
CREATE TABLE secrets(id uuid PRIMARY KEY, organization_id uuid NOT NULL, ciphertext bytea);
REVOKE ALL ON secrets FROM PUBLIC;
ALTER TABLE secrets ENABLE ROW LEVEL SECURITY;
ALTER TABLE secrets FORCE ROW LEVEL SECURITY;
CREATE POLICY scoped ON secrets USING (organization_id=current_setting('app.organization_id',true)::uuid)
 WITH CHECK (organization_id=current_setting('app.organization_id',true)::uuid);
GRANT SELECT ON flyway_schema_history TO collie_app;

package api

import (
	"os"
	"testing"
)

// Run with the restricted view owner itself, then through the real runtime
// roles. Superuser migration credentials alone would bypass forced RLS.
func TestMemberDirectoryOwner(t *testing.T) {
	if os.Getenv("BM_CONTROL_TEST") != "disposable" {
		t.Skip("requires disposable PostgreSQL")
	}
	ctx := t.Context()
	db := pool(t, "bm_migrate")
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	checkDB := func(name, expr string) {
		t.Helper()
		var ok bool
		if err := tx.QueryRow(ctx, "SELECT "+expr).Scan(&ok); err != nil || !ok {
			t.Fatalf("%s: result=%v error=%v", name, ok, err)
		}
	}
	checkDB("restricted view owner", `(SELECT count(*)=2
      FROM pg_views v JOIN pg_roles r ON r.rolname=v.viewowner
      WHERE schemaname='public' AND viewname IN ('member_directory','editable_members')
       AND r.rolname='bm_member_directory' AND NOT (rolcanlogin OR rolsuper OR rolbypassrls
       OR rolinherit OR rolcreatedb OR rolcreaterole OR rolreplication))`)
	checkDB("owner cannot be assumed by the API or coordinator", `
        NOT pg_has_role('bm_api','bm_member_directory','MEMBER')
        AND NOT pg_has_role('bm_scheduler','bm_member_directory','MEMBER')
        AND NOT has_table_privilege('bm_scheduler','member_directory','SELECT')
        AND NOT has_any_column_privilege('bm_api','memberships','UPDATE')`)
	var atlas, alice, bob string
	if err := tx.QueryRow(ctx, `SELECT o.id, a.id, b.id FROM organizations o, users a, users b
        WHERE o.name='Atlas' AND a.name='alice' AND b.name='bob'`).Scan(&atlas, &alice, &bob); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, "SET LOCAL ROLE bm_member_directory"); err != nil {
		t.Fatal(err)
	}
	checkDB("no data without context", `row_security_active('memberships')
        AND NOT EXISTS(SELECT FROM memberships)
        AND NOT EXISTS(SELECT FROM member_directory)`)
	checkDB("only the necessary columns and permissions", `
        NOT has_schema_privilege('public','CREATE')
        AND has_column_privilege('memberships','role','UPDATE')
        AND NOT has_column_privilege('memberships','user_id','UPDATE')
        AND NOT has_column_privilege('memberships','version','UPDATE')
        AND NOT has_any_column_privilege('memberships','INSERT')
        AND NOT has_table_privilege('memberships','DELETE')
        AND NOT has_any_column_privilege('sessions','UPDATE')
        AND NOT has_any_column_privilege('users','UPDATE')
        AND NOT has_any_column_privilege('reports','SELECT')`)
	if _, err = tx.Exec(ctx, "SELECT set_config('bm.org',$1,true)", atlas); err != nil {
		t.Fatal(err)
	}
	checkDB("missing actor", `NOT EXISTS(SELECT FROM memberships)`)
	if _, err = tx.Exec(ctx, "SELECT set_config('bm.actor',$1,true)", bob); err != nil {
		t.Fatal(err)
	}
	checkDB("actor outside scoped organization", `NOT EXISTS(SELECT FROM member_directory)`)
	if _, err = tx.Exec(ctx, "SELECT set_config('bm.actor',$1,true)", alice); err != nil {
		t.Fatal(err)
	}
	checkDB("forced RLS limits membership rows and an absent session denies edits", `
        (SELECT count(*)=5 AND bool_and(org_id=current_setting('bm.org')::uuid) FROM memberships)
        AND (SELECT count(*)=5 FROM member_directory)
        AND NOT EXISTS(SELECT FROM editable_members)`)
}

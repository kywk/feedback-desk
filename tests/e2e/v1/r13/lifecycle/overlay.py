"""Only rewrite test fixtures. Fail on missing splice boundaries."""
import json
from pathlib import Path
import subprocess

ROOT = Path("services/collie/internal").resolve()


def splice(s, start, end, replacement=""):
    i = s.index(start)
    return s[:i] + replacement + s[s.index(end, i + len(start)):]


def database(s):
    return splice(s, "func database(", "\n}\n", '''func database(t *testing.T) *pgx.Conn {
        conn, err := pgx.Connect(t.Context(), os.Getenv("LOCAL_DB"))
        if err != nil { t.Fatal(err) }
        t.Cleanup(func(){ conn.Close(context.Background()) })
        return conn''')


def ticket(s):
    # Preserve the real ticket handlers, reporter login and replay assertions.
    s = s.replace('"testing"', '"testing"\nproc "os/exec"')
    s = splice(s, 'if get("/workbench")', 'first := call', '''
        _, _, _ = admin, cli, compared
        direct := `{"summary":"demo","description":"body"}`
        ''')
    s = splice(s, 'op := "/operations/', 'msg :=', '''
        cmd := proc.Command("/qa/analysis", "-test.run=^TestAsk$", "-test.v")
        b, err := cmd.CombinedOutput()
        if err != nil || !strings.Contains(string(b),"--- PASS: TestAsk (") || strings.Contains(string(b),"--- SKIP:") { t.Fatalf("ask %s",b) }
        d := get(path)
        ''')
    s = s[:s.index('actor = "admin"', s.index('msg :='))] + '}\n'
    for imp in ('fmt', 'errors', 'time', 'collie/internal/queue'):
        if imp.split('/')[-1]+'.' not in s:
            s = s.replace('"'+imp+'"', '')
    return s.replace("TestFreshV09", "TestReport")


def analysis(s):
    s = database(s).replace('"os/exec"', '')
    s = splice(s, 'func TestPostgresEngine', 'func testProcess', '''
        func TestAsk(t *testing.T){ testProcess(t,"delivered") }
        func TestRD(t *testing.T){ testProcess(t,"rd") }
        ''')
    s = splice(s, 'scope := platform.Scope', 'scope.OrganizationID.Scan', '''
        var revision int
        err := db.QueryRow(ctx, `select t.organization_id,t.workspace_id,t.id,v.id,v.revision
          from tickets t join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision`).Scan(&org,&ws,&ticket,&version,&revision)
        if err != nil || revision!=map[bool]int{true:2,false:1}[mode=="rd"] { t.Fatal("input",err) }
        scope := platform.Scope{}
        ''')
    s = splice(s, '_, err := db.Exec(ctx, fmt.Sprintf(`insert into organizations', 'seed("policies"', '''
        connection, grant, provider, instruction := id(), id(), id(), id()
        if mode!="rd" {
        ''')
    s = s.replace('seed("policies", "version', 'seed("policies", "mode,version').replace('policy+"|1,1,1,true,10', 'policy+"|\'autonomous_repair\',1,3,1,true,200')
    s = splice(s, 'exec := func(sql', 'member, wm :=', '''
        } else if err = db.QueryRow(ctx,"select id from ai_providers").Scan(&provider); err != nil { t.Fatal(err) }
        exec:=func(sql string,args ...any){ if _,err:=db.Exec(ctx,sql,args...);err!=nil{ t.Fatal(err) } }
        ''')
    s = splice(s, 'if mode == "observe"', 'auth, err :=')
    s = splice(s, 'writer := &fakeWriter', 'e := Engine')
    s = splice(s, 'if mode == "outbox"', 'stages :=')
    s = splice(s, 'if stage == "triage"', 'f.lease =')
    s = splice(s, 'if stage == "triage"', 'if err != nil {\n\t\t\tt.Fatal(stage')
    s = splice(s, 'if mode == "outbox"', 'if err = e.Reconcile')
    s = splice(s, 'if selected !=', 'err = db.QueryRow(ctx, `select t.current_revision', '''
        if mode=="rd" {
            err=db.QueryRow(ctx,`select phase='approval' and (select count(*) from work_items where state='completed')=5 from tickets`).Scan(&ok)
            if err!=nil || !ok || f.sent!=2 || !f.rd { t.Fatal("rd",err,ok,f.sent,f.rd) }
            return
        }
        ''')
    s = s.replace('current_revision=42','current_revision=1').replace('!= "42"', '!= map[bool]string{true:"2",false:"1"}[f.mode=="rd"]').replace('!= "i42"', '!= map[bool]string{true:"i2",false:"i1"}[f.mode=="rd"]')
    s = s.replace('in["questions"] = []string{"internal"}', """
        in["questions"] = []string{"internal"}
        if f.mode=="rd" {
            in["classification"], in["next_action"], in["questions"] = "bug", "technical_analysis", []string{}
        }""")
    return s.replace('return RD{Decision: "handoff"}, nil, nil', 'return RD{Decision:"approval_required"}, &Plan{}, nil')


def review(s):
    s = splice(s, 'var empty bool', 't.Run(mode', 'for _, mode := range []string{"disconnect"} {\n')
    s = splice(s, 'org, ws :=', 'seed := func', '''
        parts := strings.Split(os.Getenv("T23_SCOPE"),"|")
        org,ws,user := parts[0],parts[1],parts[2]
        exec("select set_config('app.organization_id',$1,true),set_config('app.workspace_id',$2,true),set_config('app.user_id',$3,true)",org,ws,user)
        var wm,tid,version,pol,run,task string
        if e=tx.QueryRow(ctx,`select w.id,r.ticket_id,r.version_id,r.policy_id,r.id,a.id
          from workflow_runs r join work_items j on j.run_id=r.id
          join agent_tasks a on a.work_id=j.id and a.input_version_id=r.version_id
          join ticket_versions v on v.id=r.version_id and v.revision=2
          join tickets t on t.id=r.ticket_id and t.current_revision=v.revision
          cross join workspace_members w join organization_members m on m.id=w.member_id
          where m.user_id=$1 and j.stage='analysis' and a.role='rd' and a.state='completed'
          and r.state='paused' and t.phase='approval'`,user).Scan(&wm,&tid,&version,&pol,&run,&task); e!=nil { t.Fatal(e) }
        t.Log("ticket",tid,"i2",version,"run",run,"RD",task)
        exec("update tickets set phase='repair' where id=$1",tid)
        exec("update role_routes set enabled=false where role='rd'")
        aid,ev:=id(),id()
        ''')
    s = splice(s, 'seed("workspace_members"', 'seed("member_roles"')
    s = splice(s, 'binding, tid,', 'seed("analyses"')
    s = s.replace('i1','i2').replace('"s1"', '"v2"').replace("'rd',1,'test'", "'rd',2,'test'")
    s = s.replace("'llm','demo'", "'llm','repair'")
    s = s.replace('InstructionRevision: "1"', 'InstructionRevision: "2"').replace("rd.Route.Definition = rev", "rd.Route.Definition = rev; rd.InstructionRevision=\"1\"")
    s = s.replace("kind,enabled,config","kind,enabled,endpoint_mode,config").replace("managed',true,", "managed',true,'responses',")
    return s.replace('TestT21Delivery','TestReview')


def resolution(s):
    # Keep the original reporter and its credential from TestReport.
    s = splice(s, 'om, wm :=', 'exec("update source_bindings', '''
        must(tx.QueryRow(ctx,"select reporter_ref from tickets").Scan(&reporter))
        reportToken="reporter"
        ''')
    # Drop the unrelated case-sharing and reopen scenarios.
    s = splice(s, 'owner := u', 'call("case-links", tag, id(), obj{"action": "create"', 'tag, _ := read("blocked")\n')
    s = splice(s, 'ownerCheck := check', 'steps := []string')
    s = splice(s, 'worker := s', 'must(Dispatch(ctx, pool, s, h, ""))')
    s = splice(s, 'assertIndependent()', 'within(func(tx pgx.Tx) {')
    s = s.replace('"errors"',"")
    return s.replace('TestComposition','TestWriteback')


# suite.sh uses the requested protocol as the isolated database name.
def hosted(s):
    return database(s).replace('if _, err = db.Exec(ctx, "set role collie_app")', """
        if _, err = db.Exec(ctx,"update ai_providers set endpoint_mode=current_database()"); err!=nil { t.Fatal(err) }
        if _, err = db.Exec(ctx, "set role collie_app")""")


def build(d):
    for package, name, transform in [
        ('ticket', 'api', ticket), ('analysis', 'engine', analysis),
        ('review', 'delivery', review), ('resolution', 'postgres', resolution),
        ('integration/openai', 'executor', hosted), ('integration/mcp', 'postgres', database),
        ('integration/a2a', 'client', lambda s: s)]:
        src = ROOT / package / (name + '_test.go')
        out = d / src.parent.name
        code = transform(src.read_text())
        if 'exec.Command("docker"' in code or '--tmpfs' in code:
            raise ValueError(package)
        dest = out.with_suffix('.go')
        dest.write_bytes(subprocess.check_output(['gofmt'],input=code.encode()))
        overlay = out.with_suffix('.json')
        overlay.write_text(json.dumps({'Replace': {str(src): str(dest)}}))
        subprocess.run(['go','test','-c','-overlay',overlay,'-o',out,src.parent],check=True)


if __name__ == "__main__":
    import sys
    build(Path(sys.argv[1]))

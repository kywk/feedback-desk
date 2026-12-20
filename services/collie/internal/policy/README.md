# R7 T18 決策與 T19 核准

在 Queue.Complete 的 CheckWrite 後傳入同一筆 RLS 交易。Service{} 滿足 analysis.Decision。Select 接 repository.Select，與派送時共用。Visible 可再限縮當前工單有效的 evidence.id。每項引用也須出現在 R6 結果的 evidence_refs。無庫只留下初判。目前 T17 派送前遇空庫會轉人工。

Inspect 由可信接入端逐庫核對實際變更、條件規則、工具授權、實體路徑及基底，僅用交易內可查證的資料。回傳 Scope，Paths 為已驗相對檔名，Risk 為實際 R0～R4，PermissionChange 標記權限異動，CanModify 與 Preauthorized 分別表示可申請變更及已有事前授權。缺接點、基底或任一庫授權都不建方案。禁止以模型文字代填或在交易內外連。

| 條件 | 決策 |
| --- | --- |
| 0～4、5～7 | 補證、工程師確認 |
| 8～10 有零分、缺證或缺範圍、驗證、驗收 | 補證 |
| 觀察、協作、R0 或 R4 | 最多提案 |
| 受控、跨庫、R3、權限變更 | 人工核准，R3 強制獨立審查，R2 預設獨立審查 |
| 自主且單庫、預授權、達分數與風險門檻 | 僅列候選，R6 仍須有效核准 |

## T19 讀取格式

- analyses.route 為 analysis，findings 直接存 analysis.RD。assessments 與 assessment_evidence 保存五因子及有效證據關聯。
- approval_required 與 repair_candidate 才有 repair_plans。鎖目前 workflow_runs，取同 run 最大 version，轉十進位字串為 PlanRevision。risk 整數轉 R0～R4。依 deploy_order 由零遞增重建 analysis.Plan.Targets，保留 allowed_paths 陣列順序。
- 用 policy.Digest(run, risk, plan) 比對 digest。函式清空 Plan.Digest 後以 Go JSON 編碼依序包含 RunID、Job.Version、InputRevision、PolicyID、PolicyRevision、risk、Plan 的陣列，回傳 sha256 加冒號與小寫十六進位摘要。
- ReviewPlan 重查人員資格、目前輸入與政策、方案、證據、逐庫規則、權限與基底。整體通過才在同交易逐一以 repair_targets.id 新增 repair_approvals，綁定 ticket_version_id、policy_id、plan_digest、reviewer_id、decision、reason。T18 不寫核准、不派修復。

套件目錄執行 `unset GOROOT; GOPROXY=off T18_POSTGRES=1 go test -count=1 .`。需本機已有 postgres:16.11-alpine，測試只建立暫存容器與合成資料。

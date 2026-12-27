# Airedale V1.0 開工交接

**下一張卡為 [U1-01](../tasks/U.md#u1-契約與基礎)，狀態 ready-for-agent。** 2026-12-27 已確認 [Q1～Q35](../../requirements/unified-airedale.md)，U0 文件已整理。U1～U9 尚未實作或認領，原型尚未建置。此處為單一進度入口，後續完成一張卡就更新本頁。

## 開工順序

1. 讀根 [AGENTS](../../../AGENTS.md)、[SPECS](../../../SPECS.md)、[詞彙](../../../GLOSSARY.md)、[目標架構](../../architecture/unified.md)、[流程](../../workflows/unified.md)、[任務卡](../tasks/U.md)與[驗收](../acceptance-u.md)。舊雙產品規格已被 ADR 0021～0023 取代。不要回頭準備舊候選發行。
2. 先看 git status、分支與完整 HEAD，記錄實際開工 SHA。原程式基準為 11dbba7aa8a9e85aed3bdc63840d65def126e452，開工應包含 U0 文件提交。基準更新時保留工作樹，核對差異，不回退到舊 SHA。
3. **直接實作 U1-01**。盤點 [兩套既有契約](../../../contracts/README.md)、事件、四角色、CLI／MCP、產生器和實際路由。逐操作列出原入口、唯一新入口、權限、冪等／版本條件、錯誤、呼叫端及驗收案例。涵蓋既有契約檢查所列 143 項操作及新需求，整併後數量不必相同。
4. 交付可機器驗證的單一 OpenAPI、事件與正反例、用戶端產生設定及型別。先完成報案、外部參照互斥、查詢、補件、人工要求、停止、驗收與收據。後續波次能力明列實作狀態，不能假裝已有服務。禁止手改產生碼、引入舊版轉接或順手修改資料庫。共用建置檔需求記給 U1-05。
5. 在執行主機 ~/workspace/ 下的隔離副本含當次修改驗證。依[驗證規則](../../../.agent-rules/verification.md)固定工具版本並 unset GOROOT，執行下列檢查。既有驗證若僅覆蓋雙站，須擴充至整併契約並保留負例。

```sh
python3 -B scripts/verify-r0.py
python3 -B scripts/verify-u0.py
node contracts/verify.cjs
make generate
make check-generated
make check-boundaries
git diff --check
```

6. 記錄實際命令、結果、差異、未驗與清理至 U1 devlog，更新本頁。U1-01 通過才解鎖 U1-02、U1-04、U1-05，U1-03 等 U1-02。只有完成本波 QA 才進 U2。派工依[手冊](dispatch.md)，不同卡不可共寫同一檔。未授權不得提交、推送、部署、送件或操作實站。

## 不可遺失的驗收責任

舊 [R13 交接](../../history/pre-u0/current.md)、[RC](../release/RC.md)、[逐環境矩陣](../release/RC-matrix.md)與 [AI01～AI12](../acceptance-r13.md) 保留為證據索引。V13、V14、V23、V24、真實來源 403／412、同單全鏈、Git 交付及常駐 Worker 重啟仍待驗。Corgi SIT 由使用者安排，未授權不得外送或動既有環境。缺實站不阻擋本機契約開發。舊版不搬遷、不重置、不雙寫。

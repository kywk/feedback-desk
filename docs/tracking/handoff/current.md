# Airedale 開發交接

## Duke A1～A5｜本機 API 整合

[契約與回應範例](../../../contracts/unified/README.md) · [操作清單](../../../contracts/unified/duke.tsv) · [實作驗證](../devlog/duke-api.md) · [升版與回退](../../adr/0030-duke-contract.md)

- 288 項 HTTP 操作含 Duke 59 項皆已掛載。外送 Webhook 仍為 1 項。CLI 可用 `readClientCapabilities` 查詢業務主版 2。桌面授權需同源 Web 與 [HTTPS 發行者設定](../../../deploy/v1/RENDER.md)。
- 主庫以 V2 新增裝置、討論、成果審閱、回饋與派工關聯。主庫與 Receiver 的 V1 保持原樣。新版 API 和 Worker 不接受主庫 V1。升版前停止寫入、備份並驗證現有資料與 V1 指紋。不在既有庫重設歷史。
- 本機整合 `688fce4` 配 Duke `b429bc7`。在實體工作樹根目錄執行 `sh services/airedale/internal/api/duke-live.sh`，配合 Duke 的 `docs/tracking/devlog/live.md`。此隔離服務提供 HTTPS API 與一次性合成資料，無 Web 授權頁。用相同命令加 `stop` 清理。禁止保存或輸出 seed。TestDispatchV2Postgres 已追查人工恢復至受理、成果版本與失效。
- 後續以同一候選驗證 Duke 真機、OIDC、真實轉接器與直連及 DMZ 部署。下方 LabMasa 紀錄僅適用於舊候選。本輪未部署。

## W1～W6 已部署 LabMasa，正式放行待驗

六批功能與 WA01～WA12 的分批證據見[驗收矩陣](../acceptance-w.md)。WA11、WA12 已完成本機及模擬驗收。整合基準 `f9fc666a218edc4380e1ea5a01830d0a1708e7e0`，窄版英文頂欄修正版 `6020712` 通過雙引擎針對性複驗。[Web 與整合驗證](../devlog/w6-qa.md) · [實庫與安裝驗證](../devlog/w6-db.md)

- LabMasa 版本為 `c722af3`，含 `6020712` 的修正。完整建置與驗證在 W6 整合基準執行，後續僅精簡外殼測試及修正窄版樣式。選單中英文對照集中於 V25，角色限制由既有權限案例涵蓋。
- W 系列的主庫和 Receiver 的 Flyway V1 已定版。Duke 例外見上方 ADR 0030。後續一律新增 V2、V3 等遷移，首次升版須同步更新發行與驗庫工具。避免 Breaking Change，保留既有用戶端行為。[相容性與升級規範](../../adr/0029-migration-baseline.md)
- 優先確認可信觀測來源如何寫入 `dispatch_sources` 的觀測與到期時間。執行心跳不能替代節點健康。另追蹤大量工作區的逐區查詢成本及實站延遲。
- 群組僅維護名冊。矩陣不授予工作區寫權，變更直接角色須切區重驗。最後管理員提示依賴 409 訊息格式，無法辨識時只顯示通用衝突。

LabMasa 已切換主庫並啟動新版，舊庫保留且禁止連線。Corgi 五角色的收據核驗通過，合成工單 TODO-2 已驗收結案，個人待辦由 4 降至 0。人工接手與受控派工的範圍見 [SIT 驗收](../devlog/sitw-n2n.md) 與[建置紀錄](../devlog/sitw-build.md)。

## W5 驗收沿革

WA09、WA10 通過獨立 QA。`3ef0805b980150b1621a9907beb6ebe20fa60807` 的實庫證據涵蓋兩會話互撤、跨區回滾、權杖失效與收據對帳。WA10 的 Web 阻擋區提示在 `09581917c25ebdd32ed1ab47f3040e61248ab9c3` 通過雙引擎三寬度複驗。證據已納入 W6 整合基準。[W5 獨立 QA](../devlog/w5.md) · [W 任務卡](../tasks/workspace-hub.md) · [W 系列驗收](../acceptance-w.md)

## W4 驗收沿革

WA07、WA08 在 `80d70dc0c832ab0ca6a6050ce48f29548b1a1969` 通過獨立 QA。實庫與雙引擎已驗健康過期、零卡異常追查、監控授權、降權及停用 AI 的人工交付。證據已納入 W5 整合基準。可信觀測寫入及真實代理離線與恢復待實站證據。[W4 獨立 QA](../devlog/w4.md)

## W3 驗收沿革

WA05、WA06 在 `8a6b2d57e355f11c55a4aeaed25230b8690cc990` 通過獨立 QA。實庫與雙引擎覆蓋跨區隔離、收藏、換證競態、回上一頁與失權，已量測 1、10、50 區。證據提交 `82e65691a75494ceb22eef36bf150a532a957b1a` 已納入 W4 整合基準。[W3 獨立 QA](../devlog/w3.md)

## W1、W2 驗收沿革

W1-F1、W1-F2 已整合至 `feature/workspace-hub`，WA01、WA02 通過獨立 QA。受測整合 SHA 為 `e78adc245b686f508e4eb73cb375dde287f464dc`，證據提交 `67bd50ea55662521a21fabef15bf9bc7f67a7c68` 已快轉至整合分支。[W1 獨立 QA](../devlog/w1.md)

W1 的 Chromium、WebKit 模擬回歸、本機整合建置與驗證、兩項 PostgreSQL 案例均通過。實站外部身分撤權、來源回寫與實機手機待驗。[W 系列驗收](../acceptance-w.md)

1. W2-F 含 W2-C，先合入 `474728201ce01b5913f54fcb10ce3cd4765d2b40`，再合入 W2-B `0aeb11e4360aa2f198c7fc874ceb4e2025d10d0f`。獨立 QA 在 `baf81fa0130cae2f96c2436b35a6791ceca7e3d4` 發現完成卡退件，於 `d1bd5f396914a08354aff83581a087ace2bc3b02` 複驗通過。WA03、WA04 已驗收。[W2 獨立 QA](../devlog/w2.md) · [W 任務卡](../tasks/workspace-hub.md)
2. W2 更新主庫 V1 與驗庫指紋，舊庫須保留現場。驗證採空庫新裝或同版復工。本批空庫驗證及單區批次查詢通過。[W 系列驗收](../acceptance-w.md)

## 前一輪維護基準

1. 先核對 `git status` 與 `git rev-parse HEAD`。前輪[看板與流程效能驗證](../devlog/desk-flow.md)以 `fda525d` 為基準，包含先前的 Web 子路徑與 Corgi 代理前綴修正。
2. [S1～S9](../tasks/ai-sdlc.md) 已合入 main。[本機驗收紀錄](../devlog/ai-sdlc.md)涵蓋 Linux arm64 新裝、同版復工及隔離還原。當時的[單一契約](../../../contracts/unified/README.md)有 229 項 HTTP 操作及 1 個外送 Webhook。依[驗證規則](../../../.agent-rules/verification.md)重建隔離環境。
3. 尚未正式發行。須重新凍結候選，以同一 SHA 核對[建置](../../../scripts/release/BUILD.md)、[發行](../../../deploy/release/README.md)與[驗收矩陣](../acceptance-u.md)。若獲授權部署 LabMasa，先讀主機上的 `/nfs/src/AGENTS.md`，盤點既有服務、資料和掛載。禁止覆寫現有資料。

## 放行缺口

外部 OIDC、Vault、原單 403／412 與重讀回寫、實際代理及 Worker 重啟、Git 與 CI/CD、外送及復原後對帳仍需受控證據。正式自主執行及外送維持關閉。Corgi SIT 由使用者安排。缺外部環境只阻擋相關能力放行。

## 歷史證據

- [U9](../devlog/U9.md)、[介面整理](../devlog/polish.md)、[效能整理](../devlog/top-v1.md)、[候選](../release/U-candidate.md)及[逐案矩陣](../release/U-matrix.md)只適用各自版本。舊 MinIO 缺件不能套用至 S9 的 Silo。
- [R13](../../history/pre-u0/current.md)、[RC](../release/RC.md)、[環境矩陣](../release/RC-matrix.md)與 [AI01～AI12](../acceptance-r13.md)保留追溯。V13、V14、V23、V24 仍須對應實站證據。

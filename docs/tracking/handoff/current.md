# Airedale 開發交接

## 下一批從 W1 開工

使用者已核定第二版設計、六批方向及 RBAC 實作規格，正式程式尚未開始。[Issue #1](https://github.com/kywk/airedale/issues/1) 為規格追蹤，ready-for-agent。W0 前基準 b213bd799339e50b90a44b1ae891d40d8c44fd5e。先核對 git status、git rev-parse HEAD 與本文件所在提交，從含 W0 的整合版本開工，勿切回舊基準。

1. 讀 [AGENTS.md](../../../AGENTS.md) 及個人規則，再讀 [W 任務卡](../tasks/workspace-hub.md)、[規格](../../requirements/workspace-hub.md)、[圖稿 02、03](../../requirements/workspace-hub-visual.md) 與 [WA01～02](../acceptance-w.md)。介面先讀 DogStack DESIGN、專案 DESIGN、Web SHELL 及重建規格。所有圖稿已入庫，無須本機原型。
2. 本次領取 W1-F1、W1-F2，從 apps/airedale-web/work-board.test.cjs 與 src/unified/work-board.ts 入手。以 readBoard 已驗證欄位共用看板和可分組清單，保留卡片狀態、詳情與移動。只改工作看板，保留原單四欄與舊 mine。W1 無契約或資料庫異動。
3. 依[驗證規則](../../../.agent-rules/verification.md)在 ~/workspace/ 隔離副本跑 Web 建置、單元及[瀏覽器回歸](../../../tests/e2e/README.md)。交獨立 W1-QA，記錄基準、實測、待驗、清理及下一張卡。完成本批即交接，未另授權不提交、推送、部署或對外寫入。
4. 後續依[架構](../../architecture/workspace-hub.md)、[流程圖](../../workflows/workspace-hub.md)及 [RBAC 判定與交易](../../architecture/workspace-rbac.md)實作。W2 起先凍結契約。W3 即須驗跨區隔離，不得等到 W5 才補授權。詳見 [W0 紀錄](../devlog/workspace-hub.md)。

## 前一輪維護基準

1. 先核對 `git status` 與 `git rev-parse HEAD`。前輪[看板與流程效能驗證](../devlog/desk-flow.md)以 `fda525d` 為基準，包含先前的 Web 子路徑與 Corgi 代理前綴修正。
2. [S1～S9](../tasks/ai-sdlc.md) 已合入 main。[本機驗收紀錄](../devlog/ai-sdlc.md)涵蓋 Linux arm64 新裝、同版復工及隔離還原。現行[單一契約](../../../contracts/unified/README.md)有 216 項 HTTP 操作及 1 個外送 Webhook。依[驗證規則](../../../.agent-rules/verification.md)重建隔離環境。
3. 尚未正式發行。須重新凍結候選，以同一 SHA 核對[建置](../../../scripts/release/BUILD.md)、[發行](../../../deploy/release/README.md)與[驗收矩陣](../acceptance-u.md)。若獲授權部署 LabMasa，先讀主機上的 `/nfs/src/AGENTS.md`，盤點既有服務、資料和掛載。禁止覆寫現有資料。

## 放行缺口

外部 OIDC、Vault、原單 403／412 與重讀回寫、實際代理及 Worker 重啟、Git 與 CI/CD、外送及復原後對帳仍需受控證據。正式自主執行及外送維持關閉。Corgi SIT 由使用者安排。缺外部環境只阻擋相關能力放行。

## 歷史證據

- [U9](../devlog/U9.md)、[介面整理](../devlog/polish.md)、[效能整理](../devlog/top-v1.md)、[候選](../release/U-candidate.md)及[逐案矩陣](../release/U-matrix.md)只適用各自版本。舊 MinIO 缺件不能套用至 S9 的 Silo。
- [R13](../../history/pre-u0/current.md)、[RC](../release/RC.md)、[環境矩陣](../release/RC-matrix.md)與 [AI01～AI12](../acceptance-r13.md)保留追溯。V13、V14、V23、V24 仍須對應實站證據。

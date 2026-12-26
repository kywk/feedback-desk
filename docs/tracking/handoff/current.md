# Airedale｜R13 五波本機整合完成交接

2026-12-25 [Rudy v0.2.0](../devlog/rudy.md) 已接上 Collie 的 Corgi 目錄及正式派工，程式提交 b6a56aa 已通過隔離 Gateway 合成驗收。bb64b7c 已通過獨立驗收，SIT 由使用者安排。依 [SIT 手冊](../../deployment/rudy-sit.md)核對實站版號、在途數量及模型別名。2026-12-26 依使用者決定移除 legacy 派工與舊紀錄格式，只保留 Rudy 一條路徑。外部 A2A 與代管模型維持原入口。

選配 PostgreSQL 的代管派工、備援及租戶隔離回歸已通過。審查歷史按決定時間驗證據，逐庫核對現行讀權。證據到期或 AI 設定變更後紀錄消失的修正 `0f51ad8` 已通過 PM 獨立驗收，並合回 main。另補 AI 工具能力與儲存庫範圍的核准前及執行驗權回歸。見[重現、影響及逐表核對](../devlog/collie-pg.md)。

以下 R13 版本供追溯，未含本次切換。

五波已完成本機整合。Airedale 發行候選 `a612d65934ae55ee5c6a9b0f01a152ad1edec310`，Corgi `872434964e2efabc7c05486f423a22094f1c5d24`。各版獨立 QA 與分段回歸見[工程紀錄](../devlog/R13.md)及[逐項驗收](../acceptance-r13.md)。本機離線包位於 ~/workspace/tests/airedale/r13/pm/release/，未部署或推送。

2026-12-23 已在 `8ac336da` 上以 Corgi `4d7acc01` 重驗 SDK 與 Collie 兩種跨庫模式，Go SDK 仍固定 `87243496`。更換 Gateway 資料庫前請依[接入說明](../../integrations/corgi.md)排空、對帳及重綁。本次未更新發行包或切換實站。

下一步依 AI01～AI12 補受控站台與同版復原演練。真 Gateway 與工單生命週期已分開驗證，不能當作同單全鏈路、真實 Git 交付或常駐 Worker 重啟證據。取得環境、帳號、資料、費用及停止條件前不得對外送件。V13、V14、V23、V24 與 V1.0 發行簽核暫緩。

## 下一位 Agent

1. 先讀 [AGENTS.md](../../../AGENTS.md)、個人規則、[產品](../../requirements/product.md)、[路線圖](../roadmap.md)、[R13 任務卡](../tasks/R13.md)與[派工手冊](dispatch.md)。再依序讀[規格](../../requirements/ai-integration.md)、[ADR 0020](../../adr/0020-external-a2a-corgi-sdk.md)、[架構流程](../../architecture/ai-integration.md)、[SDK 對照](../../integrations/corgi.md)、[UI 要求](../../requirements/collie-ui-design.md#r13-ai-服務管理)及[驗收矩陣](../acceptance-r13.md)。
2. 核對 Airedale 與 ~/workspace/corgi 的實體路徑、規則、分支、工作樹、未提交變更、完整 SHA、SDK 來源與現有派工。規格前基準及登錄表在 [R13 紀錄](../devlog/R13.md)。本機追蹤分支不保證是遠端最新版本。保留其他人的修改。
3. 第一波已盤點 contracts/agents、contracts/collie、Collie V1、agentadmin、analysisworker、repairworker、integration 及 apps/collie-web/src/agents。對照 Corgi sdks/go 與消費端指南，凍結來源與協定矩陣、資料與 API 差異、版本及錯誤範例，建立可重現 SDK 建置和 AI01 證據。外部 A2A 與 Corgi 不能只靠協定字串分流。
4. 後續依矩陣缺口逐項獨立複驗。已同意必要的 Corgi 通用缺口修正，先拿反例並遵循該庫規則。連線檢查不產生付費任務。禁止用取消回應代替停止及回收證據。每波更新紀錄與本檔，交代實機缺口。未另行授權不推送、部署、發布 Issue、付費或送真實資料。

## 隔離環境

本次查核時舊 ui-preview 工作樹不存在。不要假設 ~/workspace/airedale 或 ~/workspace/corgi 的軟連結解析後仍在 workspace。依卡建立 ~/workspace/worktrees/airedale/ 下獨立工作樹，測試資源置於 ~/workspace/tests/airedale/r13/<卡號>/，依個人規則管理掛載、快取與清理。按 README 核對 Node 26.15.1、pnpm 12.30.1、Go 1.27.5。不得在同步專案根目錄安裝依賴或執行建置。

## 前批保留事項

R12 已在本機完成三波整合，基準為 `29a8d95` 與交接時的工具鏈及介面修改。詳見 [R12 驗收紀錄](../devlog/R12.md)。V1.0 發行簽核維持暫緩，未推送或部署。

RF01～RF05 已完成。導覽、工單、代理設定分別位於 `apps/collie-web/src/` 下的 `shell/`、`workbench/`、`agents/`。R12 當時 Collie Web 有 45 項單元測試，詳見 [結構整理與回歸](../devlog/R12.md#rf01rf05-結構整理與回歸)。

### R12 後續注意事項

1. 先讀[設計規格](../../requirements/collie-ui-design.md)、[工作區功能](../../requirements/collie-workbench-spec.md)、[系統機制](../../architecture/collie-workspace-ui.md)與 [R12 任務卡](../tasks/R12.md)。
2. 若要驗證正式環境的外部來源對帳，需有具合法授權及可對帳狀態的原單。本輪 403、412 使用合成回應，真實後端驗收涵蓋登入、組織、建立工作區、看板及保存用量。
3. 人工接手、暫停、交回及分析沿用只接受動作名稱的契約。若需保存這些動作的理由，須先調整公開契約及後端稽核流程。


既有候選版狀態見 [RC 決議](../release/RC.md)及[逐環境矩陣](../release/RC-matrix.md)。三庫只支援全新安裝與同版復工。

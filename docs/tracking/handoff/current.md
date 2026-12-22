# Airedale V1.0 交接

2026-12-22 · [文件入口](../../README.md) · [下一位 PM](next-pm.md) · [R12 任務卡](../tasks/R12.md) · [R11 紀錄](../devlog/R11.md)

R12 已在本機完成三波整合，基準為 `29a8d95` 與交接時的工具鏈及介面修改。詳見 [R12 驗收紀錄](../devlog/R12.md)。V1.0 發行簽核維持暫緩，未推送或部署。

RF01～RF05 已完成。導覽、工單、代理設定分別位於 `apps/collie-web/src/` 下的 `shell/`、`workbench/`、`agents/`。Collie Web 現有 45 項單元測試，詳見 [結構整理與回歸](../devlog/R12.md#rf01rf05-結構整理與回歸)。

## 接續工作

1. 先讀[設計規格](../../requirements/collie-ui-design.md)、[工作區功能](../../requirements/collie-workbench-spec.md)、[系統機制](../../architecture/collie-workspace-ui.md)與 [R12 任務卡](../tasks/R12.md)。
2. 若要驗證正式環境的外部來源對帳，需有具合法授權及可對帳狀態的原單。本輪 403、412 使用合成回應，真實後端驗收涵蓋登入、組織、建立工作區、看板及保存用量。
3. 人工接手、暫停、交回及分析沿用只接受動作名稱的契約。若需保存這些動作的理由，須先調整公開契約及後端稽核流程。

## 本機開發與隔離測試環境注意事項

- **Dropbox 隔離紅線**：`/Users/kywk/workspace/airedale` 為指向 `/Users/kywk/Dropbox/project/airedale` 的軟連結。**禁止**在專案根目錄執行 `pnpm install` 或寫入 `node_modules`／`dist`。所有依賴安裝、建置、測試與 Vite dev server 一律於隔離工作樹 **`~/workspace/worktrees/airedale/ui-preview`** 執行，並使用：
  ```sh
  mise x node@26.15.1 pnpm@12.30.1 go@1.27.5 -- <command>
  ```
- **預覽模式**：`http://127.0.0.1:5174/preview.html`（Collie 合成範例互動預覽）；同步檔案後 Vite HMR 會自動更新。
- **既有 RC / V1.0 發行追蹤**：歷次候選版與 V01～V24 發行簽核狀態維持於 [RC 決議](../release/RC.md) 與 [逐環境矩陣](../release/RC-matrix.md)；[三庫](../../../deploy/r2/README.md) 仍只支援全新安裝與同版復工。

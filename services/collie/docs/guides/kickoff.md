# Collie 開工指南

以 services/collie 為工作目錄。先讀[目前交接](../tracking/handoff/current.md)，核對[實作計畫](../tracking/implementation-plan.md)的下一個里程碑。避免將 C0 開始時的版本誤用為 C0 驗收完成版本。

## 先確認三件事

1. PM 取得前一波驗收紀錄與完整整合版本，將負責人、檔案清單及驗收編號填入當前派工單。若版本尚未確立，只能準備規格與測試案例。
2. 從 [SPEC](../../SPEC.md) 找到對應行為，再讀所需契約。C1 只需架構、部署與隔離規則，無須設定外部工單帳號或 Corgi 密鑰。
3. 在已備妥 Node.js、yaml、ajv 與 ajv-formats 的環境執行 `node contracts/verify.cjs`。檢查失敗時先分辨相依套件缺失、契約格式錯誤或範例不符。此命令不啟動產品。

## 可貼給 Codex 或 Claude Code 的首項任務

> 依 services/collie/AGENTS.md 與 docs/tracking/tasks/C1.md 執行 C1-01。核對派工單的 C0 整合版本與檔案範圍。完成 Go 模組、三種啟動模式及設定驗證，提供可重跑的單元測試。先固定設定欄位、資料庫就緒介面與退出行為，交給 C1-02、C1-03。禁止讀取 Airedale D1、直接呼叫模型或接入正式工單。分開列出已驗證結果與待整合項目。

## 收尾

QA 對照[驗收矩陣](../testing/acceptance.md)逐項附證據。PM 在 [交接](../tracking/handoff/current.md)留下已完成範圍、實際版本、下一張卡及阻塞原因。若實機環境尚缺，依[準備清單](../research/readiness.md)找對應負責人。

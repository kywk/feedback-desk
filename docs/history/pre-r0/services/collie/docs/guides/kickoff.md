# Collie 開工指南

以 services/collie 為工作目錄。先讀[目前交接](../tracking/handoff/current.md)，核對[實作計畫](../tracking/implementation-plan.md)的下一個里程碑。避免將 C0 開始時的版本誤用為 C0 驗收完成版本。

## 先確認三件事

1. PM 取得前一波驗收紀錄與完整整合版本，將負責人、檔案清單及驗收編號填入當前派工單。若版本尚未確立，只能準備規格與測試案例。
2. 從 [SPEC](../../SPEC.md) 找到對應行為，再讀所需契約。C1 只需架構、部署與隔離規則，無須設定外部工單帳號或 Corgi 密鑰。
3. 在已備妥 Node.js、yaml、ajv 與 ajv-formats 的環境執行 `node contracts/verify.cjs`。檢查失敗時先分辨相依套件缺失、契約格式錯誤或範例不符。此命令不啟動產品。

## 接續目前任務

先核對[波次表](../tracking/waves.md)和[下一位 PM 提示詞](../tracking/handoff/next-pm.md)。C3-05 實機由專案負責人另行驗收。以下唯讀查核供負責人啟動驗收時使用。

> 依 services/collie/AGENTS.md 與 docs/tracking/tasks/C3.md 核對實際 HEAD、受測範圍及 test/corgi/README.md 的前置條件。確認隔離 Gateway、兩位身分、無人值守核准、發布與節點。只回報設定名稱、缺項、負責人與解除方式，不印出密鑰、不建立任務。具備條件後，另依目前交接安排受控測試。

## 收尾

QA 對照[驗收矩陣](../testing/acceptance.md)逐項附證據。PM 在 [交接](../tracking/handoff/current.md)留下已完成範圍、實際版本、下一張卡及阻塞原因。若實機環境尚缺，依[準備清單](../research/readiness.md)找對應負責人。

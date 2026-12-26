# Collie 憑證程序

在 services/collie 使用[根目錄指定的 Go 版本](../../../../README.md#本機建置)。部署先預建獨立 LOGIN collie_vault，禁止繼承角色、BYPASSRLS 及管理權，僅給 Collie 庫 CONNECT、public USAGE。完成 V1、驗庫與權限檢查後才啟動程序。驗庫清單由整合卡更新。

- 僅憑證程序設定 COLLIE_VAULT_URL（collie_vault 直連）及 COLLIE_VAULT_CONFIG（受保護 JSON 檔的絕對路徑）。以獨立 OS 帳號執行，禁止記錄請求、SQL 參數與環境內容。
- 兩端設定相同的 COLLIE_VAULT_SOCKET 絕對路徑。使用憑證程序擁有、API 群組只能穿越的專用目錄，socket 權限為 0660。停止後若留有 socket，先確認程序及檔案歸屬，啟動不自動清除。
- 設定檔欄位 MAC 為獨立且固定的 32 隨機位元組，Keys 為版本代號對應各自 32 隨機位元組，皆用標準 Base64 編碼。新庫首次啟動建立 v1 狀態。輪替前先把新版本加入所有程序設定並重新啟動，再由平台管理員讀取 /api/v1/master-key，以 ETag、Idempotency-Key 和 targetVersion 呼叫 /rotate。新寫入使用新版本，舊封裝保留原版本。不可覆寫或移除歷史金鑰及 MAC，需與資料庫配套備份。
- External 為組織 UUID → secretRef → 唯讀版本檔絕對路徑的兩層對照，由外部秘密管理服務掛載。每版用不同參照，保留舊版掛載與對照。程序只依受控設定開檔，內容以原始位元組讀取，變動時拒絕解析舊版。
- 執行 `unset GOROOT` 後以 `GOWORK=off go run ./internal/secrets/cmd/vault` 啟動。API 端使用 collie_app 連線池掛載 `secrets.Register(mux, pool)`。組織管理員可查詢、建立與輪替組織憑證。平台主金鑰權限獨立判斷。管理端只回中繼資料，解密僅供程序內已驗權交易使用。

## 隔離驗證

執行 `unset GOROOT` 及 `sh internal/identity/test-postgres.sh vault`。腳本建立全新暫存 PostgreSQL，套用 Flyway V1，建置並啟動獨立程序，以合成工作階段及版本檔測試。此模式不執行需要整合版 manifest 的身分 CLI 測試。

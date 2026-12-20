# Collie 身分模組

在服務完成驗庫後呼叫 `identity.Register(mux, pool)`。連線須直接使用 `collie_app`。CLI 寫入前以 dbcheck.Verify 核對身分、權限、Flyway 歷史及結構指紋。DB_MANIFEST 指向可信發布檔，預設為工作目錄下的 db/manifest.json。驗證失敗即拒寫。維運端在全新 Collie 庫執行下列命令，密碼由受控檔案或管線提供。成功只輸出預設組織 UUID，已有使用者或組織時拒絕執行。

```sh
cd services/collie
unset GOROOT
# 由維運環境注入 COLLIE_DATABASE_URL
go run ./cmd/collie-admin bootstrap LOGIN < "$PASSWORD_FILE"
```

## 登入與綁定

- 本機密碼使用 Argon2id。工作階段有效八小時。每次新 POST 產生獨立高熵 Idempotency-Key，重送沿用原鍵。瀏覽器須保留 Secure、HttpOnly Cookie。首次尚無 Cookie 時，操作鍵摘要用於辨識重試。
- 設定單一供應者的 `COLLIE_OIDC_PROVIDER_ID`（UUIDv7）、`COLLIE_OIDC_ISSUER`、`COLLIE_OIDC_CLIENT_ID`、`COLLIE_OIDC_REDIRECT_URL` 及機密用戶端的 `COLLIE_OIDC_CLIENT_SECRET`。正式端點使用 HTTPS。回跳頁在五分鐘內將 code、state 以 JSON POST 至 callback，沿用原瀏覽器。
- 一般登入的 start 和 callback 都不送 Bearer。新 issuer、subject 建立無成員資格的人員。明確綁定時兩次均送同一有效人員工作階段 Bearer。前端只應在使用者選擇綁定時附加。既有其他主體的綁定回 409。
- V1 缺全域登入交易及收據表。以一次性 Cookie 保管隨機種子，搭配交易鎖及 system_audit 摘要辨識重放。稽核保留期間會影響去重，查詢成本隨紀錄量上升。

## 驗權責任

工作階段只代表全域人員。Token 僅代表指定組織與工作區，不繼承平台管理權。只有工作階段可以管理 Token。工作區管理員可代服務成員簽發 service。其他套件呼叫 Authenticate 後，仍須在業務寫入交易重驗成員、角色、用途與來源。服務身分不得管理成員或核准方案。

| 工作區角色 | tickets:read | tickets:write | inspection:write |
|---|---|---|---|
| 人員管理員、開發人員 | 可 | 可 | 僅人員 |
| 報案人 | 限本人 | 限本人 | 無 |
| 審查、檢視 | 可 | 無 | 無 |

以上為本卡採用的上限。多角色取聯集後與簽發範圍取交集。服務帳號限 tickets 用途。報案人與來源可見性由各業務端點逐筆核對。

工作區路徑沒有組織 ID，管理操作逐組織設定交易範圍查詢。原 V1 第 1367 行已授予 member_roles 的 DELETE，但無 UPDATE 權限，無法使用 FOR SHARE。簽發與撤銷以 SHARE 表鎖防止角色同時變動，期間其他租戶的角色異動也會等待。

## 測試

在 services/collie 執行 `sh internal/identity/test-postgres.sh`。腳本只建立新的 PostgreSQL 16.11 暫存容器，以 Flyway 13.13.0 和 migrator 執行原始 V1，測試以 app 登入。測試缺少或錯用 manifest 時拒寫，再驗併發初始化。合成 IdP 在本機簽發測試 ID Token。

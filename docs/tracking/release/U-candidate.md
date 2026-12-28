# 單站整合候選

2026-12-29（台北）。受測來源 `9dc2c1c825cc3099cf855f2941d511c9134c3367`，目標 Linux arm64。**凍結受阻，暫緩發行。** 沒有離線包、manifest 摘要或 RC ID。

[建置輸入與鎖定值](U-inputs.md) · [52 項逐案對照](U-matrix.md) · [核驗程序](../../../deploy/release/README.md)

## 阻擋原因

`scripts/release/build.sh "$sha"` 在映像查核停止。鎖定的 MinIO（摘要 `sha256:0bd79595…e55b245`）已無法匿名取得：quay.io 回 401，Docker Hub 拒絕存取，mirror.gcr.io 也沒有。其餘六項用途的映像均已按摘要備齊，ID 與 linux/arm64 相符。

解法二擇一：取得同一摘要的映像封存檔，沿用本 SHA 凍結。或改鎖另一個物件儲存映像，修改 [layout](../../../deploy/v1/layout.json) 後以新 SHA 重新凍結，並重驗私桶、權限、附件與復原。不得用其他映像冒用原標籤。

## 本次重驗

全部在隔離工作樹以 Node 26.15.1、pnpm 12.30.1、Go 1.27.5 執行，只用合成資料。

| 項目 | 結果 |
| --- | --- |
| 輸入檢查、七個 Linux arm64 命令交叉編譯 | 通過 |
| `make verify`、`make build`（離線） | 通過 |
| 網頁單元測試 | 202／202 |
| 瀏覽器（Chromium、WebKit，375／768／1280px） | 72／72 |
| 主庫 API 實庫測試，PostgreSQL 16.11 | 9 組通過，無略過 |
| corepg 的 scope、accounts，PostgreSQL 16.11 | 通過 |
| Receiver 收件迴環，PostgreSQL 16.11 | 通過 |
| 修復執行器 `TestLive`，鎖定 Go 映像 | 通過、失敗、逾時、取消四種情境均確認回收 |
| 備份復原工具、維運與發行工具測試 | 通過，資料庫與物件為替身 |
| `deploy/release/test_rc.py` | 通過，使用合成包 |
| 依賴漏洞 | npm 115 個套件、六個 Go 模組均無已知漏洞（2026-12-29 查詢） |

npm 稽核直接以鎖檔中的公開套件名稱與版本查詢 registry 公告，未執行 `pnpm audit`。

## 尚未驗證

- 正式包凍結與獨立重驗、直連及 DMZ 新裝、同版復工、錯版拒絕、真實備份還原與物件一致性，均需 MinIO。
- 外部 OIDC、真實來源 403／412、Git 交付、受控服務與常駐 Worker 重啟，須另獲授權。Corgi SIT 由使用者安排。
- 本次由開發端執行，不是獨立 QA，也未經人工簽核。

## 前一候選 f8bb84b（2026-12-27，已由上文取代）

2026-12-27（台北）。最終受測來源 `f8bb84b345a928423001e964f82c843edbe824c3`。基準為 [U8](../devlog/U8.md) 後的整合分支，異動詳 [U9](../devlog/U9.md)。目標為 Linux arm64，直連及選配 DMZ 使用同一包。

### 核對範圍

- 以完整 Git 提交、唯一契約、兩份 V1 及依賴摘要識別原始碼。離線包清單摘要與 RC ID 須由實際建置及凍結取得，目前未產生。
- 每波只沿用受測範圍及對應 SHA 的分段證據。U9 獨立 QA 分別負責主站與 Receiver 保存、交付工具與全專案整合。單元與迴環結果不代替實站。
- 本機缺少指定 ID 的 PostgreSQL、MinIO、Prometheus 及 Go 隔離映像。須補齊後在乾淨同版工作樹執行正式離線建置與獨立重驗。拒絕以其他標籤、較新 PostgreSQL 的測試結果或舊雙站摘要代替。

### 獨立 QA

第一版 `1b177f1ed1a8096ce182471f98a3a9c94fd03ad1` 的離線安裝與建置通過，驗證器在 Receiver 函式拆分後仍於啟動函式尋找迴環位址檢查，導致 make verify 失敗。後續唯一異動為 contracts/unified/verify.cjs，追蹤設定到監聽器的實際接線，13 個反例均被拒絕。其餘服務、Web、資料庫及發行腳本沿用逐檔相同的分段證據。

u9-final-qa 在乾淨副本執行 `unset GOROOT`、`make bootstrap OFFLINE=1`、`make verify`、`make build`。最終版三個 Make 命令均回傳 0。六個 Go 模組、建置測試 3 項、Web 220 項、CLI 5 項及統一契約檢查通過。170 項 HTTP 操作與 1 個外送 Webhook 已掛載。掛載檢查不代表逐項實站驗收。

Chromium 和 WebKit 的合成回應測試 20 組通過，含 40px 高、8px 圓角、焦點、看板確認、版本拒絕、保存頁及七種角色。修正版重新執行 20 組均通過，與第一版正式 Web 產物摘要相同。強制色彩模式保留原生箭頭，Chromium 圓角 8px、WebKit 5px。Impeccable 掃描為空陣列。

#### 保存與清理

u9-01-qa 在 Docker PostgreSQL 16.16-alpine、Flyway 13.13.0、實際本機程序及合成物件與來源端執行。先核對 `b4771d812bab369e5d63c8cd78e1efb3a017caec` 的 34 個路徑，再以第一版整合提交重建服務。兩座獨立 Receiver 空庫相符，同版復工只見一筆 V1。以主站、Receiver 實際驗庫角色測試，拒絕錯版。

首輪測試庫本機連線沒有要求 SCRAM，管理員建立被拒。改用正式設定後，主站 100 筆 HTTP 紀錄涵蓋六項操作、兩組織隔離、物件簽章迴環及稽核通過。管理連線改用支援 TLS 1.3 的測試端後，Receiver 46 筆 HTTP 紀錄涵蓋五項 mTLS 操作、拒無憑證、投遞清理、保留 ACK、路由隔離及程序重啟通過。另驗 Receiver 排程啟停、撤權回滾與稽核，未跨一小時觀察真實排程。未驗正式物件站台及外部來源。

#### 交付

u9-release-qa 於獨立副本執行 `scripts/release/build.sh --check-inputs "$sha"` 及 `--cross-compile "$sha"`，預期靜態輸入一致、七個命令皆為 Linux arm64，首版與修正版都通過，七筆摘要一致。兩版執行 `scripts/release/build.sh "$sha"` 都在鎖定映像查核停止。直連和 DMZ 設定輸出與合成 RC 反例通過，完整安裝、復原及實際 RC 重驗仍待驗。


兩種情境各用資料庫與物件替身執行備份和還原，實際封裝與加解密核對附件內容、類型、收據、Vault、目的端授權與停領狀態。錯誤金鑰在目的端寫入前被拒絕。合成 RC 工具 36 項檢查通過。

### 放行決議

**暫緩發行。** 沒有完整的離線包、manifest 摘要或 RC ID。不得將舊版雙站候選或本機替身簽為單站正式版。依[驗收矩陣](U-matrix.md)補證後再議。

1. 補齊鎖定映像並核對 ID 與架構，重驗 Runner 真隔離、兩種拓撲新裝、錯版拒絕、同版復原及資料一致性。
2. 備妥漏洞公告資料或可用的稽核環境，完成 V25 依賴漏洞稽核。模組完整性檢查不涵蓋漏洞資料庫。
3. 取得授權後補真實來源 403／412、Git 交付、外部登入、受控服務與常駐 Worker 重啟，含 V13、V14、V23、V24 及 AI 全鏈。Corgi SIT 由使用者安排。
4. 同一候選完成獨立重驗及人工簽核。本次僅本機整合，未推送、部署或發布。

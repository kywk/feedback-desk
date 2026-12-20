# R10-QA｜V22 災難復原獨立驗收

2026-12-20 · **修正版本卡 DR 路徑通過，完整重播 exit 0，241 項檢查皆通過。**

- 負責人 R10-QA（GPT-6）。原基準 `dfa1b2d3e037abebad2189c175f3c61d8fad3e7a`，修正後實測 `926f6ee9dd037da22d387baa51240db161cdd6f7`。依 [R10 V22](../tasks/R10.md)、[復原作業](../../deployment/recovery.md)、[部署契約](../../../deploy/v1/README.md) 在私人 clone checkout 修正版，來源及目的使用同版發行包、全新隔離資源及合成資料。
- macOS arm64、Python 3.13.15、Node 22.23.2、pnpm 11.25.0、Go 1.27.4（解除 GOROOT）。兩版均以 `scripts/release/build.sh <SHA>` 離線建置成功，指定私人 pnpm store/cache，131 筆政策驗證、76 套件重用、下載 0，Go 本機檔案 proxy。修正版發行 manifest SHA-256 `678a190cab72d853e124848d9e7320471910bfd0da30a72de5a24199d53d74c3`，66 檔案結束後逐一重算相符，19 白名單產物。layout 1，Airedale／Collie／Integrations OpenAPI 1.1.0，Agent 1.0／1.0.0，鎖版 Linux arm64 PostgreSQL 16.11、Flyway 13.13.0、MinIO 等映像。

## 修正版完整重播

來源 `f34242c071ca2a0d93ae2614`，全新還原目的 `38b7936fceedaf178c2e21a9`。備份 `a6422f6284fc2a7eba5f055e`，完成 manifest SHA-256 `e83a2b83909449ddf35eec17b3da0a520331c3e25ea640a6193572a26bd50998`。

| 驗收 | 實際結果 |
| --- | --- |
| 全新 all | 三庫初始化、11 個容器、雙站 HTTPS、Receiver、DMZ 隔離通過。Worker、native、runtime、runner 留在未配置狀態，全程無實際外送。 |
| Vault | 管理員 API 主金鑰 v1→v2，同一內建秘密及組織外部秘密各兩版輪替均成功。備份保留兩歷史主金鑰、兩外部不可變參照及摘要。還原驗舊封裝／外部 MAC，原 Vault MAC 與兩版金鑰一致，目的 run 啟動後管理員實際使用兩重掛版本均 HTTP 200，僅回中繼資料。 |
| 三庫資料 | 備份前、來源停領後與目的還原後逐表完整列摘要全等。Airedale 29 表／29 列、Collie 64 表／53 列、Receiver 8 表／5 列，共 101 表／87 列。目的三庫原系統識別、卷、網路均為新值，DB/S3 憑證及 TLS CA 各自獨立。 |
| 三桶、附件及私有檔 | Airedale 實際附件 34 bytes／text/plain，Collie evidence 32 bytes／binary/octet-stream，artifact 43 bytes／text/plain。以各桶專用身分、非 root、獨立 mc 設定實際讀回，同 SHA-256、key、大小及 Content-Type。artifact 以同桶身分 pipe 後 self-copy 設定 MIME，備份索引確認。來源與目的的 Collie 兩桶雙向 AccessDenied。兩站登入、原單與附件下載均通過，uploads、runner 及一份合成執行 journal 摘要一致。 |
| 未結及收據 | 兩站透過 API 建合成原單及附件，Collie policy 經 API 設定，於該新庫預置一筆 pending 合成 work item（attempts=0、lease=0，授權 jobs 查回）。Receiver 以本機簽章事件及合成消費者實際簽收一筆 ACK、一筆未領。原授權身分唯讀查回，恢復前後 agent_attempts、repair_attempts 均為 0。 |
| Backup／restore／停領 | 實際 `backup` 與全新 `new all` 後的 `restore` 均 exit 0。來源與目的停領期間 `local up` 皆 exit 1，state、hold 及容器執行狀態不變。來源完全停機後才建立目的 run，依參照重掛合成外部版本。 |
| Review／proof／單邊復工 | `restore --review` exit 0，before 等於 after，兩筆未結列均可證明未派送，完整保留終態收據；一份 journal 對帳。缺項 proof exit 1、`reconciliation-items-incomplete`，hold 保留。完整 proof 以具權本機操作人、證據 SHA-256 核准，resume exit 0、成功稽核後只有目的 run 解除 hold，來源再次 up 拒絕，目的實際 up 及雙站／Receiver 就緒通過。 |
| 復工去重及遮蔽 | 原兩站操作鍵再次送同一合成原單均 202、原 operationId/resourceId 不變。Receiver 已 ACK、pending 兩事件重送皆回原 delivery ID 且狀態不變。重播前後 16 張涉及原單、收據、工作、嘗試及物件的表摘要一致，跨備份至復工 work_items、deliveries、delivery_receipts 全列摘要亦一致。稽核與備份中繼資料掃描未發現本次封裝金鑰、Vault、外部版本、DB/S3、帳號或路由秘密原文。 |

受控稽核來源 9 組、目的 7 組 started/結束均配對且綁定修正版 SHA。主要請求如下。

| 動作 | request ID | 結果 |
| --- | --- | --- |
| backup | `9460737d-0206-42ab-993e-54be7df55dd2` | success / 0 |
| restore | `b792b08f-d635-4bbe-a079-aa94180f8e53` | success / 0 |
| review | `342e9a78-98f9-4b20-94b6-729d5d3f8c00` | success / 0 |
| resume 缺項 | `fd817549-edf9-4b63-8893-b882c3eb94e9` | denied / 1 |
| resume 核准 | `14ef12ee-8840-4b72-a307-0f4daf7264b5` | success / 0 |

## 故障與複驗紀錄

- 基準首次非 root artifact put exit 1，`Unable to save new mc config. open /tmp/mc/config.json: permission denied.`。鎖版 MinIO 無網路最小重現確認 root 健康檢查使用的目錄 0:0／0700、config.json 0:0／0600；非 root 共用路徑 exit 1，獨立 MC_CONFIG_DIR exit 0。初次 Vault 與兩站附件已通過。
- 基準第二次 QA 探針改用非 root 專用設定，三桶讀回及雙向拒讀、未結工作和 Receiver 收據通過，正式 backup 仍 exit 1／`recovery-transfer-failed`（request `1ce5213c-8257-402c-bbf5-5d587ad2b151`）。備份 `2002872dcd4c116e9b3fd2ab` 產出三庫 dump，尚無完成 manifest。停領閘門拒啟。已即時 hc 回報修正，保留現場。
- 修正版私人 clone 首次建置拾到系統 Python 3.9，未建立 run。固定工具路徑後離線建置通過。第一次修正版真備份 `09a4f3dc0dfa13b813c6e3fc`、全新還原、101 表／三桶／Vault／私有檔及正式 review 均通過。私人 QA 額外檢查誤用 review 的 ledgers 查 repair_attempts 而 KeyError。正式回應 counts 中 agent_attempts、repair_attempts 均 0。修正 QA 私人腳本後以同一發行摘要、新來源及新目的全程複驗通過。該次兩端 hold 及證據完整保留。

## 安全停止、交付與範圍

| 版本／run | 結束相位 | 容器／卷／網路 |
| --- | --- | --- |
| 基準初次 `384318864458033dd83be550` | stopped | 11／5／8 |
| 基準 backup 失敗 `de0e1e78b253ba8923262446` | stopped，hold | 11／5／8 |
| 修正版初次來源 `4c11faa02bf18aea39726513` | stopped，hold | 11／5／8 |
| 修正版初次目的 `89be86e04000799233491014` | stopped，hold | 5／5／8 |
| 完整複驗來源 `f34242c071ca2a0d93ae2614` | stopped，hold | 11／5／8 |
| 完整複驗目的 `38b7936fceedaf178c2e21a9` | stopped，唯一本次核准復工 | 11／5／8 |

逐一核對完整容器 ID、run 標籤、原卷與網路身分，60 個 Compose 容器運行數 0，保留 30 卷、48 網路。另兩個無網路診斷容器 exited、無卷。

私人根目錄（0700）`/private/tmp/airedale-r10-v22-qa.6B7bp1IL/`，入口 `replay.sh`、依賴 `qa.py`，說明 `README.md`。在獨立同 SHA checkout 執行 `replay.sh <完整SHA> [同版發行目錄]`，每次新建來源及目的。完整通過證據 `replay.TpEeBYYo/attempt/`（逐表 SHA、未結清單與私有 proof、命令及去敏回應），初次修正版 `replay.sG7U72wn/attempt/`，基準 `attempt-01/`、`attempt-02/`。最終資源 `evidence/final-resources.json`，mc 最小重現 `logs/mc-permission-probe-02.log`。私人 clone、原始失敗腳本及所有卷保留。唯一提交候選為本去敏報告。

本卡未驗 V22 保存政策、外部來源附件按需取用、真實外部站台及執行節點，另依相應驗收證據簽核。DR 合成工作只驗停領、授權對帳及不重送。

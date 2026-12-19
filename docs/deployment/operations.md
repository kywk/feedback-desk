# 安裝、CLI 與救援責任

以下為 R1～R10 要交付的操作契約。R0 尚未安裝或執行這些命令。

| 入口 | 目標操作 | 權限與失敗行為 |
| --- | --- | --- |
| airedale | login、workspace list、report list/create/show、message send、attachment upload、token issue、mcp | 與網站使用同一 API。依個人或受限巡檢身分授權，不能取得資料庫憑證 |
| collie | workspace/source/repository/agent/task list、task cancel、ticket analyze/takeover、doctor | 逐工作區查權。取消先封鎖結果，對帳前不能宣稱已回收 |
| make db-init | 受控環境逐庫初始化 | 限新空庫與可驗證同版。憑證和遷移角色不注入一般 CLI |
| make bootstrap-admin | 建立首位管理員及預設組織 | 僅無管理員時允許，並行執行也只成功一次，稽核不得記錄登入秘密 |
| 受控帳號救援 | 驗證維運身分及目標，核發短效單次救援憑證 | 與首次建立分開。完成後撤銷舊階段、稽核操作者與結果，不開放公開重設管理員 |
| make doctor | 確認版本、探針、驗庫、來源與佇列 | 唯讀報告可用、缺項與修復方式，敏感值一律遮罩 |
| make backup、make restore | 備份或還原至指定隔離目的地 | 先核對組織、版本、物件與金鑰版本。禁止未授權覆寫或恢復外部派工 |

## 部署順序

1. 依[部署拓撲](../architecture/overview.md)選擇獨立或組合服務，分開提供資料庫、物件桶及 Secret。DMZ Receiver 不持有內網資料庫權限。
2. 檢查發行版本，逐庫 Flyway 初始化並驗證，建立首位管理員。先通過唯讀探針，再開放人工報案。
3. 設定來源、起點、可回寫範圍。先送一張合成單確認重送不重派，再逐角色啟用 AI。跨來源備援及定期清理預設關閉。
4. 復原演練時封鎖對外寫入，使用隔離站核對原單、證據、工作與外部收據。已發送未確認的操作由原身分查回。只在有明確授權且對帳完成後恢復正常排程。

R10 管理手冊需交付實際參數、必要環境變數名稱、權限清單、預期輸出、故障排除及回復步驟。詳見[資料保存與維運要求](../architecture/storage-operations.md)。

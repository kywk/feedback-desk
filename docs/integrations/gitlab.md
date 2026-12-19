# GitLab Issues 與合併請求

GitLab.com 與 Self-Managed 每條綁定限定站台及專案。[接收端](../../contracts/integrations/openapi.yaml) 驗證 TLS、X-Gitlab-Token、事件種類及 project.id。Issue Hook 對應建立、更新、結案及重開。Note Hook 只接受 Issue 留言，排除 MR、提交及自身回聲。用站台、專案及穩定物件 ID 定位，iid 僅在專案內用於連結及 API。不同站台相同 iid 必須隔離。

以 REST v4 核對最新 Issue、Notes、保密與內部留言可見性。定期按更新時間重疊分頁，核對已知物件的可見性與修訂，補足未傳遞的異動。無權讀取時封鎖後續輸出。回寫欄位須列入許可清單。

修復任務另驗程式庫授權、目標分支與基底。推送前保存預計分支與提交，建立 MR 前記錄操作鍵。若回應遺失，按專案、來源與目標分支、提交及操作標記查核 MR，不能確定時轉人工。測試重送、機密單、Token 撤銷、來源與修復庫不同及建單後斷線。

參照 [GitLab 事件](https://docs.gitlab.com/user/project/integrations/webhook_events/) 與[共用規則](../../contracts/README.md)。

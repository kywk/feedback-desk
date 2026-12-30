# 隔離 PostgreSQL 專項

從儲存庫根目錄執行。需本機 Docker、Python 3、Go 1.27.5 與模組快取，以及已快取的 `postgres:16.16-alpine`、`flyway/flyway:13.15.0`。任一組失敗即停。

```sh
python3 -B tests/e2e/v1/corepg/run.py scope accounts
```

| 組別 | 驗證內容 |
| --- | --- |
| scope | 跨庫拒絕與租戶隔離，重啟後再跑一次 migrate validate |
| accounts | 首次建帳競爭、救援與稽核，沿用 [test-postgres.sh](../../../../services/airedale/cmd/airedale-admin/test-postgres.sh) 的 CHECK |

整併 API 由 [test.sh](../../../../services/airedale/internal/api/test.sh) 驗證，不在本入口。

每組建立無外網的新庫，只用合成資料。每組輸出一行 JSON，`result` 為 `PASS` 才算通過，略過、漏跑或未停止容器都算失敗。腳本只停止容器，由執行者依輸出的 `container`、`volume` 清除。每次執行另留下已結束的 Flyway 容器，須一併移除。

# C1 隔離測試

從 services/collie 執行。每個測試環境使用不同的 Compose 專案名稱，僅在本機發布隨機連接埠。可用 COLLIE_PORT 指定埠號。保留同一個 shell 的專案名稱和兩組密碼，既有資料卷不會因修改環境變數而重設帳號。

```sh
export COMPOSE_PROJECT_NAME="collie-c1-$(openssl rand -hex 6)"
export COMPOSE_FILE=deploy/compose.yaml
export COLLIE_MIGRATOR_PASSWORD="$(openssl rand -hex 24)"
export COLLIE_APP_PASSWORD="$(openssl rand -hex 24)"
docker compose config --quiet
docker compose build collie
```

僅使用 config --quiet 檢查，完整設定會展開密碼。以下指令供 C1-05 接上 schema 檢查並整合 db/init、db/migrations 後執行。PostgreSQL 首次初始化完成後才開放 TCP，Flyway 成功退出後才啟動 Collie。

```sh
docker compose up -d --wait --wait-timeout 120
docker compose ps -a
endpoint=$(docker compose port collie 8080)
curl -fsS "http://$endpoint/healthz"
curl -fsS "http://$endpoint/readyz"
docker compose exec -T db psql -U collie_migrator -d collie -c 'SELECT version, success FROM public.flyway_schema_history ORDER BY installed_rank;'
docker compose down
```

down 會保留資料卷。沿用原環境再次執行 up 與查核指令，重新取得連接埠。預設模式為 all，可在 up 前執行 `export COLLIE_MODE=serve` 或 `export COLLIE_MODE=worker`。若要測試空庫，另開隔離專案。

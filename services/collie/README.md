# Collie · AI 工單處理平台

> **V1.0 重構入口**　[規格與架構](../../docs/README.md) · [交接與下一張卡](../../docs/tracking/handoff/current.md)。下方記錄重構前可操作版本，指令及部署限制僅適用舊實作，請勿用於新版初始化。

開發從[開工指南](../../docs/history/pre-r0/services/collie/docs/guides/kickoff.md)開始，依[實作計畫](../../docs/history/pre-r0/services/collie/docs/tracking/implementation-plan.md)分工，並用[環境準備清單](../../docs/history/pre-r0/services/collie/docs/research/readiness.md)確認各波所需證據。

**C3-05 本機回歸完成，實機驗收由專案負責人稍後執行。** [接手清單](../../docs/history/pre-r0/services/collie/docs/tracking/handoff/current.md)分列剩餘開發與驗收。預設只提供探針。通過 C3-05 後才進入 C4，現階段在 Airedale 人工處理。

先開啟[離線互動原型](docs/ux/index.html)體驗報案、補件、審查與驗收。原型使用範例資料，沒有連接工單、Git 或模型服務。

| 工作 | 入口 |
| --- | --- |
| 確認產品與版本邊界 | [產品](../../docs/history/pre-r0/services/collie/PRODUCT.md) · [規格](../../docs/history/pre-r0/services/collie/SPEC.md) · [詞彙](GLOSSARY.md) · [50 項決策](../../docs/history/pre-r0/services/collie/docs/requirements/decisions.md) |
| 設計報案與工作台 | [UX](../../docs/history/pre-r0/services/collie/DESIGN.md) · [來源整合](../../docs/history/pre-r0/services/collie/docs/requirements/ticket-integrations.md) |
| 實作服務 | [架構](../../docs/history/pre-r0/services/collie/docs/architecture/overview.md) · [資料關聯](../../docs/history/pre-r0/services/collie/docs/architecture/data.md) · [流程](../../docs/history/pre-r0/services/collie/docs/workflows/lifecycle.md) |
| 核對操作與權限 | [服務邊界與收據](contracts/service-boundaries.md) · [整合測試情境](../../docs/history/pre-r0/services/collie/docs/testing/scenarios.md) |
| 串接外部服務 | [核心 API](contracts/openapi-v1.yaml) · [Ticket Adapter](contracts/ticket-adapter.md) · [Corgi](contracts/corgi-integration.md) |
| 規劃上線 | [部署](../../docs/history/pre-r0/services/collie/docs/deployment/topology.md) · [C9 恢復演練計畫](../../docs/history/pre-r0/services/collie/docs/deployment/clean-install.md) · [驗收](../../docs/history/pre-r0/services/collie/docs/testing/acceptance.md) |
| 接手開發 | [開發規則](AGENTS.md) · [交接](../../docs/history/pre-r0/services/collie/docs/tracking/handoff/current.md) · [Wave 計畫](../../docs/history/pre-r0/services/collie/docs/tracking/waves.md) · [派工指令](../../docs/history/pre-r0/services/collie/docs/guides/dispatch.md) |

## 待送件恢復

服務組裝端可在 `worker` 或 `all` 模式向 `app.Run` 傳入 `agents.Recovery`。每個綁定需提供同一資料庫、組織與專案的 Runtime、原 Corgi 身分、角色目標、即時授權檢查、來源連線及租約持有人。每輪每個綁定最多領一筆待重送工作。已知任務的補件沿用原任務與操作鍵。重送建立會先核對原發布版本，版本異動時停止並依[實測手冊](test/corgi/README.md#中斷與對帳)對帳。

此迴圈僅處理待送件，已送達或取消中的任務仍須另行對帳。預設 `cmd/collie` 尚未注入綁定。驗收變數僅用於測試，無法啟動來源、建立新工單或發布結果。

## 本機啟動與檢查

在 `services/collie` 使用 Docker Compose v2、OpenSSL 與 curl。以下指令都從服務目錄執行。首次建立獨立專案與空白 pgdata 卷，兩組密碼分別供遷移與應用使用。安全保存專案名稱、密碼和映像版本。同版重啟請沿用原設定，不要重跑亂數產生步驟。

```sh
export COMPOSE_PROJECT_NAME="collie-$(openssl rand -hex 8)"
export COMPOSE_FILE=deploy/compose.yaml
export COLLIE_MIGRATOR_PASSWORD="$(openssl rand -hex 24)"
export COLLIE_APP_PASSWORD="$(openssl rand -hex 24)"
export COLLIE_MODE=all
docker compose config --quiet
docker compose build collie
```

只用 `config --quiet`，完整設定會展開密碼。預設綁定本機隨機埠，可在啟動前用 `COLLIE_PORT` 指定未使用的埠。

建置只使用 Collie 目錄，採用 Go 1.25 Alpine 與 Alpine 3.23。Compose 等待 PostgreSQL 17 Alpine 就緒及 Flyway 13.13.0 以 `collie_migrator` 執行 `migrate` 和 `validate` 成功後才啟動服務。無須 Airedale、D1 或外部來源憑證。

```sh
docker compose up -d --wait --wait-timeout 120
docker compose ps -a
endpoint=$(docker compose port collie 8080)
curl -fsS -i "http://$endpoint/healthz"
curl -fsS -i "http://$endpoint/readyz"
docker compose logs flyway collie
docker compose run --rm --no-deps flyway validate
docker compose exec -T db psql -X -U collie_migrator -d collie -c 'SELECT installed_rank, version, type, script, checksum, success FROM public.flyway_schema_history ORDER BY installed_rank;'
```

首次初始化由 [db/init](db/init/) 建立應用角色，唯一版本檔為 [V1__init.sql](db/migrations/V1__init.sql)。預期歷史只有一列，順位與版本都是 1、類型 SQL、檔名與校驗碼符合本版且成功。空庫由 Flyway 安裝，單獨啟動應用不會建表。

三種模式都提供探針。`serve` 只啟動 HTTP 服務，`worker` 與 `all` 另執行背景檢查。預設未綁定來源，背景檢查通過會記錄 `worker idle`。切換模式時修改 `COLLIE_MODE` 後重跑上方的啟動與檢查指令，重新取得本機連接埠。

- `GET /healthz` 回傳 200 表示 HTTP 服務存活。
- `GET /readyz` 與背景工作共用 `platform.CheckSchema`，核對唯一歷史與校驗碼、PostgreSQL 17 欄位、限制、索引指紋及 `collie_app` 有效權限。通過時回傳 200，檢查失敗時回傳 503 並阻擋背景工作。若遷移本身失敗，先查 `docker compose logs flyway`。
- C1 的專案授權入口為 [auth.ReadProject](internal/auth/project.go)，呼叫端須傳入已驗證身分。探針不提供租戶資料，工作台與專案 HTTP API 尚未開放。

## 啟動失敗與同版恢復

1. 先看 `docker compose ps -a` 與 `docker compose logs flyway collie`。非空無歷史、版本或校驗異常可能在 Flyway 階段就中止，這時沒有可用的應用探針。若程序存活但結構或權限異常，應見就緒檢查失敗且背景工作停領。
2. 核對專案、卷、程式版本與角色。保留去敏錯誤與原卷，禁止補寫歷史、強制校正校驗碼、清庫或掛入其他版本資料卷。修正連線或權限設定後，僅在確認同版時重啟。結構不符則另建隔離空庫驗證。
3. 正常停止並重啟同一測試專案時，沿用首次建立的環境變數與映像。

```sh
docker compose stop collie
docker compose ps -a collie
docker compose down
docker compose up -d --wait --wait-timeout 120
```

收到 SIGTERM 後服務取消背景工作，HTTP 關閉最多等待 5 秒。正常停止顯示退出碼 0。`down` 保留資料卷，重新啟動後從取得 `endpoint` 那行開始重做檢查。再查歷史仍為同一列，核對合成工單、租約與收據沒有遺失或重複。未決操作先用原身分、操作鍵和內容摘要對帳，結果不明時保留待查，禁止換鍵重送。使用完畢執行 `docker compose down`，保留卷。

## 開發與隔離檢查

在服務目錄使用 Go 1.25 與 Node.js。按任務挑選檢查，先確認環境沒有指向既有資料庫或受控站的測試設定。

```sh
go test ./internal/platform ./internal/app
node contracts/verify.cjs
bash test/schema/run.sh
```

結構測試會自行建立並回收專屬 Compose 專案與卷，驗證同版重啟、錯版拒絕與權限。變更初始 SQL 時，只從新的隔離安裝重新核對 [CheckSchema](internal/platform/schema.go) 的 Flyway 校驗碼與目錄指紋，並重建映像。整合時執行 `go test ./...`，跳過的外部案例另列待驗。

## 工單事件與佇列

在服務目錄執行 `bash test/intake/run.sh`，以隔離 PostgreSQL、Flyway 與模擬來源驗證事件重送、游標補讀、雙 Worker 競領、中斷恢復及拒寫。查詢步驟見 [C2 驗收紀錄](../../docs/history/pre-r0/services/collie/docs/tracking/devlog/C2.md)。`app.Events` 需要呼叫端提供經驗證的來源綁定，預設服務仍只開放探針。

## Corgi 角色與結果

[角色契約](contracts/corgi-integration.md)區分私有回呼與 Gateway 驗證後釋出的結果。預設入口不會派工。整合端需提供核准身分、角色目標、即時授權與回收查核，私有回呼由 `app.AgentResults` 處理。Worker 恢復待送任務須取得有效租約並用 `RecoverWithLease` 或 `PollWithLease`，沿用已保存的操作鍵。

[本機測試紀錄](../../docs/history/pre-r0/services/collie/docs/tracking/devlog/C3.md)與[隔離實機測試](test/corgi/README.md)分開。未配置實機測試時，TestLivePM 會跳過。

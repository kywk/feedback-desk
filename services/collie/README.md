# Collie · AI 工單處理平台

開發從[開工指南](docs/guides/kickoff.md)開始，依[實作計畫](docs/tracking/implementation-plan.md)分工，並用[環境準備清單](docs/research/readiness.md)確認各波所需證據。

**C1、C2 已驗收，C3 待 Corgi 實機驗收。** 先開啟[離線互動原型](docs/ux/index.html)體驗報案、補件、審查與驗收。原型使用範例資料，沒有連接工單、Git 或模型服務。

| 工作 | 入口 |
| --- | --- |
| 確認產品與版本邊界 | [產品](PRODUCT.md) · [規格](SPEC.md) · [詞彙](GLOSSARY.md) · [50 項決策](docs/requirements/decisions.md) |
| 設計報案與工作台 | [UX](DESIGN.md) · [來源整合](docs/requirements/ticket-integrations.md) |
| 實作服務 | [架構](docs/architecture/overview.md) · [資料關聯](docs/architecture/data.md) · [流程](docs/workflows/lifecycle.md) |
| 核對操作與權限 | [服務邊界與收據](contracts/service-boundaries.md) · [整合測試情境](docs/testing/scenarios.md) |
| 串接外部服務 | [核心 API](contracts/openapi-v1.yaml) · [Ticket Adapter](contracts/ticket-adapter.md) · [Corgi](contracts/corgi-integration.md) |
| 規劃上線 | [部署](docs/deployment/topology.md) · [全新安裝與恢復](docs/deployment/clean-install.md) · [驗收](docs/testing/acceptance.md) |
| 接手開發 | [開發規則](AGENTS.md) · [交接](docs/tracking/handoff/current.md) · [Wave 計畫](docs/tracking/waves.md) · [派工指令](docs/guides/dispatch.md) |

## 本機啟動與檢查

在 `services/collie` 使用 Docker Compose v2、OpenSSL 與 curl。先執行[隔離測試指南](deploy/README.md)第一段指令，產生專案名稱與兩組密碼、檢查設定並建置映像。以下步驟沿用同一個 shell，避免既有資料卷的密碼失效。

建置只使用 Collie 目錄，採用 Go 1.25 Alpine 與 Alpine 3.23。Compose 等待 PostgreSQL 17 Alpine 就緒及 Flyway 13.13.0 完成[版本化遷移](db/migrations/) 後才啟動服務。無須 Airedale、D1 或外部來源憑證。

```sh
export COLLIE_MODE=all
docker compose up -d --wait --wait-timeout 120
docker compose ps -a
endpoint=$(docker compose port collie 8080)
curl -fsS -i "http://$endpoint/healthz"
curl -fsS -i "http://$endpoint/readyz"
docker compose logs collie
```

三種模式都提供探針。`serve` 只啟動 HTTP 服務，`worker` 與 `all` 另執行背景檢查。預設未綁定來源，背景檢查通過會記錄 `worker idle`。切換模式時修改 `COLLIE_MODE` 後重跑上方的啟動與檢查指令，重新取得本機連接埠。

- `GET /healthz` 回傳 200 表示 HTTP 服務存活。
- `GET /readyz` 與背景工作共用 `platform.CheckSchema`，核對成功的 Flyway 版本序列與應用帳號的資料表讀取權限。通過時回傳 200，檢查失敗時回傳 503 並阻擋背景工作。若遷移本身失敗，先查 `docker compose logs flyway`。
- C1 的專案授權入口為 [auth.ReadProject](internal/auth/project.go)，呼叫端須傳入已驗證身分。探針不提供租戶資料，工作台與專案 HTTP API 尚未開放。

## 停止與重啟

```sh
docker compose stop collie
docker compose ps -a collie
docker compose down
docker compose up -d --wait --wait-timeout 120
```

收到 SIGTERM 後服務取消背景工作，HTTP 關閉最多等待 5 秒。正常停止顯示退出碼 0。`down` 保留資料卷，重新啟動後從取得 `endpoint` 那行開始重做檢查。使用完畢執行 `docker compose down`。

## 工單事件與佇列

在服務目錄執行 `bash test/intake/run.sh`，以隔離 PostgreSQL、Flyway 與模擬來源驗證事件重送、游標補讀、雙 Worker 競領、中斷恢復及拒寫。查詢步驟見 [C2 驗收紀錄](docs/tracking/devlog/C2.md)。`app.Events` 需要呼叫端提供經驗證的來源綁定，預設服務仍只開放探針。

## Corgi 角色與結果

[角色契約](contracts/corgi-integration.md)區分私有回呼與 Gateway 驗證後釋出的結果。預設入口不會派工。整合端需提供核准身分、角色目標、即時授權與回收查核，私有回呼由 `app.AgentResults` 處理。Worker 恢復待送任務須取得有效租約並用 `RecoverWithLease` 或 `PollWithLease`，沿用已保存的操作鍵。

[本機測試紀錄](docs/tracking/devlog/C3.md)與[隔離實機測試](test/corgi/README.md)分開。未配置實機測試時，TestLivePM 會跳過。

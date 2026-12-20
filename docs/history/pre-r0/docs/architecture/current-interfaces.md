# G1-02｜Airedale 來源與介面契約

基準 `e2525879317818e652aeadd518bb87e0899e017e`。依 [G0 清冊](../research/clean-baseline.md)與 [B01～B03](../requirements/clean-baseline.md)固定驗收預期。基準程式仍接受部分反例。清理結果見 [G4](../tracking/devlog/G4.md)。本頁未宣告產品已通過驗收。

- [G2-01、G2-02](../tracking/tasks/clean-baseline.md) 分別拆除舊自動化與相容入口。G3-01、G3-02 同步移除調整重點及資料相依。依 [T1～T3](../guides/clean-baseline.md) 驗證。
- 清理後至 C4 接通前，人工報案、補件、留言、交接及結案仍可用。未綁來源或無 Corgi 時不派工、不顯示已派工、不承諾補派。不啟動 OpenCode、舊 Worker 或直連模型。
- G4 與 C3-05 均驗收後才進入 [C4](../../services/collie/docs/tracking/tasks/C4.md)。下文的跨服務例子描述轉接器行為，未新增公開 URL，也不把舊 API 改名轉送。

## 人工入口正反例

以隔離專案 `demo`、可見的第 `7` 號單、客戶稱呼「客戶」為例。以下路徑以 Worker 掛載點（Git `918c8c4cdfe4c492fcf3a305f498612f5f5a28b7:src/worker/index.tsx`） 為準，`P` 代表 `/api/v1/projects/:slug`，`R` 代表 `P/reports/:ref`，`S` 代表 `/api/patrol/projects/:slug/reports/:ref`。Web 的 `:publicId` 使用原單公開 ID。

每個反例先用有權限的身分測試，以免登入失敗掩蓋仍在註冊的入口。再以無權限身分確認不能越界。已移除的路由須查無註冊，舊請求不得成功、重新導向或改走預設操作。CLI 回非零，MCP 不列出已移除工具且直接呼叫失敗。逐案比對密碼、工單版本、留言、附件、未讀、通知與工作筆數，拒絕時不得有業務副作用。

### T1｜設定、帳號與狀態（G2-02）

| 入口 | 正例與預期 | 反例與預期 |
| --- | --- | --- |
| 執行檔與登入 | 新環境只安裝 `airedale`，預設使用 `~/.config/airedale`。使用者登入綁定站台，與專案狀態分離 | 只有 `feedback-desk` 舊目錄時要求初始化或登入，不搜尋、不搬移。無同名舊執行檔，專案指定另一站時不沿用原站憑證 |
| 帳號 | `airedale client create demo user7` → `POST P/clients` 只新增。具重設權限且帳號符合條件時，`airedale client reset demo user7` → `POST P/clients/:username/reset` | 移除 `project client-account` 與 `POST P/client-account`。重複新增不重設，重設不存在帳號不新增，拒絕重設本人自訂的密碼 |
| 建單與附檔 | `airedale create demo --title 畫面異常 --description 送出後空白 --attach a.png`；留言、草稿與留言編輯同用 `--attach` | 單用 `--image` 或混用 `--attach a.png --image b.png` 均在上傳前失敗，不忽略舊參數 |
| Web 清單 | `/p/demo?tab=client` 查等客戶，另有 `developer`、`completed`、`all` | 移除 `?status=new` 舊分支。與 `tab=client` 並送不能覆蓋頁籤。未知查詢不得放寬可見範圍 |
| 團隊清單 | `GET P/reports?status=new&status=needs_input`、`airedale reports demo --status new`、MCP `list_reports` 的 `status: ["completed"]` 可篩選 | 混入 `待處理`、`待審核` 或未知狀態時整筆失敗，團隊 API 回 422 `invalid_status`，不可退成查全部 |
| 團隊改狀態 | `airedale status demo 7 needs_input`、`POST R/status` 帶 `{"status":"等客戶"}`、MCP `set_status` 用 `new`。顯示名依站台精確比對，`new` 對應「等工程師」 | 舊別名與非本站的「等業主」拒絕，API 回 422 `invalid_status`。寫入 `completed` 或「已完成」回 422 `completed_by_client_only`，加 `force` 也不能結案 |

核對 CLI（Git `918c8c4cdfe4c492fcf3a305f498612f5f5a28b7:src/cli/index.ts`）、設定（Git `918c8c4cdfe4c492fcf3a305f498612f5f5a28b7:src/cli/config.ts`）、狀態解析（Git `918c8c4cdfe4c492fcf3a305f498612f5f5a28b7:src/shared/status.ts`）、Web（Git `918c8c4cdfe4c492fcf3a305f498612f5f5a28b7:src/worker/routes/web.tsx`） 與 團隊服務（Git `918c8c4cdfe4c492fcf3a305f498612f5f5a28b7:src/worker/lib/team.ts`）。保留現用站台設定與 API 篩選，不依設定名稱前綴整批移除。

### T2｜留言取代調整重點（G3-01、G3-02）

| 移除的入口 | 保留的正例 |
| --- | --- |
| Web `POST /p/:slug/reports/:publicId/adjustment`，一併移除既有 410 處理器 | 同單 `POST /p/:slug/reports/:publicId/messages` |
| CLI `adjust`、API（Git `918c8c4cdfe4c492fcf3a305f498612f5f5a28b7:src/worker/routes/api.ts`） `POST R/adjustment` | `airedale message demo 7 --body 已補圖 --attach a.png`，或 `POST R/messages` 帶 `{"body":"已補圖"}` |
| 巡檢（Git `918c8c4cdfe4c492fcf3a305f498612f5f5a28b7:src/worker/routes/patrol.ts`） `PUT S/adjustment` | 受限巡檢身分用 `POST S/messages` 或 `POST S/drafts`，保留寫入稽核及專案 attention 查詢 |
| MCP（Git `918c8c4cdfe4c492fcf3a305f498612f5f5a28b7:src/worker/mcp.ts`） `write_adjustment` | `add_message` 使用專案、原單公開 ID、`body` 及選用的 `upload_ids` |

- **上傳**　開單使用 `PUT P/uploads`。留言使用 `PUT R/uploads?purpose=message`、`POST R/upload-url` 帶 `{"purpose":"message"}` 或 MCP `request_image_upload` 指明 `message`。Web `PUT /p/:slug/uploads` 保留 `report`、`public`、`message` 各自權限。工單上傳、簽發及工具拒絕 `adjustment`、未知或缺漏用途，不簽發、不落檔。客戶也不得把舊用途改成留言。簽名上傳（Git `918c8c4cdfe4c492fcf3a305f498612f5f5a28b7:src/worker/routes/files.tsx`） 再驗用途、身分、效期與一次性授權。跨單、跨專案或用途不符的 ID 不得掛入留言。
- **讀寫與可見性**　正常留言夾帶 `adjustment_note` 也要拒絕。詳情、面板、相簿、清單、看板、巡檢與工具輸出均無調整欄位、唯讀區、警告或附件種類。事件、通知、未讀及 attention 不再參照 `adjustment_updated_at`。團隊草稿未送出前不進客戶 HTML、JSON 或相簿，客戶取草稿檔回 403。
- **編輯與收回**　保留 R、S 下的 `PUT /messages/:id`、`DELETE /messages/:id` 與 MCP `edit_message`、`withdraw_message`，各入口仍受原身分限制。團隊可管理團隊留言，客戶在可操作入口只能管理自己的留言。編輯、收回不改狀態與「最後更新」。收回後讀取排除軟刪除留言，附件回 404。
- **完成**　團隊在 `new` 單正常回覆後轉 `needs_input`，客戶補件回 `new`。團隊、巡檢用 `POST R/request-completion`、`POST S/request-completion` 或 MCP `request_completion` 送確認留言，維持等客戶。客戶在網頁按「完成」或「通過」才結案。

## T3｜撤除 W1～W4 API（G2-01）

依 基準 e252587 的 automation 路由 與 團隊 API（Git `918c8c4cdfe4c492fcf3a305f498612f5f5a28b7:src/worker/routes/api.ts`） 逐一反測。下表每個方法與路徑均撤銷，連同專用授權及執行鏈移除。`A` 代表 `/api/automation/:project_slug/:environment`，`T` 代表 `R/automation/:environment`。

| 基準路由（每一項皆為反例） | 後續責任 |
| --- | --- |
| `GET A/events`、`POST A/input` | Airedale 保留來源異動與可見快照，C4 由 Collie 主動讀取 |
| `POST A/claim`、`POST A/renew`、`POST A/progress` | Collie 管理工作、租約與進度，來源只接收可公開摘要 |
| `POST A/operations/intent`、`POST A/operations/receipt` | Collie 持久化操作意圖與對帳結果，來源保有自身寫入收據 |
| `POST A/decisions`、`POST A/mr-links`、`POST A/local-branches` | Collie 經 Corgi 研判，隔離 Runner 執行獲准操作，GitLab 確認 MR |
| `POST A/inspection-events`、`GET A/inspection-links`、`POST A/inspection-links` | 移除舊 Whippet 巡檢建單與關聯，不影響人工巡檢 API |
| `POST A/deployments`、`GET A/retest-intents`、`GET A/retest-intents/:request_id` | 部署系統確認實際版本，Collie 編排驗證 |
| `POST A/retest-runs`、`POST A/retest-results` | Whippet 管理 Run 與結果，通過不能直接結案 |
| `GET P/automation/:environment/deployments/:deployment_id`、`GET P/automation/:environment/retest-runs/:run_id` | 移除團隊端舊部署與重測查詢 |
| `GET T`、`POST T/review`、`POST T/evidence` | 工作台另驗成員權限、審查資格及證據可見性，不繼承舊核准 |

**保留對照**　個人團隊帳號仍可 `POST R/claim`、`POST R/release`、`POST R/handoff`。他人認領時一般搶領回 409 `claimed_by_other`。強制轉交僅改認領歸屬。指派、認領、釋放或交接均不代表切換自動處理權。移除 原 0016 由認領推定 `automation_manual_takeover` 的回填與觸發邏輯，保留獨立的明確接手狀態及 `report_revision` 來源修訂語意，不依賴舊佇列。

## 跨服務正反例（C4 起，E01、E10、E15）

依 [Ticket Adapter](../../../../../services/collie/contracts/ticket-adapter.md)、[操作與收據](../../../../../services/collie/contracts/service-boundaries.md) 及 [架構流程](clean-baseline.md)。Airedale 決定原單、版本、可見性、接手與結案。Collie 決定案例階段、授權、租約與重試。工作完成、核准、部署成功皆不等於原單完成。

### 收件與版本

已驗證的 `connectionId` 綁定組織、專案、來源實例、環境與能力。以來源實例和穩定 `external_id` 定位原單，帳號以來源實例及穩定帳號 ID 對應。保留實際觸發人、核准人與 AI 身分。不同站台同編號不得合併，來文自稱管理員、跨租戶或未宣告的能力不授權。Collie 不直讀 D1。

以下是標準事件（Git `918c8c4cdfe4c492fcf3a305f498612f5f5a28b7:services/collie/contracts/events/ticket-event.schema.json`）的合成正例。

```json
{"schema_version":"1.0","event_id":"evt-8","type":"comment.created","external_id":"ticket-a","source_revision":"8","occurred_at":"2026-12-12T01:00:00Z","comment_id":"msg-2"}
```

1. 首次綁定記錄起點，既有未結單須另獲授權。正常續讀將事件、衍生工作與游標同交易保存，失敗不推進。同版重啟從已提交游標續讀。
2. 有效事件持久化收件與唯一收據後回 202。同來源同 `event_id` 同內容只收一次，改成 `msg-3` 沿用識別回 409 並隔離。缺 `comment_id`、錯版或多帶權限欄位拒收。跨渠道按工單、有效輸入版本與階段去重，排除自身回覆。
3. 事件只提示異動。重讀一致的原單版本、狀態、留言與附件權限。補件、編輯、收回等有效輸入改變須使舊版本失效，即使畫面「最後更新」未變。游標、時間戳、工作租約、進度版本均不能代替來源修訂。

### 寫入與重送

| 情境 | 必須觀察到的結果 |
| --- | --- |
| 已保存內容摘要，持有效租約的唯一寫入者以 `{external_id:"ticket-a", expected_revision:"8", operation_key:"reply-8"}` 發布獲准公開留言 | 寫前重讀，Airedale 落筆當下原子核對版本、權限、接手與關閉狀態。成功只新增一則，回來源留言 ID 與新修訂，確認收據後才計一次追問 |
| 寫前有人補件、收回附件、明確接手或結案，或執行者失權、租約過期 | 舊結果停寫並記錄原因。版本改變重新評估，接手或結案停止後續自動寫入，釋放認領不恢復舊授權。內部內容不可改為公開 |
| 回應遺失、同版重啟或同鍵重送 | 原身分重新驗權，沿用原鍵與摘要查來源收據或留言。已成功只認原結果，同鍵異內容拒絕。未知進入 `reconciling`，無法查證交人工，不換鍵重送 |
| 進度版本 5 已顯示，再送 5 或晚到 4 | 相同投影不新增對話，拒絕倒退。只顯示獲准摘要、階段和下一步 |
| C5 工作台人工操作，具權成員帶強 `If-Match` 與 `Idempotency-Key` | 依組織、專案、操作者、工單隔離。受理回 202 與收據。同鍵同內容同條件回原收據，異內容回 409，新鍵帶過期 ETag 回 412。撤權後不得查回舊收據 |

工作台 ETag 與來源 `expected_revision` 分開驗證。上述 202、409、412 依各自契約使用，不推定尚未定義的 Airedale 轉接器 HTTP 狀態碼。

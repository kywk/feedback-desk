# Ticket Adapter v1

[Collie 核心 API](openapi-v1.yaml) 是 C0 目標契約，涵蓋工作台查詢、操作、進度串流與標準事件接收。此處定義 Collie 內部轉接器責任。Airedale 保留來源資料權威，由內網主動連線。Jira 在 C11 進行實機整合，C2 使用不同能力的模擬來源。供應商的原始 Webhook 須先驗證、正規化，不能直接作為內網 API 憑證。

## 連線與操作

以驗證後的 connectionId 決定組織、專案、來源實例及允許操作。來源實例與穩定 external_id 定位原單。外部人員以來源實例及穩定帳號 ID 對應，逐次檢查來源可見性與 Collie 角色。下列方法均以受限連線為前提。

| 方法及輸入 | 輸出與限制 |
| --- | --- |
| getCapabilities() | 公開與內部留言、附件、欄位、狀態轉換、事件、輪詢及版本條件寫入能力。未宣告就停用該操作 |
| getTicket(external_id) | 最新原單、版本、作者、目前狀態、允許轉換、可見範圍。關閉或接手即停止後續自動寫入 |
| listComments(external_id, cursor)、getAttachments(external_id, cursor) | 分頁提供穩定 ID、版本、作者、可見範圍及受控參照。排除收回內容，禁止把內部附件帶入對外回覆 |
| receiveEvents(envelope)、reconcileChanges(cursor) | 輸出[標準事件](events/ticket-event.schema.json)與下個游標。先落盤再推進游標，缺事件來源以重疊時間窗核對 |
| postComment(target, visibility, body)、transitionStatus(target, transition_id)、updateFields(target, changes) | target 含 external_id、expected_revision、operation_key。回傳外部收據或待對帳。狀態預設唯讀，僅允許白名單欄位與合法轉換，內部留言不可降級為公開 |

## 一致性與驗收

1. 事件依來源實例及 event_id 去重，內容摘要不符回 409。輪詢事件以穩定物件 ID、版本、事件類型產生固定識別。跨渠道再以工單、有效輸入版本與階段去重。事件只提示變更，重新查證原單和操作者，排除自身回覆。時間戳不代表版本順序。
2. 手動操作依組織、專案、操作者、工單及 Idempotency-Key 去重。先驗身分與權限，同鍵同內容及相同 If-Match 回原收據，異內容回 409。新操作須核對最新強 ETag，過期回 412。核准須具 Reviewer 人員資格、當前方案摘要及有效授權。來源標籤與留言均不能提高權限。
3. 對外操作先持久化操作鍵、內容摘要與預期版本。實際寫入前重查狀態與唯一寫入者，能條件寫入時必須使用。來源無法保證原子條件時記錄競態風險並事後查證。結果不明進入 reconciling，查原留言、轉換或外部收據，無法證明未執行時交人工，禁止盲目重送。
4. 驗收含同一事件重送、同鍵不同內容、過期核准、AI 自身回聲、失聯期間結案、不可見留言、同編號不同站台與跨租戶拒絕。對外顯示只使用獲准的摘要。

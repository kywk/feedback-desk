# W 系列實作計畫與任務卡

[Issue #1](https://github.com/kywk/airedale/issues/1) · [規格](../../requirements/workspace-hub.md) · [畫面](../../requirements/workspace-hub-visual.md) · [架構](../../architecture/workspace-hub.md) · [流程](../../workflows/workspace-hub.md) · [RBAC](../../architecture/workspace-rbac.md) · [驗收](../acceptance-w.md)

W0 規格完成。W1 實作與 QA 證據已整合至 `feature/workspace-hub`。W2 進入契約階段，W3～W6 各待前批 QA。接手時核對並記錄任務卡的實際基準 SHA。[目前交接](../handoff/current.md)

## 依賴與交付

| 批次 | 前置 | 可交付路徑 | 故事 | 驗收 |
|---|---|---|---|---|
| W1 | W0 | 原工作看板切清單，保留節點、狀態與操作 | 11～16、28，責任與健康待後批 | WA01～02 |
| W2 | W1-QA | 本區嚴格等我處理、排序及決策入口 | 2～5、16 | WA03～04 |
| W3 | W2-QA | 跨區總覽、收藏、側欄、換證與返回 | 1、6～10、28 | WA05～06 |
| W4 | W3-QA | 節點健康、異常入口與監控追查 | 17～20 | WA07～08 |
| W5 | W4-QA | 本區人員及直接角色管理、對帳 | 21～22、26～27 | WA09～10 |
| W6 | W5-QA | 組織矩陣、群組、停用與全流程 | 23～28 | WA11～12 |

## 寫入責任

按[派工手冊](../handoff/dispatch.md)核對基準、認領與權限。每批依 C → B → F → QA 整合，W1 只需 F 與 QA。可在 C 凍結後用合成回應並行 B、F。獨立工作樹，單一路徑同時只給一位作者。

- C 契約負責人獨占 contracts/unified、產生的用戶端、相關契約檢查及操作清單。先做授權與正反例，make generate 後移交。既有操作數及文件須隨實際新增更新。
- B 後端負責人獨占 services/airedale 的 API、主庫 V1、資料權限與整合測試，連動驗庫指紋。所有批次沿用同一個授權實作。禁止重設現有資料庫。
- F 前端負責人獨占 apps/airedale-web 的正式頁、語言包及對應前端測試，更新 SHELL.md 和 DESIGN.md 的已實作說明。共用元件不得直接改同步副本。
- QA 由不同人或獨立 Agent 對整合 SHA 驗證，獨占該批 devlog 與驗收結果；整合負責人核對差異、更新交接及路線圖。未授權不推送、部署或異動 Issue。

## 工作清單

### W1　單區雙檢視

- **W1-F1（已整合）** 擴充 `work-board.test.cjs`，涵蓋同原單雙卡、舊版同名節點、空欄、停止待查、無負責人與失權，核對顯示及請求數。純分組邏輯使用 `work-data.ts` 的 `readBoard` 驗證結果。
- **W1-F2（已整合）** `work-board.ts` 提供看板與四種清單檢視，共用篩選、密度偏好、狀態、警示、詳情、移轉選單與重驗。支援收合、鍵盤、窄版與雙語，切換後保有搜尋草稿與未送出編輯。
- **W1-QA（通過）** WA01、WA02 通過，涵蓋 `mine`、原單四欄、撤權與移轉回歸。[W1 獨立 QA](../devlog/w1.md)

### W2　本人責任

- **W2-C（開發中，`w2/c`）** 凍結 `requires_me`、責任類型、等待起點、目標、未知值及舊客戶端相容例。W2-B、W2-F 待契約凍結。
- W2-B 整合 sdlc_board.go、sdlc_actions.go、queue.go、decision_policy.go，提供同一責任判定與批次投影。若無可靠時間依架構補事件，不可用 updatedAt 代替。
- W2-F 看板、清單及決策入口共用責任資料，區分可接手與本人待辦。W2-QA 核對 WA03～04。

### W3　跨區工作台

- W3-C 定義總覽、收藏、集合版本與收據查核。W3-B 以 auth.go、projects.go 建立唯讀逐區投影、穩定續頁和收藏 RLS。先驗 R02、R06、R07、R11。
- W3-F 擴充外殼與 navigation.ts，依圖 01、04、08 做收藏、搜尋、總數、切區序列化、返回及無權降級。W3-QA 核對 WA05～06。

### W4　Agent 狀態

- W4-C 定義健康摘要及異常投影，補無權省略與未知值。W4-B 串接 runs.go、版本綁定和已授權排隊資料，不新增模型呼叫或探測外部服務。
- W4-F 欄首、群組、平鋪列及總覽呈現一致，回到相符監控。W4-QA 核對 WA07～08。

### W5　工作區 RBAC

- W5-C 先盤點現有 members 操作、eligible、候選與對帳缺口，只補缺少的介面。W5-B 按 RBAC 規格核對 membership.go、receipt.go、projects.go 的鎖定、重播、撤銷、差異稽核及原子回滾。
- W5-F 延伸 members.ts、members-editor.ts，加入範圍確認、角色差異、失權與待對帳。W5-QA 核對 WA09～10。

### W6　組織人員與整合

- W6-C 定義矩陣視窗、組織群組操作及收據。W6-B 增補名冊、組織停用清理、管理員下限與查詢索引，禁止群組隱式授權。
- W6-F 人員搜尋、組織角色與停用、群組維護、矩陣唯讀格及切區編輯。W6-QA 核對 WA11～12 和全套 R01～R12，補安裝與復原限制。

## 每批完成條件

可從正式入口走完該批路徑，負向案例通過，交接記錄驗收 SHA、命令、結果、待驗與清理。失敗退回該卡，不跨批依賴未驗功能。回退用前一驗證版本及其相符隔離環境，異版 V1 保留現場另行復原，不在原庫降版。實站外部證據按能力分開放行。

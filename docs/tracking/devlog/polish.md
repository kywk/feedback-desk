# 2026-12-29 介面、效能與文件整理

基準 `a3b598555`（main），工作樹分支 `refactor/polish-v1`。未改 OpenAPI、產生碼、V1、共用樣式或跨產品設計。**原候選 `f8bb84b` 不含本次變更，發行前須重新凍結候選並重驗。**

環境為 macOS、Node 26.15.1、pnpm 12.30.1、Go 1.27.5、Playwright Core 1.65.2（Chromium、WebKit）、`postgres:16-alpine`（16.16，非發行鎖定的 16.11）、Flyway 13.13.0、`nginx:stable-alpine`。資料皆為合成。未驗實站、OIDC、離線包與備份復原。

## 實測

| 項目 | 之前 | 之後 | 條件 |
| --- | ---: | ---: | --- |
| 登入頁 JS（gzip） | 115 KB | 47 KB | Vite 建置輸出 |
| 登入插畫 | 1,443 KB | 68 KB | PNG 改 WebP |
| 同工作區換頁 | 約 280 ms | 約 78 ms | 攔截回應，每次延遲 60 ms |
| 讀取 50 張外部單 | 6.09 s | 0.63 s | 本機 TLS 替身，每次延遲 20 ms |
| 瀏覽器回歸 | 32／64 | 72／72 | 新增 8 項，先前失敗皆為撤權提示 |
| 主庫 API 實測 | 預設略過 | 9／9 組 | 每組一座空庫 |

內建工單清單在 5,000 張時約 50～160 ms（`sh internal/api/test.sh bench`）。未改查詢，避免影響權限與未讀判斷。

## 變更

- **缺陷**：撤權後工作台只清空而未說明原因，自 `ae7f05c` 起發生。密碼錯誤會遺失原本要開的網址。無效時間改為顯示「時間不明」。
- **Web**：換頁保留側欄，三項驗權並行，登入與頁面分開載入，清單整列可點，時間格式與完整分頁讀取各合併為一處。
- **API**：同一來源綁定只驗一次帳號與專案，再以最多 6 個並行請求讀單。篩選、報案人限制與單張失敗略過的規則不變。
- **Gateway**：HTTP/2、靜態檔壓縮與長期快取，缺少的資產回 404。API 不壓縮，保留強 ETag。新增禁止內嵌與內容類型標頭。

## 移除的測試與替代

| 移除 | 原因 | 替代 |
| --- | --- | --- |
| `contract.test.mjs` 的報案、限單與附件案例 | 只測未掛載的舊模組 | `shell.test.mjs` E01、E04，`upload.test.mjs`、`upload-ui.test.mjs` |
| 同檔的留言、草稿、標讀、驗收與交接案例 | 同上 | `thread.test.mjs`、`human.test.mjs`、`board.test.cjs`、`focus.test.cjs` |
| 同檔的刪單確認 | 整併版 Web 沒有刪單入口 | 無。API 的 `deleteTicket` 未受影響 |
| 同檔的分頁與相簿觀察案例 | 模組仍在使用 | 移至 `desk-state.test.mjs` |
| `TestV07` 及其對話、流程輔助測試 | 路由已退役，執行即失敗 | `Test{Unified,Conversation,Report,Upload}Postgres`，並行重送移至 `TestReportPostgres` |
| `tests/bench/ticket-list.mjs` | 只量舊模組 | `BenchmarkTicketsPostgres` |

## 2026-12-29 產品側欄

- 正式版與合成入口共用 `unified/navigation.ts`，延用現有群組授權。底部設定選單、切換鈕與品牌尺寸見 [DESIGN](../../../DESIGN.md)。官網頂列未變動。
- 本機以 main `0390815` 加本次變更建置 Web、完整預覽和官網嵌入版。型別檢查通過。合成資料與攔截回應測試通過 202 項 Node、80 項 Chromium／WebKit，補強低高度與正式入口後另重跑 16 項通過。
- 驗收資料已於 2026-12-30 清除。真實 API、部署站與實機待驗。

## 2026-12-31 套用 DogStack 共用設計

- 工作台、案件詳情、設定分區與展示版改用 DogStack 1.1.1 的共用元件，規則與保留差異見 [DESIGN](../../../DESIGN.md)。正式版與展示版共用 `ticket-view.ts` 的清單列與看板卡片。API、權限與操作契約未變更。
- 狀態符號字元改為線性圖示，`controls.ts` 拆成 `ticketState()`／`taskState()`（圖示、文字、色調）與 `status()`（只有文字）。瀏覽器測試改驗 `ds-status` 內同時有圖示與文字。
- 高風險提示移出分頁限制，固定列在下一步列並標記於分析分頁。「證據與缺口」內的同一提示也改為危險色。
- 本機合成回歸通過 202 項 Node、120 項 Chromium／WebKit，新增 `layout.test.cjs`。真實 API、部署站與實機待驗。

## 2026-12-31 深色主題

- 正式版與展示版支援系統、淺色、深色，淺色外觀不變。規則與例外見 [DESIGN](../../../DESIGN.md#深色主題)。官網與內嵌展示維持淺色。
- `theme.js` 放在 `apps/airedale-web/public/`。`.gitignore` 原本忽略所有 `public/`，只為這個檔案開例外。發行檢查 `rc.mjs` 原本拒收 `assets/` 以外的網頁檔案，改為要求 `theme.js` 與原始碼相同。
- 修正 Safari 在抽屜內點選設定選單時，焦點退回抽屜而提早關閉選單。
- 新增 `theme.test.cjs`，逐頁核對文字 4.5:1、欄位框線 3:1 與殘留淺色區塊。
- 本機合成回歸通過 202 項 Node、145 項 Chromium／WebKit。真實 API、部署站、實機與發行自測待驗。

## 2026-12-31 英文介面與語言切換

- 正式版與展示版支援繁體中文、英文，切換列在主題下方。公開報案、限單查詢與選區頁新增「顯示設定」。規則與譯名見 [DESIGN](../../../DESIGN.md#語言)。API、權限與送出的值未變更。
- 導覽、分頁、檢視模式與展示角色改用代碼識別，不再以中文標籤判斷。展示版的分頁儲存鍵改為 `airedale.preview.u104.v2`，舊狀態不沿用。
- 修正登入頁重繪時還原未送出的帳號。
- 官網內嵌展示跟隨官網語言。後端產生的說明文字沒有代碼，英文介面仍顯示原文。
- 新增 `language.test.mjs` 與 `language.test.cjs`。本機合成回歸通過 208 項 Node、177 項 Chromium／WebKit 與官網展示測試。真實 API、部署站與實機待驗。

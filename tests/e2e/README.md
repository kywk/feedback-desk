# 瀏覽器回歸

## 雙引擎介面回歸

以正式建置與合成回應驗證 Airedale Web。所有請求在瀏覽器內攔截，不連外，也不需後端。

準備 Playwright Core（目前驗證版本 1.66.1）與對應的 Chromium、WebKit。放在 `~/workspace/tests/` 的任務目錄，不加入專案依賴。從隔離工作樹根目錄執行：

```sh
unset GOROOT
make build-airedale-web
pnpm --filter @airedale/airedale-web build:preview
export NODE_PATH=/絕對路徑/node_modules
export CHROMIUM_EXECUTABLE=/絕對路徑/chromium WEBKIT_EXECUTABLE=/絕對路徑/webkit
cd apps/airedale-web
node --test --test-concurrency=4 *.test.cjs
```

每組以兩種引擎驗 375、768、1280px，並檢查頁面錯誤與橫向溢位。

| 檔案 | 範圍 |
| --- | --- |
| `shell.test.cjs` | 登入失敗、深層連結、換頁保留側欄、連續點選、整列開啟、頁面例外提示 |
| `focus.test.cjs`、`pagination.test.cjs` | 詳情與返回位置、已讀、分頁、清除篩選、撤權清空 |
| `board.test.cjs`、`albums.test.cjs` | 看板移動與衝突、搜尋不凍結、附件延遲載入與鍵盤 |
| `layout.test.cjs` | 工具列等高、拖放標示、狀態圖示、詳情與設定分頁 |
| `rail.test.cjs` | 共用側欄、品牌圖、頂列切換、設定選單與手機焦點 |
| `theme.test.cjs` | 主題切換與保存、跟隨系統、列印淺色、正式頁與合成預覽各情境的深色對比 |
| `language.test.cjs` | 語言切換與保存、保留輸入、公開頁入口、正式頁與合成預覽在英文下的殘留中文、截斷與橫向溢出 |
| `decisions.test.cjs` | 人工決策，使用合成預覽 |
| `work-board.test.cjs`、`workflow.test.cjs` | 工作看板、流程版本、搜尋及移轉 |
| `agents.test.cjs`、`decision-center.test.cjs`、`run.test.cjs` | 資源、人工決策與執行監控 |
| `context.test.cjs`、`delivery.test.cjs`、`operations.test.cjs` | 記憶撤權、交付、通知與報表 |
| `d13.test.cjs` | 兩種語言、深淺色、鍵盤與觸控的跨流程回歸 |

共用工具為 [desk-browser.cjs](../../apps/airedale-web/desk-browser.cjs)。

主庫 API 由 [test.sh](../../services/airedale/internal/api/test.sh) 驗證。

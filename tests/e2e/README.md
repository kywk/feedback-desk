# 瀏覽器回歸

以正式建置與合成回應驗證 Airedale Web。所有請求在瀏覽器內攔截，不連外，也不需後端。

準備 Playwright Core（目前驗證版本 1.65.2）與對應的 Chromium、WebKit。放在 `~/workspace/tests/` 的任務目錄，不加入專案依賴。從隔離工作樹根目錄執行：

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
| `shell.test.cjs` | 登入失敗、深層連結、換頁保留側欄、連續點選、整列開啟 |
| `focus.test.cjs`、`pagination.test.cjs` | 詳情與返回位置、已讀、分頁、撤權清空 |
| `board.test.cjs`、`albums.test.cjs` | 看板移動與衝突、附件延遲載入與鍵盤 |
| `decisions.test.cjs` | 人工決策，使用合成預覽 |

共用工具為 [desk-browser.cjs](../../apps/airedale-web/desk-browser.cjs)。

## 歷史腳本

`r3.sh`、`r3.mjs`、`ui-alignment.cjs` 及 `v1/` 下的 Collie 案例依賴已退役的雙站建置，保留供查考，無法在目前工作區執行。主庫 API 改由 [test.sh](../../services/airedale/internal/api/test.sh) 驗證。

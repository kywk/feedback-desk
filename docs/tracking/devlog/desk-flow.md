# 2026-12-31 工單搜尋與工作流程選路

基準 `fda525ded47ef4f3462e58813235bce2e7afda6a`。在工作區隔離副本以 Node 26.15.1、pnpm 12.31.0、Go 1.27.5 驗證。未改 OpenAPI、產生碼、V1 或共用樣式。

## 規範與結構

- 兩個看板的搜尋草稿原本都由父頁追蹤。抽取函式（Extract Function）`searchDraft`，提交時才讀值，保留切換檢視及語言時的輸入。工單每頁只分欄一次，移動選項共用目前欄位。
- 工作流程抽出 `singleRoute`。一般節點逐條比較，不建候選清單，也不排序。平行分支仍穩定排序。大範圍 SQL、工作流程交易及授權不在這次改動內。
- 先跑基準 `make test`。補分欄與查詢草稿回歸、選路測試及基準量測，原版通過才改實作。`TestSelectPriorityAndForkOrder` 取代 `TestConditionsAndRoutes` 只驗平行分支數量的片段，另驗同順位順序、無匹配及晚出現的更優路徑。保留歧義、循環及權限回歸。

## 需求與模擬驗證

工單篩選無結果時提供雙語清除操作。鍵盤清除後回到第一頁，保留看板與我的報案範圍。分頁及撤權案例另驗過濾條件、查詢次數與焦點。瀏覽器使用 Playwright Core 1.65.2 及配套 Chromium、WebKit，攔截網路，以合成資料驗 375、768、1280px。最終版 507 項通過，無略過。

### 搜尋量測

使用 [desk-browser.cjs](../../../apps/airedale-web/desk-browser.cjs) 的 50 張合成工單，在 1280px 登入 `reports?filter=waiting_input`，切到看板。對搜尋框以 `locator.evaluate` 執行以下程式。每版暖機一次，再取五次中位數。Chromium 由 247.2 ms 降至 1.0 ms，WebKit 由 154 ms 降至 1 ms。僅量測合成事件及 Vue 更新微任務，優化後接近計時解析度。未包含實際鍵盤、繪製、網路或查詢時間。

```js
async input => {
  const start = performance.now()
  for (let i = 0; i < 1000; i++) {
    input.value = String(i)
    input.dispatchEvent(new Event('input', { bubbles: true }))
    await Promise.resolve()
  }
  return performance.now() - start
}
```

## 本機驗證

- `make bootstrap OFFLINE=1`、`make build`、`make verify` 通過，含 216 項 HTTP 掛載、1 個 Webhook、Web 286 項及 CLI 5 項。登入入口 JS、CSS gzip 分別 41.70、3.47 kB，插畫 68.03 kB。
- `go -C services/airedale test ./internal/flow -bench SelectBranch -count 3 -benchtime=300ms`，Apple M5 Pro，64 條倒序匹配路徑，三次中位數 9,485 → 317.3 ns/op，15,712 → 112 B/op，7 → 1 次配置。此為特定資料分布的函式量測。
- 在 `services/airedale` 執行 `sh internal/api/test.sh`，隔離 PostgreSQL 16.16 與 Flyway 13.15.0 共 38 組通過。`sh internal/api/test.sh bench` 以 5,000 張工單每組 20 次，首頁、關鍵字、未讀、進度、已受理、等待分別平均 46.6、48.6、43.9、41.3、42.9、40.3 ms。SQL 未變更，這組數字只供核對門檻。

文件檢查 `scripts/verify-r0.py`、`scripts/verify-u0.py`、`scripts/verify-s0.py` 及 `git diff --check` 均通過。

## 實站待驗

本輪未部署、未接真實身分或來源、未驗端到端負載及外送。未以全站 axe 掃描、實機觸控或讀屏軟體簽核無障礙。發行缺口見[交接](../handoff/current.md)。

# Airedale 正式 Web 入口

正式建置從 `index.html` 載入 `src/index.ts`，同源呼叫 `/api/v1`。合成入口見 [PREVIEW.md](PREVIEW.md)。兩者共用 DESIGN 2.0.0 的側欄、表單、品牌與樣式。沿用 Whippet 1.0.0、Husky 1.0.1 的側欄斷點與鍵盤行為，功能分組依 Airedale Q22。

## 登入與切區

- `#/login` 支援本機帳密及提供者 ID。OIDC 導回正式頁，讀取 query 的 code、state 後立即移除，透過同源 Cookie 完成回呼。提供者與安全 Cookie 須由伺服器配置。
- `#/choose` 讓使用者選組織、工作區。先讀工作階段 ETag，切換後換發憑證，再核對登入者、組織、工作區與角色。平台管理、工作區管理、審查及報案分開授權。
- 工作階段、單案憑證、送件重試與案件內容只留在記憶體。重新載入須登入並選區。瀏覽器僅保存該分頁的側欄偏好及依使用者、工作區區分的預設頁，進入時重驗頁面權限。
- 直接開啟 `#/public/{workspaceId}/{productId}` 可指定工作區和產品，產品可省略。限單查詢用 `#/lookup/{workspaceId}`，另輸入案件 UUID 與限單憑證。公開頁無內部導覽。建單、查單待 U3 掛載，附件上傳尚未開放。

## U2-03 接點

在 [views.ts](src/unified/views.ts) 的 `workspacePage(ctx: PageContext)` 接入工作台。正式版只使用 `@airedale/airedale-client/unified` 型別。未供應的清單、看板、明細與指標保留未開放提示，不產生示範案件或計數。

- `#/{workspaceId}/{page}` 的頁名與角色映射見 [routes.ts](src/unified/routes.ts)。reports、todo、tickets、handoffs 可再接 `/{ticketId}`。首頁捷徑以 `?filter=` 傳入 waiting_input、waiting_confirmation、urgent、attention、usage。這些是畫面篩選意圖，須依操作契約轉成查詢。
- 用 `ctx.go(page, filter?, ticketId?)` 導覽。新頁由外殼提供標題與焦點。清單若要在返回時恢復位置，可把捲動位置與非敏感的畫面選項保留在同一筆 history state。避免保存案件或草稿。
- `ctx.request<T>('/tickets', options)` 自動限定目前工作區與 Bearer，回傳 data、etag。寫入依操作傳 method、body、expected、key、match。仍須由來源與服務端逐單驗權。401、403、404 清除目前工作階段。412 由功能頁封鎖舊寫入並要求重讀。
- 換頁、切區、登出及失權會中止 `ctx.signal`，丟棄晚到結果。功能頁須一起取消自訂計時器與訂閱。視窗回焦、分頁恢復與前景每 60 秒重驗角色。

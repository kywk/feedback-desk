# Airedale CLI

使用根工作區的 Node 22.23.x、pnpm 11.25.0 和固定依賴。在本目錄執行
`pnpm run typecheck`、`pnpm run build`、`pnpm test`。測試會啟動本機回送 HTTP 替身。
建置時讀取公開 OpenAPI，用工作區的 YAML、Ajv 和 ajv-formats 產生及打包驗證邏輯。
發行只需 Node 和可執行的 `dist/index.js`。

## 操作

將 AIREDALE_URL 設為可信任的 HTTPS 站點根網址。本機測試才用 HTTP 回送位址。
執行 `./dist/index.js interactive`，輸入 `login` 後依提示輸入帳號和隱藏密碼。
輸入 `listProjects` 後按 Enter，從結果取得 workspaceId。輸入 exit 結束。
登入、簽發令牌、開始公開報案、公開送單都會切換目前憑證。離開後不保留，
如需撤銷登入，先 readSession 取得 etag，再 logout。

批次模式由秘密管理工具注入 AIREDALE_TOKEN。以公開契約 operationId 為命令，
`help` 列出可用操作，`help actOnTicket` 查看 JSON 結構。標準輸入是單一 JSON 物件。
路徑、查詢參數與 etag 放在最外層，請求本文放在 body。以下 UUID 為合成範例。

```sh
echo '{"workspaceId":"00000000-0000-4000-8000-000000000001","unread":true}' | ./dist/index.js listTickets
echo '{"workspaceId":"00000000-0000-4000-8000-000000000001","body":{"summary":"測試","description":"合成案例"}}' | ./dist/index.js createTicket
```

- 回應的 data 是授權資料，可能含客戶內容，勿寫入日誌。分頁將 nextCursor 帶入 cursor。
  收據的 accepted 只代表受理。寫入可指定唯一 key，重試沿用原鍵、本文和版本。省略時自動產生，不自動重試。
- 原單及子資源寫入帶 readTicket 回傳的 etag，含雙引號。其他資源使用各自單筆讀取版本。
  巡檢只用 inspectTickets 與 inspectTicketAction，版本取對應列的 etag。412 時重新讀取並核對變更。
- 公開報案依序使用 startPublicReport、選用 upload、createPublicTicket。換發的單案憑證只供該案。
  upload 接受 workspaceId、file、mediaType，將整檔讀入記憶體並核對 SHA-256。
  可用的 attachmentId 放入報案、補件 postMessage 或草稿的 body.attachmentIds。
  downloadAttachment 另給 file，限新檔，權限 0600。傳輸中斷時勿使用殘檔。
- 批次簽發需加 --credential-fd3，由呼叫程式建立專用匿名管線或 socket 接收 fd 3 的原始憑證，
  不加換行。登入 JSON 也透過管線傳入。禁止把機密放進命令列、查詢或一般輸出。
- mcp-config 只輸出 /mcp 的 HTTP 設定範本。需支援 `${env:AIREDALE_MCP_TOKEN}`
  代換的用戶端，注入具 mcp 與對應操作範圍的令牌。

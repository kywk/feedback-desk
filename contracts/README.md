# Airedale V1.0 契約

現行契約只有[整併契約](unified/README.md)與 [OpenAPI 3.1](unified/openapi.yaml)，共 229 項 HTTP 操作（222 項已掛載，W6 的 7 項待掛載）與 1 個已掛載的外送 Webhook。用戶端只有由它產生的 `@airedale/airedale-client/unified`。掛載不代表實站可用。

| 要做的事 | 操作 |
| --- | --- |
| 改契約 | 先改 `unified/openapi.yaml` 與正反例，再執行 `make generate` |
| 驗證 | `make test-contracts check-generated` |

## 其餘目錄

下列檔案是核對素材，不是第二份契約。`node contracts/verify.cjs` 用它們確認舊操作都有對應或已明列退役，所以不能直接刪除，也不可依其實作。

| 目錄 | 用途 |
| --- | --- |
| `airedale/`、`collie/` | 舊雙站 OpenAPI，供操作對應 |
| `integrations/`、`events/` | Webhook、DMZ 收件與正規化事件 |
| `agents/` | 四角色輸入、輸出與案例 |

外部服務接法見 [Jira](../docs/integrations/jira.md)、[GitLab](../docs/integrations/gitlab.md)、[MCP](../docs/integrations/mcp.md)、[Corgi](../docs/integrations/corgi.md)、[Whippet](../docs/integrations/whippet.md)。舊雙站的操作表以 `git show 7dde06f:contracts/README.md` 查閱。

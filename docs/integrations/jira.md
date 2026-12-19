# Jira Cloud 與 Data Center

每條綁定選定站台、部署類型、專案、JQL、同步模式及允許回寫項目。Cloud 與 Data Center 分別使用各自支援的 REST 版本及內容格式，保留原始內容參照，另產生去敏文字供分析。以站台及 issue.id 定位，issue.key 只供顯示。

1. [原生端點](../../contracts/integrations/openapi.yaml) 接收 jira:issue_created、jira:issue_updated、jira:issue_deleted 及 comment_created、comment_updated、comment_deleted。以配置的共享密鑰核對原始本文 X-Hub-Signature，無法支援已驗證通知的部署使用 API 同步。Cloud 優先使用 X-Atlassian-Webhook-Identifier，其餘用穩定物件、異動及事件類別組鍵。
2. 更新通知重讀狀態與允許轉換，依綁定映射辨識結案或重開。API 以更新時間重疊窗及穩定 ID 分頁，查閱留言與附件權限。轉移專案後重新核准範圍。
3. 留言標示 AI 身分，保留外部留言 ID。限制可見的留言無法確認權限時不取用。狀態預設唯讀。實測重送、漏件、同名異站台、限制留言、回聲及離線關單。

參照 [Cloud Webhook](https://developer.atlassian.com/cloud/jira/platform/webhooks/)、[Data Center Webhook](https://developer.atlassian.com/server/jira/platform/webhooks/) 及[共用規則](../../contracts/README.md)。

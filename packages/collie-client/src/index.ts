// Generated from contracts/collie/openapi.yaml and resolved R9 paths. Do not edit.
// SHA-256: b3f7436132d92e6f988c9ff34a9517251135d149ca9d8102f359ce06c959264b
export interface paths {
    "/api/v1/workspaces/{workspaceId}/tickets": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 逐單驗工作區與來源後才篩選分頁。條件取交集，status 為標準化狀態，依 updatedAt 降冪及 ticketId 排序，游標綁定身分、工作區及條件 */
        get: operations["listTickets"];
        put?: never;
        /**
         * 建立原單或接入外部原單
         * @description 內建單由本人建立，無 AI 仍受理。外部 connectionId 為工作區綁定，須逐單重讀核對 externalId、sourceRevision 與來源授權。失敗不得另建。重送按工作區、主體、操作及目標查原收據，內容或版本衝突回 409。
         */
        post: operations["createTicket"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 讀取授權工單
         * @description 本人限自己的單。逐次驗工作區及來源可見性。version 為本地版本，sourceRevision 為原單修訂，inputRevision 為有效輸入。R4 工作台另回列表欄位，外部單才帶 externalId。allowedActions 僅供顯示。
         */
        get: operations["readTicket"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/messages": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 每頁重驗，排除收回、未發布及無權讀取的內部留言 */
        get: operations["listMessages"];
        put?: never;
        /**
         * 新增留言或內部討論
         * @description 本人可補件，成員依權限回覆。附件須同區、本人且已完成。內部留言無私密通道只留工作台。有效補件作廢舊核准，自身回聲不觸發。
         */
        post: operations["postMessage"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/acceptance": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 回報驗收結果
         * @description 限有權報案人。resolved 依來源權限結案，unresolved 或 help 保留後續處理。外部單以原站狀態為準。
         */
        post: operations["acceptTicket"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/actions": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 人工控制及審查
         * @description 開發人員指派不停止 AI。接手、取消或關單立即封鎖舊寫入，任務確認停止前維持 cancelling。交回須重驗來源、輸入與政策。close、reopen 限內建單，重開新輪。reconcile 只對帳。核准或退回限人員審查者，重驗方案、政策、輸入及各庫基底。
         */
        post: operations["controlTicket"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tasks/{taskId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 取得任務執行狀態
         * @description 依關聯工單重驗可見性。
         */
        get: operations["readTask"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tasks/{taskId}/cancel": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 要求停止任務
         * @description 限有權開發人員，取消立即阻擋舊寫入。
         */
        post: operations["cancelTask"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/sources": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 限管理員，列出本區授權綁定及同步健康 */
        get: operations["listSources"];
        put?: never;
        /** 工作區管理員依連線與專案授權建立外部綁定。回寫與同步不得超過 grant 及即時來源權限。回傳綁定 ID，通知模式附 Webhook URL */
        post: operations["createSource"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/sources/{connectionId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 管理員查綁定，未同步省略 lastSyncAt */
        get: operations["readSource"];
        /** 管理員變更設定或停用外部綁定。停用、縮權立即阻止舊寫入，禁止替換原站與專案 */
        put: operations["updateSource"];
        post?: never;
        /** 管理員撤銷外部綁定並停止工作，保留歷史 */
        delete: operations["deleteSource"];
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/sources/{connectionId}/imports": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 管理員指定外部歷史區間，含起不含迄，僅登記匯入，不觸發分析 */
        post: operations["importSource"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/workbench": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 目前成員能力及缺項，未設定 AI 仍可人工處理。登入與套用範本沿用 R2 */
        get: operations["readWorkbench"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/workbench/sources": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 僅列本人可見來源供篩選，排除管理設定 */
        get: operations["listVisibleSources"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/attachments": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 每頁重驗，排除收回內容，草稿限團隊，不含下載網址 */
        get: operations["listAttachments"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/events": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 限授權團隊，依時間追蹤去重事件、有效版本與操作 */
        get: operations["listTicketEvents"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/jobs": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 限授權團隊，查延遲、重試、租約及隔離，不回租約憑證 */
        get: operations["listTicketJobs"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/receipts": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 限授權團隊，追蹤操作及 Outbox，結果不明先對帳，禁止盲目重送 */
        get: operations["listTicketReceipts"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/operations/{operationId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 按操作 ID 查收據。先驗原目標與操作人權限，失權或不可見回 404 */
        get: operations["readOperation"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/attachments": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 限有上傳權者，回一次性限時 PUT 授權及完成用強 ETag，禁止記錄網址 */
        post: operations["createAttachment"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/attachments/{attachmentId}/complete": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 限原上傳者，以建立時的 ETag 驗內容、大小及摘要，異常 422 */
        post: operations["completeAttachment"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/attachments/{attachmentId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 重驗原單、留言及附件可見性，收回後 404。限時下載時再次驗權 */
        get: operations["downloadAttachment"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/local": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 本機人員登入 */
        post: operations["loginLocal"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/oidc/start": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 建立短效登入交易，綁定瀏覽器、state、nonce 與 PKCE */
        post: operations["startOidc"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/oidc/callback": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 單次驗證交易、簽發者、受眾與主體，不依名稱或信箱合併 */
        post: operations["finishOidc"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/me": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 查目前身分 */
        get: operations["readPrincipal"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/session": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 查目前登入身分與工作階段版本 */
        get: operations["readSession"];
        put?: never;
        post?: never;
        /** 撤銷目前工作階段 */
        delete: operations["logout"];
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/organizations": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 列出可見組織 */
        get: operations["listOrganizations"];
        put?: never;
        /** 平台管理員建立組織 */
        post: operations["createOrganization"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/organizations/{organizationId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 讀取可見組織 */
        get: operations["readOrganization"];
        /** 平台管理員更名或啟停組織 */
        put: operations["updateOrganization"];
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/organizations/{organizationId}/users": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 組織管理員新增本機一般成員 */
        post: operations["createLocalUser"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/organizations/{organizationId}/members": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 組織管理員列出成員 */
        get: operations["listOrganizationMembers"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/organizations/{organizationId}/members/{userId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 讀取成員或待加入者的資格與版本 */
        get: operations["readOrganizationMember"];
        /** 組織管理員設定成員，保留最後一位管理員 */
        put: operations["putOrganizationMember"];
        post?: never;
        /** 組織管理員移除成員，保留最後一位管理員 */
        delete: operations["removeOrganizationMember"];
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/members": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 工作區管理員列出成員 */
        get: operations["listWorkspaceMembers"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/members/{userId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 讀取成員或待加入者的資格與版本 */
        get: operations["readWorkspaceMember"];
        /** 工作區管理員設定成員，保留最後一位管理員 */
        put: operations["putWorkspaceMember"];
        post?: never;
        /** 工作區管理員移除成員，保留最後一位管理員 */
        delete: operations["removeWorkspaceMember"];
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/organizations/{organizationId}/service-accounts": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 組織管理員列出服務帳號 */
        get: operations["listServiceAccounts"];
        put?: never;
        /** 組織管理員建立受限服務成員 */
        post: operations["createServiceAccount"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/organizations/{organizationId}/service-accounts/{userId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 組織管理員查服務帳號 */
        get: operations["readServiceAccount"];
        /** 組織管理員啟停服務帳號，停用立即撤權 */
        put: operations["updateServiceAccount"];
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/organizations/{organizationId}/workspaces": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 列出可進入的工作區 */
        get: operations["listWorkspaces"];
        put?: never;
        /** 組織管理員建立工作區，選用同組織範本快照，逐項重建授權 */
        post: operations["createWorkspace"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 切換時重新驗權，回傳當前角色、政策及缺項 */
        get: operations["readWorkspace"];
        /** 組織管理員更名或啟停工作區 */
        put: operations["updateWorkspace"];
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/external-accounts": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 列出本人已驗證的來源帳號 */
        get: operations["listExternalAccounts"];
        put?: never;
        /** 本人提交來源證明，依已授權連線的實例與穩定帳號驗證後綁定 */
        post: operations["bindExternalAccount"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/external-accounts/{accountId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 讀取本人綁定 */
        get: operations["readExternalAccount"];
        put?: never;
        post?: never;
        /** 解除本人綁定並撤權 */
        delete: operations["unbindExternalAccount"];
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tokens": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 列出本人或受管服務的 Token 中繼資料 */
        get: operations["listTokens"];
        put?: never;
        /** 本人或管理員為受管服務簽發，限制用途、角色及效期，只顯示一次 */
        post: operations["issueToken"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tokens/{tokenId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 查 Token 狀態 */
        get: operations["readToken"];
        put?: never;
        post?: never;
        /** 立即撤銷本人或受管服務的 Token */
        delete: operations["revokeToken"];
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/organizations/{organizationId}/templates": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 列出組織內可用的範本版本 */
        get: operations["listTemplates"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/organizations/{organizationId}/templates/{templateId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 讀取不可變政策快照 */
        get: operations["readTemplate"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/organizations/{organizationId}/connections": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 組織管理員列出共用與專屬連線 */
        get: operations["listConnections"];
        put?: never;
        /** 組織管理員建立核准端點，專屬工作區與密鑰須同組織 */
        post: operations["createConnection"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/organizations/{organizationId}/connections/{connectionId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 組織管理員查連線健康度 */
        get: operations["readConnection"];
        /** 組織管理員更新連線，變更實例須重新授權 */
        put: operations["updateConnection"];
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/organizations/{organizationId}/connections/{connectionId}/probe": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 組織管理員唯讀探測核准端點，AI 連線回傳 version、checks，禁止派工與建案 */
        post: operations["probeConnection"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/connection-grants": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 管理員查本工作區獨立資源與動作範圍 */
        get: operations["listConnectionGrants"];
        put?: never;
        /** 組織管理員授予同組織連線，專屬連線限指定工作區 */
        post: operations["grantConnection"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/connection-grants/{grantId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 管理員查本工作區單一授權 */
        get: operations["readConnectionGrant"];
        put?: never;
        post?: never;
        /** 組織管理員撤權並阻止舊工作寫入 */
        delete: operations["revokeConnectionGrant"];
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/organizations/{organizationId}/secrets": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 組織管理員查密鑰版本 */
        get: operations["listSecrets"];
        put?: never;
        /** 組織管理員建立內建加密或外部管理密鑰 */
        post: operations["createSecret"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/organizations/{organizationId}/secrets/{secretId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 組織管理員查單一密鑰版本 */
        get: operations["readSecret"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/organizations/{organizationId}/secrets/{secretId}/rotate": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 組織管理員輪替同一供應者的憑證並保留舊版解密能力 */
        post: operations["rotateSecret"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/master-key": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 平台管理員查內建主金鑰版本 */
        get: operations["readMasterKey"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/master-key/rotate": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 平台管理員切換至受控金鑰版本，保留舊版解密能力 */
        post: operations["rotateMasterKey"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/templates": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 工作區管理員發布純政策範本，同名新增版本 */
        post: operations["createTemplate"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/agent-providers": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 以來源及協定登記，須符合授權的連線類型 */
        post: operations["registerAgentProvider"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/agent-providers/{providerId}/binding": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 明示啟用或停用，僅 Corgi 可指定母案及建立子案 */
        post: operations["setAgentBinding"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/agent-providers/{providerId}/sync": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 合併同範圍同步，失敗保留最後成功快照 */
        post: operations["syncAgentCatalog"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/agent-providers/{providerId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 查詢提供者、綁定及最近同步狀態 */
        get: operations["readAgentProvider"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/agent-providers/{providerId}/catalog": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 查詢可見助手，快照不授予派工權 */
        get: operations["listAgentCatalog"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/agent-rules": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 取得指定角色階段的生效版或草稿 */
        get: operations["readAgentRules"];
        put?: never;
        /** 儲存角色草稿，回傳草稿版本 */
        post: operations["saveAgentRules"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/agent-rules/activate": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 核對版本、權限、能力與唯一順位，原子發布整組候選 */
        post: operations["activateAgentRules"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/agent-selection": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 列出工單目前可人工指定的助手，ETag 為工單版本 */
        get: operations["listTicketAgents"];
        put?: never;
        /** 人工指定仍須通過政策及外送重驗 */
        post: operations["selectTicketAgent"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/agent-trials": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 明示確認後執行合成範例，禁止正式寫入與建立 MR */
        post: operations["startAgentTrial"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tasks/{taskId}/events": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 查詢去敏事件及待處理動作 */
        get: operations["listAgentEvents"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/agent-usage": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 分列每次嘗試的用量及幣別 */
        get: operations["listAgentUsage"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/agent-audit": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 僅回有權查看的去敏稽核紀錄 */
        get: operations["listAgentAudit"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/resolution": {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: string;
                ticketId: string;
            };
            cookie?: never;
        };
        get: operations["readResolution"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/case-links": {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: string;
                ticketId: string;
            };
            cookie?: never;
        };
        get?: never;
        put?: never;
        post: operations["changeCaseLink"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/verifications": {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: string;
                ticketId: string;
            };
            cookie?: never;
        };
        get?: never;
        put?: never;
        post: operations["verifyDeployment"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/invitations": {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: string;
                ticketId: string;
            };
            cookie?: never;
        };
        get?: never;
        put?: never;
        post: operations["inviteAcceptance"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
}
export type webhooks = Record<string, never>;
export interface components {
    schemas: {
        LocalLogin: {
            login: string;
            password: string;
        };
        OidcStart: {
            /** Format: uuid */
            providerId: string;
        };
        OidcChallenge: {
            /** Format: uri */
            authorizationUrl: string;
            state: string;
        };
        OidcCallback: {
            code: string;
            state: string;
        };
        Session: {
            accessToken: string;
            /** Format: date-time */
            expiresAt: string;
            /** Format: uuid */
            userId: string;
        };
        Principal: {
            /** Format: uuid */
            userId: string;
            displayName: string;
            /** @enum {string} */
            kind: "human" | "service";
            platformAdmin: boolean;
            issuer?: string;
            subject?: string;
        };
        OrganizationInput: {
            slug: string;
            name: string;
        };
        Organization: {
            /** Format: uuid */
            organizationId: string;
            slug: string;
            name: string;
            /** @enum {string} */
            state: "active" | "disabled";
        };
        UpdateOrganization: {
            name: string;
            /** @enum {string} */
            state: "active" | "disabled";
        };
        OrganizationMembership: {
            /** @enum {string} */
            role: "organization_admin" | "member";
            /** @enum {string} */
            state: "active" | "disabled";
        };
        OrganizationMember: {
            /** Format: uuid */
            userId: string;
            displayName: string;
            /** @enum {string} */
            kind: "human" | "service";
            /** @enum {string} */
            role: "organization_admin" | "member";
            /** @enum {string} */
            state: "active" | "disabled";
        };
        LocalUser: {
            login: string;
            password: string;
            displayName: string;
        };
        ServiceAccountInput: {
            displayName: string;
        };
        ServiceAccount: {
            /** Format: uuid */
            userId: string;
            displayName: string;
            /** @enum {string} */
            state: "active" | "disabled";
        };
        AccountState: {
            /** @enum {string} */
            state: "active" | "disabled";
        };
        WorkspaceInput: {
            slug: string;
            name: string;
            /** Format: uuid */
            templateId?: string;
        };
        WorkspaceSummary: {
            /** Format: uuid */
            workspaceId: string;
            /** Format: uuid */
            organizationId: string;
            name: string;
            slug: string;
            /** @enum {string} */
            state: "active" | "disabled";
        };
        Workspace: {
            /** Format: uuid */
            workspaceId: string;
            /** Format: uuid */
            organizationId: string;
            name: string;
            slug: string;
            /** @enum {string} */
            state: "active" | "disabled";
            roles: ("workspace_admin" | "developer" | "reviewer" | "viewer" | "reporter")[];
            /** Format: uuid */
            templateId?: string;
            defaults?: components["schemas"]["TemplateDefaults"];
            missing: ("credentials" | "grants" | "members" | "sources" | "repositories" | "agents" | "verification")[];
        };
        UpdateWorkspace: {
            name: string;
            /** @enum {string} */
            state: "active" | "disabled";
        };
        Membership: {
            roles: ("workspace_admin" | "developer" | "reviewer" | "viewer" | "reporter")[];
        };
        Member: {
            /** Format: uuid */
            userId: string;
            displayName: string;
            roles: ("workspace_admin" | "developer" | "reviewer" | "viewer" | "reporter")[];
        };
        ExternalVerification: {
            /** Format: uuid */
            connectionId: string;
            externalUserId: string;
            proof: string;
        };
        ExternalAccount: {
            /** Format: uuid */
            accountId: string;
            /** Format: uuid */
            userId: string;
            instanceKey: string;
            externalUserId: string;
            /** Format: date-time */
            verifiedAt: string;
        };
        IssueToken: {
            /** Format: uuid */
            userId: string;
            /** @enum {string} */
            kind: "api" | "cli";
            scopes: ("tickets:read" | "tickets:write")[];
            /** Format: date-time */
            expiresAt: string;
        } | {
            /** Format: uuid */
            userId: string;
            /** @enum {string} */
            kind: "service";
            scopes: ("tickets:read" | "tickets:write")[];
            /** Format: date-time */
            expiresAt: string;
        } | {
            /** Format: uuid */
            userId: string;
            /** @enum {string} */
            kind: "inspection";
            scopes: "inspection:write"[];
            /** Format: date-time */
            expiresAt: string;
        };
        Token: {
            /** Format: uuid */
            tokenId: string;
            /** Format: uuid */
            workspaceId: string;
            /** Format: uuid */
            userId: string;
            /** @enum {string} */
            kind: "api" | "cli";
            scopes: ("tickets:read" | "tickets:write")[];
            /** Format: date-time */
            expiresAt: string;
            /** Format: date-time */
            revokedAt?: string;
        } | {
            /** Format: uuid */
            tokenId: string;
            /** Format: uuid */
            workspaceId: string;
            /** Format: uuid */
            userId: string;
            /** @enum {string} */
            kind: "service";
            scopes: ("tickets:read" | "tickets:write")[];
            /** Format: date-time */
            expiresAt: string;
            /** Format: date-time */
            revokedAt?: string;
        } | {
            /** Format: uuid */
            tokenId: string;
            /** Format: uuid */
            workspaceId: string;
            /** Format: uuid */
            userId: string;
            /** @enum {string} */
            kind: "inspection";
            scopes: "inspection:write"[];
            /** Format: date-time */
            expiresAt: string;
            /** Format: date-time */
            revokedAt?: string;
        };
        IssuedToken: {
            metadata: components["schemas"]["Token"];
            accessToken: string;
        };
        TemplateRoute: {
            /** @enum {string} */
            role: "pm" | "rd" | "reviewer" | "qa";
            /** @enum {string} */
            mode: "hosted_llm" | "mcp_bridge" | "external_a2a" | "corgi_a2a";
        };
        TemplateDefaults: {
            routes: components["schemas"]["TemplateRoute"][];
            analysisTriggers: ("type" | "label" | "command" | "manual")[];
            minimumConfidence: number;
            /** @enum {string} */
            riskCeiling: "low" | "medium" | "high";
            repositorySelection: ("module" | "keyword" | "dependency" | "manual")[];
            /** @description 僅允許通過政策檢查、不含憑證的建置指令，不授予執行權 */
            buildCommands: string[];
            /** @description 僅允許通過政策檢查、不含憑證的測試指令，不授予執行權 */
            testCommands: string[];
            /** @enum {string} */
            repair: "disabled" | "proposal" | "isolated";
            /** @enum {string} */
            mergeRequest: "disabled" | "draft" | "review";
            notifications: ("question" | "review" | "failure" | "completion")[];
        };
        TemplateInput: {
            name: string;
            defaults: components["schemas"]["TemplateDefaults"];
        };
        Template: {
            /** Format: uuid */
            templateId: string;
            name: string;
            version: number;
            defaults: components["schemas"]["TemplateDefaults"];
        };
        ConnectionInput: {
            /** @enum {unknown} */
            authScheme?: "bearer" | "api_key";
            name: string;
            /** @enum {string} */
            kind: "airedale" | "jira" | "gitlab" | "git" | "llm" | "mcp" | "bridge" | "corgi" | "a2a" | "whippet";
            /** Format: uri */
            endpoint: string;
            /**
             * Format: uuid
             * @description 同組織的密鑰 ID，不接受原文或外部管理路徑
             */
            secretRef: string;
            /** Format: uuid */
            privateWorkspaceId?: string;
        };
        Connection: {
            /** @enum {unknown} */
            authScheme?: "bearer" | "api_key";
            version?: number;
            checks?: {
                /** @enum {unknown} */
                transport: "allowed" | "denied" | "unknown" | "unavailable";
                /** @enum {unknown} */
                identity: "allowed" | "denied" | "unknown" | "unavailable";
                /** @enum {unknown} */
                discover: "allowed" | "denied" | "unknown" | "unavailable";
                /** @enum {unknown} */
                invoke: "allowed" | "denied" | "unknown" | "unavailable";
                /** @enum {unknown} */
                read: "allowed" | "denied" | "unknown" | "unavailable";
                /** @enum {unknown} */
                cancel: "allowed" | "denied" | "unknown" | "unavailable";
                /** @enum {unknown} */
                createSubproject: "allowed" | "denied" | "unknown" | "unavailable";
            };
            /** Format: uuid */
            connectionId: string;
            name: string;
            /** @enum {string} */
            kind: "airedale" | "jira" | "gitlab" | "git" | "llm" | "mcp" | "bridge" | "corgi" | "a2a" | "whippet";
            /** Format: uri */
            endpoint: string;
            /**
             * Format: uuid
             * @description 同組織的密鑰 ID，不接受原文或外部管理路徑
             */
            secretRef: string;
            /** Format: uuid */
            privateWorkspaceId?: string;
            enabled: boolean;
            instanceKey: string;
            /** @enum {string} */
            health: "unknown" | "healthy" | "failed";
            /** Format: date-time */
            checkedAt?: string;
            /** Format: date-time */
            lastSuccessAt?: string;
            /** @enum {string} */
            failureReason?: "timeout" | "unauthorized" | "unavailable" | "denied";
        } & ({
            /** @enum {unknown} */
            kind: "llm" | "mcp" | "bridge" | "corgi" | "a2a";
            version: number;
            checks: {
                /** @enum {unknown} */
                transport: "allowed" | "denied" | "unknown" | "unavailable";
                /** @enum {unknown} */
                identity: "allowed" | "denied" | "unknown" | "unavailable";
                /** @enum {unknown} */
                discover: "allowed" | "denied" | "unknown" | "unavailable";
                /** @enum {unknown} */
                invoke: "allowed" | "denied" | "unknown" | "unavailable";
                /** @enum {unknown} */
                read: "allowed" | "denied" | "unknown" | "unavailable";
                /** @enum {unknown} */
                cancel: "allowed" | "denied" | "unknown" | "unavailable";
                /** @enum {unknown} */
                createSubproject: "allowed" | "denied" | "unknown" | "unavailable";
            };
        } | {
            /** @enum {unknown} */
            kind: "airedale" | "jira" | "gitlab" | "git" | "whippet";
        });
        UpdateConnection: {
            /** @enum {unknown} */
            authScheme?: "bearer" | "api_key";
            name: string;
            /** Format: uri */
            endpoint: string;
            /**
             * Format: uuid
             * @description 同組織的密鑰 ID，不接受原文或外部管理路徑
             */
            secretRef: string;
            enabled: boolean;
        };
        GrantInput: {
            /** Format: uuid */
            connectionId: string;
            resourceRef: string;
            actions: ("read" | "webhook" | "sync" | "comment" | "update" | "push" | "merge_request" | "invoke" | "discover" | "cancel" | "create_subproject")[];
            /**
             * @description 省略時採 hybrid
             * @enum {string}
             */
            mode?: "webhook" | "api" | "hybrid";
        };
        Grant: {
            /** Format: uuid */
            grantId: string;
            /** Format: uuid */
            workspaceId: string;
            /** Format: uuid */
            connectionId: string;
            /** @description 此工作區仍獲探索或呼叫授權的 AI 服務名稱 */
            serviceName?: string;
            /** @enum {unknown} */
            serviceKind?: "llm" | "mcp" | "bridge" | "corgi" | "a2a";
            resourceRef: string;
            actions: ("read" | "webhook" | "sync" | "comment" | "update" | "push" | "merge_request" | "invoke" | "discover" | "cancel" | "create_subproject")[];
            /**
             * @description 省略時採 hybrid
             * @enum {string}
             */
            mode: "webhook" | "api" | "hybrid";
            /** Format: date-time */
            revokedAt?: string;
        };
        SecretInput: {
            /** @constant */
            provider: "builtin";
            value: string;
        } | {
            /** @constant */
            provider: "external";
            /** @description 已核准外部秘密管理服務內的參照 */
            secretRef: string;
        };
        Secret: {
            /** Format: uuid */
            secretId: string;
            /** @enum {string} */
            provider: "builtin" | "external";
            keyVersion: string;
            /** Format: date-time */
            rotatedAt?: string;
        };
        MasterKey: {
            keyVersion: string;
        };
        RotateMasterKey: {
            /** @description 已預置的版本代號，不接受主金鑰原文 */
            targetVersion: string;
        };
        Receipt: {
            /** Format: uuid */
            resourceId: string;
            /** Format: uuid */
            operationId: string;
            /** @constant */
            state: "recorded";
        };
        OrganizationPage: {
            items: components["schemas"]["Organization"][];
            nextCursor: string | null;
        };
        OrganizationMemberPage: {
            items: components["schemas"]["OrganizationMember"][];
            nextCursor: string | null;
        };
        MemberPage: {
            items: components["schemas"]["Member"][];
            nextCursor: string | null;
        };
        ServiceAccountPage: {
            items: components["schemas"]["ServiceAccount"][];
            nextCursor: string | null;
        };
        WorkspaceSummaryPage: {
            items: components["schemas"]["WorkspaceSummary"][];
            nextCursor: string | null;
        };
        ExternalAccountPage: {
            items: components["schemas"]["ExternalAccount"][];
            nextCursor: string | null;
        };
        TokenPage: {
            items: components["schemas"]["Token"][];
            nextCursor: string | null;
        };
        TemplatePage: {
            items: components["schemas"]["Template"][];
            nextCursor: string | null;
        };
        ConnectionPage: {
            items: components["schemas"]["Connection"][];
            nextCursor: string | null;
        };
        GrantPage: {
            items: components["schemas"]["Grant"][];
            nextCursor: string | null;
        };
        SecretPage: {
            items: components["schemas"]["Secret"][];
            nextCursor: string | null;
        };
        MemberView: components["schemas"]["Member"] | {
            /** Format: uuid */
            userId: string;
            displayName: string;
            /** @constant */
            state: "eligible";
        };
        OrganizationMemberView: components["schemas"]["OrganizationMember"] | {
            /** Format: uuid */
            userId: string;
            displayName: string;
            /** @constant */
            state: "eligible";
        };
        /** @description 省略或空陣列不限制。欄位間取交集，同欄取聯集。原生查詢不得擴大專案或授權範圍。 */
        SourceFilters: {
            issueTypes?: string[];
            statuses?: string[];
            labels?: string[];
            priorities?: string[];
            components?: string[];
            query?: string;
        };
        SourceTrigger: {
            /** @enum {string} */
            kind: "automatic" | "manual";
        } | {
            /** @enum {string} */
            kind: "label" | "command";
            value: string;
        };
        /** @description read 唯讀，comment 加留言，update 再開放指定欄位，transition 僅允許列出的轉換與欄位。逐次重驗來源權限。 */
        SourcePermissions: {
            /** @enum {string} */
            level: "read" | "comment";
        } | {
            /** @enum {string} */
            level: "update";
            fields: string[];
        } | {
            /** @enum {string} */
            level: "transition";
            fields: string[];
            transitions: string[];
        };
        /** @description 僅 Jira、GitLab。部署須符合連線且不可變更。api 禁用通知設定，其他模式須同時指定入口與驗證密鑰。 */
        NativeSource: {
            /** @enum {string} */
            deployment: "jira_cloud" | "jira_data_center" | "gitlab_com" | "gitlab_self_managed";
            /** @enum {string} */
            ingress?: "direct" | "receiver";
            /**
             * Format: uuid
             * @description 已授權的綁定專用驗證密鑰 ID，與來源 API 憑證分離
             */
            verifySecretRef?: string;
        };
        /** @description connectionRef 與 projectRef 須精確匹配本區 grant。api 對應輪詢。預設 hybrid、留言，Airedale 預選 automatic，Jira 與 GitLab 預選 label。先篩選再觸發。標籤與指令不能核准或升權。 */
        SourceInput: {
            /**
             * Format: uuid
             * @description R2 組織連線 ID，與 projectRef 一起解析本工作區有效授權
             */
            connectionRef: string;
            projectRef: string;
            /** @enum {string} */
            mode: "webhook" | "api" | "hybrid";
            trigger: components["schemas"]["SourceTrigger"];
            permissions: components["schemas"]["SourcePermissions"];
            filters?: components["schemas"]["SourceFilters"];
            native?: components["schemas"]["NativeSource"];
            intervalSeconds?: number;
            enabled?: boolean;
        };
        SourceUpdate: {
            /** @enum {string} */
            mode: "webhook" | "api" | "hybrid";
            trigger: components["schemas"]["SourceTrigger"];
            permissions: components["schemas"]["SourcePermissions"];
            filters: components["schemas"]["SourceFilters"];
            native?: components["schemas"]["NativeSource"];
            intervalSeconds?: number;
            enabled: boolean;
        };
        Source: {
            /**
             * Format: uuid
             * @description 工作區來源綁定 ID，供外部參照及篩選使用
             */
            connectionId: string;
            /** @enum {string} */
            health: "ready" | "degraded" | "unavailable" | "disabled" | "unknown";
            /** Format: date-time */
            lastSyncAt?: string;
            /** @constant */
            kind: "builtin";
            /** @constant */
            mode: "builtin";
            /** @constant */
            enabled: true;
        } | ({
            /**
             * Format: uuid
             * @description 工作區來源綁定 ID，供外部參照及篩選使用
             */
            connectionId: string;
            /** @enum {string} */
            health: "ready" | "degraded" | "unavailable" | "disabled" | "unknown";
            /** Format: date-time */
            lastSyncAt?: string;
            /** @enum {string} */
            kind: "airedale" | "jira" | "gitlab";
            /** Format: uuid */
            grantId: string;
            /**
             * Format: uuid
             * @description R2 組織連線 ID，與 projectRef 一起解析本工作區有效授權
             */
            connectionRef: string;
            projectRef: string;
            /** @enum {string} */
            mode: "webhook" | "api" | "hybrid";
            trigger: components["schemas"]["SourceTrigger"];
            permissions: components["schemas"]["SourcePermissions"];
            filters: components["schemas"]["SourceFilters"];
            native?: components["schemas"]["NativeSource"];
            capabilities?: components["schemas"]["SourcePermissions"];
            intervalSeconds?: number;
            enabled: boolean;
            /** Format: uri */
            webhookUrl?: string;
        } & (unknown & unknown));
        SourceSummary: {
            /** Format: uuid */
            connectionId: string;
            /** @enum {string} */
            kind: "builtin" | "airedale" | "jira" | "gitlab";
            name: string;
            /** @enum {string} */
            health: "ready" | "degraded" | "unavailable" | "disabled" | "unknown";
            /** Format: date-time */
            lastSyncAt?: string;
        };
        Workbench: {
            /** Format: uuid */
            workspaceId: string;
            capabilities: ("report" | "sync" | "comment" | "assign" | "takeover" | "analyze" | "investigate" | "repair" | "test" | "push" | "merge_request" | "manage_sources")[];
            missing: ("credentials" | "grants" | "members" | "sources" | "repositories" | "agents" | "verification" | "ai" | "repository_read" | "repository_write" | "git_push" | "merge_request")[];
            aiConfigured: boolean;
        };
        TicketSummary: {
            /** Format: uuid */
            ticketId: string;
            displayKey: string;
            summary: string;
            sourceState: string;
            progress: string;
            /** @enum {unknown} */
            control: "active" | "paused" | "blocked" | "manual_takeover" | "cancelled" | "reconciling";
            version: string;
            /** @enum {string} */
            sourceKind: "builtin" | "airedale" | "jira" | "gitlab";
            /** Format: uuid */
            connectionId: string;
            externalId?: string;
            sourceRevision: string;
            inputRevision: string;
            /** @enum {string} */
            status: "new" | "open" | "in_progress" | "waiting" | "resolved" | "closed" | "cancelled";
            /** Format: uuid */
            assigneeId?: string;
            /** Format: date-time */
            updatedAt: string;
            allowedActions: ("analyze" | "pause" | "takeover" | "return_ai" | "assign" | "approve" | "reject" | "close" | "reopen" | "cancel" | "reconcile")[];
            issueType?: string;
            priority?: string;
            labels?: string[];
            component?: string;
        };
        TicketMessage: {
            commentId: string;
            revision: string;
            authorRef: string;
            /** @enum {string} */
            visibility: "public" | "internal";
            body: string;
            attachmentIds: string[];
            /** Format: date-time */
            occurredAt: string;
            /** Format: uuid */
            operationId?: string;
        };
        TicketAttachment: {
            /** Format: uuid */
            attachmentId: string;
            revision: string;
            authorRef: string;
            /** @enum {string} */
            visibility: "public" | "internal";
            name: string;
            mediaType: string;
            size: number;
            commentId?: string;
        };
        UploadInput: {
            name: string;
            size: number;
            mediaType: string;
            digest: string;
        };
        UploadGrant: {
            /** Format: uuid */
            attachmentId: string;
            /** Format: uri */
            uploadUrl: string;
            /** Format: date-time */
            expiresAt: string;
        };
        UploadComplete: {
            digest: string;
        };
        DownloadGrant: {
            /** Format: uri */
            downloadUrl: string;
            /** Format: date-time */
            expiresAt: string;
        };
        ImportRange: {
            /** Format: date-time */
            from: string;
            /** Format: date-time */
            until: string;
        };
        /** @description 依綁定及事件 ID 去重，異內容 409。亂序重讀原單，關單、失權、刪除及輸入過期均阻擋舊寫入。 */
        TicketEvent: {
            eventId: string;
            /** Format: uuid */
            connectionId: string;
            kind: string;
            sourceRevision: string;
            inputRevision: string;
            version: string;
            /** Format: date-time */
            occurredAt: string;
            actorRef: string;
            /** Format: uuid */
            operationId?: string;
            commentId?: string;
            /** @enum {unknown} */
            control: "active" | "paused" | "blocked" | "manual_takeover" | "cancelled" | "reconciling";
            progress: string;
        };
        /** @description 同一原單、有效輸入及階段合併工作。availableAt 含退避，租約依資料庫時間到期即拒寫。結果不明先對帳。 */
        TicketJob: {
            /** Format: uuid */
            jobId: string;
            eventId: string;
            inputRevision: string;
            stage: string;
            /** @enum {string} */
            state: "pending" | "leased" | "completed" | "failed" | "cancelled" | "reconciling" | "quarantined";
            priority: number;
            attempts: number;
            /** Format: date-time */
            availableAt: string;
            /** Format: date-time */
            leaseUntil?: string;
            /** Format: uuid */
            taskId?: string;
            /** Format: uuid */
            operationId?: string;
            errorCode?: string;
        };
        /** @description operationId 對應受理收據，resourceId 指向目標。只回去敏追蹤資料，不回操作鍵、原始請求或外部內容。 */
        OperationReceipt: {
            /** Format: uuid */
            operationId: string;
            /** Format: uuid */
            resourceId: string;
            /** Format: uuid */
            ticketId?: string;
            actorRef: string;
            action: string;
            /** @enum {string} */
            state: "pending" | "accepted" | "recorded" | "reconciling" | "failed";
            /** Format: date-time */
            updatedAt: string;
            externalRef?: string;
            /** Format: date-time */
            checkedAt?: string;
            eventId?: string;
            /** Format: uuid */
            jobId?: string;
            /** Format: uuid */
            outboxId?: string;
            deliveryAttempts?: number;
            /** Format: date-time */
            deliveredAt?: string;
        };
        SourcePage: {
            items: components["schemas"]["Source"][];
            nextCursor: string | null;
        };
        SourceSummaryPage: {
            items: components["schemas"]["SourceSummary"][];
            nextCursor: string | null;
        };
        TicketSummaryPage: {
            items: components["schemas"]["TicketSummary"][];
            nextCursor: string | null;
        };
        TicketMessagePage: {
            items: components["schemas"]["TicketMessage"][];
            nextCursor: string | null;
        };
        TicketAttachmentPage: {
            items: components["schemas"]["TicketAttachment"][];
            nextCursor: string | null;
        };
        TicketEventPage: {
            items: components["schemas"]["TicketEvent"][];
            nextCursor: string | null;
        };
        TicketJobPage: {
            items: components["schemas"]["TicketJob"][];
            nextCursor: string | null;
        };
        OperationReceiptPage: {
            items: components["schemas"]["OperationReceipt"][];
            nextCursor: string | null;
        };
        AgentProviderInput: {
            /** Format: uuid */
            grantId: string;
            /** @enum {unknown} */
            kind: "managed" | "external" | "corgi";
            /** @enum {unknown} */
            protocol: "responses" | "chat_completions" | "mcp" | "bridge" | "a2a_1.0";
        } & ({
            /** @constant */
            kind?: "managed";
            /** @enum {unknown} */
            protocol?: "responses" | "chat_completions";
        } | {
            /** @constant */
            kind?: "external";
            /** @enum {unknown} */
            protocol?: "mcp" | "bridge" | "a2a_1.0";
        } | {
            /** @constant */
            kind?: "corgi";
            /** @constant */
            protocol?: "a2a_1.0";
        });
        AgentProvider: {
            /** Format: uuid */
            providerId: string;
            version: number;
            registration: components["schemas"]["AgentProviderInput"];
            binding: components["schemas"]["AgentBinding"];
            sync: components["schemas"]["AgentSync"];
        };
        AgentResource: {
            /** Format: uuid */
            resourceId: string;
        };
        AgentBindingInput: {
            enabled: boolean;
            parentRef?: string;
            /** @constant */
            confirmParentChange?: true;
        };
        AgentBinding: {
            /** @enum {unknown} */
            state: "pending" | "active" | "disabled" | "reconciling";
            version: number;
            parentRef?: string;
            subprojectRef?: string;
        };
        AgentRevision: {
            version: number;
        };
        AgentSync: {
            /** @enum {unknown} */
            state: "never" | "syncing" | "ready" | "stale" | "failed";
            /** Format: date-time */
            lastSuccessAt: string | null;
        } & ({
            /** @constant */
            state: "ready";
            /** Format: date-time */
            lastSuccessAt: string;
        } | {
            /** @enum {unknown} */
            state: "never" | "syncing" | "stale" | "failed";
        });
        AgentTarget: {
            alias: string;
            /** @description 查詢時依提供者及別名附上目前可選的角色定義，未指派為空陣列。 */
            definitions: {
                /** @enum {unknown} */
                role: "pm" | "rd" | "reviewer" | "qa";
                /** Format: uuid */
                definitionId: string;
            }[];
            name: string;
            description: string;
            capabilities: string[];
            roles: ("pm" | "rd" | "reviewer" | "qa")[];
            /** @enum {unknown} */
            state: "available" | "unavailable" | "stale" | "denied";
            /** @enum {unknown} */
            mode: "consultation" | "execution" | "disabled";
            cardDigest?: string;
            /** Format: date-time */
            lastSuccessAt: string | null;
        };
        AgentCandidate: {
            /** Format: uuid */
            definitionId: string;
            priority: number;
            ticketTypes: string[];
            repositoryIds: string[];
            capabilities: string[];
            /** @enum {unknown} */
            dataLevel: "basic" | "deep" | "development";
            tools: string[];
            /** @default false */
            fallback: boolean;
            tokenLimit: number;
            /** @description 幣別的億分之一 */
            costLimit: number;
            currency: string;
        };
        AgentRules: {
            /** @enum {unknown} */
            role: "pm" | "rd" | "reviewer" | "qa";
            phase: string;
            candidates: components["schemas"]["AgentCandidate"][];
        };
        AgentRuleView: {
            /** @enum {unknown} */
            role: "pm" | "rd" | "reviewer" | "qa";
            phase: string;
            candidates: components["schemas"]["AgentCandidate"][];
            /** @description 指定狀態的政策版本。未儲存為零，空草稿儲存後也有獨立正版本。集合併發控制使用 ETag。 */
            version: number;
        };
        AgentActivation: {
            /** @enum {unknown} */
            role: "pm" | "rd" | "reviewer" | "qa";
            phase: string;
            version: number;
        };
        AgentChoice: {
            /** @enum {unknown} */
            role: "pm" | "rd" | "reviewer" | "qa";
            phase: string;
            /** Format: uuid */
            definitionId: string;
            policyVersion: number;
        };
        AgentChoiceItem: {
            /** Format: uuid */
            definitionId: string;
            name: string;
            /** @enum {unknown} */
            role: "pm" | "rd" | "reviewer" | "qa";
            phase: string;
            policyVersion: number;
            /** @enum {unknown} */
            dataLevel: "basic" | "deep" | "development";
            /** @constant */
            mode: "execution";
        };
        AgentChoicePage: {
            items: components["schemas"]["AgentChoiceItem"][];
        };
        AgentTrial: {
            /** Format: uuid */
            definitionId: string;
            /** @enum {unknown} */
            sampleId: "synthetic_basic" | "synthetic_deep";
            /** @constant */
            confirmed: true;
        };
        AgentDecision: {
            reason: string;
            /** @enum {unknown} */
            mode: "execution" | "consultation" | "manual";
            /** Format: uuid */
            taskId?: string;
        };
        AgentEvent: {
            /** Format: uuid */
            attemptId: string;
            eventKey: string;
            summary: string;
            waitReason?: string;
            nextAction: string;
            /** Format: date-time */
            occurredAt: string;
            stopVerified: boolean;
            releaseVerified: boolean;
        };
        AgentMeter: {
            /** Format: uuid */
            attemptId: string;
            trial: boolean;
            source: string;
            /** @enum {unknown} */
            quality: "unknown" | "estimated" | "measured";
            amount: number | null;
            unit: string;
            currency?: string;
        };
        AgentAuditEntry: {
            /** Format: uuid */
            requestId: string;
            actorRef: string;
            action: string;
            outcome: string;
            /** Format: date-time */
            occurredAt: string;
        };
        AgentTargetPage: {
            items: components["schemas"]["AgentTarget"][];
            nextCursor: string | null;
        };
        AgentEventPage: {
            items: components["schemas"]["AgentEvent"][];
            nextCursor: string | null;
        };
        AgentMeterPage: {
            items: components["schemas"]["AgentMeter"][];
            nextCursor: string | null;
        };
        AgentAuditEntryPage: {
            items: components["schemas"]["AgentAuditEntry"][];
            nextCursor: string | null;
        };
    };
    responses: {
        /** @description 附件過大 */
        Error413: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                /**
                 * @example {
                 *       "code": "payload_too_large",
                 *       "message": "附件過大",
                 *       "requestId": "demo-1"
                 *     }
                 */
                "application/json": {
                    /** @enum {string} */
                    code: "payload_too_large";
                    message: string;
                    requestId: string;
                };
            };
        };
        /** @description 格式錯誤 */
        Error400: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                /**
                 * @example {
                 *       "code": "invalid_request",
                 *       "message": "格式錯誤",
                 *       "requestId": "demo-1"
                 *     }
                 */
                "application/json": {
                    /** @enum {string} */
                    code: "invalid_request";
                    message: string;
                    requestId: string;
                };
            };
        };
        /** @description 身分無效或已撤銷 */
        Error401: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                /**
                 * @example {
                 *       "code": "unauthorized",
                 *       "message": "身分無效或已撤銷",
                 *       "requestId": "demo-1"
                 *     }
                 */
                "application/json": {
                    /** @enum {string} */
                    code: "unauthorized";
                    message: string;
                    requestId: string;
                };
            };
        };
        /** @description 無操作權 */
        Error403: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                /**
                 * @example {
                 *       "code": "forbidden",
                 *       "message": "無操作權",
                 *       "requestId": "demo-1"
                 *     }
                 */
                "application/json": {
                    /** @enum {string} */
                    code: "forbidden";
                    message: string;
                    requestId: string;
                };
            };
        };
        /** @description 資源不存在或不可見 */
        Error404: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                /**
                 * @example {
                 *       "code": "not_found",
                 *       "message": "資源不存在或不可見",
                 *       "requestId": "demo-1"
                 *     }
                 */
                "application/json": {
                    /** @enum {string} */
                    code: "not_found";
                    message: string;
                    requestId: string;
                };
            };
        };
        /** @description 版本以外的衝突 */
        Error409: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                /**
                 * @example {
                 *       "code": "conflict",
                 *       "message": "版本以外的衝突",
                 *       "requestId": "demo-1"
                 *     }
                 */
                "application/json": {
                    /** @enum {string} */
                    code: "conflict" | "idempotency_conflict" | "duplicate_slug" | "last_admin" | "already_bound";
                    message: string;
                    requestId: string;
                };
            };
        };
        /** @description 版本過期 */
        Error412: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                /**
                 * @example {
                 *       "code": "stale_version",
                 *       "message": "版本過期",
                 *       "requestId": "demo-1"
                 *     }
                 */
                "application/json": {
                    /** @enum {string} */
                    code: "stale_version";
                    message: string;
                    requestId: string;
                };
            };
        };
        /** @description 輸入或授權範圍無效 */
        Error422: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                /**
                 * @example {
                 *       "code": "invalid_input",
                 *       "message": "輸入或授權範圍無效",
                 *       "requestId": "demo-1"
                 *     }
                 */
                "application/json": {
                    /** @enum {string} */
                    code: "invalid_input" | "endpoint_denied" | "invalid_scope" | "unverified_identity";
                    message: string;
                    requestId: string;
                };
            };
        };
        /** @description 缺少 If-Match */
        Error428: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                /**
                 * @example {
                 *       "code": "precondition_required",
                 *       "message": "缺少 If-Match",
                 *       "requestId": "demo-1"
                 *     }
                 */
                "application/json": {
                    /** @enum {string} */
                    code: "precondition_required";
                    message: string;
                    requestId: string;
                };
            };
        };
        /** @description 超過流量限制 */
        Error429: {
            headers: {
                /** @description 等待秒數 */
                "Retry-After"?: number;
                [name: string]: unknown;
            };
            content: {
                /**
                 * @example {
                 *       "code": "rate_limited",
                 *       "message": "超過流量限制",
                 *       "requestId": "demo-1"
                 *     }
                 */
                "application/json": {
                    /** @enum {string} */
                    code: "rate_limited";
                    message: string;
                    requestId: string;
                };
            };
        };
        /** @description 暫時無法服務 */
        Error503: {
            headers: {
                /** @description 等待秒數 */
                "Retry-After"?: number;
                [name: string]: unknown;
            };
            content: {
                /**
                 * @example {
                 *       "code": "unavailable",
                 *       "message": "暫時無法服務",
                 *       "requestId": "demo-1"
                 *     }
                 */
                "application/json": {
                    /** @enum {string} */
                    code: "unavailable";
                    message: string;
                    requestId: string;
                };
            };
        };
    };
    parameters: {
        providerId: string;
        taskId: string;
        ticketId: string;
        operationId: string;
        attachmentId: string;
        "Idempotency-Key": string;
        "If-Match": string;
        cursor: string;
        limit: number;
        organizationId: string;
        userId: string;
        workspaceId: string;
        accountId: string;
        tokenId: string;
        templateId: string;
        connectionId: string;
        grantId: string;
        secretId: string;
    };
    requestBodies: never;
    headers: never;
    pathItems: never;
}
export type $defs = Record<string, never>;
export interface operations {
    listTickets: {
        parameters: {
            query?: {
                limit?: components["parameters"]["limit"];
                cursor?: components["parameters"]["cursor"];
                sourceKind?: "builtin" | "airedale" | "jira" | "gitlab";
                connectionId?: string;
                projectRef?: string;
                status?: "new" | "open" | "in_progress" | "waiting" | "resolved" | "closed" | "cancelled";
                sourceState?: string;
                control?: "active" | "paused" | "blocked" | "manual_takeover" | "cancelled" | "reconciling";
                progress?: string;
                keyword?: string;
                assigneeId?: string;
                issueType?: string;
                label?: string;
                priority?: string;
                component?: string;
            };
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["TicketSummaryPage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    createTicket: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": string;
            };
            path: {
                workspaceId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                /**
                 * @example {
                 *       "summary": "儲存失敗",
                 *       "description": "送出後一直轉圈",
                 *       "issueType": "bug"
                 *     }
                 */
                "application/json": {
                    summary: string;
                    description: string;
                    issueType?: string;
                    priority?: string;
                    labels?: string[];
                    environment?: {
                        name: string;
                        version: string;
                    };
                    attachmentIds?: string[];
                } | {
                    /** Format: uuid */
                    connectionId: string;
                    externalId: string;
                    sourceRevision: string;
                };
            };
        };
        responses: {
            /** @description 已持久化受理，不代表後續完成 */
            202: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uuid */
                        operationId: string;
                        /** Format: uuid */
                        resourceId: string;
                        /** @enum {unknown} */
                        state: "accepted" | "recorded" | "reconciling";
                    };
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
            /** @description 拒絕或暫時失敗，詳見契約索引 */
            default: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        code: string;
                        message: string;
                        requestId: string;
                    };
                };
            };
        };
    };
    readTicket: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: string;
                ticketId: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權後的現況 */
            200: {
                headers: {
                    /** @description 強版本標籤 */
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uuid */
                        ticketId: string;
                        displayKey: string;
                        summary: string;
                        description: string;
                        sourceState: string;
                        progress: string;
                        version: string;
                        /** @enum {unknown} */
                        control: "active" | "paused" | "blocked" | "manual_takeover" | "cancelled" | "reconciling";
                        /** @description 限來源範圍的報案人參照，不含存取權杖 */
                        reporterRef: string;
                        /** @enum {string} */
                        sourceKind?: "builtin" | "airedale" | "jira" | "gitlab";
                        /** Format: uuid */
                        connectionId?: string;
                        externalId?: string;
                        sourceRevision?: string;
                        inputRevision?: string;
                        /** @enum {string} */
                        status?: "new" | "open" | "in_progress" | "waiting" | "resolved" | "closed" | "cancelled";
                        /** Format: uuid */
                        assigneeId?: string;
                        /** Format: date-time */
                        updatedAt?: string;
                        allowedActions?: ("analyze" | "pause" | "takeover" | "return_ai" | "assign" | "approve" | "reject" | "close" | "reopen" | "cancel" | "reconcile")[];
                        issueType?: string;
                        priority?: string;
                        labels?: string[];
                        environment?: {
                            name: string;
                            version: string;
                        };
                        attachmentIds?: string[];
                    };
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
            /** @description 拒絕或暫時失敗，詳見契約索引 */
            default: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        code: string;
                        message: string;
                        requestId: string;
                    };
                };
            };
        };
    };
    listMessages: {
        parameters: {
            query?: {
                limit?: components["parameters"]["limit"];
                cursor?: components["parameters"]["cursor"];
            };
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                ticketId: components["parameters"]["ticketId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["TicketMessagePage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    postMessage: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": string;
                "If-Match": string;
            };
            path: {
                workspaceId: string;
                ticketId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": {
                    body: string;
                    /** @enum {unknown} */
                    visibility: "public" | "internal";
                    attachmentIds?: string[];
                };
            };
        };
        responses: {
            /** @description 已持久化受理，不代表後續完成 */
            202: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uuid */
                        operationId: string;
                        /** Format: uuid */
                        resourceId: string;
                        /** @enum {unknown} */
                        state: "accepted" | "recorded" | "reconciling";
                    };
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
            /** @description 拒絕或暫時失敗，詳見契約索引 */
            default: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        code: string;
                        message: string;
                        requestId: string;
                    };
                };
            };
        };
    };
    acceptTicket: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": string;
                "If-Match": string;
            };
            path: {
                workspaceId: string;
                ticketId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": {
                    /** @enum {unknown} */
                    outcome: "resolved" | "unresolved" | "help";
                    comment?: string;
                };
            };
        };
        responses: {
            /** @description 已持久化受理，不代表後續完成 */
            202: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uuid */
                        operationId: string;
                        /** Format: uuid */
                        resourceId: string;
                        /** @enum {unknown} */
                        state: "accepted" | "recorded" | "reconciling";
                    };
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
            /** @description 拒絕或暫時失敗，詳見契約索引 */
            default: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        code: string;
                        message: string;
                        requestId: string;
                    };
                };
            };
        };
    };
    controlTicket: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": string;
                "If-Match": string;
            };
            path: {
                workspaceId: string;
                ticketId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": {
                    /** @enum {unknown} */
                    action: "analyze" | "pause" | "takeover" | "return_ai";
                } | {
                    /** @enum {unknown} */
                    action: "assign";
                    /** Format: uuid */
                    userId: string;
                } | {
                    /** @enum {unknown} */
                    action: "approve" | "reject";
                    /** Format: uuid */
                    planId: string;
                    planRevision: string;
                    policyRevision: string;
                    reason: string;
                } | {
                    /** @enum {string} */
                    action: "close" | "reopen" | "cancel" | "reconcile";
                    reason: string;
                };
            };
        };
        responses: {
            /** @description 已持久化受理，不代表後續完成 */
            202: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uuid */
                        operationId: string;
                        /** Format: uuid */
                        resourceId: string;
                        /** @enum {unknown} */
                        state: "accepted" | "recorded" | "reconciling";
                    };
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
            /** @description 拒絕或暫時失敗，詳見契約索引 */
            default: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        code: string;
                        message: string;
                        requestId: string;
                    };
                };
            };
        };
    };
    readTask: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: string;
                taskId: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權後的現況 */
            200: {
                headers: {
                    /** @description 強版本標籤 */
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uuid */
                        taskId: string;
                        /** @enum {unknown} */
                        role: "pm" | "rd" | "reviewer" | "qa";
                        /** @enum {unknown} */
                        state: "pending" | "dispatched" | "running" | "waiting_input" | "validating" | "completed" | "failed" | "cancelling" | "cancelled" | "reconciling";
                    };
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
            /** @description 拒絕或暫時失敗，詳見契約索引 */
            default: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        code: string;
                        message: string;
                        requestId: string;
                    };
                };
            };
        };
    };
    cancelTask: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": string;
                "If-Match": string;
            };
            path: {
                workspaceId: string;
                taskId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": {
                    reason: string;
                };
            };
        };
        responses: {
            /** @description 已持久化受理，不代表後續完成 */
            202: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uuid */
                        operationId: string;
                        /** Format: uuid */
                        resourceId: string;
                        /** @enum {unknown} */
                        state: "accepted" | "recorded" | "reconciling";
                    };
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
            /** @description 拒絕或暫時失敗，詳見契約索引 */
            default: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        code: string;
                        message: string;
                        requestId: string;
                    };
                };
            };
        };
    };
    listSources: {
        parameters: {
            query?: {
                limit?: components["parameters"]["limit"];
                cursor?: components["parameters"]["cursor"];
            };
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["SourcePage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    createSource: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["SourceInput"];
            };
        };
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Source"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readSource: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                connectionId: components["parameters"]["connectionId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Source"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    updateSource: {
        parameters: {
            query?: never;
            header: {
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                connectionId: components["parameters"]["connectionId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["SourceUpdate"];
            };
        };
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Source"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    deleteSource: {
        parameters: {
            query?: never;
            header: {
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                connectionId: components["parameters"]["connectionId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Receipt"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    importSource: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                connectionId: components["parameters"]["connectionId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ImportRange"];
            };
        };
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Receipt"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readWorkbench: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Workbench"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listVisibleSources: {
        parameters: {
            query?: {
                limit?: components["parameters"]["limit"];
                cursor?: components["parameters"]["cursor"];
            };
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["SourceSummaryPage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listAttachments: {
        parameters: {
            query?: {
                limit?: components["parameters"]["limit"];
                cursor?: components["parameters"]["cursor"];
            };
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                ticketId: components["parameters"]["ticketId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["TicketAttachmentPage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listTicketEvents: {
        parameters: {
            query?: {
                limit?: components["parameters"]["limit"];
                cursor?: components["parameters"]["cursor"];
            };
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                ticketId: components["parameters"]["ticketId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["TicketEventPage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listTicketJobs: {
        parameters: {
            query?: {
                limit?: components["parameters"]["limit"];
                cursor?: components["parameters"]["cursor"];
                state?: "pending" | "leased" | "completed" | "failed" | "cancelled" | "reconciling" | "quarantined";
                eventId?: string;
            };
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                ticketId: components["parameters"]["ticketId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["TicketJobPage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listTicketReceipts: {
        parameters: {
            query?: {
                limit?: components["parameters"]["limit"];
                cursor?: components["parameters"]["cursor"];
                operationId?: string;
            };
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                ticketId: components["parameters"]["ticketId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["OperationReceiptPage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readOperation: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                operationId: components["parameters"]["operationId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["OperationReceipt"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    createAttachment: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["UploadInput"];
            };
        };
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["UploadGrant"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    completeAttachment: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                attachmentId: components["parameters"]["attachmentId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["UploadComplete"];
            };
        };
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Receipt"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    downloadAttachment: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                ticketId: components["parameters"]["ticketId"];
                attachmentId: components["parameters"]["attachmentId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["DownloadGrant"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    loginLocal: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
            };
            path?: never;
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["LocalLogin"];
            };
        };
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Session"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    startOidc: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
            };
            path?: never;
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["OidcStart"];
            };
        };
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["OidcChallenge"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    finishOidc: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
            };
            path?: never;
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["OidcCallback"];
            };
        };
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Session"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readPrincipal: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Principal"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readSession: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Principal"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    logout: {
        parameters: {
            query?: never;
            header: {
                "If-Match": components["parameters"]["If-Match"];
            };
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 撤銷或移除已生效 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Receipt"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listOrganizations: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
            };
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["OrganizationPage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    createOrganization: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
            };
            path?: never;
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["OrganizationInput"];
            };
        };
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Organization"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readOrganization: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                organizationId: components["parameters"]["organizationId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Organization"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    updateOrganization: {
        parameters: {
            query?: never;
            header: {
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                organizationId: components["parameters"]["organizationId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["UpdateOrganization"];
            };
        };
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Organization"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    createLocalUser: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
            };
            path: {
                organizationId: components["parameters"]["organizationId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["LocalUser"];
            };
        };
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["OrganizationMember"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listOrganizationMembers: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
            };
            header?: never;
            path: {
                organizationId: components["parameters"]["organizationId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["OrganizationMemberPage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readOrganizationMember: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                organizationId: components["parameters"]["organizationId"];
                userId: components["parameters"]["userId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["OrganizationMemberView"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    putOrganizationMember: {
        parameters: {
            query?: never;
            header: {
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                organizationId: components["parameters"]["organizationId"];
                userId: components["parameters"]["userId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["OrganizationMembership"];
            };
        };
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["OrganizationMember"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    removeOrganizationMember: {
        parameters: {
            query?: never;
            header: {
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                organizationId: components["parameters"]["organizationId"];
                userId: components["parameters"]["userId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 撤銷或移除已生效 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Receipt"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listWorkspaceMembers: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
            };
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["MemberPage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readWorkspaceMember: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                userId: components["parameters"]["userId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["MemberView"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    putWorkspaceMember: {
        parameters: {
            query?: never;
            header: {
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                userId: components["parameters"]["userId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["Membership"];
            };
        };
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Member"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    removeWorkspaceMember: {
        parameters: {
            query?: never;
            header: {
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                userId: components["parameters"]["userId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 撤銷或移除已生效 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Receipt"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listServiceAccounts: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
            };
            header?: never;
            path: {
                organizationId: components["parameters"]["organizationId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ServiceAccountPage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    createServiceAccount: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
            };
            path: {
                organizationId: components["parameters"]["organizationId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ServiceAccountInput"];
            };
        };
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ServiceAccount"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readServiceAccount: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                organizationId: components["parameters"]["organizationId"];
                userId: components["parameters"]["userId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ServiceAccount"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    updateServiceAccount: {
        parameters: {
            query?: never;
            header: {
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                organizationId: components["parameters"]["organizationId"];
                userId: components["parameters"]["userId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["AccountState"];
            };
        };
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ServiceAccount"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listWorkspaces: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
            };
            header?: never;
            path: {
                organizationId: components["parameters"]["organizationId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["WorkspaceSummaryPage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    createWorkspace: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
            };
            path: {
                organizationId: components["parameters"]["organizationId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["WorkspaceInput"];
            };
        };
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Workspace"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readWorkspace: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Workspace"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    updateWorkspace: {
        parameters: {
            query?: never;
            header: {
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["UpdateWorkspace"];
            };
        };
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Workspace"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listExternalAccounts: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
            };
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ExternalAccountPage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    bindExternalAccount: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ExternalVerification"];
            };
        };
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ExternalAccount"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readExternalAccount: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                accountId: components["parameters"]["accountId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ExternalAccount"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    unbindExternalAccount: {
        parameters: {
            query?: never;
            header: {
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                accountId: components["parameters"]["accountId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 撤銷或移除已生效 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Receipt"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listTokens: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
            };
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["TokenPage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    issueToken: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["IssueToken"];
            };
        };
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["IssuedToken"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readToken: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                tokenId: components["parameters"]["tokenId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Token"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    revokeToken: {
        parameters: {
            query?: never;
            header: {
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                tokenId: components["parameters"]["tokenId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 撤銷或移除已生效 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Receipt"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listTemplates: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
            };
            header?: never;
            path: {
                organizationId: components["parameters"]["organizationId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["TemplatePage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readTemplate: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                organizationId: components["parameters"]["organizationId"];
                templateId: components["parameters"]["templateId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Template"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listConnections: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
            };
            header?: never;
            path: {
                organizationId: components["parameters"]["organizationId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ConnectionPage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    createConnection: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
            };
            path: {
                organizationId: components["parameters"]["organizationId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ConnectionInput"];
            };
        };
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Connection"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readConnection: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                organizationId: components["parameters"]["organizationId"];
                connectionId: components["parameters"]["connectionId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Connection"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    updateConnection: {
        parameters: {
            query?: never;
            header: {
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                organizationId: components["parameters"]["organizationId"];
                connectionId: components["parameters"]["connectionId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["UpdateConnection"];
            };
        };
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Connection"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    probeConnection: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                organizationId: components["parameters"]["organizationId"];
                connectionId: components["parameters"]["connectionId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Connection"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listConnectionGrants: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
            };
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["GrantPage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    grantConnection: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["GrantInput"];
            };
        };
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Grant"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readConnectionGrant: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                grantId: components["parameters"]["grantId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Grant"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    revokeConnectionGrant: {
        parameters: {
            query?: never;
            header: {
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                grantId: components["parameters"]["grantId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 撤銷或移除已生效 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Receipt"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listSecrets: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
            };
            header?: never;
            path: {
                organizationId: components["parameters"]["organizationId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["SecretPage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    createSecret: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
            };
            path: {
                organizationId: components["parameters"]["organizationId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["SecretInput"];
            };
        };
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Secret"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readSecret: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                organizationId: components["parameters"]["organizationId"];
                secretId: components["parameters"]["secretId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Secret"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    rotateSecret: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                organizationId: components["parameters"]["organizationId"];
                secretId: components["parameters"]["secretId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["SecretInput"];
            };
        };
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Secret"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readMasterKey: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["MasterKey"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    rotateMasterKey: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path?: never;
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["RotateMasterKey"];
            };
        };
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["MasterKey"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    createTemplate: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["TemplateInput"];
            };
        };
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Template"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    registerAgentProvider: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["AgentProviderInput"];
            };
        };
        responses: {
            /** @description 成功，版本由 ETag 提供 */
            200: {
                headers: {
                    ETag: string;
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AgentResource"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    setAgentBinding: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                providerId: components["parameters"]["providerId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["AgentBindingInput"];
            };
        };
        responses: {
            /** @description 成功，版本由 ETag 提供 */
            200: {
                headers: {
                    ETag: string;
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AgentBinding"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    syncAgentCatalog: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                providerId: components["parameters"]["providerId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["AgentRevision"];
            };
        };
        responses: {
            /** @description 成功，版本由 ETag 提供 */
            200: {
                headers: {
                    ETag: string;
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AgentSync"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readAgentProvider: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                providerId: components["parameters"]["providerId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功，版本由 ETag 提供 */
            200: {
                headers: {
                    ETag: string;
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AgentProvider"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listAgentCatalog: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
            };
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                providerId: components["parameters"]["providerId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功，版本由 ETag 提供 */
            200: {
                headers: {
                    ETag: string;
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AgentTargetPage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readAgentRules: {
        parameters: {
            query: {
                role: "pm" | "rd" | "reviewer" | "qa";
                phase: string;
                state: "draft" | "active";
            };
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功，版本由 ETag 提供 */
            200: {
                headers: {
                    ETag: string;
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AgentRuleView"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    saveAgentRules: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["AgentRules"];
            };
        };
        responses: {
            /** @description 成功，版本由 ETag 提供 */
            200: {
                headers: {
                    ETag: string;
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AgentRevision"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    activateAgentRules: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["AgentActivation"];
            };
        };
        responses: {
            /** @description 成功，版本由 ETag 提供 */
            200: {
                headers: {
                    ETag: string;
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AgentRevision"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listTicketAgents: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                ticketId: components["parameters"]["ticketId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功，版本由 ETag 提供 */
            200: {
                headers: {
                    ETag: string;
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AgentChoicePage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    selectTicketAgent: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                ticketId: components["parameters"]["ticketId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["AgentChoice"];
            };
        };
        responses: {
            /** @description 成功，版本由 ETag 提供 */
            200: {
                headers: {
                    ETag: string;
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AgentDecision"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    startAgentTrial: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["AgentTrial"];
            };
        };
        responses: {
            /** @description 成功，版本由 ETag 提供 */
            200: {
                headers: {
                    ETag: string;
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AgentDecision"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listAgentEvents: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
            };
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                taskId: components["parameters"]["taskId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功，版本由 ETag 提供 */
            200: {
                headers: {
                    ETag: string;
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AgentEventPage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listAgentUsage: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
            };
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功，版本由 ETag 提供 */
            200: {
                headers: {
                    ETag: string;
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AgentMeterPage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listAgentAudit: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
            };
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功，版本由 ETag 提供 */
            200: {
                headers: {
                    ETag: string;
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AgentAuditEntryPage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readResolution: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: string;
                ticketId: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 工程師依原單授權取得的投影 */
            200: {
                headers: {
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uuid */
                        ticketId: string;
                        cases: {
                            /** Format: uuid */
                            caseId: string;
                            ticketIds: string[];
                        }[];
                        checks: {
                            /** Format: uuid */
                            planId: string;
                            /** Format: uuid */
                            environmentId: string;
                            /** @enum {unknown} */
                            state: "blocked" | "deployed" | "verifying" | "failed" | "inconclusive" | "passed";
                            deploymentDigest?: string;
                            evidenceDigest?: string;
                        }[];
                    };
                };
            };
            /** @description 400 格式、401 未登入、403 無權、404 不可見、409 冪等或狀態衝突、412 過期、422 規則不合法、428 缺條件、429 節流、503 暫不可用 */
            default: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** @enum {unknown} */
                        code: "invalid_request" | "unauthorized" | "forbidden" | "not_found" | "conflict" | "idempotency_conflict" | "stale_version" | "invalid_input" | "endpoint_denied" | "invalid_scope" | "precondition_required" | "rate_limited" | "unavailable";
                        message: string;
                        requestId: string;
                    };
                };
            };
        };
    };
    changeCaseLink: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": string;
                "If-Match": string;
            };
            path: {
                workspaceId: string;
                ticketId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": {
                    /** @constant */
                    action: "create";
                    title: string;
                } | {
                    /** @enum {unknown} */
                    action: "confirm" | "release";
                    /** Format: uuid */
                    caseId: string;
                };
            };
        };
        responses: {
            /** @description 持久受理，resourceId 指原單 */
            202: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uuid */
                        operationId: string;
                        /** Format: uuid */
                        resourceId: string;
                        /** @enum {unknown} */
                        state: "accepted" | "recorded" | "reconciling";
                    };
                };
            };
            /** @description 400 格式、401 未登入、403 無權、404 不可見、409 冪等或狀態衝突、412 過期、422 規則不合法、428 缺條件、429 節流、503 暫不可用 */
            default: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** @enum {unknown} */
                        code: "invalid_request" | "unauthorized" | "forbidden" | "not_found" | "conflict" | "idempotency_conflict" | "stale_version" | "invalid_input" | "endpoint_denied" | "invalid_scope" | "precondition_required" | "rate_limited" | "unavailable";
                        message: string;
                        requestId: string;
                    };
                };
            };
        };
    };
    verifyDeployment: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": string;
                "If-Match": string;
            };
            path: {
                workspaceId: string;
                ticketId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": {
                    /** Format: uuid */
                    planId: string;
                    /** Format: uuid */
                    environmentId: string;
                    /** @enum {unknown} */
                    mode: "inspect" | "whippet" | "manual";
                    manual?: {
                        deploymentDigest: string;
                        /** Format: date-time */
                        executedAt: string;
                        coverage: string[];
                        /** Format: uuid */
                        proofId: string;
                        /** @enum {unknown} */
                        result: "passed" | "failed" | "inconclusive";
                    };
                };
            };
        };
        responses: {
            /** @description 持久受理，resourceId 指原單 */
            202: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uuid */
                        operationId: string;
                        /** Format: uuid */
                        resourceId: string;
                        /** @enum {unknown} */
                        state: "accepted" | "recorded" | "reconciling";
                    };
                };
            };
            /** @description 400 格式、401 未登入、403 無權、404 不可見、409 冪等或狀態衝突、412 過期、422 規則不合法、428 缺條件、429 節流、503 暫不可用 */
            default: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** @enum {unknown} */
                        code: "invalid_request" | "unauthorized" | "forbidden" | "not_found" | "conflict" | "idempotency_conflict" | "stale_version" | "invalid_input" | "endpoint_denied" | "invalid_scope" | "precondition_required" | "rate_limited" | "unavailable";
                        message: string;
                        requestId: string;
                    };
                };
            };
        };
    };
    inviteAcceptance: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": string;
                "If-Match": string;
            };
            path: {
                workspaceId: string;
                ticketId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": {
                    /** Format: uuid */
                    planId: string;
                    /** Format: uuid */
                    environmentId: string;
                    evidenceDigest: string;
                    summary: string;
                    version: string;
                    steps: string[];
                };
            };
        };
        responses: {
            /** @description 持久受理，resourceId 指原單 */
            202: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uuid */
                        operationId: string;
                        /** Format: uuid */
                        resourceId: string;
                        /** @enum {unknown} */
                        state: "accepted" | "recorded" | "reconciling";
                    };
                };
            };
            /** @description 400 格式、401 未登入、403 無權、404 不可見、409 冪等或狀態衝突、412 過期、422 規則不合法、428 缺條件、429 節流、503 暫不可用 */
            default: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** @enum {unknown} */
                        code: "invalid_request" | "unauthorized" | "forbidden" | "not_found" | "conflict" | "idempotency_conflict" | "stale_version" | "invalid_input" | "endpoint_denied" | "invalid_scope" | "precondition_required" | "rate_limited" | "unavailable";
                        message: string;
                        requestId: string;
                    };
                };
            };
        };
    };
}

export type CreateTicket = operations['createTicket']['requestBody']['content']['application/json']
export const createTicketExample = {
  "summary": "儲存失敗",
  "description": "送出後一直轉圈",
  "issueType": "bug"
} satisfies CreateTicket

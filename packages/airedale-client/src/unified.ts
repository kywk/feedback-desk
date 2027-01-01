// Generated from contracts/unified/openapi.yaml. Do not edit.
// SHA-256: f39d80526640517675de6dba20419a08e091389693b8bc9c0494133b06fdf801
export interface paths {
    "/api/v1/workspaces/{workspaceId}/tickets": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 逐單驗工作區與來源後才篩選分頁。條件取交集，status 為標準化狀態，依 updatedAt 降冪及 ticketId 排序，游標綁定身分、工作區及條件
         * @description 每張原單只列一次。僅提單權限用 PublicTicket，限單憑證不得列舉。每頁重驗目前主體的工作區與原單讀權，只對可見資料套用所有條件的交集，再排序、分頁及產生 nextCursor。
         *     布林條件省略時不限，true 選符合者，false 選可見集合內不符合者。游標區分省略與 false。
         */
        get: operations["listTickets"];
        put?: never;
        /**
         * 建立原單或接入外部原單
         * @description 正式新單鎖定工作區已發布版並依入口建立首卡，純人工不派 AI。內建單由本人建立，無 AI 仍受理。外部 connectionId 為工作區綁定，須逐單重讀核對 externalId、sourceRevision 與來源授權。失敗不得另建。重送按工作區、主體、操作及目標查原收據，內容或版本衝突回 409。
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
         * @description 限本人單或有來源與工作區授權的成員，只回授權投影。原文與已發布分析分離。僅提單權限或限單憑證使用 PublicTicket。內部詳情依權限彙整工作項目與交付進度。ETag 綁定當前投影、驗收輪次及交付版本，不能用於單卡寫入。
         */
        get: operations["readTicket"];
        put?: never;
        post?: never;
        /** 管理員軟刪並保留同步標記 */
        delete: operations["deleteTicket"];
        options?: never;
        head?: never;
        /** 本人或獲授權團隊更新原單，保留最初原文 */
        patch: operations["updateTicket"];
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
         * @description 依來源授權回覆，公開留言禁止私人附件。內部留言無私密通道只留工作台。有效補件使用 supplementTicket。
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
        /** 原單驗收紀錄 */
        get: operations["listAcceptances"];
        put?: never;
        /**
         * 來源授權驗收、異議重開或報案人要求人工協助
         * @description 限來源授權的報案人或驗收人。help 限報案人。resolved 須對應最新已驗證交付，正式結案另依來源。unresolved 沿用原單，可指定本輪公開成果局部退回。help 立即提升整單控制版本，封鎖所有卡片舊寫入、派工及自動回覆後要求停止。
         */
        post: operations["acceptTicket"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/assist": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 真人開發人員接手後依本機規則取得內部分析或草稿，不外送或發布 */
        post: operations["assistTicket"];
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
         * 指派不解鎖。接手先阻寫再取消。交回與重試須停止、回收、對帳及重驗。方案決策限真人 Reviewer。
         * @description 開發人員指派不停止 AI。接手、取消或關單立即封鎖舊寫入，任務確認停止前維持 stopping。交回須重驗來源、輸入與政策。close、reopen 限內建單，重開新輪。reconcile 只對帳。核准或退回限人員審查者，重驗方案、政策、輸入及各庫基底。 reconcile 重讀原單，單一外送結果改用 reconcileOperation。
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
         * 先提升控制版本並阻寫，發出取消不等於已停止。
         * @description 限有權開發人員。回 202 只表示取消意圖已落盤，先封鎖再取消，以 readTask 查證停止及回收。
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
        /** 僅限工作區成員，缺 AI 仍可人工處理 */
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
        /**
         * 查目前身分
         * @description 接受真人工作階段或有效且限定工作區的 service、api、cli Bearer。管理權不授予核准或原單存取權。
         */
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
        /**
         * 查目前登入身分與工作階段版本
         * @description 限真人工作階段。切換工作區與登出使用此回應的強 ETag。
         */
        get: operations["readSession"];
        put?: never;
        post?: never;
        /**
         * 撤銷目前工作階段
         * @description 限真人工作階段，使用 readSession 的強 ETag。
         */
        delete: operations["logout"];
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/session/workspace": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 切換目前工作階段的工作區
         * @description 限真人工作階段。If-Match 使用 readSession 的強 ETag。重驗目標組織與工作區權限後，原子撤銷舊憑證並簽發新憑證，沿用原到期時間。舊憑證重送回 401，不重發明文。
         */
        post: operations["switchWorkspace"];
        delete?: never;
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
    "/api/v1/organizations/{organizationId}/access-matrix": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 依人員分頁查組織直接角色
         * @description 限有效人員工作階段，重驗路徑組織的 organization_admin。拒絕服務身分、未知及重複參數。
         *     按 userId 升冪。search 比對顯示名稱或完整 userId，與 groupId 取交集。workspaceIds 省略只查人員，指定時依序逐人逐區回一格。視窗外未載入，禁止補 none。必要查詢失敗整頁拒絕。
         */
        get: operations["readAccessMatrix"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/organizations/{organizationId}/groups": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 搜尋組織群組
         * @description 限有效人員工作階段，重驗路徑組織的 organization_admin。拒絕服務身分、未知及重複參數。
         *     search 比對名稱，按 groupId 升冪。游標綁目前操作者、授權、組織、篩選及頁量。
         */
        get: operations["listOrganizationGroups"];
        put?: never;
        /**
         * 建立組織群組
         * @description 限有效人員工作階段，重驗路徑組織的 organization_admin。拒絕服務身分、未知及重複參數。
         *     只分類同組織有效人員，無授權效果。組織內名稱去頭尾空白後不分大小寫唯一。原鍵綁 groups 集合，成功 target 為新 groupId。
         */
        post: operations["createOrganizationGroup"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/organizations/{organizationId}/groups/{groupId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 讀取群組名稱與完整名冊
         * @description 限有效人員工作階段，重驗路徑組織的 organization_admin。拒絕服務身分、未知及重複參數。
         *     回傳 userId 集合供預覽差異。強版本涵蓋名稱與成員修訂。
         */
        get: operations["readOrganizationGroup"];
        /**
         * 整份替換群組名稱與名冊
         * @description 限有效人員工作階段，重驗路徑組織的 organization_admin。拒絕服務身分、未知及重複參數。
         *     以單筆強版本替換。名稱與成員限制同建立。清空名冊不刪群組，不變更直接角色。
         */
        put: operations["replaceOrganizationGroup"];
        post?: never;
        /**
         * 刪除組織群組
         * @description 限有效人員工作階段，重驗路徑組織的 organization_admin。拒絕服務身分、未知及重複參數。
         *     以單筆強版本刪除群組及名冊關聯，不變更成員資格與直接角色。
         */
        delete: operations["deleteOrganizationGroup"];
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/organizations/{organizationId}/group-receipt-lookup": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 唯讀查核本人群組異動
         * @description 限有效人員工作階段，重驗路徑組織的 organization_admin。拒絕服務身分、未知及重複參數。
         *     只查本人本組織已提交收據，原鍵僅入本文。建立以 groups 查，回新 groupId，其餘以原 groupId 查，刪除後仍可對帳。查無或不可揭露回 404，不自動重送。
         */
        post: operations["lookupOrganizationGroupReceipt"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/organizations/{organizationId}/membership-receipt-lookup": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 唯讀查核本人執行的組織成員異動
         * @description 限有效人員工作階段，已選組織且具 organization_admin。重驗目前權限，拒絕服務身分及額外參數。
         *     target 為原路徑 userId。依本人、組織、原操作、目標及本文原鍵查已提交收據。禁止將鍵放 URL。
         *     查無或不可揭露回 404。失權或查無均不能推定未提交，不得自動重送。
         */
        post: operations["lookupOrganizationMembershipReceipt"];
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
    "/api/v1/workspaces/{workspaceId}/membership-receipt-lookup": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 唯讀查核本人執行的工作區成員異動
         * @description 限有效人員工作階段，選區一致且具 workspace_admin。重驗目前權限，拒絕服務身分及額外參數。
         *     target 為原路徑 userId。依本人、工作區、原操作、目標及本文原鍵查已提交收據。禁止將鍵放 URL。
         *     查無或不可揭露回 404。失權或查無均不能推定未提交，不得自動重送。
         */
        post: operations["lookupWorkspaceMembershipReceipt"];
        delete?: never;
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
    "/api/v1/organizations/{organizationId}/me/overview": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 讀取本人跨區待辦
         * @description 限有效人員工作階段及目前所選組織的 active 成員本人。拒絕服務身分、過期憑證及額外參數。
         *     同一快照逐區重驗有效成員、角色、來源與逐庫權限，先過濾再計數。必要查詢失敗整份失敗。不得改選區。
         *     每個工作區、工作項目、最新造訪一件。依 W2 優先度、waitingSince 升冪（未知最後）、workspaceId、workItemId 升冪。
         *     每頁重驗。游標綁本人、組織、授權修訂、條件與末排序鍵，竄改或不符拒絕並從首頁重讀。
         *     僅接受列出的單值參數。include=alerts 時逐區另驗 runAccess 人員 developer、節點綁定及實例可見性。
         *     無權區完全排除，無任何監控權或未選用時省略 alerts。異常獨立於待辦篩選、計數及分頁，游標綁 include。
         */
        get: operations["readOverview"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/organizations/{organizationId}/me/favorites": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 讀取本人有序收藏
         * @description 限有效人員工作階段及目前所選組織的 active 成員本人。拒絕服務身分、過期憑證及額外參數。
         *     只回同組織本人有效加入的工作區。強 ETag 綁本人、組織、成員版本與專屬收藏修訂，空集合亦有版本。
         */
        get: operations["readFavorites"];
        /**
         * 整份替換本人收藏
         * @description 限有效人員工作階段及目前所選組織的 active 成員本人。拒絕服務身分、過期憑證及額外參數。
         *     依 readFavorites 強版本寫入。按 UUID 去重保留首次順序，空陣列清空。鎖內重驗所有目標有效成員資格，任一不合法整份拒絕。
         *     重驗後按本人、組織、操作、目標及鍵查收據，同內容及版本回原收據，異內容或版本回 409。新鍵缺版本 428、過期 412。
         *     收藏修訂、稽核與收據同交易提交，不變更角色修訂。結果不明先讀現況再查收據，禁止盲目重送。
         */
        put: operations["replaceFavorites"];
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/organizations/{organizationId}/me/favorites/receipt-lookup": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 唯讀查核本人收藏收據
         * @description 限有效人員工作階段及目前所選組織的 active 成員本人。拒絕服務身分、過期憑證及額外參數。
         *     原鍵只放本文，禁止放 URL。依目前本人及組織重算索引，只回仍有權讀取的本人收據。查無回 404，失權或查無均不代表未提交。
         */
        post: operations["lookupFavoritesReceipt"];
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
        /**
         * 切換時重新驗權，回傳當前角色、政策及缺項
         * @description 選定工作區前即可查詢可見工作區，查詢不改變工作階段。
         */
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
    "/api/v1/workspaces/{workspaceId}/changes": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 限授權來源依序續讀，排除內部內容與草稿 */
        get: operations["readChanges"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/public/sessions": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 限已開放並指定預設產品的入口，依伺服器設定綁定工作區與產品，限流簽發單次報案及暫存上傳 Bearer */
        post: operations["startPublicReport"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/public/tickets": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 限短效報案階段，原子認領本人附件，限單憑證只發一次。依發布版流程入口建立首卡，純人工不派 AI。
         * @description 產品與工作區由入口固定，若提供 productId 必須一致。重送先重驗交易，僅首次回限單 Bearer。
         */
        post: operations["createPublicTicket"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/read-position": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /** 只推進本人已讀至已取得的活動時間 */
        put: operations["markRead"];
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/handoffs": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 限團隊查閱交接紀錄 */
        get: operations["listHandoffs"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/messages/{commentId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post?: never;
        /** 同編輯權限，交易內同步封鎖附件 */
        delete: operations["withdrawMessage"];
        options?: never;
        head?: never;
        /** 團隊管理團隊留言，客戶限本人 */
        patch: operations["editMessage"];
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
        /** 限本人暫存，回傳短效上傳授權與初始 ETag */
        post: operations["startUpload"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/attachments/{attachmentId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 上傳者查詢處理狀態與版本 */
        get: operations["readUpload"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/attachments/{attachmentId}/content": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /** 上傳者出示限次授權並傳送原始位元組，回傳新版 ETag */
        put: operations["uploadContent"];
        post?: never;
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
        /** 核對大小、類型與 SHA-256，僅 available 可認領 */
        post: operations["completeUpload"];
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
        /** 逐次驗權，排除收回附件及未獲授權的草稿 */
        get: operations["listAttachments"];
        put?: never;
        post?: never;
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
        /** 每次核對原單、父留言或草稿可見性，失效回 404 */
        get: operations["downloadAttachment"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/drafts": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 團隊審閱待發布草稿 */
        get: operations["listDrafts"];
        put?: never;
        /** 團隊建立私有草稿，附件一併隔離 */
        post: operations["createDraft"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/drafts/{draftId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /** 團隊編輯未發布草稿與附件 */
        put: operations["updateDraft"];
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/drafts/{draftId}/actions": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 團隊限一次發布成公開留言或捨棄並封鎖附件 */
        post: operations["actOnDraft"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/inspection/tickets": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 限 inspection:read，逐單驗權並稽核，不含本文 */
        get: operations["inspectTickets"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/inspection/tickets/{ticketId}/actions": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 限 inspection:reply 管理留言或 inspection:confirm 請求確認，使用巡檢列 etag 並稽核 */
        post: operations["inspectTicketAction"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/mcp": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 僅 Airedale mcp 範圍，工具另驗對應操作權，留言固定公開，文字結果為對應 API JSON，讀單附 etag */
        post: operations["reportMcp"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/webhooks/jira/{connectionId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 收取原生通知，先驗證原始內容 */
        post: operations["receivejira"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/webhooks/gitlab/{connectionId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 收取原生通知，先驗證原始內容 */
        post: operations["receivegitlab"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/connections/{connectionId}/deliveries": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 內網按連線取得最早一批尚未確認的通知 */
        get: operations["pullDeliveries"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/connections/{connectionId}/deliveries/{deliveryId}/ack": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 驗證內網服務身分，持久化後逐件確認 */
        post: operations["ackDelivery"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/connections/{connectionId}/deliveries/{deliveryId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 限本綁定維運者，讀取狀態與強版本，不發租約 */
        get: operations["readDelivery"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/connections/{connectionId}/deliveries/{deliveryId}/quarantine": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 隔離未確認且無有效租約的通知 */
        post: operations["quarantineDelivery"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/connections/{connectionId}/deliveries/{deliveryId}/replay": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 重播未到期隔離件，保留事件識別 */
        post: operations["replayDelivery"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/agents": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 查詢工作區角色與實例 */
        get: operations["listAgentRegistry"];
        put?: never;
        /** 定義角色與指令版本 */
        post: operations["defineAgent"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/agents/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 查詢角色設定 */
        get: operations["readAgentDefinition"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/agents/{id}/pairings": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 首次簽發短效配對碼 */
        post: operations["issueAgentPairing"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/agent-pairings/exchange": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 一次交換實例憑證 */
        post: operations["exchangeAgentPairing"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/agent-instances/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 查詢執行實例 */
        get: operations["readAgentInstance"];
        put?: never;
        post?: never;
        /**
         * 撤銷實例並阻擋在途寫入
         * @description 封鎖憑證並對未結束任務記錄取消意圖，後續由工作程序對帳。
         */
        delete: operations["revokeAgentInstance"];
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/analysis": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 讀取目前輸入的分析、能力缺口與審查歷史 */
        get: operations["readAnalysis"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/analysis-policy": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 查詢工作區初判及修復政策，缺能力時顯示人工退路 */
        get: operations["readAnalysisPolicy"];
        /** 發布新版或停用分析 */
        put: operations["replaceAnalysisPolicy"];
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/repositories": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 列出工作區程式庫與有效規則 */
        get: operations["listRepositories"];
        put?: never;
        /** 登記已核准的來源與首版規則 */
        post: operations["createRepository"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/repositories/{repositoryId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 讀取單庫設定 */
        get: operations["readRepository"];
        /** 更新設定與規則，全部拒絕即停用 */
        put: operations["replaceRepository"];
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
            path?: never;
            cookie?: never;
        };
        /** 依原單權限查驗證及案例 */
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
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 逐單重驗後關聯或解除案例 */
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
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 核對部署版本與驗證證據 */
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
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 邀請報案人驗收 */
        post: operations["inviteAcceptance"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/supplements": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 有效補件提升輸入版本，阻擋舊結果及核准 */
        post: operations["supplementTicket"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/operations/{operationId}/reconcile": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 只查核送出、停止與回收證據，不重派 */
        post: operations["reconcileOperation"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/subscriptions": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 僅允許核准且已驗證端點 */
        post: operations["createSubscription"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/subscriptions/{subscriptionId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 查詢本人訂閱 */
        get: operations["readSubscription"];
        put?: never;
        post?: never;
        /** 撤權立即停送 */
        delete: operations["revokeSubscription"];
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/subscriptions/{subscriptionId}/notifications": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 查詢隔離通知及版本 */
        get: operations["listNotifications"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/subscriptions/{subscriptionId}/notifications/{eventId}/replay": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 使用通知清單版本，重驗後沿用事件 ID */
        post: operations["replayNotification"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/knowledge": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 只取仍有權的已確認版本 */
        get: operations["searchKnowledge"];
        put?: never;
        /** 登記候選來源 */
        post: operations["proposeKnowledge"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/knowledge/{knowledgeId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 候選限審閱者 */
        get: operations["readKnowledge"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/knowledge/{knowledgeId}/reviews": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 重驗出處及版本 */
        post: operations["reviewKnowledge"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/cases": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 逐單重驗，關聯不授權 */
        get: operations["listCases"];
        put?: never;
        /** 同區可見原單人工確認 */
        post: operations["createCase"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/decisions": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 只顯示授權待辦
         * @description S4 每區各自查詢，游標綁身分、篩選與排序。跨區合併仍須逐區重驗。
         */
        get: operations["listDecisions"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tasks": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 任務狀態獨立於工單進度 */
        get: operations["listTasks"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/reports": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 確認與逾期分列，缺值回 null */
        get: operations["readReport"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/audit": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 僅去敏事件 */
        get: operations["readAudit"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/budget": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 工作區額度，依操作收據去重 */
        get: operations["readBudget"];
        /** 工作區額度，依操作收據去重 */
        put: operations["replaceBudget"];
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/retention": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 保留政策與清理。使用 readRetention 取得版本，執行前重驗保留清單 */
        get: operations["readRetention"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/retention/policy": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /** 保留政策與清理。使用 readRetention 取得版本，執行前重驗保留清單 */
        put: operations["setRetention"];
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/retention/organization-policy": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /** 保留政策與清理。使用 readRetention 取得版本，執行前重驗保留清單 */
        put: operations["setOrganizationRetention"];
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/retention/hold": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /** 保留政策與清理。使用 readRetention 取得版本，執行前重驗保留清單 */
        put: operations["holdResource"];
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/retention/preview": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 保留政策與清理。使用 readRetention 取得版本，執行前重驗保留清單 */
        post: operations["previewCleanup"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/retention/execute": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 保留政策與清理。使用 readRetention 取得版本，執行前重驗保留清單 */
        post: operations["executeCleanup"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/agents/claims": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 領件 MCP 與 Bridge 限配對實例，工具逐次核對嘗試及租約。配對走 exchangeAgentPairing。 */
        post: operations["claimMcp"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/agents/cleanup": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 僅登記待查證的停止與回收參照，不提供讀取權或直接重派 */
        post: operations["reportCleanup"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/ops/v1/routes/{routeId}/retention": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** Receiver 限獲授路由維運者，使用該路由保留政策版本 */
        get: operations["readRetentionForReceiver"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/ops/v1/routes/{routeId}/retention/policy": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /** Receiver 限獲授路由維運者，使用該路由保留政策版本 */
        put: operations["setRetentionForReceiver"];
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/ops/v1/routes/{routeId}/retention/hold": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /** Receiver 限獲授路由維運者，使用該路由保留政策版本 */
        put: operations["holdResourceForReceiver"];
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/ops/v1/routes/{routeId}/retention/preview": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** Receiver 限獲授路由維運者，使用該路由保留政策版本 */
        post: operations["previewCleanupForReceiver"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/ops/v1/routes/{routeId}/retention/execute": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** Receiver 限獲授路由維運者，使用該路由保留政策版本 */
        post: operations["executeCleanupForReceiver"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/workflow/draft": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 讀取工作區草稿與生效版本
         * @description 初始空草稿亦有強 ETag。指定 compareVersionId 時另回傳同區歷史快照與相對草稿的差異。
         */
        get: operations["readWorkflowDraft"];
        /**
         * 儲存正規化草稿
         * @description 圖形與 YAML 共用定義。遞增草稿修訂並使舊驗證失效，回傳新草稿 ETag。
         */
        put: operations["saveWorkflowDraft"];
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/workflow/validation": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 驗證指定草稿
         * @description 核對入口、可達性、合法終點、有界退修、優先序、條件、技能與規範資格、人工替代與例外出口。純人工不要求 Agent。失敗只回診斷與收據，不發驗證識別。
         */
        post: operations["validateWorkflowDraft"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/workflow/versions": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 發布已驗證的同版草稿
         * @description 核對驗證識別、草稿修訂與內容，重驗資格。建立不可變快照並原子切換唯一生效指標，僅新單採用。
         */
        post: operations["publishWorkflowVersion"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/workflow-preview": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 預覽工單移轉影響
         * @description 管理員另須原單操作權。預覽綁主體、原單、來源及目標流程、所有受影響造訪和版本，不更動工作項目。
         */
        post: operations["previewWorkflowTransfer"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/workflow-transfer": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 套用工單移轉預覽
         * @description 管理員另須原單操作權。核對預覽識別、版本、期限與完整影響範圍，過期回 412。未映射或未完成停止對帳回 409。原子更新綁定、失效相關成果及核准並建立新造訪。
         */
        post: operations["transferTicketWorkflow"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/board": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 讀取授權看板
         * @description 每次先驗有效人員、組織、工作區、來源、逐庫可見性及最新造訪，再與 search（代號、標題、處理者）取交集、計數。
         *     mine 仍指 allowedActions 非空，exception 為失敗或警告。requires_me 只取本人現在有責任的卡，不依操作清單推算。
         *     include=responsibility 才附本人責任，與 filter 獨立。無責任省略。每區每工作項目目前造訪一件，處理後重算。
         *     include=health 可與 responsibility 合用。限 runAccess 人員 developer，逐版重驗節點綁定及實例可見性。
         *     未選用、人工欄或無權時省略 health。選用且有權時 exception 另聯集相符版本、節點離線或部分離線的未完成卡，仍套搜尋。
         *     健康與負載取篩選前授權全量，零卡仍回。不得探測外部服務、呼叫模型、改卡或重派。
         *     保留流程欄序及空欄，同節點同處理者類型可共欄，舊欄保留至清空，控制節點不占欄。
         *     requires_me 欄內及平鋪依 P0/critical、P1/high、P2/normal（含其他）、P3/low，
         *     再按 waitingSince 由早到晚（未知最後）、workspaceId、workItemId 升冪。其餘篩選維持原序。
         */
        get: operations["readBoard"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/decisions/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 重驗可見性並讀取單筆決策與停止證據
         * @description 強 ETag 涵蓋決策、票況、相依版本及停止查核。只回傳獲授權內容。
         */
        get: operations["readDecision"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/work-items/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 讀取工作項目與造訪
         * @description 重驗原單與相依資源後裁切內容及動作。ETag 綁本卡及工單控制與輸入，不因無關卡異動失效。
         */
        get: operations["readWorkItem"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/work-items": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 建立工作項目與首次造訪
         * @description 須具原單操作權。沿用工單固定版本與合法入口，核對同單前置項目並拒絕循環。同單同階段可有多卡。
         */
        post: operations["createWorkItem"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/work-items/{id}/transitions": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 移轉工作項目
         * @description 須具原單及卡片操作權。重驗雙層版本、造訪、合法目標、相依、成果及核准，跳關另驗權限並留痕。不得跳過必要人工核准。在途先停止對帳，非法移轉回 409。退回另建造訪。
         */
        post: operations["transitionWorkItem"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/work-items/{id}/actions": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 單卡求助、指派、回答、提交成果、接手、查核及交回
         * @description 預設只控制本卡並阻擋受影響的相依項目。重驗原單、造訪、雙層版本與 allowedActions 或 decisionActions。停止未確認只准 reconcile。提交成果不代表移轉、公開或驗收。處理待辦須帶 decision，單純回答原卡可省。resume 只重啟主動暫停，接手須明確 return_ai。
         */
        post: operations["actOnWorkItem"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/decisions/{id}/votes": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 依當輪決策版本投票
         * @description 逐票驗真人、角色、授權、版本、順序、獨立性及證據。不同鍵重複投票或順序不符回 409，禁止自批回 403，失效版本回 412。逾時不得自動計票。
         */
        post: operations["voteDecision"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/agent-resources": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 讀取角色、綁定、實例及流程階段缺口 */
        get: operations["readAgentResources"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/agent-resources/preview": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 逐項驗權並預覽變更，不授予執行權 */
        post: operations["previewAgentChange"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/agent-resources/apply": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 核對同一人、內容、範圍及版本後套用預覽 */
        post: operations["applyAgentChange"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/skills": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 列出授權技能各版、審查與使用情形 */
        get: operations["listSkills"];
        put?: never;
        /** 建立不可變且待審的技能版本 */
        post: operations["createSkillVersion"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/agent-resources/trials": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 以合成範例檢驗階段綁定，禁止正式工具與外送 */
        post: operations["trialAgentBinding"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/work-items/{id}/claim": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 重驗原單、造訪與可見實例後讀取合成領件狀態 */
        get: operations["readAgentClaim"];
        put?: never;
        /** 合成待辦唯一認領，原子建立嘗試與容量預留，競爭失敗回 409 */
        post: operations["claimWorkItem"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/work-items/{id}/claim/acceptance": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 只接受原嘗試的可信合成受理回報，結果不明保留預留並封鎖重派 */
        post: operations["confirmAgentAcceptance"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/runs": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 依授權列出合成執行、健康、排隊、心跳、進展及用量 */
        get: operations["listRuns"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/runs/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 重驗同一造訪，讀取期限、時間軸、停止證據與決策定位 */
        get: operations["readRun"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/runs/{id}/events": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 核對原預留及租約，依序記錄合成執行事件或查證證據 */
        post: operations["reportRunEvent"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/runs/{id}/actions": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 逐次驗權，待查只准對帳，可信回收後才可申請重派 */
        post: operations["controlRun"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/rules": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 依層級與來源列出可讀版本、審查及節點預算 */
        get: operations["readRules"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/rules/preview": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 按節點及實例預覽合成、衝突與影響 */
        post: operations["previewRuleChange"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/rules/apply": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 確認未過期預覽，建立、審核、撤銷規範或調整預算 */
        post: operations["applyRuleChange"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/memory": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 按來源重驗正式記憶、版本與審查佇列 */
        get: operations["readMemory"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/memory/proposals": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 附原單、執行與證據提出變更或疑義 */
        post: operations["proposeMemory"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/memory/reviews": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 人工比對提案版本、目標及影響後裁決 */
        post: operations["reviewMemory"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/markdown": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 列出獲准匯出的有效規範、正式記憶與交接版本 */
        get: operations["listMarkdownSources"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/markdown/export": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 重新驗權後產生單一版本的本機 Markdown */
        post: operations["exportMarkdown"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/runs/{id}/context": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 逐版重驗輸入、引用及預算 */
        get: operations["readRunContext"];
        put?: never;
        /** 補充後建立新評估，保留原清單且不自動重派 */
        post: operations["supplementRunContext"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/runs/{id}/handoff": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 重驗交接、執行版本與停止回收證據 */
        get: operations["readRunHandoff"];
        put?: never;
        /** 保存交接或依最近可信證據重建，不授予執行權 */
        post: operations["recordRunHandoff"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/deliveries": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 核對全單各庫、環境門檻與缺證 */
        get: operations["readDeliveries"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/deliveries/plans": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 宣告逐項逐庫範圍、相依順序與必要環境 */
        post: operations["planDelivery"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/deliveries/actions": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 逐庫申請隔離作業、查回或安全清理 */
        post: operations["actOnDelivery"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/deliveries/decisions": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 真人核對版本與證據後裁決指定關卡 */
        post: operations["decideDelivery"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/deliveries/evidence": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 受信任本機轉接器查證原操作並回報合成收據 */
        post: operations["reportDeliveryEvidence"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/notification-preferences": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 讀取工作區預設、本人訂閱與生效設定 */
        get: operations["readNotificationPreferences"];
        /** 替換工作區預設或本人訂閱，不啟用正式外送 */
        put: operations["setNotificationPreferences"];
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/inbox": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 依目前授權查詢本人站內通知與合併來源 */
        get: operations["listInbox"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/client-capabilities": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 登入前查詢協定與可用能力
         * @description 不得揭露租戶或人員。404 視為舊站，不推測能力、不送密碼。主版不合、低於最低版本或未知必要列舉停止相關寫入，不降版或代理舊路徑。
         */
        get: operations["readClientCapabilities"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/oauth/authorize": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 啟動外部瀏覽器授權
         * @description desktopGrant.v1。核對已登記客戶端與完整回呼，非法目的地留站報錯。建立最長五分鐘的單次瀏覽器交易，僅導向同源互動頁，拒絕自動同意。OIDC 另用獨立 state、nonce、回呼及 PKCE。
         */
        get: operations["authorizeDesktop"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/oauth/token": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 以單次授權碼換證
         * @description 公開客戶端無共用密鑰。建立會話免 If-Match，鍵綁交易。原子核銷代碼，核對期限、client_id、完全相同的 redirect_uri 和 S256 verifier。無效、過期、重播一律 400 invalid_grant。同鍵異體拒絕，結果不明重新登入，禁止重發或記錄憑證。
         */
        post: operations["exchangeDesktopCode"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/auth/desktop/grants/{transactionId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 讀取本人授權交易
         * @description 同源真人登入與啟始瀏覽器 cookie 必須相符，交易 ID 不授權。過期或已使用拒絕。
         */
        get: operations["readDesktopGrant"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/auth/desktop/grants": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 明示允許或拒絕桌面連線
         * @description 重驗同源、防 CSRF、啟始瀏覽器、真人與交易。單次決定，拒絕時不得發碼。已消耗交易重送回 409，不重發導向或權杖。
         */
        post: operations["decideDesktopGrant"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/auth/devices": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 列出本人裝置會話
         * @description 分頁限有效真人本人，不回任何登入材料。撤銷取單筆 etag，不使用整頁版本。
         */
        get: operations["listDevices"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/auth/devices/{deviceSessionId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post?: never;
        /**
         * 撤銷單一裝置會話鏈
         * @description 核對本人及政策要求的近期認證，隱藏其他人的裝置。以該筆 etag 撤銷整條換證鏈，關閉串流並記錄收據，不影響其他裝置。
         */
        delete: operations["revokeDevice"];
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/auth/local": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 本機人員登入
         * @description 限同源瀏覽器，核對來源與 CSRF。建立交易或會話免 If-Match，鍵綁登入交易，不重發一次性資料，回應遺失重新登入。OIDC 核對交易 cookie、回呼、state、nonce、PKCE 和發行者。
         */
        post: operations["loginLocalV2"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/auth/oidc/start": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 建立短效登入交易，綁定瀏覽器、state、nonce 與 PKCE
         * @description 限同源瀏覽器，核對來源與 CSRF。建立交易或會話免 If-Match，鍵綁登入交易，不重發一次性資料，回應遺失重新登入。OIDC 核對交易 cookie、回呼、state、nonce、PKCE 和發行者。
         */
        post: operations["startOidcV2"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/auth/oidc/callback": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 單次驗證交易、簽發者、受眾與主體，不依名稱或信箱合併
         * @description 限同源瀏覽器，核對來源與 CSRF。建立交易或會話免 If-Match，鍵綁登入交易，不重發一次性資料，回應遺失重新登入。OIDC 核對交易 cookie、回呼、state、nonce、PKCE 和發行者。
         */
        post: operations["finishOidcV2"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/auth/session": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 查目前登入身分與工作階段版本
         * @description 限真人工作階段。切換工作區與登出使用此回應的強 ETag。
         */
        get: operations["readSessionV2"];
        put?: never;
        post?: never;
        /**
         * 撤銷目前工作階段
         * @description 限真人工作階段，使用 readSessionV2 的強 ETag。 立即清本機會話，離線時不得聲稱遠端已撤銷。 If-Match 取 readSessionV2 的強 ETag。
         */
        delete: operations["logoutV2"];
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/auth/session/workspace": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 切換目前工作階段的工作區
         * @description 限真人工作階段。If-Match 使用 readSessionV2 的強 ETag。重驗目標組織與工作區權限後，原子撤銷舊憑證並簽發新憑證，沿用原到期時間。舊憑證重送回 401，不重發明文。 關閉舊串流，舊權杖失效，結果不明重新登入，不重發憑證。 If-Match 取 readSessionV2 的強 ETag。
         */
        post: operations["switchWorkspaceV2"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/organizations": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 列出可見組織 */
        get: operations["listOrganizationsV2"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/organizations/{organizationId}/workspaces": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 列出可進入的工作區 */
        get: operations["listWorkspacesV2"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 切換時重新驗權，回傳當前角色、政策及缺項
         * @description 選定工作區前即可查詢可見工作區，查詢不改變工作階段。
         */
        get: operations["readWorkspaceV2"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/operation-receipt-lookup": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 依原意圖查本人收據
         * @description receiptLookup.v1。唯讀 POST，拒絕寫入標頭，原鍵只入本文。重驗原真人、區、操作及目標後才查，僅回可見識別與狀態，不建立收據。404 或未查明維持待查，不換鍵重送。
         */
        post: operations["lookupOperationReceipt"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/organizations/{organizationId}/me/overview": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 讀取本人跨區待辦
         * @description 限有效人員工作階段及目前所選組織的 active 成員本人。拒絕服務身分、過期憑證及額外參數。
         *     同一快照逐區重驗有效成員、角色、來源與逐庫權限，先過濾再計數。必要查詢失敗整份失敗。不得改選區。
         *     每個工作區、工作項目、最新造訪一件。依 W2 優先度、waitingSince 升冪（未知最後）、workspaceId、workItemId 升冪。
         *     每頁重驗。游標綁本人、組織、授權修訂、條件與末排序鍵，竄改或不符拒絕並從首頁重讀。
         *     僅接受列出的單值參數。include=alerts 時逐區另驗 runAccess 人員 developer、節點綁定及實例可見性。
         *     無權區完全排除，無任何監控權或未選用時省略 alerts。異常獨立於待辦篩選、計數及分頁，游標綁 include。
         */
        get: operations["readOverviewV2"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/board": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 讀取授權看板
         * @description 每次先驗有效人員、組織、工作區、來源、逐庫可見性及最新造訪，再與 search（代號、標題、處理者）取交集、計數。
         *     mine 仍指 allowedActions 非空，exception 為失敗或警告。requires_me 只取本人現在有責任的卡，不依操作清單推算。
         *     include=responsibility 才附本人責任，與 filter 獨立。無責任省略。每區每工作項目目前造訪一件，處理後重算。
         *     include=health 可與 responsibility 合用。限 runAccess 人員 developer，逐版重驗節點綁定及實例可見性。
         *     未選用、人工欄或無權時省略 health。選用且有權時 exception 另聯集相符版本、節點離線或部分離線的未完成卡，仍套搜尋。
         *     健康與負載取篩選前授權全量，零卡仍回。不得探測外部服務、呼叫模型、改卡或重派。
         *     保留流程欄序及空欄，同節點同處理者類型可共欄，舊欄保留至清空，控制節點不占欄。
         *     requires_me 欄內及平鋪依 P0/critical、P1/high、P2/normal（含其他）、P3/low，
         *     再按 waitingSince 由早到晚（未知最後）、workspaceId、workItemId 升冪。其餘篩選維持原序。 本人責任使用 filter=requires_me 及 include=responsibility，不可退回 mine。
         */
        get: operations["readBoardV2"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/inbox": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 依目前授權查詢本人站內通知與合併來源
         * @description 提醒不授予責任或動作。
         */
        get: operations["listInboxV2"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/decisions": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 只顯示授權待辦
         * @description S4 每區各自查詢，游標綁身分、篩選與排序。跨區合併仍須逐區重驗。
         */
        get: operations["listDecisionsV2"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/decisions/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 重驗可見性並讀取單筆決策與停止證據
         * @description 強 ETag 涵蓋決策、票況、相依版本及停止查核。只回傳獲授權內容。
         */
        get: operations["readDecisionV2"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/work-items/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 讀取工作項目與造訪
         * @description 重驗原單與相依資源後裁切內容及動作。ETag 綁本卡及工單控制與輸入，不因無關卡異動失效。
         */
        get: operations["readWorkItemV2"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/work-items/{id}/actions": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 單卡求助、指派、回答、提交成果、接手、查核及交回
         * @description 預設只控制本卡並阻擋受影響的相依項目。重驗原單、造訪、雙層版本與 allowedActions 或 decisionActions。停止未確認只准 reconcile。提交成果不代表移轉、公開或驗收。處理待辦須帶 decision，單純回答原卡可省。resume 只重啟主動暫停，接手須明確 return_ai。  有決策時每次只處理一個有效決策。includeThread 依 thread.v1 回同版串尾及游標。feedbackRefs 僅限 feedback.v1 明選，禁止靜默剔除。原子重驗同區、同卡、造訪、成果、修訂、定位、用途和可見性，拒絕重複、撤回、待定位或 context，任一不符整筆失敗。成功附凍結 feedbackSet，重播只回原收據及當下有權的投影。 If-Match 取 readWorkItemV2 的強 ETag。
         */
        post: operations["actOnWorkItemV2"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/decisions/{id}/votes": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 依當輪決策版本投票
         * @description 逐票驗真人、角色、授權、版本、順序、獨立性及證據。不同鍵重複投票或順序不符回 409，禁止自批回 403，失效版本回 412。逾時不得自動計票。  每次只處理一個有效決策。includeThread 依 thread.v1 回同版串尾及游標。feedbackRefs 僅限 feedback.v1 明選，禁止靜默剔除。原子重驗同區、同卡、造訪、成果、修訂、定位、用途和可見性，拒絕重複、撤回、待定位或 context，任一不符整筆失敗。成功附凍結 feedbackSet，重播只回原收據及當下有權的投影。 重驗近期認證，僅伺服器依提交順序計票。 If-Match 取 readDecisionV2 的強 ETag。
         */
        post: operations["voteDecisionV2"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/operations/{operationId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 按操作 ID 查收據。先驗原目標與操作人權限，失權或不可見回 404
         * @description 限原真人重驗目標，結果不明先讀本操作。 受理狀態只代表操作本身，執行去向另查 readOperationFollowUp。
         */
        get: operations["readOperationV2"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/operations/{operationId}/reconcile": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 只查核送出、停止與回收證據，不重派
         * @description 限原操作人有查證權且允許查核的操作，只查證不重派。 If-Match 取 readOperationV2 的強 ETag。
         */
        post: operations["reconcileOperationV2"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/tickets/{ticketId}/deliveries": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 核對全單各庫、環境門檻與缺證 */
        get: operations["readDeliveriesV2"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/tickets/{ticketId}/deliveries/decisions": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 真人核對版本與證據後裁決指定關卡
         * @description 另驗交付與逐庫證據，不接受討論串代投。 If-Match 取 readDeliveriesV2 的強 ETag。
         */
        post: operations["decideDeliveryV2"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/tickets/{ticketId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 讀取授權工單
         * @description 限本人單或有來源與工作區授權的成員，只回授權投影。原文與已發布分析分離。僅提單權限或限單憑證使用 PublicTicket。內部詳情依權限彙整工作項目與交付進度。ETag 綁定當前投影、驗收輪次及交付版本，不能用於單卡寫入。
         */
        get: operations["readTicketV2"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/tickets/{ticketId}/messages": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 每頁重驗，排除收回、未發布及無權讀取的內部留言 */
        get: operations["listMessagesV2"];
        put?: never;
        /**
         * 新增留言或內部討論
         * @description 依來源授權回覆，公開留言禁止私人附件。內部留言無私密通道只留工作台。有效補件使用 supplementTicket。 If-Match 取 readTicketV2 的強 ETag。 不得將內部協作串、標註或凍結集合轉為公開內容。
         */
        post: operations["postMessageV2"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/tickets/{ticketId}/messages/{commentId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post?: never;
        /**
         * 同編輯權限，交易內同步封鎖附件
         * @description If-Match 取 readTicketV2 的強 ETag。
         */
        delete: operations["withdrawMessageV2"];
        options?: never;
        head?: never;
        /**
         * 團隊管理團隊留言，客戶限本人
         * @description If-Match 取 readTicketV2 的強 ETag。
         */
        patch: operations["editMessageV2"];
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/tickets/{ticketId}/supplements": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 有效補件提升輸入版本，阻擋舊結果及核准
         * @description If-Match 取 readTicketV2 的強 ETag。
         */
        post: operations["supplementTicketV2"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/tickets/{ticketId}/acceptance": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 來源授權驗收、異議重開或報案人要求人工協助
         * @description 限來源授權的報案人或驗收人。help 限報案人。resolved 須對應最新已驗證交付，正式結案另依來源。unresolved 沿用原單，可指定本輪公開成果局部退回。help 立即提升整單控制版本，封鎖所有卡片舊寫入、派工及自動回覆後要求停止。 If-Match 取 readTicketV2 的強 ETag。
         */
        post: operations["acceptTicketV2"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/work-items/{id}/thread": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 讀取單卡內部討論
         * @description thread.v1。先驗團隊與來源可見性。歷史游標綁本人、授權、卡片、造訪及快照。寫入只用最新首頁串版本。
         */
        get: operations["readWorkItemThread"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/work-items/{id}/thread/messages": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 新增團隊留言
         * @description 固定 team。核對當前造訪、同串父項和有權的同版標註。禁止派工、投票、公開或變更案件。includeThread 回同版串尾及游標，重播只回原收據與目前授權投影。
         */
        post: operations["postThreadMessage"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/operations/{operationId}/follow-up": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 查本人操作去向
         * @description followUp.v1。重驗原操作者和目標；收據、排隊、心跳及 202 都不能代替可信受理。
         */
        get: operations["readOperationFollowUp"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/organizations/{organizationId}/me/events": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 訂閱本人跨區失效提示
         * @description events.v1。Authorization 標頭串流，禁止 URL 權杖與代理緩衝。每次依提交順序重驗可見性，id 為綁本人、裝置會話、組織、授權世代及範圍的不透明游標。Last-Event-ID 同範圍續讀 24 小時。世代不符 409 或串內 reset，過期 410，均全量重讀。切區、失權、撤銷關閉串流並清舊投影。漏訊或解析失敗重建，無串流改前景輪詢。
         */
        get: operations["streamMyEvents"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/work-items/{id}/artifacts": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 列出指定造訪可見成果
         * @description artifacts.v1。逐筆重驗原單、造訪、結果與程式庫後分頁。
         */
        get: operations["listArtifacts"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/work-items/{id}/artifacts/{artifactId}/versions/{revision}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 讀取指定成果版本與標註
         * @description ETag 涵蓋版本、標註集合、造訪及可見性。歷史成果只供追溯。
         */
        get: operations["readArtifactVersion"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/work-items/{id}/artifacts/{artifactId}/versions/{revision}/content": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 串流指定版本內容
         * @description 重驗下載或預覽權、媒體白名單、大小限制與摘要。只接受單一合法位元組範圍，拒絕跨域導向及外部 URL。無法安全預覽只准授權下載。
         */
        get: operations["readArtifactContent"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/work-items/{id}/artifacts/{artifactId}/versions/{revision}/annotations": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 讀取標註集合快照
         * @description review.v1。since 是同人同造訪快照版本。僅授權、集合版本與 If-None-Match 全部一致才回 304。缺本機快照、版本倒退或漏訊均完整重讀。
         */
        get: operations["listAnnotations"];
        put?: never;
        /**
         * 建立內部標註
         * @description 重驗當前造訪、成果、錨點、同串父項與測項。固定內部意見，不自動送 Agent。
         */
        post: operations["createAnnotation"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/work-items/{id}/artifacts/{artifactId}/versions/{revision}/annotation-imports": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 原子匯入單筆或整批標註
         * @description review.v1。重驗匯入權。最多 100 筆與 256 KiB，超限 413。結構、引用或錨點錯誤 400，回首筆錯誤索引，整批零寫入。外來文字和建議碼不授權執行。
         */
        post: operations["importAnnotations"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/work-items/{id}/annotations/{annotationId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 讀取單筆意見及修訂
         * @description 逐筆重驗來源、造訪與成果。ETag 只適用本筆。
         */
        get: operations["readAnnotation"];
        put?: never;
        post?: never;
        /**
         * 撤回指定未凍結意見
         * @description 只撤回本人有權的單筆，凍結回 409。保留稽核，禁止依來源或整批清除。
         */
        delete: operations["withdrawAnnotation"];
        options?: never;
        head?: never;
        /**
         * 修訂意見或建議碼
         * @description 限授權編輯者。拒絕額外欄位及變更引用關係。新修訂不取代已凍結內容。
         */
        patch: operations["updateAnnotation"];
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/work-items/{id}/annotations/{annotationId}/actions": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 解決或重開內部意見
         * @description 重驗允許的狀態轉換及理由，保留歷史，不影響工單開結案。
         */
        post: operations["actOnAnnotation"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/work-items/{id}/artifacts/{artifactId}/versions/{revision}/review-progress": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 讀取本人已閱進度
         * @description review.v1。未建立時仍回目前 snapshotId、空 viewedFiles 與強 ETag。
         */
        get: operations["readReviewProgress"];
        /**
         * 替換本人已閱進度
         * @description review.v1。逐檔驗證可見路徑與指紋。快照或目標不符 409，並行修改 412。清空傳空陣列。已閱不代表核准，草稿只留記憶體。
         */
        put: operations["replaceReviewProgress"];
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/runs/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 重驗同一造訪，讀取期限、時間軸、停止證據與決策定位
         * @description 限有權參與者，僅綁定轉接器取得租約識別。
         */
        get: operations["readRunV2"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/runs/{id}/context": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 逐版重驗輸入、引用及預算 */
        get: operations["readRunContextV2"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/runs/{id}/handoff": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 重驗交接、執行版本與停止回收證據 */
        get: operations["readRunHandoffV2"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/work-items/{id}/claim": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 重驗原單、造訪與可見實例後讀取領件狀態
         * @description 限授權派工參與者。版本涵蓋凍結輸入與受理證據。 僅綁定實例可見 leaseId，須與預留及嘗試一致。
         */
        get: operations["readAgentClaimV2"];
        put?: never;
        /**
         * 待辦唯一認領，原子建立嘗試與容量預留，競爭失敗回 409
         * @description 送前重驗角色、來源、政策、配額及不可變輸入，預留不代表受理。 If-Match 取 readAgentClaimV2 的強 ETag。 僅綁定實例可見 leaseId，須與預留及嘗試一致。
         */
        post: operations["claimWorkItemV2"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/work-items/{id}/claim/acceptance": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 只接受原嘗試的可信受理回報，結果不明保留預留並封鎖重派
         * @description 僅可信轉接器，拒絕 Duke 與一般人員。依伺服器時間核對實例、租約、預留、嘗試、操作、輸入、回饋及證據，失租 409。接手、停止、結案、失權或過期拒絕舊結果。依嘗試與輸入去重，證據衝突 409。心跳不構成受理，不支援關聯維持未確認，禁止重派。 If-Match 取 readAgentClaimV2 的強 ETag。
         */
        post: operations["confirmAgentAcceptanceV2"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v2/workspaces/{workspaceId}/runs/{id}/events": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 核對原預留及租約，依序記錄執行事件或查證證據
         * @description 僅可信轉接器，拒絕 Duke 與一般人員。依伺服器時間核對實例、租約、預留、嘗試、操作、輸入、回饋及證據，失租 409。接手、停止、結案、失權或過期拒絕舊結果。依嘗試與輸入去重，證據衝突 409。心跳不構成受理，不支援關聯維持未確認，禁止重派。 另驗單調序號。過期租約僅允許獨立授權的 probe 或 cleanup 查核。 If-Match 取 readRunV2 的強 ETag。
         */
        post: operations["reportRunEventV2"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
}
export interface webhooks {
    ticketStatus: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 簽章涵蓋時間戳與原始本文，核對時間窗後按事件去重並回查。
         * @description X-Signature 為 sha256= 加上 HMAC-SHA256 小寫十六進位值，輸入為 UTC RFC3339Nano 的 X-Timestamp、半形句點和原始本文。接收端拒絕時間差超過五分鐘的請求。
         */
        post: operations["notifyTicketStatus"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
}
export interface components {
    schemas: {
        /** Format: uuid */
        SdlcId: string;
        SdlcRevision: number;
        WorkflowNodeId: string;
        /** @description 僅允許具型別比較、集合、成果檢查與邏輯組合，禁止執行程式。 */
        WorkflowCondition: {
            /** @enum {string} */
            field: "priority" | "result" | "sourceKind" | "reason";
            /** @constant */
            operator: "equals";
            value: string;
        } | {
            /** @enum {string} */
            field: "priority" | "result" | "sourceKind" | "reason";
            /** @constant */
            operator: "in";
            values: string[];
        } | {
            artifact: components["schemas"]["WorkflowNodeId"];
        } | {
            /** @enum {string} */
            operator: "and" | "or";
            conditions: components["schemas"]["WorkflowCondition"][];
        };
        WorkflowProcessor: {
            /** @constant */
            type: "human";
            role: string;
            approvalRequired: boolean;
            decisionPolicy?: components["schemas"]["DecisionPolicy"];
        } | {
            /** @constant */
            type: "ai";
            roles: string[];
            skillVersionIds: components["schemas"]["SdlcIds"];
            manualNodeId: components["schemas"]["WorkflowNodeId"];
            exceptionNodeId: components["schemas"]["WorkflowNodeId"];
        };
        SdlcIds: components["schemas"]["SdlcId"][];
        WorkflowOutput: {
            key: components["schemas"]["WorkflowNodeId"];
            /**
             * @description 對應人工替代時的 ManualResult 欄位
             * @enum {string}
             */
            source: "summary" | "changes" | "tests" | "evidenceIds";
            required: boolean;
            /** @enum {string} */
            format: "text" | "markdown" | "diff" | "test_report" | "version" | "deployment" | "evidence";
            /** @enum {string} */
            verification: "nonempty" | "evidence" | "human_review";
        };
        /** @description 省略項目沿用工作區政策，費用採工作區幣別的百萬分之一。不得放寬強制上限。 */
        WorkflowLimits: {
            heartbeatSeconds?: components["schemas"]["SdlcRevision"];
            missedHeartbeats?: components["schemas"]["SdlcRevision"];
            warnAfterSeconds?: components["schemas"]["SdlcRevision"];
            stallSeconds?: components["schemas"]["SdlcRevision"];
            totalSeconds?: components["schemas"]["SdlcRevision"];
            maxRetries?: number;
            maxRepeatedErrors?: components["schemas"]["SdlcRevision"];
            maxTokens?: components["schemas"]["SdlcRevision"];
            maxCostMicros?: number;
        };
        WorkflowNode: {
            nodeId: components["schemas"]["WorkflowNodeId"];
            name: string;
            /** @constant */
            kind: "stage";
            processor: components["schemas"]["WorkflowProcessor"];
            inputs: string[];
            outputs: components["schemas"]["WorkflowOutput"][];
            helpRole?: components["schemas"]["WorkflowNodeId"];
            contextSources?: ("ticket" | "upstream" | "agents_md" | "knowledge")[];
            limits?: components["schemas"]["WorkflowLimits"];
            completion?: components["schemas"]["WorkflowCondition"];
            ruleVersionIds: components["schemas"]["SdlcIds"];
        } | {
            nodeId: components["schemas"]["WorkflowNodeId"];
            /** @enum {string} */
            kind: "branch" | "end";
        } | {
            nodeId: components["schemas"]["WorkflowNodeId"];
            /** @constant */
            kind: "fork";
            joinNodeId: components["schemas"]["WorkflowNodeId"];
        } | {
            nodeId: components["schemas"]["WorkflowNodeId"];
            /** @constant */
            kind: "join_all";
        } | {
            nodeId: components["schemas"]["WorkflowNodeId"];
            /** @constant */
            kind: "join_any";
            /** @enum {string} */
            remaining: "stop" | "independent";
        };
        /** @description 同來源與事件以小優先序先行，分支取首個符合者，平行分出所有符合者。退修累計次數、秒數或費用達限轉指定人工階段。 */
        WorkflowEdge: {
            from: components["schemas"]["WorkflowNodeId"];
            to: components["schemas"]["WorkflowNodeId"];
            priority: number;
            condition?: components["schemas"]["WorkflowCondition"];
        } & ({
            /** @enum {string} */
            event: "complete" | "approve" | "skip" | "help" | "failure" | "timeout" | "resume";
        } | {
            /** @constant */
            event: "return";
            maxVisits: components["schemas"]["SdlcRevision"];
            maxSeconds: components["schemas"]["SdlcRevision"];
            maxCostMicros: number;
            escalationNodeId: components["schemas"]["WorkflowNodeId"];
        });
        /** @description 圖形與 YAML 唯一交換格式。節點識別唯一，引用限本圖。只接受資料，拒絕重複鍵、自訂標籤、錨點及別名。 */
        WorkflowDefinition: {
            entryNodeId?: components["schemas"]["WorkflowNodeId"];
            /** @description 陣列順序決定業務列表順序。空白草稿可缺入口，發布前必須通過圖形檢查。 */
            nodes: components["schemas"]["WorkflowNode"][];
            edges: components["schemas"]["WorkflowEdge"][];
        };
        /** @description 只複製定義。不得夾帶憑證、授權或執行狀態。空白範本尚不可發布。 */
        WorkflowTemplates: {
            manual: components["schemas"]["WorkflowSnapshot"] & {
                nodes?: unknown;
            };
            bugfix: components["schemas"]["WorkflowSnapshot"];
            feature: components["schemas"]["WorkflowSnapshot"];
            ai_sdlc: components["schemas"]["WorkflowSnapshot"];
            code_review: components["schemas"]["WorkflowSnapshot"];
            research: components["schemas"]["WorkflowSnapshot"];
            maintenance: components["schemas"]["WorkflowSnapshot"];
            /** @constant */
            blank: {
                nodes: never[];
                edges: never[];
            };
        };
        /** @description 從指定版本到本次回傳的草稿。依穩定節點識別及邊的起點、事件、終點、優先序比對。指標相對於各自的定義。 */
        WorkflowComparison: {
            workflowVersionId: components["schemas"]["SdlcId"];
            definition: components["schemas"]["WorkflowSnapshot"];
            changes: ({
                /** @constant */
                kind: "added";
                /** Format: json-pointer */
                after: string;
            } | {
                /** @constant */
                kind: "removed";
                /** Format: json-pointer */
                before: string;
            } | {
                /** @enum {string} */
                kind: "changed" | "moved";
                /** Format: json-pointer */
                before: string;
                /** Format: json-pointer */
                after: string;
            })[];
        };
        WorkflowEditor: {
            draft: components["schemas"]["WorkflowDraft"];
            templates: components["schemas"]["WorkflowTemplates"];
            versions: {
                workflowVersionId: components["schemas"]["SdlcId"];
                version: components["schemas"]["SdlcRevision"];
                /** Format: date-time */
                publishedAt: string;
            }[];
            /** @description 僅指定 compareVersionId 時回傳 */
            comparison?: components["schemas"]["WorkflowComparison"];
        };
        WorkflowDraft: {
            workspaceId: components["schemas"]["SdlcId"];
            workflowId: components["schemas"]["SdlcId"];
            activeVersionId?: components["schemas"]["SdlcId"];
            draftRevision: components["schemas"]["SdlcRevision"];
            definition: components["schemas"]["WorkflowDefinition"];
        };
        SaveWorkflowDraft: {
            draftRevision: components["schemas"]["SdlcRevision"];
            definition: components["schemas"]["WorkflowDefinition"];
        };
        /** @description 同一交易提交狀態、稽核、收據及內部事件。重驗授權後，依主體、工作區、操作與目標查鍵。同內容及預期版本重播原收據，不再發事件。異內容回 409，缺前置條件回 428，版本過期回 412。結果不明先對帳。 */
        SdlcReceipt: {
            operationId: components["schemas"]["SdlcId"];
            receiptId: components["schemas"]["SdlcId"];
            eventId: components["schemas"]["SdlcId"];
            /** @constant */
            state: "recorded";
        };
        SavedWorkflowDraft: {
            draft: components["schemas"]["WorkflowDraft"];
            receipt: components["schemas"]["SdlcReceipt"];
        };
        ValidateWorkflowDraft: {
            draftRevision: components["schemas"]["SdlcRevision"];
        };
        WorkflowValidation: {
            draftRevision: components["schemas"]["SdlcRevision"];
            validationId?: components["schemas"]["SdlcId"];
            valid: boolean;
            diagnostics: {
                /** @enum {string} */
                code: "entry" | "duplicate_node" | "unknown_node" | "unreachable" | "unbounded" | "terminal" | "conflict" | "condition" | "invalid_join" | "invalid_output" | "invalid_limits" | "missing_agent" | "missing_skill" | "revoked_skill" | "revoked_rule" | "missing_manual" | "missing_exception";
                nodeId?: components["schemas"]["WorkflowNodeId"];
                relatedPointers?: string[];
                /** Format: json-pointer */
                pointer: string;
                message: string;
            }[];
            receipt: components["schemas"]["SdlcReceipt"];
        };
        PublishWorkflowVersion: {
            draftRevision: components["schemas"]["SdlcRevision"];
            validationId: components["schemas"]["SdlcId"];
        };
        WorkflowSnapshot: components["schemas"]["WorkflowDefinition"] & {
            entryNodeId: components["schemas"]["WorkflowNodeId"];
            nodes: components["schemas"]["WorkflowNode"][];
        };
        PublishedWorkflowVersion: {
            workspaceId: components["schemas"]["SdlcId"];
            workflowId: components["schemas"]["SdlcId"];
            workflowVersionId: components["schemas"]["SdlcId"];
            version: components["schemas"]["SdlcRevision"];
            draftRevision: components["schemas"]["SdlcRevision"];
            validationId: components["schemas"]["SdlcId"];
            definition: components["schemas"]["WorkflowSnapshot"];
            /** Format: date-time */
            publishedAt: string;
            receipt: components["schemas"]["SdlcReceipt"];
        };
        /** @description 工單固定的流程與原單版本。權限及來源授權仍逐次重驗。 */
        TicketWorkflow: {
            ticketId: components["schemas"]["SdlcId"];
            workflowVersionId: components["schemas"]["SdlcId"];
            sourceRevision: string;
            inputRevision: string;
            controlVersion: components["schemas"]["SdlcRevision"];
            round: components["schemas"]["SdlcRevision"];
        };
        /** @description 同一工作項目及節點的序號遞增，重入不可沿用造訪識別。 */
        StageVisit: {
            visitId: components["schemas"]["SdlcId"];
            nodeId: components["schemas"]["WorkflowNodeId"];
            sequence: components["schemas"]["SdlcRevision"];
            /** Format: date-time */
            enteredAt: string;
        };
        WorkItemVersion: {
            workItemId: components["schemas"]["SdlcId"];
            inputRevision: string;
            controlVersion: components["schemas"]["SdlcRevision"];
            visit: components["schemas"]["StageVisit"];
        };
        PreviewWorkflowTransfer: {
            ticket: components["schemas"]["TicketWorkflow"];
            targetVersionId: components["schemas"]["SdlcId"];
            /** @description 指定舊階段對應的新階段，未指定者按穩定識別比對。每個來源至多一筆。 */
            mappings?: {
                from: components["schemas"]["WorkflowNodeId"];
                to: components["schemas"]["WorkflowNodeId"];
            }[];
        };
        WorkflowTransferPreview: {
            previewId: components["schemas"]["SdlcId"];
            previewRevision: components["schemas"]["SdlcRevision"];
            /** Format: date-time */
            expiresAt: string;
            ticket: components["schemas"]["TicketWorkflow"];
            targetVersionId: components["schemas"]["SdlcId"];
            impacts: {
                current: components["schemas"]["WorkItemVersion"];
                /** @description 無法映射時回 null，禁止套用。 */
                targetNodeId: components["schemas"]["WorkflowNodeId"] | null;
                pendingTaskIds: components["schemas"]["SdlcIds"];
                invalidatedApprovalIds: components["schemas"]["SdlcIds"];
                invalidatedResults: components["schemas"]["ResultVersion"][];
                reconciliationRequired: boolean;
            }[];
            receipt: components["schemas"]["SdlcReceipt"];
        };
        TransferTicketWorkflow: {
            ticket: components["schemas"]["TicketWorkflow"];
            targetVersionId: components["schemas"]["SdlcId"];
            previewId: components["schemas"]["SdlcId"];
            previewRevision: components["schemas"]["SdlcRevision"];
            reason: string;
        };
        WorkflowTransferResult: {
            previewId: components["schemas"]["SdlcId"];
            ticket: components["schemas"]["TicketWorkflow"];
            items: components["schemas"]["WorkItemVersion"][];
            receipt: components["schemas"]["SdlcReceipt"];
        };
        WorkItemDependencies: {
            /** @enum {string} */
            mode: "all" | "any";
            itemIds: components["schemas"]["SdlcIds"];
        };
        CreateWorkItem: {
            ticket: components["schemas"]["TicketWorkflow"];
            title: string;
            dependencies: components["schemas"]["WorkItemDependencies"];
            assigneeId?: components["schemas"]["SdlcId"];
            repositoryIds?: components["schemas"]["SdlcIds"];
        };
        WorkItemTransition: {
            /** @enum {string} */
            event: "complete" | "return" | "skip" | "resume" | "help";
            targetNodeId: components["schemas"]["WorkflowNodeId"];
        };
        TransitionWorkItem: {
            ticket: components["schemas"]["TicketWorkflow"];
            expected: components["schemas"]["WorkItemVersion"];
            transition: components["schemas"]["WorkItemTransition"];
            reason: string;
        };
        WorkText: string;
        /** @description 內部成果。依節點要求檢查修改、測試及證據，不接受客端指定作者、狀態或公開權限。 */
        ManualResult: {
            summary: components["schemas"]["WorkText"];
            changes?: components["schemas"]["WorkText"];
            tests?: components["schemas"]["WorkText"];
            evidenceIds?: components["schemas"]["SdlcIds"];
        };
        ResultVersion: {
            resultId: components["schemas"]["SdlcId"];
            revision: components["schemas"]["SdlcRevision"];
        };
        WorkItemResultRecord: {
            version: components["schemas"]["ResultVersion"];
            ticket: components["schemas"]["TicketWorkflow"];
            current: components["schemas"]["WorkItemVersion"];
            runId: components["schemas"]["SdlcId"];
            authorId: components["schemas"]["SdlcId"];
            upstreamResults?: components["schemas"]["ResultVersion"][];
            /** Format: date-time */
            submittedAt: string;
            result: components["schemas"]["ManualResult"];
            valid: boolean;
        };
        /** @description 由伺服器解析合格人選，指派不授權。 */
        DecisionTarget: {
            /** @enum {string} */
            type: "person" | "group" | "repository_maintainer";
            id: components["schemas"]["SdlcId"];
        } | {
            /** @constant */
            type: "role";
            role: components["schemas"]["WorkText"];
        } | {
            /** @enum {string} */
            type: "ticket_owner" | "item_owner" | "agent_owner" | "reporter" | "workspace_admin";
        };
        /** @enum {string} */
        DecisionKind: "clarification" | "decision" | "approval" | "review" | "assistance" | "takeover" | "acceptance" | "memory" | "exception";
        ApprovalRule: {
            /** @enum {string} */
            mode: "single" | "any" | "all" | "quorum" | "sequential";
            targets: components["schemas"]["DecisionTarget"][];
            minimum?: components["schemas"]["SdlcRevision"];
            prohibitSelfApproval: boolean;
            independentReview: boolean;
            requiredEvidence: components["schemas"]["WorkText"][];
        } & (unknown & unknown);
        /** @description 以工作日曆的工作分鐘計時。逐級通知依開立後的偏移遞增，無合格人員時轉備援群組。 */
        DecisionPolicy: {
            kind: components["schemas"]["DecisionKind"];
            owner: components["schemas"]["DecisionTarget"];
            fallbackGroupId: components["schemas"]["SdlcId"];
            calendarId: components["schemas"]["SdlcId"];
            dueMinutes: components["schemas"]["SdlcRevision"];
            reminderMinutes: components["schemas"]["SdlcRevision"][];
            escalations: {
                afterMinutes: components["schemas"]["SdlcRevision"];
                target: components["schemas"]["DecisionTarget"];
            }[];
            approval?: components["schemas"]["ApprovalRule"];
        };
        HelpRequest: {
            background: components["schemas"]["WorkText"];
            question: components["schemas"]["WorkText"];
            options: components["schemas"]["WorkText"][];
            suggestion: components["schemas"]["WorkText"];
            evidenceIds: components["schemas"]["SdlcIds"];
            impact: components["schemas"]["WorkText"];
            waitingItemIds: components["schemas"]["SdlcIds"];
        };
        DecisionRef: {
            decisionId: components["schemas"]["SdlcId"];
            revision: components["schemas"]["SdlcRevision"];
            round: components["schemas"]["SdlcRevision"];
        };
        /** @description 每輪固定授權標的。比較全部欄位及來源修訂，結果失效不得沿用舊票。 */
        DecisionBinding: {
            decision: components["schemas"]["DecisionRef"];
            ticket: components["schemas"]["TicketWorkflow"];
            current: components["schemas"]["WorkItemVersion"];
            results: components["schemas"]["ResultVersion"][];
            policyVersionId: components["schemas"]["SdlcId"];
            repositoryBases: {
                repositoryId: components["schemas"]["SdlcId"];
                baseRevision: components["schemas"]["WorkText"];
            }[];
            scope: components["schemas"]["WorkText"];
        };
        /** @description 僅真人。由登入身分認定投票人，不接受代投或客端票數。缺證時只能要求補件或退回。 */
        DecisionVote: {
            expected: components["schemas"]["DecisionBinding"];
            /** @enum {string} */
            vote: "approve" | "reject" | "return" | "request_evidence";
            reason: components["schemas"]["WorkText"];
        };
        /** @description 只讀。逐一查證原嘗試、外部副作用及容量回收。未知時不得離開原列或再次執行。 */
        StopCheck: {
            runId: components["schemas"]["SdlcId"];
            attemptId: components["schemas"]["SdlcId"];
            /** @enum {string} */
            state: "stopping" | "unknown" | "stopped";
            stopReceiptId?: components["schemas"]["SdlcId"];
            releaseReceiptId?: components["schemas"]["SdlcId"];
            reconciliationId?: components["schemas"]["SdlcId"];
        };
        DecisionSummary: {
            ref: components["schemas"]["DecisionRef"];
            workspaceId: components["schemas"]["SdlcId"];
            current: components["schemas"]["WorkItemVersion"];
            kind: components["schemas"]["DecisionKind"];
            /** @enum {string} */
            urgency: "low" | "normal" | "high" | "critical";
            /** Format: date-time */
            openedAt: string;
            /** Format: date-time */
            dueAt: string;
            overdue: boolean;
            blockedItemIds: components["schemas"]["SdlcIds"];
            /** @enum {string} */
            scope: "item" | "ticket";
            runId?: components["schemas"]["SdlcId"];
            /** @enum {string} */
            state: "pending" | "checking" | "approved" | "returned" | "rejected" | "invalidated" | "resolved";
        };
        DecisionDetail: {
            summary: components["schemas"]["DecisionSummary"];
            binding: components["schemas"]["DecisionBinding"];
            help: components["schemas"]["HelpRequest"];
            policy: components["schemas"]["DecisionPolicy"];
            sourceNodeId: components["schemas"]["WorkflowNodeId"];
            suggestedReturnNodeId?: components["schemas"]["WorkflowNodeId"];
            assignee: components["schemas"]["DecisionTarget"];
            escalationLevel: number;
            /** @description 依授權裁切的決策紀錄。舊輪票只供稽核。 */
            history?: {
                decision: components["schemas"]["DecisionRef"];
                actorId: components["schemas"]["SdlcId"];
                /** @enum {string} */
                action: "help" | "assign" | "choose" | "supplement" | "answer" | "request_evidence" | "approve" | "reject" | "return" | "takeover" | "reconcile" | "return_ai" | "resume";
                /** Format: date-time */
                at: string;
                reason: components["schemas"]["WorkText"];
            }[];
            /** Format: date-time */
            lastNotificationAt?: string;
            /** Format: date-time */
            nextNotificationAt?: string;
            stops: components["schemas"]["StopCheck"][];
            missingEvidence: components["schemas"]["WorkText"][];
            approval?: {
                proposerId: components["schemas"]["SdlcId"];
                eligibleIds: components["schemas"]["SdlcIds"];
                approvedBy: components["schemas"]["SdlcIds"];
                remaining: number;
                independentReviewPending: boolean;
                nextVoterId?: components["schemas"]["SdlcId"];
            };
            allowedActions: ("answer" | "choose" | "supplement" | "request_evidence" | "assign" | "approve" | "reject" | "return" | "takeover" | "reconcile" | "return_ai" | "resume")[];
            /** @enum {string} */
            nextStep: "check_stop" | "wait" | "supply_evidence" | "correct" | "reevaluate" | "released" | "closed";
        } & (unknown & unknown & unknown & unknown & unknown & unknown & unknown & unknown);
        DecisionVoteResult: {
            decision: components["schemas"]["DecisionDetail"];
            receipt: components["schemas"]["SdlcReceipt"];
        };
        WorkItemAction: {
            ticket: components["schemas"]["TicketWorkflow"];
            expected: components["schemas"]["WorkItemVersion"];
        } & ({
            /** @constant */
            action: "submit";
            result: components["schemas"]["ManualResult"];
        } | {
            /** @constant */
            action: "answer";
            decision?: components["schemas"]["DecisionRef"];
            answer: components["schemas"]["WorkText"];
        } | {
            /** @enum {string} */
            action: "pause" | "takeover" | "terminate" | "reconcile" | "resume";
            decision?: components["schemas"]["DecisionRef"];
            reason: components["schemas"]["WorkText"];
        });
        WorkItemDecisionAction: {
            ticket: components["schemas"]["TicketWorkflow"];
            expected: components["schemas"]["WorkItemVersion"];
        } & ({
            /** @constant */
            action: "help";
            help: components["schemas"]["HelpRequest"];
        } | {
            /** @constant */
            action: "assign";
            decision: components["schemas"]["DecisionRef"];
            assignee: components["schemas"]["DecisionTarget"];
        } | {
            /** @constant */
            action: "choose";
            decision: components["schemas"]["DecisionRef"];
            option: components["schemas"]["WorkText"];
        } | {
            /** @enum {string} */
            action: "supplement" | "request_evidence";
            decision: components["schemas"]["DecisionRef"];
            reason: components["schemas"]["WorkText"];
            evidenceIds?: components["schemas"]["SdlcIds"];
        } | {
            /** @constant */
            action: "return_ai";
            decision?: components["schemas"]["DecisionRef"];
            reason: components["schemas"]["WorkText"];
        });
        /** @description 只讀。本輪選入的成員在分支時固定。群組及輪次只能產生一次匯合，遲到結果不可再次推進。 */
        WorkflowJoin: {
            groupId: components["schemas"]["SdlcId"];
            round: components["schemas"]["SdlcRevision"];
            joinNodeId: components["schemas"]["WorkflowNodeId"];
            /** @enum {string} */
            mode: "all" | "any";
            memberIds: components["schemas"]["SdlcIds"] & unknown;
            completedIds: components["schemas"]["SdlcIds"];
            joined: boolean;
        };
        /** @description 只在單卡詳情提供。依來源、角色與保存政策裁切，執行與成果分別識別。 */
        WorkItemDetail: {
            pendingDecisions?: components["schemas"]["DecisionSummary"][];
            stops?: components["schemas"]["StopCheck"][];
            joins?: components["schemas"]["WorkflowJoin"][];
            requirements: components["schemas"]["WorkText"];
            acceptanceCriteria: components["schemas"]["WorkText"];
            results: components["schemas"]["WorkItemResultRecord"][];
            decisions: {
                visitId: components["schemas"]["SdlcId"];
                decision?: components["schemas"]["DecisionRef"];
                /** @enum {string} */
                action: "answer" | "pause" | "takeover" | "terminate" | "resume" | "return" | "skip" | "approve" | "reject";
                /** Format: date-time */
                at: string;
                reason: components["schemas"]["WorkText"];
                version?: components["schemas"]["ResultVersion"];
            }[];
            runs: {
                runId: components["schemas"]["SdlcId"];
                visitId: components["schemas"]["SdlcId"];
                /** @enum {string} */
                processor: "human" | "ai";
                actor?: components["schemas"]["WorkText"];
                /** Format: date-time */
                startedAt: string;
                /** Format: date-time */
                endedAt?: string;
                contextSummary?: components["schemas"]["WorkText"];
                evidenceIds?: components["schemas"]["SdlcIds"];
            }[];
        };
        WorkItem: components["schemas"]["WorkItemFields"];
        WorkItemFields: {
            workspaceId: components["schemas"]["SdlcId"];
            ticket: components["schemas"]["TicketWorkflow"];
            current: components["schemas"]["WorkItemVersion"];
            displayKey: string;
            summary: components["schemas"]["WorkText"];
            nextStep: components["schemas"]["WorkText"];
            waitingFor?: components["schemas"]["WorkText"];
            warnings: ("stop_unconfirmed" | "result_unknown" | "overdue" | "blocked" | "needs_help")[];
            detail?: components["schemas"]["WorkItemDetail"];
            title: string;
            priority: string;
            /** @enum {string} */
            processor: "human" | "ai";
            assignee?: string;
            /** @enum {string} */
            state: "waiting_agent" | "agent_running" | "waiting_human" | "human_running" | "waiting_approval" | "waiting_dependency" | "paused" | "failed" | "completed" | "stopping" | "reconciliation_required" | "needs_help";
            waitingReason?: string;
            dependencies: components["schemas"]["WorkItemDependencies"];
            nextSteps: components["schemas"]["WorkItemTransition"][];
            allowedActions: ("transition" | "pause" | "takeover" | "terminate" | "reconcile" | "resume" | "review" | "submit" | "answer")[];
            /** @description 單卡新增的決策動作。未提供時一律不開放。 */
            decisionActions?: ("help" | "assign" | "choose" | "supplement" | "request_evidence" | "return_ai")[];
            /** Format: date-time */
            updatedAt: string;
        } & (unknown & unknown & unknown & unknown & unknown & unknown);
        WorkItemResult: {
            item: components["schemas"]["WorkItem"];
            receipt: components["schemas"]["SdlcReceipt"];
        };
        WorkItemCard: components["schemas"]["WorkItem"] & {
            detail?: never;
        };
        OverviewCursor: string;
        /** @description 每區每版每節點最多一筆，含零卡異常。切區後重驗綁定與監控權。 */
        NodeAlert: {
            workspaceId: components["schemas"]["SdlcId"];
            workflowVersionId: components["schemas"]["SdlcId"];
            nodeId: components["schemas"]["WorkflowNodeId"];
            /** @enum {string} */
            status: "offline" | "partial_offline";
            /** @description 僅本節點可見未預留工作項目數，未取得為 null */
            queued: number | null;
        };
        WorkspaceOverview: {
            organizationId: components["schemas"]["SdlcId"];
            /** Format: date-time */
            asOf: string;
            /** @description 每個有效加入區一列，無案件讀權省略 pendingCount，具讀權但無待辦回零。收藏不授權。 */
            workspaces: {
                workspaceId: components["schemas"]["SdlcId"];
                favorite: boolean;
                pendingCount?: number;
            }[];
            /** @description 僅選用且有監控權時提供。查詢成功且無可見異常回空陣列，無法取得完整異常清單回 null。 */
            alerts?: components["schemas"]["NodeAlert"][] | null;
            /** @description 全部 pendingCount 總和 */
            total: number;
            /** @description 套用 kind 後跨頁筆數 */
            filteredTotal: number;
            items: components["schemas"]["OverviewItem"][];
            /** @description 末頁省略 */
            nextCursor?: components["schemas"]["OverviewCursor"];
        };
        OverviewItem: {
            workspaceId: components["schemas"]["SdlcId"];
            ticketId: components["schemas"]["SdlcId"];
            workItemId: components["schemas"]["SdlcId"];
            visitId: components["schemas"]["SdlcId"];
            displayKey: string;
            title: string;
            nodeId: components["schemas"]["WorkflowNodeId"];
            nodeName: string;
            /** @enum {string} */
            state: "waiting_human" | "human_running" | "waiting_approval" | "needs_help";
            priority: string;
            /** @description work_item 目標使用本列 workItemId */
            responsibility: components["schemas"]["BoardResponsibility"];
            nextStep: components["schemas"]["WorkText"];
        };
        ReplaceFavoritesInput: {
            workspaceIds: components["schemas"]["SdlcId"][];
        };
        WorkspaceFavorites: {
            workspaceIds: components["schemas"]["SdlcId"][];
        };
        /** @enum {string} */
        WorkspaceMembershipOperation: "putWorkspaceMember" | "removeWorkspaceMember";
        OrganizationGroupName: string;
        OrganizationGroupUsers: components["schemas"]["SdlcId"][];
        OrganizationGroupInput: {
            name: components["schemas"]["OrganizationGroupName"];
            userIds: components["schemas"]["OrganizationGroupUsers"];
        };
        OrganizationGroup: {
            groupId: components["schemas"]["SdlcId"];
            name: components["schemas"]["OrganizationGroupName"];
            userIds: components["schemas"]["OrganizationGroupUsers"];
        };
        OrganizationGroupSummary: {
            groupId: components["schemas"]["SdlcId"];
            name: components["schemas"]["OrganizationGroupName"];
            memberCount: number;
        };
        OrganizationGroupPage: {
            items: components["schemas"]["OrganizationGroupSummary"][];
            nextCursor?: string;
        };
        AccessMatrix: {
            organizationId: components["schemas"]["SdlcId"];
            workspaceIds: components["schemas"]["SdlcId"][];
            items: components["schemas"]["AccessMatrixRow"][];
            nextCursor?: string;
        };
        AccessMatrixRow: {
            member: components["schemas"]["OrganizationMember"];
            groupIds: components["schemas"]["SdlcId"][];
            cells: components["schemas"]["AccessMatrixCell"][];
        };
        /** @description granted 僅列有效直接角色，none 表示查無授權，disabled 表示停用。canManage 僅提示操作者有本區管理資格，仍須切區重驗。 */
        AccessMatrixCell: {
            workspaceId: components["schemas"]["SdlcId"];
            canManage: boolean;
            /** @constant */
            state: "granted";
            roles: ("workspace_admin" | "developer" | "reviewer" | "viewer" | "reporter")[];
        } | {
            workspaceId: components["schemas"]["SdlcId"];
            canManage: boolean;
            /** @enum {string} */
            state: "none" | "disabled";
        };
        CreatedGroupReceipt: {
            receiptId: components["schemas"]["SdlcId"];
            /** @constant */
            operation: "createOrganizationGroup";
            target: components["schemas"]["SdlcId"];
            /** @constant */
            status: "committed";
        };
        ReplacedGroupReceipt: {
            receiptId: components["schemas"]["SdlcId"];
            /** @constant */
            operation: "replaceOrganizationGroup";
            target: components["schemas"]["SdlcId"];
            /** @constant */
            status: "committed";
        };
        DeletedGroupReceipt: {
            receiptId: components["schemas"]["SdlcId"];
            /** @constant */
            operation: "deleteOrganizationGroup";
            target: components["schemas"]["SdlcId"];
            /** @constant */
            status: "committed";
        };
        OrganizationGroupReceipt: components["schemas"]["CreatedGroupReceipt"] | components["schemas"]["ReplacedGroupReceipt"] | components["schemas"]["DeletedGroupReceipt"];
        OrganizationGroupReceiptLookup: {
            /** @constant */
            operation: "createOrganizationGroup";
            /** @constant */
            target: "groups";
            idempotencyKey: string;
        } | {
            /** @enum {string} */
            operation: "replaceOrganizationGroup" | "deleteOrganizationGroup";
            target: components["schemas"]["SdlcId"];
            idempotencyKey: string;
        };
        WorkspaceMembershipReceiptLookup: {
            operation: components["schemas"]["WorkspaceMembershipOperation"];
            target: components["schemas"]["SdlcId"];
            idempotencyKey: string;
        };
        WorkspaceMembershipReceipt: {
            receiptId: components["schemas"]["SdlcId"];
            operation: components["schemas"]["WorkspaceMembershipOperation"];
            target: components["schemas"]["SdlcId"];
            /** @constant */
            status: "committed";
        };
        /** @enum {string} */
        OrganizationMembershipOperation: "putOrganizationMember" | "removeOrganizationMember";
        OrganizationMembershipReceiptLookup: {
            operation: components["schemas"]["OrganizationMembershipOperation"];
            target: components["schemas"]["SdlcId"];
            idempotencyKey: string;
        };
        OrganizationMembershipReceipt: {
            receiptId: components["schemas"]["SdlcId"];
            operation: components["schemas"]["OrganizationMembershipOperation"];
            target: components["schemas"]["SdlcId"];
            /** @constant */
            status: "committed";
        };
        FavoritesReceiptLookup: {
            /** @constant */
            operation: "replaceFavorites";
            /** @constant */
            target: "me/favorites";
            idempotencyKey: string;
        };
        FavoritesReceipt: {
            receiptId: components["schemas"]["SdlcId"];
            /** @constant */
            operation: "replaceFavorites";
            /** @constant */
            target: "me/favorites";
            /** @constant */
            status: "committed";
        };
        /**
         * @description 限目前可回答且綁本次造訪的有效決策。指定本人、已生效指定本人升級或必投優先於人工直接受派。
         *     必投須含本人仍可能達標，排除本人即不可能。重驗獨立性、自審限制、有效票、順序與現有資格。
         *     共用候選、已投、失效、待查、缺資格證據皆排除。多筆按本人責任生效時間升冪（未知最後），再按 decisionId 升冪取第一筆。
         *     無決策才取直接受派且能推進的人工回覆、執行或審查。僅可接手、通知或等待相依不算。
         */
        BoardResponsibility: {
            /** @enum {string} */
            kind: "direct" | "escalated" | "required_vote";
            waitingSince: components["schemas"]["ResponsibilityStart"];
            /**
             * @description 以 decisionId 重讀 readDecision
             * @constant
             */
            target: "decision";
            decisionId: components["schemas"]["SdlcId"];
            /** @description 本卡仍需本人回答的相異決策數 */
            decisionCount: number;
        } | {
            /** @enum {string} */
            kind: "reply" | "execute" | "review";
            waitingSince: components["schemas"]["ResponsibilityStart"];
            /**
             * @description 以同卡 current.workItemId 重讀 readWorkItem 並核對 visitId
             * @constant
             */
            target: "work_item";
            /** @constant */
            decisionCount: 0;
        };
        /**
         * Format: date-time
         * @description 本次個人責任實際生效時間。無可靠時間證據必回 null，禁止用 updatedAt 或 enteredAt 推估。
         */
        ResponsibilityStart: string | null;
        BoardCard: {
            detail?: never;
            responsibility?: components["schemas"]["BoardResponsibility"];
        } & (components["schemas"]["WorkItemFields"] & unknown);
        /**
         * @description 欄內每個授權流程版本按 nodeId 與實際綁定聚合。共用池不可跨列相加。服務健康不代表執行心跳或有效進度。
         *     停用、未配置、全部撤銷依序優先。觀測缺漏或過期即 unknown，保留最後觀測時間，撤下失效數字。
         *     其餘依序判斷全部離線、部分離線、全忙或無空位、在線。只有 offline 和 partial_offline 為節點異常。
         */
        NodeHealth: {
            workflowVersionId: components["schemas"]["SdlcId"];
            /** @enum {string} */
            status: "disabled" | "unconfigured" | "no_eligible" | "unknown" | "offline" | "partial_offline" | "busy" | "online";
            /**
             * Format: date-time
             * @description 最後有效觀測，無紀錄為 null
             */
            observedAt: string | null;
            /**
             * Format: date-time
             * @description 最早健康期限，屆時撤下數字並重讀
             */
            expiresAt: string | null;
            /** @description 可見範圍內共用實例池，未取得為 null */
            shared: boolean | null;
            /** @description 含忙碌實例 */
            online: number | null;
            /** @description 可派候選實例依 ID 去重，排除撤銷 */
            total: number | null;
            /** @description 池已占用名額 */
            reserved: number | null;
            /** @description 池總名額 */
            capacity: number | null;
            /** @description 在線且可接件的剩餘名額 */
            available: number | null;
            /** @description 本版此節點可見未預留工作項目數，未取得為 null */
            queued: number | null;
        } & (unknown & unknown & unknown & unknown & unknown & unknown);
        WorkItemBoard: {
            workspaceId: components["schemas"]["SdlcId"];
            activeVersionId: components["schemas"]["SdlcId"];
            columns: {
                nodeId: components["schemas"]["WorkflowNodeId"];
                name: string;
                /** @enum {string} */
                processor: "human" | "ai";
                /** @description 人工角色或 AI 群組名稱 */
                processorName: components["schemas"]["WorkText"];
                legacy: boolean;
                /** @description 只列本欄 versionIds 內已授權的版本，每版一筆，無權省略整段。 */
                health?: components["schemas"]["NodeHealth"][];
                versionIds: components["schemas"]["SdlcId"][];
                count: number;
                cards: components["schemas"]["BoardCard"][];
            }[];
        };
        /** @description 僅供內部 outbox 使用，依 eventId 去重，不含工單內容或憑證。 */
        SdlcEvent: {
            /** @constant */
            schemaVersion: "1.0";
            eventId: components["schemas"]["SdlcId"];
            organizationId: components["schemas"]["SdlcId"];
            workspaceId: components["schemas"]["SdlcId"];
            /** Format: date-time */
            occurredAt: string;
            operationId: components["schemas"]["SdlcId"];
            receiptId: components["schemas"]["SdlcId"];
        } & ({
            /** @enum {string} */
            kind: "workflow.draft_saved";
            workflowId: components["schemas"]["SdlcId"];
            draftRevision: components["schemas"]["SdlcRevision"];
        } | {
            /** @enum {string} */
            kind: "workflow.validated";
            workflowId: components["schemas"]["SdlcId"];
            draftRevision: components["schemas"]["SdlcRevision"];
            valid: boolean;
        } | {
            /** @enum {string} */
            kind: "workflow.published";
            workflowId: components["schemas"]["SdlcId"];
            draftRevision: components["schemas"]["SdlcRevision"];
            workflowVersionId: components["schemas"]["SdlcId"];
        } | {
            /** @enum {string} */
            kind: "workflow.transfer_previewed";
            ticket: components["schemas"]["TicketWorkflow"];
            previewId: components["schemas"]["SdlcId"];
            targetVersionId: components["schemas"]["SdlcId"];
        } | {
            /** @enum {string} */
            kind: "workflow.transferred";
            ticket: components["schemas"]["TicketWorkflow"];
            previewId: components["schemas"]["SdlcId"];
        } | {
            /** @enum {string} */
            kind: "work_item.created" | "work_item.transitioned";
            ticket: components["schemas"]["TicketWorkflow"];
            current: components["schemas"]["WorkItemVersion"];
        } | {
            /** @enum {string} */
            kind: "work_item.acted";
            decision?: components["schemas"]["DecisionRef"];
            /** @enum {string} */
            action: "answer" | "submit" | "pause" | "takeover" | "terminate" | "reconcile" | "resume" | "help" | "assign" | "choose" | "supplement" | "request_evidence" | "return_ai";
            version?: components["schemas"]["ResultVersion"];
            runId?: components["schemas"]["SdlcId"];
            ticket: components["schemas"]["TicketWorkflow"];
            current: components["schemas"]["WorkItemVersion"];
        } | {
            /** @enum {string} */
            kind: "decision.voted";
            ticket: components["schemas"]["TicketWorkflow"];
            current: components["schemas"]["WorkItemVersion"];
            decision: components["schemas"]["DecisionRef"];
            /** @enum {unknown} */
            vote: "approve" | "reject" | "return" | "request_evidence";
        } | {
            /** @enum {string} */
            kind: "agent.previewed" | "agent.changed";
            previewId: components["schemas"]["SdlcId"];
        } | {
            /** @enum {string} */
            kind: "skill.submitted";
            skillVersionId: components["schemas"]["SdlcId"];
        } | {
            /** @enum {string} */
            kind: "agent.trialed";
            instanceId: components["schemas"]["SdlcId"];
            nodeId: components["schemas"]["WorkflowNodeId"];
        } | {
            /** @enum {string} */
            kind: "agent.claim_decided";
            context: components["schemas"]["DispatchContext"];
            decision: components["schemas"]["ClaimDecision"];
        } | {
            /** @enum {string} */
            kind: "agent.acceptance_recorded";
            context: components["schemas"]["DispatchContext"];
            attemptId: components["schemas"]["SdlcId"];
            /** @enum {unknown} */
            state: "accepted" | "sent_unknown";
        } | {
            /** @enum {string} */
            kind: "run.event_recorded" | "run.control_recorded";
            runId: components["schemas"]["SdlcId"];
            attemptId: components["schemas"]["SdlcId"];
            revision: components["schemas"]["SdlcRevision"];
            state: components["schemas"]["RunState"];
        } | {
            /** @enum {string} */
            kind: "rule.previewed";
            previewId: components["schemas"]["SdlcId"];
        } | {
            /** @enum {string} */
            kind: "rule.changed" | "memory.proposed" | "memory.reviewed";
            versionId: components["schemas"]["SdlcId"];
            revision: components["schemas"]["SdlcRevision"];
        } | {
            /** @enum {string} */
            kind: "markdown.exported";
            versionId: components["schemas"]["SdlcId"];
        } | {
            /** @enum {string} */
            kind: "context.evaluated" | "handoff.recorded";
            runId: components["schemas"]["SdlcId"];
            attemptId: components["schemas"]["SdlcId"];
            versionId: components["schemas"]["SdlcId"];
            revision: components["schemas"]["SdlcRevision"];
        } | {
            /** @enum {string} */
            kind: "delivery.planned" | "delivery.requested" | "delivery.decided" | "delivery.observed";
            ticketId: components["schemas"]["SdlcId"];
            versionId: components["schemas"]["SdlcId"];
            revision: components["schemas"]["SdlcRevision"];
        } | {
            /** @enum {string} */
            kind: "notifications.preferences_changed";
            /** @enum {unknown} */
            scope: "workspace" | "personal";
            versionId: components["schemas"]["SdlcId"];
            revision: components["schemas"]["SdlcRevision"];
        });
        /** @enum {string} */
        NotificationImportance: "normal" | "important" | "critical";
        /** @enum {string} */
        NotificationTopic: "work_item" | "decision" | "run" | "delivery" | "acceptance" | "memory";
        /** @description 站內必備。靜音只抑制額外提醒。外部管道只記偏好，不建立端點。合併窗零秒表示逐筆，升級秒數為 null 表示停用。 */
        NotificationPolicy: {
            channels: ("in_app" | "email" | "teams" | "slack" | "line" | "webhook")[];
            topics: components["schemas"]["NotificationTopic"][];
            minimumImportance: components["schemas"]["NotificationImportance"];
            /** Format: date-time */
            mutedUntil: string | null;
            mergeSeconds: number;
            escalateAfterSeconds: number | null;
        };
        /** @description null 表示沿用工作區預設。 */
        PersonalSubscription: components["schemas"]["NotificationPolicy"] | null;
        SetNotificationPreferences: {
            /** @constant */
            scope: "workspace";
            policy: components["schemas"]["NotificationPolicy"];
        } | {
            /** @constant */
            scope: "personal";
            policy: components["schemas"]["PersonalSubscription"];
        };
        NotificationPreferences: {
            revision: components["schemas"]["SdlcRevision"];
            workspace: components["schemas"]["NotificationPolicy"];
            personal: components["schemas"]["PersonalSubscription"];
            effective: components["schemas"]["NotificationPolicy"];
            canEditWorkspace: boolean;
            /** @constant */
            externalEnabled: false;
        };
        /** @description 依發生時間與來源序號排列，同組織、工作區、收件人、原單、主題與輪次的唯一事件。重播沿用識別。 */
        NotificationSources: string[];
        InboxNotification: {
            notificationId: components["schemas"]["SdlcId"];
            /** Format: uuid */
            ticketId: string;
            topic: components["schemas"]["NotificationTopic"];
            importance: components["schemas"]["NotificationImportance"];
            sourceEventIds: components["schemas"]["NotificationSources"];
            /** Format: date-time */
            occurredAt: string;
            escalated: boolean;
            /** Format: date-time */
            escalatedAt?: string;
        } & ({
            /** @constant */
            escalated?: true;
        } | {
            /** @constant */
            escalated?: false;
        });
        InboxPage: {
            items: components["schemas"]["InboxNotification"][];
            nextCursor?: string;
        };
        /** @description 依分頁與群組呈現。次數與總量分母固定為 1，平均及比率按有效樣本計。分母為零或無證據時不推算。 */
        SdlcMetric: ({
            definition: string;
            groupId?: string;
            /** @enum {unknown} */
            section: "delivery" | "human" | "agent" | "usage" | "quality" | "knowledge";
            name: string;
            /** @enum {unknown} */
            unit: "count" | "seconds" | "ratio" | "tokens";
            numerator: number | null;
            denominator: number;
            value: number | null;
        } & (unknown & unknown & unknown & unknown & unknown)) & ({
            /** @constant */
            section?: "delivery";
            /** @enum {unknown} */
            name?: "lead_seconds" | "cycle_seconds" | "completed" | "closed" | "stage_seconds" | "stage_returns";
        } | {
            /** @constant */
            section?: "human";
            /** @enum {unknown} */
            name?: "wait_seconds" | "takeovers";
        } | {
            /** @constant */
            section?: "agent";
            /** @enum {unknown} */
            name?: "agent_successes" | "agent_failures" | "agent_success_rate";
        } | {
            /** @constant */
            section?: "usage";
            /** @constant */
            name?: "tokens";
        } | {
            /** @constant */
            section?: "quality";
            /** @enum {unknown} */
            name?: "verification_rate" | "acceptance_passed" | "acceptance_rate";
        } | {
            /** @constant */
            section?: "knowledge";
            /** @enum {unknown} */
            name?: "skill_uses" | "skill_success_rate" | "memory_references" | "memory_adoptions" | "memory_expired";
        });
        /** @description 按計費幣別統計應計費嘗試，coverage 為已知筆數除以已知加未知筆數。缺任何一筆即不提供完整總額。 */
        SdlcCost: {
            currency: string;
            known: number;
            unknown: number;
            knownMicros: number | null;
            totalMicros: number | null;
            coverage: number | null;
        } & ({
            /** @constant */
            known?: 0;
            knownMicros?: null;
            totalMicros?: null;
        } | {
            known?: unknown;
            knownMicros?: number;
            unknown?: unknown;
            totalMicros?: null;
            coverage?: number;
        } | {
            known?: unknown;
            knownMicros?: number;
            /** @constant */
            unknown?: 0;
            totalMicros?: number;
            /** @constant */
            coverage?: 1;
        });
        /** @description 查詢當下仍可讀的待辦，依原單與選用識別重新查證。不得回填歷史分母。 */
        SdlcAnomaly: {
            /** Format: uuid */
            ticketId: string;
            workItemId?: components["schemas"]["SdlcId"];
            runId?: components["schemas"]["SdlcId"];
            /** @enum {unknown} */
            reason: "waiting_human" | "stalled" | "failed" | "missing_evidence" | "overdue";
            /** Format: date-time */
            since: string;
        };
        /** @description 沿用 readReport 工作區、來源授權及期間。按事件識別去重後由程式重建歷史，當下異常以 asOf 為準。無 AI 分析或外送。 */
        SdlcReport: {
            /** Format: date-time */
            asOf: string;
            metrics: components["schemas"]["SdlcMetric"][];
            costs: components["schemas"]["SdlcCost"][];
            current: components["schemas"]["SdlcAnomaly"][];
        };
        /** @description 未配置即拒絕。沿用 repositoryId、ruleVersion、baseBranch 與 dependencies。指令僅引用本機受控設定，權限逐主體取交集。 */
        EngineeringPolicy: {
            buildProfileId: components["schemas"]["SdlcId"];
            testProfileId: components["schemas"]["SdlcId"];
            agents: components["schemas"]["SdlcIds"];
            /** @constant */
            forcePush: false;
            grants: {
                principalId: components["schemas"]["SdlcId"];
                permissions: ("read" | "provision" | "modify" | "test" | "commit" | "push_branch" | "open_request" | "build" | "deploy" | "verify" | "release_capacity" | "reconcile" | "cleanup")[];
            }[];
            environments: components["schemas"]["DeliveryEnvironment"][];
        };
        /** @description 憑證僅傳本機設定識別。正式環境只登錄真人執行證據。 */
        DeliveryEnvironment: {
            environmentId: components["schemas"]["SdlcId"];
            /** @enum {unknown} */
            tier: "sandbox" | "development" | "test" | "sit" | "uat" | "production";
            /** @enum {unknown} */
            gate: "automatic" | "human_approval" | "human_execution";
            credentialRefId: components["schemas"]["SdlcId"];
            verifierId: components["schemas"]["SdlcId"];
            agents: components["schemas"]["SdlcIds"];
            operators: components["schemas"]["SdlcIds"];
            fingerprintRequired: boolean;
            /** @enum {unknown} */
            provider: "github_actions" | "gitlab_ci" | "jenkins" | "webhook" | "api" | "runner";
        } & (unknown & unknown);
        DeliveryDigest: string;
        /** @description 每一項目與庫一列。分支由服務逐列配置。範圍以已驗權的目錄或檔案識別表示。 */
        DeliveryTarget: {
            expected: components["schemas"]["DispatchContext"];
            repositoryId: components["schemas"]["SdlcId"];
            ruleVersion: components["schemas"]["SdlcRevision"];
            baseCommit: components["schemas"]["ResolutionCommit"];
            /** @enum {unknown} */
            isolation: "worktree" | "clone" | "remote_copy";
            /** @enum {unknown} */
            executor: "local" | "remote" | "container" | "corgi" | "external_agent";
            locationId: components["schemas"]["SdlcId"];
            scopeIds: components["schemas"]["SdlcIds"];
            /** @enum {unknown} */
            overlap: "warn" | "queue" | "exclusive";
            environmentIds: components["schemas"]["SdlcIds"];
            dependsOn: components["schemas"]["SdlcIds"];
        };
        PlanDelivery: {
            /** @constant */
            synthetic: true;
            ticket: components["schemas"]["TicketWorkflow"];
            requirementVersionId: components["schemas"]["SdlcId"];
            targets: components["schemas"]["DeliveryTarget"][];
        };
        DeliveryActor: {
            /** @constant */
            kind: "human";
            principalId: components["schemas"]["SdlcId"];
        } | {
            /** @constant */
            kind: "agent";
            reservation: components["schemas"]["ClaimReservation"] & {
                ruleVersionIds: components["schemas"]["SdlcIds"];
                contextVersionId: components["schemas"]["SdlcId"];
            };
            acceptanceReceiptId: components["schemas"]["SdlcId"];
            leaseId: components["schemas"]["SdlcId"];
            runRevision: components["schemas"]["SdlcRevision"];
            memoryVersionIds: components["schemas"]["SdlcIds"];
        };
        DeliveryStep: {
            /** @enum {unknown} */
            action: "provision" | "modify" | "test" | "commit" | "push_branch" | "open_request" | "build" | "release_capacity" | "cleanup";
        } | {
            /** @enum {unknown} */
            action: "deploy" | "verify";
            environmentId: components["schemas"]["SdlcId"];
            /** @enum {unknown} */
            tier: "sandbox" | "development" | "test" | "sit" | "uat";
        } | {
            /** @constant */
            action: "reconcile";
            operationId: components["schemas"]["SdlcId"];
        };
        /** @description 服務依原預留及真人身分解析執行者。僅可申請本機合成操作，未知結果只准查回原操作。 */
        DeliveryAction: {
            /** @constant */
            synthetic: true;
            expected: components["schemas"]["DispatchContext"];
            planId: components["schemas"]["SdlcId"];
            repositoryId: components["schemas"]["SdlcId"];
            step: components["schemas"]["DeliveryStep"];
        };
        DeliveryDecision: {
            /** @constant */
            synthetic: true;
            ticket: components["schemas"]["TicketWorkflow"];
            planId: components["schemas"]["SdlcId"];
            evidenceDigest: components["schemas"]["DeliveryDigest"];
            /** @constant */
            confirmed: true;
            /** @enum {unknown} */
            decision: "approve" | "reject";
            gate: {
                /** @constant */
                kind: "plan";
            } | {
                /** @enum {unknown} */
                kind: "review" | "merge";
                repositoryId: components["schemas"]["SdlcId"];
                workItemId: components["schemas"]["SdlcId"];
            } | {
                /** @constant */
                kind: "environment";
                repositoryId: components["schemas"]["SdlcId"];
                workItemId: components["schemas"]["SdlcId"];
                environmentId: components["schemas"]["SdlcId"];
            };
        };
        WorkCopy: {
            copyId: components["schemas"]["SdlcId"];
            branch: string;
            /** @enum {unknown} */
            ownership: "dedicated" | "shared" | "unknown";
            /** @enum {unknown} */
            changes: "clean" | "uncommitted" | "unknown";
            /** @enum {unknown} */
            phase: "running" | "waiting" | "failed" | "awaiting_merge" | "retained" | "expired" | "removed" | "unknown";
            /** @enum {unknown} */
            capacity: "held" | "released" | "unknown";
            /** Format: date-time */
            retainUntil?: string;
            diagnosticId?: components["schemas"]["SdlcId"];
            cleanupAllowed: boolean;
        } & (unknown & unknown & unknown & unknown);
        RequestReadiness: {
            commit: components["schemas"]["ResolutionCommit"];
            /** @constant */
            conflict: "clear";
            /** @constant */
            review: "passed";
            /** @constant */
            tests: "passed";
            /** @constant */
            dependencyTests: "passed";
        };
        GitEvidence: {
            diffDigest: components["schemas"]["DeliveryDigest"];
            actualScopeIds: components["schemas"]["SdlcIds"];
            /** @enum {unknown} */
            conflict: "clear" | "overlap" | "queued" | "manual";
            review: components["schemas"]["DeliveryCheck"];
            tests: components["schemas"]["DeliveryCheck"];
            dependencyTests: components["schemas"]["DeliveryCheck"];
            commit?: components["schemas"]["ResolutionCommit"];
            requestId?: components["schemas"]["SdlcId"];
            /** @enum {unknown} */
            requestKind?: "pr" | "mr";
            mergedBy?: components["schemas"]["SdlcId"];
            mergeCommit?: components["schemas"]["ResolutionCommit"];
        };
        /** @enum {unknown} */
        DeliveryCheck: "pending" | "passed" | "failed" | "unknown";
        BuildEvidence: {
            buildId: components["schemas"]["SdlcId"];
            commit: components["schemas"]["ResolutionCommit"];
            build: components["schemas"]["DeliveryCheck"];
            tests: components["schemas"]["DeliveryCheck"];
            artifactDigest?: components["schemas"]["DeliveryDigest"];
        };
        /** @description 逐庫逐環境的最新觀測。版本比對與驗證分列。人工執行者由轉接器核實。 */
        DeploymentEvidence: {
            environmentId: components["schemas"]["SdlcId"];
            /** @enum {unknown} */
            tier: "sandbox" | "development" | "test" | "sit" | "uat" | "production";
            /** @enum {unknown} */
            gate: "automatic" | "human_approval" | "human_execution";
            fingerprintRequired: boolean;
            schemaFingerprint?: components["schemas"]["DeliveryDigest"];
            approvalReceiptId?: components["schemas"]["SdlcId"];
            buildId?: components["schemas"]["SdlcId"];
            deploymentId?: components["schemas"]["SdlcId"];
            deployedDigest?: components["schemas"]["DeliveryDigest"];
            executedBy?: components["schemas"]["DeliveryActor"];
            proofId?: components["schemas"]["SdlcId"];
            deployment: components["schemas"]["DeliveryCheck"];
            versionCheck: components["schemas"]["DeliveryCheck"];
            verification: components["schemas"]["DeliveryCheck"];
        } & (unknown & unknown & unknown & unknown & unknown & unknown & unknown);
        /** @description 只接受受信任本機轉接器查回原操作的去敏觀測。依操作、逐庫目標、執行版本、平台收據與序號驗證，不能直接指定全案結論。 */
        DeliveryReport: {
            /** @constant */
            synthetic: true;
            planId: components["schemas"]["SdlcId"];
            expected: components["schemas"]["DispatchContext"];
            repositoryId: components["schemas"]["SdlcId"];
            actor: components["schemas"]["DeliveryActor"];
            operationId: components["schemas"]["SdlcId"];
            adapterReceiptId: components["schemas"]["SdlcId"];
            sequence: components["schemas"]["SdlcRevision"];
            /** Format: date-time */
            observedAt: string;
            /** @enum {unknown} */
            result: "observed" | "failed" | "sent_unknown" | "confirmed_absent";
            diagnosticId?: components["schemas"]["SdlcId"];
            copy?: components["schemas"]["WorkCopy"];
            git?: components["schemas"]["GitEvidence"];
            ci?: components["schemas"]["BuildEvidence"];
            environment?: components["schemas"]["DeploymentEvidence"];
        } & (unknown & unknown);
        /** @description 所有列皆為本輪必要目標。history 保留每次查回與執行者。服務端依最新有效證據推導投影。 */
        DeliveryRow: {
            target: components["schemas"]["DeliveryTarget"];
            history: components["schemas"]["DeliveryReport"][];
            environments: components["schemas"]["DeploymentEvidence"][];
            allowedActions: components["schemas"]["DeliveryStep"][];
            /** @enum {unknown} */
            state: "pending" | "blocked" | "failed" | "sent_unknown" | "verified";
            unknownOperationId?: components["schemas"]["SdlcId"];
            copy?: components["schemas"]["WorkCopy"];
            git?: components["schemas"]["GitEvidence"];
            ci?: components["schemas"]["BuildEvidence"];
        } & (unknown & unknown & unknown & unknown);
        DeliveryGap: {
            repositoryId: components["schemas"]["SdlcId"];
            workItemId: components["schemas"]["SdlcId"];
            environmentId?: components["schemas"]["SdlcId"];
            /** @enum {unknown} */
            tab: "git" | "ci_cd" | "acceptance";
            /** @enum {unknown} */
            reason: "permission" | "stale" | "conflict" | "review" | "tests" | "unknown_result" | "build" | "approval" | "deployment" | "version" | "fingerprint" | "verification" | "missing_evidence";
        };
        /** @description 查回本機受理與平台副作用的對照。人工合併及正式交付只可引用核准收據查證。 */
        DeliveryRequest: {
            request: components["schemas"]["DeliveryAction"];
            receipt: components["schemas"]["SdlcReceipt"];
            actor: components["schemas"]["DeliveryActor"];
            /** Format: date-time */
            requestedAt: string;
            /** @enum {unknown} */
            state: "pending" | "observed" | "failed" | "sent_unknown" | "confirmed_absent";
        };
        /** @description 未規劃時只回原單、修訂與空集合。跨庫不可見時拒絕整份，不依可見子集判定通過。邀驗沿用 readResolution 的強 ETag。 */
        DeliveryView: {
            ticket: components["schemas"]["TicketWorkflow"];
            revision: components["schemas"]["SdlcRevision"];
            planId?: components["schemas"]["SdlcId"];
            requirementVersionId?: components["schemas"]["SdlcId"];
            evidenceDigest?: components["schemas"]["DeliveryDigest"];
            deploymentDigest?: components["schemas"]["DeliveryDigest"];
            /** @enum {unknown} */
            development: "unplanned" | "working" | "complete";
            /** @enum {unknown} */
            delivery: "pending" | "blocked" | "verified";
            /** @enum {unknown} */
            acceptance: "pending" | "invited" | "accepted" | "rejected";
            /** @enum {unknown} */
            source: "open" | "closed";
            acceptanceProofId?: components["schemas"]["SdlcId"];
            sourceProofId?: components["schemas"]["SdlcId"];
            canInvite: boolean;
            requests: components["schemas"]["DeliveryRequest"][];
            rows: components["schemas"]["DeliveryRow"][];
            gaps: components["schemas"]["DeliveryGap"][];
            decisions: {
                request: components["schemas"]["DeliveryDecision"];
                reviewerId: components["schemas"]["SdlcId"];
                /** Format: date-time */
                decidedAt: string;
                receipt: components["schemas"]["SdlcReceipt"];
            }[];
        } & (unknown & unknown & unknown & unknown & unknown & unknown & unknown);
        /** @description 僅限去敏合成文字，不執行內嵌指令或載入遠端資源。 */
        LocalMarkdown: string;
        SourceList: components["schemas"]["ContextSource"][];
        /** @description 受控識別及不可變版本。由服務解析所屬組織、工作區、原單與上游依賴，每次沿完整來源重新驗權。 */
        ContextSource: {
            /** @enum {unknown} */
            kind: "ticket" | "run" | "evidence" | "artifact" | "repository" | "directory" | "rule" | "role" | "skill" | "memory" | "knowledge" | "work_item" | "session" | "handoff" | "authorization";
            sourceId: components["schemas"]["SdlcId"];
            version: string;
        };
        /** @description 由受控程式庫或目錄識別解析適用路徑與提交，僅供比較。 */
        RepositoryRule: {
            source: components["schemas"]["ContextSource"] & {
                /** @enum {unknown} */
                kind?: "repository" | "directory";
            };
            markdown: components["schemas"]["LocalMarkdown"];
        };
        /** @description 新紀錄識別與修訂。對帳後重讀對應清單，不回放舊內容。 */
        VersionOutcome: {
            versionId: components["schemas"]["SdlcId"];
            revision: components["schemas"]["SdlcRevision"];
            receipt: components["schemas"]["SdlcReceipt"];
        };
        /** @description 組織管理員、工作區管理員或獲授權項目負責人分層維護。下層不得放寬強制規範。 */
        RuleScope: {
            /** @constant */
            layer: "organization";
        } | {
            /** @constant */
            layer: "workspace";
        } | {
            /** @constant */
            layer: "stage";
            nodeId: components["schemas"]["WorkflowNodeId"];
        } | {
            /** @constant */
            layer: "role";
            role: components["schemas"]["WorkflowNodeId"];
        } | {
            /** @constant */
            layer: "work_item";
            workItemId: components["schemas"]["SdlcId"];
        };
        /** @description 僅 active 可作 S3 rule 資格。庫內規範保留獨立來源。 */
        RuleVersion: {
            versionId: components["schemas"]["SdlcId"];
            previousVersionId?: components["schemas"]["SdlcId"];
            scope: components["schemas"]["RuleScope"];
            mandatory: boolean;
            markdown: components["schemas"]["LocalMarkdown"];
            sources?: components["schemas"]["SourceList"];
            /** @enum {unknown} */
            state: "pending" | "active" | "rejected" | "revoked";
            /** Format: date-time */
            createdAt: string;
            reviewerId?: components["schemas"]["SdlcId"];
            reason?: string;
        };
        /** @description 依序為規範、角色與技能、任務、記憶與知識、成果與程式碼及預留的 Token 數。 */
        TokenAllocation: {
            rules: number;
            roleSkills: number;
            task: number;
            memory: number;
            artifacts: number;
            reserve: number;
        };
        /** @description 分類合計須等於 limit。有效值另受組織、工作區、項目及執行端剩餘額度限制。 */
        ContextBudget: {
            nodeId: components["schemas"]["WorkflowNodeId"];
            limit: components["schemas"]["SdlcRevision"];
            allocation: components["schemas"]["TokenAllocation"];
        };
        /** @description 依權限列出歷程。程式庫及適用目錄的 AGENTS.md 獨立讀取，不覆寫。 */
        RuleCatalog: {
            revision: components["schemas"]["SdlcRevision"];
            versions: components["schemas"]["RuleVersion"][];
            repositoryRules: components["schemas"]["RepositoryRule"][];
            budgets: components["schemas"]["ContextBudget"][];
        };
        /** @description 建立與匯入只產生待審版本。撤銷立即阻寫並使舊資格失效。 */
        RuleChange: {
            /** @constant */
            action: "create";
            scope: components["schemas"]["RuleScope"];
            mandatory: boolean;
            markdown: components["schemas"]["LocalMarkdown"];
            previousVersionId?: components["schemas"]["SdlcId"];
            sources?: components["schemas"]["SourceList"];
        } | {
            /** @constant */
            action: "import";
            scope: components["schemas"]["RuleScope"];
            mandatory: boolean;
            markdown: components["schemas"]["LocalMarkdown"];
            sources: components["schemas"]["SourceList"];
            previousVersionId?: components["schemas"]["SdlcId"];
        } | {
            /** @enum {unknown} */
            action: "approve" | "reject" | "revoke";
            versionId: components["schemas"]["SdlcId"];
            reason: string;
        } | {
            /** @constant */
            action: "budget";
            budget: components["schemas"]["ContextBudget"];
        } | {
            /** @constant */
            action: "inspect";
        };
        /** @description 合成指定節點、角色、實例與適用目錄。項目層須核對 expected。預覽不取得執行權。 */
        PreviewRuleChange: {
            nodeId?: components["schemas"]["WorkflowNodeId"];
            instanceId?: components["schemas"]["SdlcId"];
            change: components["schemas"]["RuleChange"];
            expected?: components["schemas"]["DispatchContext"];
        };
        /** @description 來源不可見時只回分類。 */
        RuleConflict: {
            /** @enum {unknown} */
            code: "mandatory_conflict" | "repository_conflict" | "revoked" | "missing_source" | "required_overflow";
            sources?: components["schemas"]["SourceList"];
        };
        /** @description 衝突轉人工，禁止截斷或啟用。預覽綁定操作者、內容、權限與版本。 */
        RulePreview: {
            previewId: components["schemas"]["SdlcId"];
            /** Format: date-time */
            expiresAt: string;
            applicable: boolean;
            ruleVersionIds: components["schemas"]["SdlcIds"];
            repositoryRules: components["schemas"]["ContextSource"][];
            effectiveMarkdown?: components["schemas"]["LocalMarkdown"];
            conflicts: components["schemas"]["RuleConflict"][];
            affectedNodes: components["schemas"]["WorkflowNodeId"][];
            affectedWorkItemIds: components["schemas"]["SdlcIds"];
            receipt: components["schemas"]["SdlcReceipt"];
        };
        /** @description 僅適用且未過期的變更可確認。重驗影響、草稿版本及來源資格，不能改寫已發布流程。 */
        ApplyRuleChange: {
            previewId: components["schemas"]["SdlcId"];
            /** @constant */
            confirmed: true;
        };
        /** @description 疑義只標記待確認。修改、取代及撤銷均須核對當前有效目標。 */
        MemoryDraft: {
            /** @constant */
            action: "add";
            markdown: components["schemas"]["LocalMarkdown"];
        } | {
            /** @enum {unknown} */
            action: "amend" | "replace";
            targetVersionId: components["schemas"]["SdlcId"];
            markdown: components["schemas"]["LocalMarkdown"];
        } | {
            /** @enum {unknown} */
            action: "revoke" | "question";
            targetVersionId: components["schemas"]["SdlcId"];
        };
        /** @description Markdown 匯入走相同待審流程。核對同一工單與執行證據，組織提升另須組織管理權。 */
        ProposeMemory: {
            change: components["schemas"]["MemoryDraft"];
            /** @enum {unknown} */
            category: "decision" | "domain_rule" | "engineering";
            /** @enum {unknown} */
            scope: "workspace" | "organization";
            expected: components["schemas"]["DispatchContext"];
            runId: components["schemas"]["SdlcId"];
            evidence: components["schemas"]["SourceList"];
            reason: string;
            conflicts: components["schemas"]["SdlcIds"];
            openQuestions: string[];
            previousProposalVersionId?: components["schemas"]["SdlcId"];
        };
        MemoryDecision: {
            /** @enum {unknown} */
            action: "approve" | "return" | "reject";
        } | {
            /** @constant */
            action: "edit_approve";
            markdown: components["schemas"]["LocalMarkdown"];
        } | {
            /** @constant */
            action: "merge";
            targetVersionId: components["schemas"]["SdlcId"];
            markdown: components["schemas"]["LocalMarkdown"];
        };
        /** @description 限真人管理員，重驗提案、目標及合併版本。不得藉編修擴大範圍或解除來源限制。 */
        ReviewMemory: {
            proposalVersionId: components["schemas"]["SdlcId"];
            revision: components["schemas"]["SdlcRevision"];
            decision: components["schemas"]["MemoryDecision"];
            reason: string;
        };
        MemoryReview: {
            reviewId: components["schemas"]["SdlcId"];
            reviewerId: components["schemas"]["SdlcId"];
            /** Format: date-time */
            reviewedAt: string;
            review: components["schemas"]["ReviewMemory"];
            resultVersionId?: components["schemas"]["SdlcId"];
        };
        /** @description 僅審查檢視可見，不能作為正式檢索結果。 */
        MemoryProposal: {
            proposalVersionId: components["schemas"]["SdlcId"];
            revision: components["schemas"]["SdlcRevision"];
            proposal: components["schemas"]["ProposeMemory"];
            /** @enum {unknown} */
            state: "pending" | "returned" | "approved" | "rejected" | "merged";
            impacts: components["schemas"]["SdlcIds"];
            /** Format: date-time */
            createdAt: string;
            reviews: components["schemas"]["MemoryReview"][];
        };
        /** @description 每版保留核准、來源與取代關係。僅有效且已核准版本可跨單引用。 */
        MemoryVersion: {
            versionId: components["schemas"]["SdlcId"];
            proposalVersionId: components["schemas"]["SdlcId"];
            revision: components["schemas"]["SdlcRevision"];
            /** @enum {unknown} */
            category: "decision" | "domain_rule" | "engineering";
            /** @enum {unknown} */
            scope: "workspace" | "organization";
            markdown: components["schemas"]["LocalMarkdown"];
            /** @enum {unknown} */
            state: "active" | "reconfirm" | "superseded" | "revoked";
            sources: components["schemas"]["SourceList"];
            /** Format: date-time */
            lastVerifiedAt: string;
            replaces?: components["schemas"]["SdlcIds"];
            reviewId: components["schemas"]["SdlcId"];
        };
        /** @description 正式檢索只回 matches。提案與歷程限另有審查權的管理檢視，失權不回傳內容或來源。 */
        MemoryCatalog: {
            /** @enum {unknown} */
            view: "search" | "review";
            revision: components["schemas"]["SdlcRevision"];
            matches: (components["schemas"]["MemoryVersion"] & {
                /** @constant */
                state?: "active";
            })[];
            proposals: components["schemas"]["MemoryProposal"][];
            history: components["schemas"]["MemoryVersion"][];
        };
        MarkdownTarget: {
            /** @enum {unknown} */
            kind: "rule" | "memory" | "handoff";
            versionId: components["schemas"]["SdlcId"];
        };
        /** @description 限當下可匯出的版本，強 ETag 綁定主體、版本及授權。 */
        MarkdownSources: {
            targets: components["schemas"]["MarkdownTarget"][];
        };
        /** @description 逐次重驗含衍生引用的全部來源。僅本機下載，禁止 Git 寫入及正式外送。 */
        ExportMarkdown: {
            target: components["schemas"]["MarkdownTarget"];
            /** @constant */
            format: "markdown";
        };
        /** @description 不得快取。重播須重驗來源並從同版資料重新產生。 */
        MarkdownExport: {
            target: components["schemas"]["MarkdownTarget"];
            markdown: components["schemas"]["LocalMarkdown"];
            receipt: components["schemas"]["SdlcReceipt"];
        };
        /** @description 僅已授權項目可展開。排除項不含原文、識別、摘要及可反查的版本。 */
        ContextEntry: {
            /** @enum {unknown} */
            category: "rules" | "roleSkills" | "task" | "memory" | "artifacts";
            /** @constant */
            status: "loaded";
            source: components["schemas"]["ContextSource"];
            required: boolean;
            tokens: number;
            summary?: string;
        } | {
            /** @constant */
            status: "excluded";
            /** @enum {unknown} */
            reason: "pending" | "revoked" | "unauthorized" | "cross_workspace" | "superseded" | "unconfirmed" | "other_agent_log" | "irrelevant" | "budget" | "unavailable";
        };
        /** @description 保留實際輸入版本及計量。重讀依當下權限重新裁切，撤權時封鎖舊輸入，預算不足不得截斷必要內容。 */
        ContextSnapshot: {
            versionId: components["schemas"]["SdlcId"];
            revision: components["schemas"]["SdlcRevision"];
            /** Format: date-time */
            capturedAt: string;
            expected: components["schemas"]["DispatchContext"];
            attemptId: components["schemas"]["SdlcId"];
            reservationId: components["schemas"]["SdlcId"];
            budget: components["schemas"]["ContextBudget"];
            used: components["schemas"]["TokenAllocation"];
            totalTokens: number;
            entries: components["schemas"]["ContextEntry"][];
            /** @enum {unknown} */
            state: "ready" | "blocked";
            blockers: components["schemas"]["ContextBlocker"][];
        };
        /** @description 依修訂排序，原執行清單唯讀。補充只產生新的評估。 */
        RunContextHistory: {
            runId: components["schemas"]["SdlcId"];
            versions: components["schemas"]["ContextSnapshot"][];
        };
        /** @description 逐一重驗補充來源及執行狀態。禁止修改歷史輸入，續做須另走派工。 */
        SupplementRunContext: {
            expected: components["schemas"]["DispatchContext"];
            attemptId: components["schemas"]["SdlcId"];
            baseVersionId: components["schemas"]["SdlcId"];
            sources: components["schemas"]["SourceList"];
            reason: string;
        };
        /** @description 同一份結構產生人讀 Markdown 與機器交接。決策只含業務理由。檔案、分支與提交依來源權限裁切。 */
        HandoffContent: {
            goal: string;
            done: string[];
            remaining: string[];
            decisions: string[];
            files: string[];
            branches: string[];
            commits: string[];
            environment: string;
            artifacts: components["schemas"]["ContextSource"][];
            verification: string[];
            blockers: string[];
            openQuestions: string[];
            nextSteps: string[];
            sources: components["schemas"]["SourceList"];
        };
        /** @description 保存限有效執行權。重建限獲授權查核者，先對帳再取最近可信進度與證據，禁止自填停止、回收或查證結果。 */
        RecordRunHandoff: {
            /** @constant */
            action: "save";
            expected: components["schemas"]["DispatchContext"];
            attemptId: components["schemas"]["SdlcId"];
            contextVersionId: components["schemas"]["SdlcId"];
            /** @enum {unknown} */
            trigger: "finish" | "pause" | "reassign" | "session_switch";
            content: components["schemas"]["HandoffContent"];
        } | {
            /** @constant */
            action: "rebuild";
            expected: components["schemas"]["DispatchContext"];
            attemptId: components["schemas"]["SdlcId"];
            contextVersionId: components["schemas"]["SdlcId"];
            runRevision: components["schemas"]["SdlcRevision"];
        };
        /** @description 中斷重建須引用同次執行最新可信證據，無證據時保持待查。 */
        HandoffVersion: {
            versionId: components["schemas"]["SdlcId"];
            revision: components["schemas"]["SdlcRevision"];
            /** Format: date-time */
            createdAt: string;
            contextVersionId: components["schemas"]["SdlcId"];
            runRevision: components["schemas"]["SdlcRevision"];
            /** @enum {unknown} */
            trigger: "finish" | "pause" | "reassign" | "session_switch" | "interruption";
            checkpointId?: components["schemas"]["SdlcId"];
            latestEvidenceId?: components["schemas"]["SdlcId"];
            content: components["schemas"]["HandoffContent"];
        };
        /** @description 失權不回傳交接內容。停止查核沿用 S6，交接本身不授予續做或重派權。 */
        RunHandoffView: {
            runId: components["schemas"]["SdlcId"];
            attemptId: components["schemas"]["SdlcId"];
            expected: components["schemas"]["DispatchContext"];
            /** @enum {unknown} */
            status: "empty" | "available" | "restricted";
            handoff?: components["schemas"]["HandoffVersion"];
            stop?: components["schemas"]["StopCheck"];
        };
        /** @enum {unknown} */
        ContextBlocker: "rule_conflict" | "revoked_rule" | "missing_skill" | "required_overflow" | "source_denied" | "stale_input" | "budget_exhausted" | "reconciliation";
        /** @description 工作區預設與節點覆寫受上層限制，採用時凍結有效值。短租期須長於連失查證窗，警告早於停損。受理起算硬期限，僅有效心跳可續至伺服器現在加短租期與硬期限較早者。 */
        RunPolicy: {
            /** @default 30 */
            heartbeatSeconds: number;
            /** @default 3 */
            missedHeartbeats: number;
            /** @default 120 */
            leaseSeconds: number;
            /** @default 600 */
            warnSeconds: number;
            /** @default 1200 */
            stallSeconds: number;
            /** @default 3600 */
            timeoutSeconds: number;
            /** @default 2 */
            maxRetries: number;
            /** @default 3 */
            sameErrorLimit: number;
            unchangedFailureLimit: components["schemas"]["SdlcRevision"];
            roundTripLimit: components["schemas"]["SdlcRevision"];
            toolLimit: components["schemas"]["SdlcRevision"];
            maxDepth: number;
            tokenLimit: number;
            costLimitMicros: number;
        };
        /** @enum {unknown} */
        RunState: "reserved" | "sent_unknown" | "running" | "warning" | "probing" | "verifying" | "stopping" | "pending" | "released";
        /** @enum {unknown} */
        RunAction: "pause" | "stop" | "reconcile" | "reassign";
        /** @description 僅受信合成轉接器回報。證據為受控參照，查證及回收須綁定伺服器已發出的查核，均不直接授權釋放。 */
        RunSignal: {
            /** @constant */
            kind: "heartbeat";
        } | {
            /** @constant */
            kind: "progress";
            /** @enum {unknown} */
            source: "stage" | "tool" | "test" | "artifact" | "checkpoint";
            evidenceId: components["schemas"]["SdlcId"];
        } | {
            /** @constant */
            kind: "result";
            /** @enum {unknown} */
            result: "COMPLETED" | "NEEDS_INPUT" | "NEEDS_DECISION" | "NEEDS_APPROVAL" | "BLOCKED" | "VALIDATION_FAILED" | "FAILED" | "CANCELLED";
            reasonId: components["schemas"]["SdlcId"];
            evidenceId: components["schemas"]["SdlcId"];
            receiptId: components["schemas"]["SdlcId"];
        } | {
            /** @constant */
            kind: "error";
            errorId: components["schemas"]["SdlcId"];
            evidenceId: components["schemas"]["SdlcId"];
        } | {
            /** @constant */
            kind: "probe";
            queryId: components["schemas"]["SdlcId"];
            /** @enum {unknown} */
            status: "running" | "completed" | "stopped" | "unknown";
            evidenceId: components["schemas"]["SdlcId"];
        } | {
            /** @constant */
            kind: "cleanup";
            queryId: components["schemas"]["SdlcId"];
            stopReceiptId: components["schemas"]["SdlcId"];
            releaseReceiptId: components["schemas"]["SdlcId"];
            reconciliationId: components["schemas"]["SdlcId"];
        };
        /** @description 租約識別不作憑證。原嘗試序號嚴格遞增，舊租約僅可在獨立查核權限下提交 probe 或 cleanup 證據，不續租、不採用過期成果。 */
        ReportRunEvent: {
            /** @constant */
            synthetic: true;
            expected: components["schemas"]["DispatchContext"];
            reservation: components["schemas"]["ClaimReservation"];
            leaseId: components["schemas"]["SdlcId"];
            sequence: components["schemas"]["SdlcRevision"];
            signal: components["schemas"]["RunSignal"];
        };
        /** @description 只受理人工意圖。先封鎖再請求停止，查核不派工。重派須依 S5 另建嘗試。 */
        ControlRun: {
            /** @constant */
            synthetic: true;
            expected: components["schemas"]["DispatchContext"];
            attemptId: components["schemas"]["SdlcId"];
            action: components["schemas"]["RunAction"];
        };
        /** @description 累計值由服務端核算，未知用量或餘額省略，不補零。 */
        RunUsage: {
            elapsedSeconds: number;
            humanWaitSeconds: number;
            retries: number;
            reassignments: number;
            sameErrors: number;
            unchangedFailures: number;
            roundTrips: number;
            toolCalls: number;
            depth: number;
            tokens?: number;
            costMicros?: number;
            remainingTokens?: number;
            remainingCostMicros?: number;
            /** @constant */
            controlModelCalls: 0;
        };
        /** @description 伺服器持久時間。無心跳或有效進展時分別由開始時間起算。重啟、查證、重播不得展延。 */
        RunClock: {
            /** Format: date-time */
            startedAt: string;
            /** Format: date-time */
            deadlineAt: string;
            /** Format: date-time */
            leaseExpiresAt: string;
            /** Format: date-time */
            probeAt: string;
            /** Format: date-time */
            warnAt: string;
            /** Format: date-time */
            stallAt: string;
            /** Format: date-time */
            lastHeartbeatAt?: string;
            /** Format: date-time */
            lastProgressAt?: string;
        };
        RunIncident: {
            /** @enum {unknown} */
            code: "TIMEOUT" | "STALLED" | "CONNECTION_LOST" | "BUDGET_EXCEEDED";
            reason: string;
        } & ({
            /** @constant */
            code?: "TIMEOUT";
            /** @constant */
            reason?: "deadline";
        } | {
            /** @constant */
            code?: "CONNECTION_LOST";
            /** @enum {unknown} */
            reason?: "missed_heartbeats" | "lease_expired";
        } | {
            /** @constant */
            code?: "STALLED";
            /** @enum {unknown} */
            reason?: "no_progress" | "repeated_error" | "unchanged_test" | "round_trips";
        } | {
            /** @constant */
            code?: "BUDGET_EXCEEDED";
            /** @enum {unknown} */
            reason?: "tools" | "depth" | "retries" | "tokens" | "cost";
        });
        /** @description 原預留及造訪供定位。待查留原列，僅已核銷且重新驗權通過才可重派。 */
        RunSummary: {
            /** @constant */
            synthetic: true;
            context: components["schemas"]["DispatchContext"];
            reservation: components["schemas"]["ClaimReservation"];
            revision: components["schemas"]["SdlcRevision"];
            state: components["schemas"]["RunState"];
            /** @enum {unknown} */
            health: "online" | "busy" | "offline" | "unknown" | "revoked";
            usage: components["schemas"]["RunUsage"];
            clock?: components["schemas"]["RunClock"];
            incident?: components["schemas"]["RunIncident"];
            decision?: components["schemas"]["DecisionRef"];
            stop?: components["schemas"]["StopCheck"];
            allowedActions: components["schemas"]["RunAction"][];
        } & (unknown & unknown & unknown & unknown);
        /** @description 只投影可見實例及負載，不列出其他執行內容。服務在線不代表執行仍存活。 */
        RunInstance: {
            instanceId: components["schemas"]["SdlcId"];
            /** @enum {unknown} */
            health: "online" | "busy" | "offline" | "unknown" | "revoked";
            capacity: components["schemas"]["SdlcRevision"];
            reserved: number;
        };
        /** @description 未取得預留的排隊項目沒有執行識別，與已預留嘗試分列。 */
        RunList: {
            instances: components["schemas"]["RunInstance"][];
            runs: components["schemas"]["RunSummary"][];
            queued: components["schemas"]["DispatchContext"][];
        };
        RunTimelineEvent: {
            revision: components["schemas"]["SdlcRevision"];
            /** Format: date-time */
            recordedAt: string;
            /** @constant */
            kind: "report";
            sequence: components["schemas"]["SdlcRevision"];
            signal: components["schemas"]["RunSignal"];
            effectiveProgress: boolean;
        } | {
            revision: components["schemas"]["SdlcRevision"];
            /** Format: date-time */
            recordedAt: string;
            /** @enum {unknown} */
            kind: "warning" | "restart_reconcile" | "fenced" | "stop_requested" | "released";
            evidenceId: components["schemas"]["SdlcId"];
        } | {
            revision: components["schemas"]["SdlcRevision"];
            /** Format: date-time */
            recordedAt: string;
            /** @constant */
            kind: "notified";
            /** @enum {unknown} */
            reason: "no_progress" | "reconciliation_required" | "human_required";
            notificationId: components["schemas"]["SdlcId"];
        } | {
            revision: components["schemas"]["SdlcRevision"];
            /** Format: date-time */
            recordedAt: string;
            /** @enum {unknown} */
            kind: "probe_requested" | "cleanup_requested";
            queryId: components["schemas"]["SdlcId"];
        } | {
            revision: components["schemas"]["SdlcRevision"];
            /** Format: date-time */
            recordedAt: string;
            /** @constant */
            kind: "incident";
            incident: components["schemas"]["RunIncident"];
        } | {
            revision: components["schemas"]["SdlcRevision"];
            /** Format: date-time */
            recordedAt: string;
            /** @constant */
            kind: "control";
            action: components["schemas"]["RunAction"];
        };
        /** @description 依 revision 遞增。leaseId 僅原受信轉接器可見。最新有效證據供中斷交接，重讀時逐項重驗來源。 */
        RunDetail: {
            run: components["schemas"]["RunSummary"];
            policy: components["schemas"]["RunPolicy"];
            lastSequence: number;
            events: components["schemas"]["RunTimelineEvent"][];
            leaseId?: components["schemas"]["SdlcId"];
            latestEvidenceId?: components["schemas"]["SdlcId"];
        };
        RunOutcome: {
            run: components["schemas"]["RunSummary"];
            receipt: components["schemas"]["SdlcReceipt"];
        };
        /** @description 連同工作區及相同刷新範圍去重。啟用及定期探索，心跳與通知僅更新可用性，派工只刷新必要的過期候選。 */
        AgentCatalogKey: {
            connectionId: components["schemas"]["SdlcId"];
            bindingVersion: components["schemas"]["SdlcRevision"];
        };
        /** @description 合成轉接器只使用明示能力。查詢、取消與訂閱互不推定，取消不代表停止。無查詢能力且受理不明轉人工查核。 */
        AdapterCapabilities: {
            /** @enum {unknown} */
            channel: "corgi" | "a2a_1.0" | "mcp" | "bridge";
            /** @enum {unknown} */
            handshake: "push" | "pull";
            dynamicSkills: boolean;
            query: boolean;
            cancel: boolean;
            subscribe: boolean;
            heartbeat: boolean;
        };
        /** @description 個別端點獨立逾時與退避，目錄命中仍重驗權限。 */
        AgentDiscovery: {
            key: components["schemas"]["AgentCatalogKey"];
            adapter: components["schemas"]["AdapterCapabilities"];
            /** @enum {unknown} */
            state: "never" | "syncing" | "ready" | "stale" | "failed" | "timeout";
            /** Format: date-time */
            lastSuccessAt?: string;
            /** Format: date-time */
            validUntil?: string;
        };
        DispatchRole: {
            key: components["schemas"]["WorkflowNodeId"];
            name: string;
            capabilities: string[];
            tools: string[];
        };
        /** @description 個人所有人取自登入身分，工作區核准後仍逐次驗雙方權限。組織共用須另有授權。 */
        DispatchDefinition: {
            definitionId: components["schemas"]["SdlcId"];
            name: string;
            roles: components["schemas"]["WorkflowNodeId"][];
            /** @enum {unknown} */
            scope: "organization" | "workspace" | "personal";
            ownerId?: components["schemas"]["SdlcId"];
            /** @enum {unknown} */
            approval: "pending" | "approved" | "rejected" | "revoked";
        };
        DispatchInstance: {
            instanceId: components["schemas"]["SdlcId"];
            definitionId: components["schemas"]["SdlcId"];
            key: components["schemas"]["AgentCatalogKey"];
            /** @enum {unknown} */
            status: "online" | "offline" | "unknown" | "revoked";
            capacity: components["schemas"]["SdlcRevision"];
            reserved: number;
            installedSkillVersionIds: components["schemas"]["SdlcIds"];
            capabilities: string[];
            tools: string[];
            priority: number;
        };
        /** @description 組織上限唯讀。先驗權限、資料層級、外送、能力、技能與容量，再依策略排序。預設依延續性、優先序與負載。 */
        DispatchPolicy: {
            runPolicy?: components["schemas"]["RunPolicy"];
            /** @enum {unknown} */
            strategy: "default" | "priority" | "load" | "capability" | "cost" | "continuity";
            organizationConcurrency: components["schemas"]["SdlcRevision"];
            organizationCostMicros: number;
            workspaceConcurrency: components["schemas"]["SdlcRevision"];
            workspaceTokens: number;
            workspaceCostMicros: number;
            itemSeconds: components["schemas"]["SdlcRevision"];
            itemCostMicros: number;
        };
        WorkspaceDispatchPolicy: {
            runPolicy?: components["schemas"]["RunPolicy"];
            /** @enum {unknown} */
            strategy: "default" | "priority" | "load" | "capability" | "cost" | "continuity";
            workspaceConcurrency: components["schemas"]["SdlcRevision"];
            workspaceTokens: number;
            workspaceCostMicros: number;
            itemSeconds: components["schemas"]["SdlcRevision"];
            itemCostMicros: number;
        };
        /** @description 對應同一流程草稿 AI 節點。正式快照不可變。自動轉派預設關閉。L0 禁拆分，L1 僅提案，L2 依規則委派，L3 可調整相依。所有子項回到 Airedale，超深度交人工。 */
        StageDispatch: {
            runPolicy?: components["schemas"]["RunPolicy"];
            nodeId: components["schemas"]["WorkflowNodeId"];
            roles: components["schemas"]["WorkflowNodeId"][];
            skillVersionIds: components["schemas"]["SdlcIds"];
            definitionId?: components["schemas"]["SdlcId"];
            /** @enum {unknown} */
            mode: "push" | "pull" | "manual" | "hybrid";
            autoReassign: boolean;
            timeoutSeconds: components["schemas"]["SdlcRevision"];
            maxRetries: number;
            /** @enum {unknown} */
            delegation: "L0" | "L1" | "L2" | "L3";
            maxDepth: number;
        };
        /** @description 指定階段的篩選快照，不能代替認領。只能動態載入已核准啟用的指定版本，否則須預裝相同版本。 */
        StageEligibility: {
            nodeId: components["schemas"]["WorkflowNodeId"];
            instanceId: components["schemas"]["SdlcId"];
            eligible: boolean;
            reasons: components["schemas"]["DispatchBlocker"][];
            missingSkillVersionIds: components["schemas"]["SdlcIds"];
        } & unknown;
        /** @description ETag 涵蓋同一工作區草稿、目錄、審查與政策版本。工程師僅見獲准的個人資源。 */
        AgentResources: {
            /** @constant */
            synthetic: true;
            draftRevision: components["schemas"]["SdlcRevision"];
            roles: components["schemas"]["DispatchRole"][];
            definitions: components["schemas"]["DispatchDefinition"][];
            instances: components["schemas"]["DispatchInstance"][];
            catalogs: components["schemas"]["AgentDiscovery"][];
            stages: components["schemas"]["StageDispatch"][];
            eligibility: components["schemas"]["StageEligibility"][];
            policy: components["schemas"]["DispatchPolicy"];
        };
        AgentImpact: {
            previewId: components["schemas"]["SdlcId"];
            /** Format: date-time */
            expiresAt: string;
            affectedNodes: components["schemas"]["WorkflowNodeId"][];
            candidates: components["schemas"]["StageEligibility"][];
            affectedWorkItemIds: components["schemas"]["SdlcIds"];
            lostCapabilities: string[];
            receipt: components["schemas"]["SdlcReceipt"];
        };
        /** @description 限原預覽者。逐項重驗變更內容、草稿與受影響資源，過期拒絕，不自動改寫在途工作。 */
        ConfirmAgentChange: {
            previewId: components["schemas"]["SdlcId"];
            /** @constant */
            confirmed: true;
        };
        AppliedAgentChange: {
            previewId: components["schemas"]["SdlcId"];
            resourceId: components["schemas"]["SdlcId"];
            receipt: components["schemas"]["SdlcReceipt"];
        };
        /** @description instructions 為 SKILL.md，參考文件與腳本只收受控參照，不執行。每次編輯產生新版本並重新審查。 */
        SkillDraft: {
            skillKey: components["schemas"]["WorkflowNodeId"];
            name: string;
            purpose: string;
            version: string;
            /** @enum {unknown} */
            source: "workspace" | "organization" | "external";
            sourceRef: string;
            instructions: string;
            references: string[];
            scripts: string[];
            tools: string[];
            capabilities: string[];
            roles: components["schemas"]["WorkflowNodeId"][];
            stages: components["schemas"]["WorkflowNodeId"][];
            expectedInput: string;
            expectedOutput: string;
            previousVersionId?: components["schemas"]["SdlcId"];
        };
        /** @description skillVersionId 與 S3 workflow_resource_versions 同一 UUIDv7，kind=skill。核准啟用才 active，撤銷立即 revoked，不允許原版復活。 */
        SkillVersion: {
            skillVersionId: components["schemas"]["SdlcId"];
            draft: components["schemas"]["SkillDraft"];
            /** @enum {unknown} */
            review: "pending" | "approved" | "rejected" | "revoked";
            enabled: boolean;
            reviewEvidenceId?: components["schemas"]["SdlcId"];
            compatibleInstanceIds: components["schemas"]["SdlcIds"];
            usedByDefinitionIds: components["schemas"]["SdlcIds"];
            workflowVersionIds: components["schemas"]["SdlcIds"];
        };
        SkillCatalog: {
            items: components["schemas"]["SkillVersion"][];
        };
        CreatedSkillVersion: {
            skill: components["schemas"]["SkillVersion"];
            receipt: components["schemas"]["SdlcReceipt"];
        } & {
            skill: {
                /** @constant */
                review?: "pending";
                /** @constant */
                enabled?: false;
                reviewEvidenceId?: never;
            };
        };
        BindingTrial: {
            /** @constant */
            synthetic: true;
            nodeId: components["schemas"]["WorkflowNodeId"];
            instanceId: components["schemas"]["SdlcId"];
            /** @enum {unknown} */
            sampleId: "synthetic_basic" | "synthetic_deep";
        };
        AgentTrialReport: {
            /** @constant */
            synthetic: true;
            eligibility: components["schemas"]["StageEligibility"];
            /** @constant */
            controlModelCalls: 0;
            receipt: components["schemas"]["SdlcReceipt"];
        };
        /** @enum {unknown} */
        DispatchBlocker: "unauthorized" | "unapproved" | "offline" | "stale" | "timeout" | "role" | "missing_skill" | "revoked_skill" | "capability" | "tool" | "data_level" | "egress" | "capacity" | "budget" | "depth" | "business" | "reconciliation";
        /** @description 個人登記只允許工程師本人且初始待審。其餘限真人工作區管理員。角色與階段共用流程草稿，組織上限不得變更。審查證據由服務端查驗來源與安全檢查。 */
        AgentChange: {
            /** @constant */
            action: "bind_agent";
            definitionId: components["schemas"]["SdlcId"];
            key: components["schemas"]["AgentCatalogKey"];
            capacity: components["schemas"]["SdlcRevision"];
            priority: number;
        } | {
            /** @constant */
            action: "register_personal";
            name: string;
            roles: components["schemas"]["WorkflowNodeId"][];
            key: components["schemas"]["AgentCatalogKey"];
        } | {
            /** @enum {unknown} */
            action: "approve_agent" | "reject_agent" | "revoke_agent";
            definitionId: components["schemas"]["SdlcId"];
            reason: string;
        } | {
            /** @constant */
            action: "save_role";
            role: components["schemas"]["DispatchRole"];
        } | {
            /** @constant */
            action: "bind_stage";
            stage: components["schemas"]["StageDispatch"];
            draftRevision: components["schemas"]["SdlcRevision"];
        } | {
            /** @constant */
            action: "set_policy";
            policy: components["schemas"]["WorkspaceDispatchPolicy"];
        } | {
            /** @enum {unknown} */
            action: "approve_skill" | "reject_skill";
            skillVersionId: components["schemas"]["SdlcId"];
            reviewEvidenceId: components["schemas"]["SdlcId"];
            reason: string;
        } | {
            /** @enum {unknown} */
            action: "enable_skill" | "revoke_skill";
            skillVersionId: components["schemas"]["SdlcId"];
            reason: string;
        };
        /** @description 必須比對原單版本、當前項目及造訪，拒絕接手、失權、結案或過期輸入。 */
        DispatchContext: {
            ticket: components["schemas"]["TicketWorkflow"];
            current: components["schemas"]["WorkItemVersion"];
        };
        /** @description 混合節點允許多種來源競爭，實際一次只有一種。Push 限調度端，Pull 限該實例，指定限有權工程師。能力、技能、容量、費用和拆分深度由服務端重算。 */
        ClaimWorkItem: {
            /** @constant */
            synthetic: true;
            expected: components["schemas"]["DispatchContext"];
            /** @enum {unknown} */
            mode: "push" | "pull" | "manual";
            instanceId: components["schemas"]["SdlcId"];
            key: components["schemas"]["AgentCatalogKey"];
        };
        /** @description 同一工作項目僅一份有效執行權，與容量、額度、版本、稽核及待送事件同交易。送前重驗，不持鎖等待網路。 */
        ClaimReservation: {
            runId: components["schemas"]["SdlcId"];
            attemptId: components["schemas"]["SdlcId"];
            reservationId: components["schemas"]["SdlcId"];
            instanceId: components["schemas"]["SdlcId"];
            key: components["schemas"]["AgentCatalogKey"];
            skillVersionIds: components["schemas"]["SdlcIds"];
            ruleVersionIds?: components["schemas"]["SdlcIds"];
            contextVersionId?: components["schemas"]["SdlcId"];
        };
        /** @description 僅明確未送可釋放預留。忙碌排隊，無合格者、業務判斷或超限轉人工。 */
        ClaimDecision: {
            /** @enum {unknown} */
            state: "reserved" | "queued" | "manual";
            reservation?: components["schemas"]["ClaimReservation"];
            reason?: components["schemas"]["DispatchBlocker"];
        } & ({
            /** @constant */
            state: "reserved";
            reservation: components["schemas"]["ClaimReservation"];
            reason?: never;
        } | {
            /** @constant */
            state: "queued";
            /** @enum {unknown} */
            reason: "capacity" | "timeout";
            reservation?: never;
        } | {
            /** @constant */
            state: "manual";
            reason: components["schemas"]["DispatchBlocker"];
            reservation?: never;
        });
        ClaimOutcome: {
            decision: components["schemas"]["ClaimDecision"];
            receipt: components["schemas"]["SdlcReceipt"];
        };
        /** @description 同一嘗試由 Push 回執或受信 Pull 確認。受理版本及外部工作識別僅於查證受理時提供。 */
        AdapterAcceptance: {
            attemptId: components["schemas"]["SdlcId"];
            instanceId: components["schemas"]["SdlcId"];
            reservationId: components["schemas"]["SdlcId"];
            key: components["schemas"]["AgentCatalogKey"];
            /** @enum {unknown} */
            state: "accepted" | "sent_unknown";
            externalWorkId?: string;
            acceptanceVersion?: components["schemas"]["SdlcRevision"];
        } & ({
            /** @constant */
            state: "accepted";
            externalWorkId: string;
            acceptanceVersion: components["schemas"]["SdlcRevision"];
        } | {
            /** @constant */
            state: "sent_unknown";
            externalWorkId?: never;
            acceptanceVersion?: never;
        });
        ConfirmAcceptance: {
            /** @constant */
            synthetic: true;
            expected: components["schemas"]["DispatchContext"];
            acceptance: components["schemas"]["AdapterAcceptance"];
        };
        AcceptanceOutcome: {
            acceptance: components["schemas"]["AdapterAcceptance"];
            receipt: components["schemas"]["SdlcReceipt"];
        };
        /** @description ETag 涵蓋造訪、政策、綁定與嘗試。未受理不可視為執行中。結果不明保留原預留，依查詢能力對帳或人工查核。 */
        ClaimView: {
            contextBlockers?: components["schemas"]["ContextBlocker"][];
            /** @constant */
            synthetic: true;
            context: components["schemas"]["DispatchContext"];
            candidates: components["schemas"]["StageEligibility"][];
            decision?: components["schemas"]["ClaimDecision"];
            acceptance?: components["schemas"]["AdapterAcceptance"];
        } & unknown;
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
        SwitchWorkspaceInput: {
            /** Format: uuid */
            workspaceId: string;
        };
        /** @description 未選工作區時省略 organizationId 與 workspaceId，選定後或工作區限定憑證須同時回傳兩者。 */
        Principal: {
            /** Format: uuid */
            userId: string;
            /** Format: uuid */
            organizationId?: string;
            /** Format: uuid */
            workspaceId?: string;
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
            publicReporting?: boolean;
            /** Format: uuid */
            defaultProductId?: string;
            /** @default true */
            autoTriage: boolean;
            confirmationPolicy?: {
                /**
                 * @default [
                 *       3,
                 *       7
                 *     ]
                 */
                reminderDays: number[];
                /** @default 14 */
                expireAfterDays: number | null;
            };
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
            publicReporting?: boolean;
            /** Format: uuid */
            defaultProductId?: string;
            /** @default true */
            autoTriage: boolean;
            confirmationPolicy?: {
                /**
                 * @default [
                 *       3,
                 *       7
                 *     ]
                 */
                reminderDays: number[];
                /** @default 14 */
                expireAfterDays: number | null;
            };
        };
        UpdateWorkspace: {
            name: string;
            /** @enum {string} */
            state: "active" | "disabled";
            publicReporting?: boolean;
            /** Format: uuid */
            defaultProductId?: string;
            /** @default true */
            autoTriage: boolean;
            confirmationPolicy?: {
                /**
                 * @default [
                 *       3,
                 *       7
                 *     ]
                 */
                reminderDays: number[];
                /** @default 14 */
                expireAfterDays: number | null;
            };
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
            scopes: ("tickets:read" | "tickets:write" | "mcp")[];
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
            scopes: ("inspection:read" | "inspection:reply" | "inspection:confirm")[];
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
            scopes: ("tickets:read" | "tickets:write" | "mcp")[];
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
            scopes: ("inspection:read" | "inspection:reply" | "inspection:confirm")[];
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
            kind: "jira" | "gitlab" | "git" | "llm" | "mcp" | "bridge" | "corgi" | "a2a" | "whippet";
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
            kind: "jira" | "gitlab" | "git" | "llm" | "mcp" | "bridge" | "corgi" | "a2a" | "whippet";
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
            kind: "jira" | "gitlab" | "git" | "whippet";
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
        /** @description 使用授權組織連線與專案。autoTriage 只限制流程允許的初判，不能覆蓋入口。歷史匯入不建首卡或派工。 */
        SourceInput: {
            /**
             * Format: uuid
             * @description 組織連線 ID，與 projectRef 一起解析本工作區有效授權
             */
            connectionRef: string;
            projectRef: string;
            /** @enum {string} */
            mode: "webhook" | "api" | "hybrid";
            trigger: components["schemas"]["SourceTrigger"];
            permissions: components["schemas"]["SourcePermissions"];
            filters?: components["schemas"]["SourceFilters"];
            native: components["schemas"]["NativeSource"];
            intervalSeconds?: number;
            enabled?: boolean;
            autoTriage?: boolean;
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
            autoTriage?: boolean;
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
            kind: "jira" | "gitlab";
            /** Format: uuid */
            grantId: string;
            /**
             * Format: uuid
             * @description 組織連線 ID，與 projectRef 一起解析本工作區有效授權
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
        } & ({
            native: Record<string, never>;
        } & unknown));
        SourceSummary: {
            /** Format: uuid */
            connectionId: string;
            /** @enum {string} */
            kind: "builtin" | "jira" | "gitlab";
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
            delivery?: components["schemas"]["TicketDelivery"];
            /** Format: uuid */
            ticketId: string;
            displayKey: string;
            summary: string;
            /** @enum {string} */
            sourceKind: "builtin" | "jira" | "gitlab";
            /** @enum {string} */
            sourceState: "open" | "closed" | "reopened" | "deleted";
            sourceRevision: string;
            inputRevision: string;
            controlVersion: number;
            round: number;
            /** @enum {string} */
            progress: "received" | "analysis" | "waiting_input" | "waiting_review" | "manual" | "repair" | "verification" | "waiting_confirmation" | "completed";
            /** @enum {string} */
            control: "active" | "paused" | "awaiting_human" | "manual_takeover" | "blocked";
            /** Format: date-time */
            updatedAt: string;
            allowedActions: ("assign" | "claim" | "handoff" | "guide" | "takeover" | "return_ai" | "pause" | "cancel" | "reconcile" | "retry" | "analyze" | "approve" | "reject" | "request_changes" | "close" | "reopen" | "share" | "request_confirmation" | "classify" | "help" | "resolved" | "unresolved" | "reply" | "supplement")[];
            /** Format: uuid */
            assigneeId?: string;
            /** Format: uuid */
            productId?: string;
            unread?: boolean;
            attachmentCount?: number;
            messageCount?: number;
            version?: string;
            /** @enum {string} */
            status?: "new" | "open" | "in_progress" | "waiting" | "resolved" | "closed" | "cancelled";
            source?: components["schemas"]["ExternalReference"];
        } & (unknown & unknown & unknown & unknown);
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
            /** @enum {string} */
            control: "active" | "paused" | "awaiting_human" | "manual_takeover" | "blocked";
            /** @enum {string} */
            progress: "received" | "analysis" | "waiting_input" | "waiting_review" | "manual" | "repair" | "verification" | "waiting_confirmation" | "completed";
            controlVersion: number;
            round: number;
        };
        /** @description 依原單、輪次、輸入版本、階段與目標去重。leased 表示領件，須有執行證據才投影 running。 */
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
            controlVersion: number;
            round: number;
            target: string;
        };
        /** @description 依操作 ID 查詢。重驗主體與原目標，不回原文、操作鍵或租約。已提交未 ACK 只重放原收據。 */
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
            /** Format: uuid */
            receiptId: string;
            recovery?: components["schemas"]["Recovery"];
        } & ({
            /** @enum {unknown} */
            state?: "pending" | "reconciling";
            recovery: {
                /** @enum {unknown} */
                phase?: "claimed" | "sent_unknown" | "stopping";
            };
        } | {
            /** @constant */
            state?: "recorded";
            recovery?: {
                /** @constant */
                phase?: "committed_unacked";
            };
        } | {
            /** @constant */
            state?: "accepted";
            recovery?: never;
        } | {
            /** @constant */
            state?: "failed";
            recovery?: {
                /** @enum {unknown} */
                phase?: "not_sent" | "released";
            };
        });
        SourcePage: {
            items: components["schemas"]["Source"][];
            nextCursor: string | null;
        };
        SourceSummaryPage: {
            items: components["schemas"]["SourceSummary"][];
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
        ReportingReceipt: {
            /** Format: uuid */
            operationId: string;
            /** Format: uuid */
            resourceId: string;
            /** @enum {unknown} */
            state: "accepted" | "recorded" | "reconciling";
        };
        ReportingCredential: {
            accessToken: string;
            /** Format: date-time */
            expiresAt: string;
        };
        ReportingReport: components["schemas"]["DirectReport"];
        ReportingMessage: {
            /** Format: uuid */
            commentId: string;
            revision: string;
            authorRef: string;
            authorName: string;
            /** Format: date-time */
            occurredAt: string;
            /** @enum {string} */
            authorKind: "reporter" | "team" | "agent" | "service" | "system";
            /** @enum {string} */
            visibility: "public" | "internal";
            body: string;
            attachmentIds: string[];
            /** Format: uuid */
            operationId?: string;
            /** @enum {string} */
            origin: "ai_generated" | "ai_confirmed" | "ai_assisted" | "human";
        };
        ReportingEditMessage: {
            body: string;
        };
        ReportingUploadInput: {
            name: string;
            size: number;
            mediaType: string;
            digest: string;
        };
        ReportingUpload: {
            /** Format: uuid */
            attachmentId: string;
            uploadToken: string;
            /** Format: date-time */
            expiresAt: string;
        };
        ReportingUploadState: {
            /** Format: uuid */
            attachmentId: string;
            /** @enum {string} */
            state: "pending" | "available" | "quarantined" | "failed";
            /** Format: date-time */
            expiresAt: string;
        };
        ReportingCompleteUpload: {
            digest: string;
        };
        ReportingAttachment: {
            /** Format: uuid */
            attachmentId: string;
            revision: string;
            name: string;
            mediaType: string;
            size: number;
            authorRef: string;
            /** @enum {string} */
            visibility: "public" | "internal";
            /** Format: uuid */
            commentId?: string;
            /** Format: uuid */
            draftId?: string;
            caption?: string;
        };
        ReportingDraftInput: {
            body: string;
            attachmentIds: string[];
        };
        ReportingDraft: {
            /** @enum {string} */
            origin: "ai_generated" | "ai_confirmed" | "ai_assisted" | "human";
            /** Format: uuid */
            draftId: string;
            body: string;
            attachmentIds: string[];
            authorRef: string;
            authorName: string;
            /** Format: date-time */
            occurredAt: string;
            revision: string;
            /** @enum {string} */
            state: "draft";
        };
        ReportingDraftAction: {
            /** @enum {string} */
            action: "publish" | "discard";
        };
        ReportingReadPosition: {
            /** Format: date-time */
            through: string;
        };
        ReportingHandoff: {
            /** @enum {unknown} */
            scope?: "item" | "ticket";
            current?: components["schemas"]["WorkItemVersion"];
            decision?: components["schemas"]["DecisionRef"];
            runId?: components["schemas"]["SdlcId"];
            /** Format: uuid */
            handoffId: string;
            authorRef: string;
            authorName: string;
            /** Format: date-time */
            occurredAt: string;
            body: string;
            /** Format: uuid */
            assigneeId?: string;
        };
        ReportingAcceptance: {
            /** @description 僅 unresolved 可指定本單本輪可見的公開成果，伺服器重驗後對應內部退回範圍。 */
            publicResultIds?: components["schemas"]["SdlcIds"];
            /** @enum {string} */
            outcome: "resolved" | "unresolved" | "help";
            reporterRef: string;
            revision: string;
            /** Format: date-time */
            occurredAt: string;
            comment?: string;
        };
        ReportingInspection: {
            publicProgress?: components["schemas"]["PublicProgress"];
            /** Format: uuid */
            ticketId: string;
            displayKey: string;
            /** @enum {string} */
            status: "open" | "in_progress" | "waiting" | "resolved" | "closed" | "reopened";
            replyNeeded: boolean;
            /** Format: date-time */
            latestActivityAt: string;
            etag: string;
        };
        ReportingInspectionAction: {
            /** @enum {string} */
            action: "reply";
            body: string;
        } | {
            /** @enum {string} */
            action: "edit";
            /** Format: uuid */
            commentId: string;
            body: string;
        } | {
            /** @enum {string} */
            action: "withdraw";
            /** Format: uuid */
            commentId: string;
        } | {
            /** @enum {string} */
            action: "request_confirmation";
            body: string;
        };
        ReportingHandoffPage: {
            items: components["schemas"]["ReportingHandoff"][];
            nextCursor: string | null;
        };
        ReportingAcceptancePage: {
            items: components["schemas"]["ReportingAcceptance"][];
            nextCursor: string | null;
        };
        ReportingAttachmentPage: {
            items: components["schemas"]["ReportingAttachment"][];
            nextCursor: string | null;
        };
        ReportingDraftPage: {
            items: components["schemas"]["ReportingDraft"][];
            nextCursor: string | null;
        };
        ReportingInspectionPage: {
            items: components["schemas"]["ReportingInspection"][];
            nextCursor: string | null;
        };
        ReportingMcpRequest: {
            /** @enum {string} */
            jsonrpc: "2.0";
            id: string | number;
            /** @enum {string} */
            method: "initialize";
            params: {
                /** @enum {string} */
                protocolVersion: "2025-06-18";
                clientInfo: {
                    name: string;
                    version: string;
                };
                capabilities: Record<string, never>;
            };
        } | {
            /** @enum {string} */
            jsonrpc: "2.0";
            /** @enum {string} */
            method: "notifications/initialized";
            params?: Record<string, never>;
        } | {
            /** @enum {string} */
            jsonrpc: "2.0";
            id: string | number;
            /** @enum {string} */
            method: "tools/list";
        } | {
            /** @enum {string} */
            jsonrpc: "2.0";
            id: string | number;
            /** @enum {string} */
            method: "tools/call";
            params: {
                /** @enum {string} */
                name: "create_ticket";
                arguments: {
                    /** Format: uuid */
                    workspaceId: string;
                    idempotencyKey: string;
                    report: components["schemas"]["ReportingReport"];
                };
            } | {
                /** @enum {string} */
                name: "read_ticket";
                arguments: {
                    /** Format: uuid */
                    workspaceId: string;
                    /** Format: uuid */
                    ticketId: string;
                };
            } | {
                /** @enum {string} */
                name: "list_messages";
                arguments: {
                    /** Format: uuid */
                    workspaceId: string;
                    /** Format: uuid */
                    ticketId: string;
                    cursor?: string;
                    limit?: number;
                };
            } | {
                /** @enum {string} */
                name: "post_message";
                arguments: {
                    /** Format: uuid */
                    workspaceId: string;
                    /** Format: uuid */
                    ticketId: string;
                    idempotencyKey: string;
                    ifMatch: string;
                    body: string;
                    attachmentIds?: string[];
                };
            } | {
                /** @enum {string} */
                name: "edit_message";
                arguments: {
                    /** Format: uuid */
                    workspaceId: string;
                    /** Format: uuid */
                    ticketId: string;
                    idempotencyKey: string;
                    ifMatch: string;
                    /** Format: uuid */
                    commentId: string;
                    body: string;
                };
            } | {
                /** @enum {string} */
                name: "withdraw_message";
                arguments: {
                    /** Format: uuid */
                    workspaceId: string;
                    /** Format: uuid */
                    ticketId: string;
                    idempotencyKey: string;
                    ifMatch: string;
                    /** Format: uuid */
                    commentId: string;
                };
            } | {
                /** @enum {string} */
                name: "request_confirmation";
                arguments: {
                    /** Format: uuid */
                    workspaceId: string;
                    /** Format: uuid */
                    ticketId: string;
                    idempotencyKey: string;
                    ifMatch: string;
                    body: string;
                };
            } | {
                /** @enum {string} */
                name: "accept_ticket";
                arguments: {
                    /** Format: uuid */
                    workspaceId: string;
                    /** Format: uuid */
                    ticketId: string;
                    idempotencyKey: string;
                    ifMatch: string;
                    acceptance: components["schemas"]["AcceptanceInput"];
                };
            } | {
                /** @enum {string} */
                name: "supplement_ticket";
                arguments: {
                    /** Format: uuid */
                    workspaceId: string;
                    /** Format: uuid */
                    ticketId: string;
                    idempotencyKey: string;
                    ifMatch: string;
                    body: string;
                    attachmentIds?: string[];
                };
            };
        };
        ReportingMcpResponse: {
            /** @enum {string} */
            jsonrpc: "2.0";
            id: string | number;
            result: {
                /** @enum {string} */
                protocolVersion: "2025-06-18";
                serverInfo: {
                    name: string;
                    version: string;
                };
                capabilities: {
                    tools: Record<string, never>;
                };
            };
        } | {
            /** @enum {string} */
            jsonrpc: "2.0";
            id: string | number;
            result: {
                tools: {
                    /** @enum {string} */
                    name: "create_ticket" | "read_ticket" | "list_messages" | "post_message" | "edit_message" | "withdraw_message" | "request_confirmation" | "accept_ticket" | "supplement_ticket";
                    inputSchema: Record<string, never>;
                }[];
            };
        } | {
            /** @enum {string} */
            jsonrpc: "2.0";
            id: string | number;
            result: {
                content: {
                    /** @enum {string} */
                    type: "text";
                    text: string;
                }[];
                isError: boolean;
            };
        } | {
            /** @enum {string} */
            jsonrpc: "2.0";
            id: string | number;
            error: {
                code: number;
                message: string;
            };
        };
        RegistryId: string;
        /** @enum {unknown} */
        RegistryProtocol: "responses" | "chat_completions" | "bridge" | "mcp" | "a2a_1.0";
        RegistryPositive: number;
        RegistryDefinitionFields: {
            /** @enum {unknown} */
            role: "pm" | "rd" | "reviewer" | "qa";
            providerId: components["schemas"]["RegistryId"];
            /** @description 目錄型服務必填，須符合目前提供者、授權範圍及角色的可用別名。保存至 agent_definitions.target，查詢時回傳。 */
            targetAlias?: string;
            instructionRevision: components["schemas"]["RegistryPositive"];
            capabilities: ("text" | "image" | "structured" | "read" | "search" | "command" | "test" | "modify" | "commit" | "mr")[];
        } & (unknown & unknown);
        RegistryDefinitionInput: components["schemas"]["RegistryDefinitionFields"];
        RegistryDefinition: {
            id: components["schemas"]["RegistryId"];
        } & components["schemas"]["RegistryDefinitionFields"];
        RegistryPairing: {
            instanceName: string;
            concurrency: components["schemas"]["RegistryPositive"];
        };
        RegistryExchange: {
            code: string;
            instanceRef: components["schemas"]["RegistryId"];
        };
        RegistryCredential: {
            credential: string;
        };
        RegistryResource: {
            resourceId: components["schemas"]["RegistryId"];
        };
        RegistryIssued: {
            resourceId: components["schemas"]["RegistryId"];
            code?: string;
        };
        RegistryInstance: {
            id: components["schemas"]["RegistryId"];
            definitionId: components["schemas"]["RegistryId"];
            instanceName: string;
            concurrency: components["schemas"]["RegistryPositive"];
            /** @enum {unknown} */
            state: "pending" | "expired" | "paired" | "revoked";
            version: number;
            lastSeenAt: string | null;
        };
        RegistryRegistry: {
            definitions: components["schemas"]["RegistryDefinition"][];
            instances: components["schemas"]["RegistryInstance"][];
            providers: ({
                id: components["schemas"]["RegistryId"];
                grantId: components["schemas"]["RegistryId"];
                /** @enum {unknown} */
                kind: "managed" | "external" | "corgi";
                protocol: components["schemas"]["RegistryProtocol"];
                enabled: boolean;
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
            }))[];
        };
        /** Format: uuid */
        AnalysisID: string;
        AnalysisText: string;
        AnalysisList: components["schemas"]["AnalysisText"][];
        /**
         * @default collaborative
         * @enum {unknown}
         */
        AnalysisMode: "observe" | "collaborative" | "controlled_repair" | "autonomous_repair";
        /** @enum {unknown} */
        AnalysisRisk: "R0" | "R1" | "R2" | "R3" | "R4";
        AppliedClassification: {
            /** @enum {unknown} */
            severity: "S1" | "S2" | "S3" | "S4";
            /** @enum {unknown} */
            priority: "P0" | "P1" | "P2" | "P3";
            reason: components["schemas"]["AnalysisText"];
            /** @enum {unknown} */
            origin: "human" | "ai_generated";
        };
        AnalysisAnalysis: {
            ticketId: components["schemas"]["AnalysisID"];
            inputRevision: string;
            sourceRevision: components["schemas"]["AnalysisText"];
            policyRevision?: components["schemas"]["AnalysisText"];
            mode: components["schemas"]["AnalysisMode"];
            capabilities: components["schemas"]["AnalysisList"];
            gaps: components["schemas"]["AnalysisList"];
            suggestedClassification?: components["schemas"]["Classification"];
            appliedClassification?: components["schemas"]["AppliedClassification"];
            deliveredRounds: number;
            pm?: components["schemas"]["AnalysisPM"];
            rd?: components["schemas"]["AnalysisRD"];
            plan?: components["schemas"]["AnalysisPlan"];
            engineeringSteps?: components["schemas"]["AnalysisStep"][];
            history: components["schemas"]["AnalysisApproval"][];
        } & (unknown & unknown);
        AnalysisPM: {
            /** @enum {unknown} */
            classification: "explanation" | "needs_information" | "bug" | "change_request" | "environment" | "data" | "duplicate" | "unclassified";
            risk?: components["schemas"]["AnalysisRisk"];
            summary: components["schemas"]["AnalysisText"];
            title?: components["schemas"]["AnalysisText"];
            steps?: components["schemas"]["AnalysisList"];
            actual?: components["schemas"]["AnalysisText"];
            expected?: components["schemas"]["AnalysisText"];
            impact?: components["schemas"]["AnalysisText"];
            urgency?: components["schemas"]["AnalysisText"];
            missing?: components["schemas"]["AnalysisList"];
            suggestedRepositories?: components["schemas"]["AnalysisList"];
            evidenceRefs: components["schemas"]["AnalysisList"];
            /** @enum {unknown} */
            nextAction: "ask" | "reply" | "technical_analysis" | "handoff";
            questions: components["schemas"]["AnalysisList"];
            replyDraft?: components["schemas"]["AnalysisText"];
            delivery?: components["schemas"]["AnalysisDelivery"];
        } & ({
            /** @constant */
            nextAction?: "ask";
            questions?: unknown;
        } | {
            /** @constant */
            nextAction?: "reply";
            questions?: unknown;
        } | {
            /** @enum {unknown} */
            nextAction?: "technical_analysis" | "handoff";
            questions?: unknown;
        });
        AnalysisDelivery: {
            operationId: components["schemas"]["AnalysisID"];
            /** @enum {unknown} */
            state: "pending" | "reconciling" | "delivered" | "failed";
            receiptRef?: components["schemas"]["AnalysisText"];
        };
        AnalysisFactor: {
            score: number;
            reason: components["schemas"]["AnalysisText"];
            evidence_refs: components["schemas"]["AnalysisList"];
        };
        AnalysisAssessment: {
            cause_or_requirement: components["schemas"]["AnalysisFactor"];
            implementation: components["schemas"]["AnalysisFactor"];
            impact: components["schemas"]["AnalysisFactor"];
            scope_and_checks: components["schemas"]["AnalysisFactor"];
            verification: components["schemas"]["AnalysisFactor"];
        };
        AnalysisRD: {
            summary: components["schemas"]["AnalysisText"];
            assessment: components["schemas"]["AnalysisAssessment"];
            total: number;
            risk: components["schemas"]["AnalysisRisk"];
            repositories: components["schemas"]["AnalysisID"][];
            proposedChanges: components["schemas"]["AnalysisList"];
            verificationPlan: components["schemas"]["AnalysisList"];
            acceptanceCriteria: components["schemas"]["AnalysisList"];
            gaps: components["schemas"]["AnalysisList"];
            /** @enum {unknown} */
            decision: "supplement" | "engineer_review" | "proposal" | "approval_required" | "repair_candidate" | "handoff";
            independentReview: boolean;
        } & (unknown & unknown & unknown & unknown & unknown);
        AnalysisPlan: {
            /** @description 自主修復派工時採用的預授權紀錄。僅供追溯，執行與交付仍須重驗。 */
            preauthorization?: {
                digest: string;
                /** Format: date-time */
                expiresAt: string;
                confidence: number;
            };
            planId: components["schemas"]["AnalysisID"];
            planRevision: components["schemas"]["AnalysisText"];
            digest: components["schemas"]["AnalysisText"];
            scope: components["schemas"]["AnalysisText"];
            strategy: components["schemas"]["AnalysisText"];
            verification: components["schemas"]["AnalysisText"];
            acceptance: components["schemas"]["AnalysisText"];
            targets: components["schemas"]["AnalysisTarget"][];
        };
        AnalysisTarget: {
            repositoryId: components["schemas"]["AnalysisID"];
            baseCommit: components["schemas"]["AnalysisText"];
            allowedPaths: components["schemas"]["AnalysisList"];
            ruleVersion: number;
            deployOrder: number;
        };
        AnalysisStep: {
            /** @enum {unknown} */
            stage: "analysis" | "plan" | "repair" | "diff" | "qa";
            /** @enum {unknown} */
            state: "passed" | "failed";
            taskId: components["schemas"]["AnalysisID"];
            attemptId: components["schemas"]["AnalysisID"];
            summary?: components["schemas"]["AnalysisText"];
            evidenceRefs?: components["schemas"]["AnalysisList"];
            rootCause?: components["schemas"]["AnalysisText"];
            diffRefs?: components["schemas"]["AnalysisList"];
            /** @enum {unknown} */
            verdict?: "pass" | "changes_requested" | "blocked";
            findings?: components["schemas"]["AnalysisList"];
            /** @enum {unknown} */
            outcome?: "passed" | "failed" | "inconclusive" | "plan";
            coverage?: components["schemas"]["AnalysisList"];
            gaps?: components["schemas"]["AnalysisList"];
            runRefs?: components["schemas"]["AnalysisList"];
            proofs?: components["schemas"]["AnalysisProof"][];
        };
        AnalysisProof: {
            repositoryId: components["schemas"]["AnalysisID"];
            attemptId: components["schemas"]["AnalysisID"];
            status: components["schemas"]["AnalysisText"];
            diffId?: components["schemas"]["AnalysisID"];
            reportId?: components["schemas"]["AnalysisID"];
            diffDigest?: components["schemas"]["AnalysisText"];
            reportDigest?: components["schemas"]["AnalysisText"];
            changedPaths?: components["schemas"]["AnalysisList"];
            passedChecks?: components["schemas"]["AnalysisList"];
            reclaimed: boolean;
        };
        AnalysisReview: {
            /** @enum {unknown} */
            action: "approve" | "reject" | "request_changes";
            planId: components["schemas"]["AnalysisID"];
            planRevision: components["schemas"]["AnalysisText"];
            policyRevision: components["schemas"]["AnalysisText"];
            reason: components["schemas"]["AnalysisText"];
        };
        AnalysisApproval: {
            review: components["schemas"]["AnalysisReview"];
            reviewerId: components["schemas"]["AnalysisID"];
            inputRevision: string;
            planDigest: components["schemas"]["AnalysisText"];
            /** Format: date-time */
            decidedAt: string;
            effective: boolean;
        };
        AnalysisReceipt: {
            operationId: components["schemas"]["AnalysisID"];
            resourceId: components["schemas"]["AnalysisID"];
            /** @enum {unknown} */
            state: "accepted" | "recorded" | "reconciling";
        };
        AnalysisPolicyView: {
            policyRevision: components["schemas"]["AnalysisText"];
            policy: components["schemas"]["AnalysisPolicy"];
        };
        AnalysisRoleRoute: {
            /** @enum {unknown} */
            role: "pm" | "rd" | "reviewer" | "qa";
            priority: number;
            definitionId: components["schemas"]["AnalysisID"];
            enabled: boolean;
        };
        AnalysisPolicy: {
            routes: components["schemas"]["AnalysisRoleRoute"][];
            /**
             * @description 僅在已發布流程入口指定初判且政策允許時啟動。純人工與歷史匯入不派 AI，未配置能力時走人工路徑。
             * @default true
             */
            enabled: boolean;
            mode: components["schemas"]["AnalysisMode"];
            /** @default 2 */
            maxRounds: number;
            /** @default 3 */
            questionsPerRound: number;
            /** @default 8 */
            autoScore: number;
            maxRisk: number;
            /** @default 3 */
            maxAttempts: number;
            /** @default 30 */
            minutes: number;
            maxParallel: number;
            tokenBudget: number;
            costLimit: string;
        };
        AnalysisRepository: {
            repositoryId: components["schemas"]["AnalysisID"];
            ruleVersion: number;
            config: components["schemas"]["AnalysisRepositoryInput"];
        };
        AnalysisRepositoryInput: {
            engineering?: components["schemas"]["EngineeringPolicy"];
            name: components["schemas"]["AnalysisText"];
            /** @enum {unknown} */
            mode: "remote" | "local" | "external";
            locator: components["schemas"]["AnalysisText"];
            grantId?: components["schemas"]["AnalysisID"];
            instanceId?: components["schemas"]["AnalysisID"];
            baseBranch: components["schemas"]["AnalysisText"];
            purpose: components["schemas"]["AnalysisText"];
            stack: components["schemas"]["AnalysisList"];
            dependencies: components["schemas"]["AnalysisID"][];
            rules: components["schemas"]["AnalysisRule"][];
        } & ({
            /** @constant */
            mode?: "remote";
            locator?: unknown;
        } | {
            /** @constant */
            mode?: "local";
            locator?: unknown;
        } | {
            /** @constant */
            mode?: "external";
            locator?: unknown;
        });
        AnalysisRule: {
            /** @enum {unknown} */
            action: "read" | "search" | "modify" | "command" | "test" | "commit" | "mr";
            /** @enum {unknown} */
            effect: "allow" | "deny";
            pathPattern: string;
            riskFloor: number;
            sources: components["schemas"]["AnalysisID"][];
            modules: components["schemas"]["AnalysisList"];
            keywords: components["schemas"]["AnalysisList"];
        };
        ResolutionLink: {
            /** @constant */
            action: "create";
            title: string;
        } | {
            /** @enum {unknown} */
            action: "confirm" | "release";
            /** Format: uuid */
            caseId: string;
        };
        /** @description S8 方案必帶 readResolution 的 deliveryRevision，逐庫核對指定環境及版本，不接受呼叫端縮減必要目標。 */
        ResolutionVerify: {
            deliveryRevision?: components["schemas"]["SdlcRevision"];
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
        /** @description S8 方案必帶 deliveryRevision，重驗全案 canInvite、最新部署與證據摘要及每一必要環境。 */
        ResolutionInvitation: {
            deliveryRevision?: components["schemas"]["SdlcRevision"];
            /** Format: uuid */
            planId: string;
            /** Format: uuid */
            environmentId: string;
            evidenceDigest: string;
            summary: string;
            /** @description 全單最新驗證的 deploymentDigest */
            version: string;
            steps: string[];
        };
        ResolutionCommit: string;
        ResolutionResolution: {
            deliveryRevision?: components["schemas"]["SdlcRevision"];
            /** Format: uuid */
            ticketId: string;
            inputRevision: string;
            deliveries: {
                planId: components["schemas"]["AnalysisID"];
                repositoryId: components["schemas"]["AnalysisID"];
                deployOrder: number;
                branch: string;
                baseCommit: components["schemas"]["ResolutionCommit"];
                headCommit: components["schemas"]["ResolutionCommit"];
                mrRef?: string;
                /** @enum {unknown} */
                state: "pushing" | "pushed" | "creating" | "open" | "stopped";
            }[];
            cases: {
                /** Format: uuid */
                caseId: string;
                ticketIds: string[];
            }[];
            /** @description 各方案及環境最近一次紀錄，依全單時間新到舊排序。僅首筆可接續驗證或邀請，寫入時重驗授權及版本。 */
            checks: {
                /** Format: uuid */
                planId: string;
                /** Format: uuid */
                environmentId: string;
                /** @enum {unknown} */
                mode: "inspect" | "manual" | "whippet";
                /** Format: date-time */
                createdAt: string;
                invited: boolean;
                proofId?: components["schemas"]["AnalysisID"];
                targets: {
                    repositoryId: components["schemas"]["AnalysisID"];
                    headCommit: components["schemas"]["ResolutionCommit"];
                    mergedCommit: components["schemas"]["ResolutionCommit"];
                    deployedCommit: components["schemas"]["ResolutionCommit"];
                    /** Format: date-time */
                    deployedAt: string;
                }[];
                /** @enum {unknown} */
                state: "blocked" | "deployed" | "verifying" | "failed" | "inconclusive" | "passed";
                deploymentDigest: string;
                evidenceDigest?: string;
            }[];
        };
        /** @description 產品可由入口帶入。sourceSystem、externalRef 僅供追蹤，原單屬內建來源。 */
        DirectReport: {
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
            reporterName?: string;
            category?: string;
            /** Format: uri */
            pageUrl?: string;
            /** Format: uuid */
            productId?: string;
            sourceSystem?: string;
            externalRef?: string;
            /** Format: date-time */
            occurredAt?: string;
            steps?: string;
            expectedResult?: string;
            impact?: string;
            connectionId?: never;
            externalId?: never;
            sourceRevision?: never;
        };
        /** @description 僅授權轉接者。connectionId 指工作區綁定，重讀來源後受理。同組織、工作區、綁定及 externalId 的不同事件和操作鍵不得重建原單或首卡。 */
        ExternalReference: {
            /** Format: uuid */
            connectionId: string;
            externalId: string;
            sourceRevision: string;
            summary?: never;
            description?: never;
            issueType?: never;
            priority?: never;
            labels?: never;
            environment?: never;
            attachmentIds?: never;
            reporterName?: never;
            category?: never;
            pageUrl?: never;
            productId?: never;
            sourceSystem?: never;
            externalRef?: never;
            occurredAt?: never;
            steps?: never;
            expectedResult?: never;
            impact?: never;
        };
        CreateTicket: components["schemas"]["DirectReport"] | components["schemas"]["ExternalReference"];
        TicketReceipt: {
            /** Format: uuid */
            operationId: string;
            /** Format: uuid */
            receiptId: string;
            /** Format: uuid */
            resourceId: string;
            /** Format: uuid */
            ticketId: string;
            displayKey: string;
            sourceRevision: string;
            inputRevision: string;
            controlVersion: number;
            round: number;
            /** @constant */
            state: "accepted";
        };
        /** @description 首次另發限單 Bearer，原鍵重送僅回原收據。 */
        PublicTicketReceipt: {
            /** Format: uuid */
            operationId: string;
            /** Format: uuid */
            receiptId: string;
            /** Format: uuid */
            resourceId: string;
            /** Format: uuid */
            ticketId: string;
            displayKey: string;
            sourceRevision: string;
            inputRevision: string;
            controlVersion: number;
            round: number;
            /** @constant */
            state: "accepted";
            ticketToken: string;
            /** Format: date-time */
            expiresAt: string;
        } | components["schemas"]["TicketReceipt"];
        Classification: {
            /** @enum {string} */
            kind: "defect" | "operation" | "misunderstanding" | "feature" | "environment" | "data" | "test" | "insufficient";
            /** @enum {string} */
            severity: "S1" | "S2" | "S3" | "S4";
            /** @enum {string} */
            priority: "P0" | "P1" | "P2" | "P3";
            confidence: number;
            impact: string;
            gaps: string[];
            possibleMisunderstanding: boolean;
            needsAnalysis: boolean;
            rationale: string;
            /** @enum {string} */
            origin: "ai_generated" | "ai_confirmed" | "ai_assisted" | "human";
        };
        /** @description 委派才排隊。領件且有執行證據才執行。失聯維持阻寫，查證停止及回收後才能顯示已停止。 */
        TaskState: {
            /** @constant */
            state: "queued";
            /** Format: date-time */
            dispatchedAt: string;
        } | {
            /** @constant */
            state: "running";
            /** Format: date-time */
            startedAt: string;
            executionRef: string;
            /**
             * Format: uuid
             * @description 領件紀錄識別，不能用於授權
             */
            leaseId: string;
        } | {
            /** @enum {string} */
            state: "stopping" | "reconciling";
            /** @constant */
            blocked: true;
        } | {
            /** @constant */
            state: "stopped";
            /** @constant */
            blocked: true;
            /** Format: uuid */
            stopReceiptId: string;
            /** Format: uuid */
            releaseReceiptId: string;
        } | {
            /** @enum {string} */
            state: "completed" | "failed";
            /** Format: uuid */
            receiptId: string;
        };
        Task: {
            /** Format: uuid */
            taskId: string;
            /** Format: uuid */
            ticketId: string;
            sourceRevision: string;
            inputRevision: string;
            controlVersion: number;
            round: number;
            stage: string;
            target: string;
            /** @description 同一工作鍵下的嘗試序號，重試不得改變工作目標。 */
            attempt: number;
            status: components["schemas"]["TaskState"];
        };
        PendingReview: {
            /** Format: uuid */
            planId: string;
            planRevision: string;
            inputRevision: string;
            policyRevision: string;
            bases: {
                /** Format: uuid */
                repositoryId: string;
                revision: string;
            }[];
            /** @enum {unknown} */
            risk: "R0" | "R1" | "R2" | "R3" | "R4";
            summary: string;
            evidence: string[];
            impact: string;
            actions: ("approve" | "reject" | "request_changes")[];
        } & unknown;
        /** @description 依整單必要成果及驗證彙整，各里程碑獨立於原單 sourceState。不得洩漏未授權卡片數或識別。 */
        TicketDelivery: {
            /** @enum {string} */
            development: "not_required" | "pending" | "completed";
            /** @enum {string} */
            delivery: "pending" | "delivered";
            /** @enum {string} */
            verification: "pending" | "failed" | "passed";
            /** @enum {string} */
            acceptance: "not_requested" | "requested" | "returned" | "accepted";
        };
        /** @description request_confirmation 須由真人檢視全部必要成果及證據後提交。公開本文用 body，公開成果另經授權裁切。服務核對版本、交付目標及驗證，不以 confirmed 取代必要核准。 */
        ManualDelivery: {
            results: components["schemas"]["ResultVersion"][];
            target: components["schemas"]["WorkText"];
            verification: components["schemas"]["WorkText"];
            /** @constant */
            confirmed: true;
            /** @description 另行核准的公開文字。省略不公開任何成果，不得自動複製內部摘要。 */
            publicResults?: {
                version: components["schemas"]["ResultVersion"];
                summary: components["schemas"]["WorkText"];
            }[];
        };
        PublicText: {
            text: components["schemas"]["WorkText"];
            /** @enum {string} */
            origin: "human" | "ai_confirmed" | "ai_assisted" | "ai_generated";
        };
        /** @description 限目前獲准公開的問題、摘要與成果。publicId 是本輪公開識別，不使用內部卡片或成果識別。 */
        PublicProgress: {
            /** @enum {string} */
            stage: "received" | "processing" | "waiting_input" | "waiting_confirmation" | "accepted" | "closed";
            questions: components["schemas"]["PublicText"][];
            approvedSummary?: components["schemas"]["PublicText"];
            results: {
                publicId: components["schemas"]["SdlcId"];
                summary: components["schemas"]["PublicText"];
            }[];
            allowedActions: ("reply" | "supplement" | "help" | "resolved" | "unresolved")[];
        } & (unknown & unknown & unknown & unknown);
        /** @description 僅有提單人或限單權限時的完整投影。由伺服器決定，禁止混用內部欄位。 */
        PublicTicket: {
            ticketId: components["schemas"]["SdlcId"];
            displayKey: components["schemas"]["WorkText"];
            publicProgress: components["schemas"]["PublicProgress"];
            /** Format: date-time */
            updatedAt: string;
        };
        /** @description 原文、摘要與來源修訂分離。只投影允許閱覽的內容與動作，失權後拒絕整份查詢。 */
        TicketDetail: {
            /** @description 同單所有獲授權卡片。由 current.workItemId 讀取單卡，禁止用此投影直接寫入。 */
            workItems?: components["schemas"]["WorkItemCard"][];
            delivery?: components["schemas"]["TicketDelivery"];
            /** @description 已綁定流程且有內部工作項目讀權時提供，外部投影省略。 */
            workflowVersionId?: components["schemas"]["SdlcId"];
            review?: components["schemas"]["PendingReview"];
            /** Format: uuid */
            ticketId: string;
            displayKey: string;
            summary: string;
            /** @enum {string} */
            sourceKind: "builtin" | "jira" | "gitlab";
            /** @enum {string} */
            sourceState: "open" | "closed" | "reopened" | "deleted";
            sourceRevision: string;
            inputRevision: string;
            controlVersion: number;
            round: number;
            /** @enum {string} */
            progress: "received" | "analysis" | "waiting_input" | "waiting_review" | "manual" | "repair" | "verification" | "waiting_confirmation" | "completed";
            /** @enum {string} */
            control: "active" | "paused" | "awaiting_human" | "manual_takeover" | "blocked";
            /** Format: date-time */
            updatedAt: string;
            allowedActions: ("create_work_item" | "assign" | "claim" | "handoff" | "guide" | "takeover" | "return_ai" | "pause" | "cancel" | "reconcile" | "retry" | "analyze" | "approve" | "reject" | "request_changes" | "close" | "reopen" | "share" | "request_confirmation" | "classify" | "help" | "resolved" | "unresolved" | "reply" | "supplement")[];
            /** Format: uuid */
            assigneeId?: string;
            /** Format: uuid */
            productId?: string;
            unread?: boolean;
            attachmentCount?: number;
            messageCount?: number;
            original: components["schemas"]["DirectReport"];
            /** @description 內建原單更新後的完整報案內容。original 始終保留首次提交的原文。 */
            currentReport?: components["schemas"]["DirectReport"];
            /** @enum {string} */
            waitingFor: "reporter" | "team" | "reviewer" | "worker" | "none";
            nextStep: string;
            /** @description 僅回傳可公開識別，不發租約憑證。未委派時為空。 */
            tasks: components["schemas"]["VisibleTask"][];
            classification?: components["schemas"]["Classification"];
            appliedClassification?: components["schemas"]["AppliedClassification"];
            publishedSummary?: {
                text: string;
                /** @enum {string} */
                origin: "ai_generated" | "ai_confirmed" | "ai_assisted" | "human";
            };
            /**
             * @description 逾期與確認分列。外部來源關單由來源決定。
             * @enum {string}
             */
            closureReason?: "confirmed" | "expired" | "manual" | "source";
            timeline: {
                /** Format: date-time */
                at: string;
                /** @enum {string} */
                progress: "received" | "analysis" | "waiting_input" | "waiting_review" | "manual" | "repair" | "verification" | "waiting_confirmation" | "completed";
                /** @enum {string} */
                origin: "ai_generated" | "ai_confirmed" | "ai_assisted" | "human";
                text: string;
            }[];
            /** @description 限具來源讀取權者，原單識別與綁定須逐次驗權 */
            source?: components["schemas"]["ExternalReference"];
            version?: string;
            automationMode?: components["schemas"]["AnalysisMode"];
            preventAutoClose?: boolean;
        } & (unknown & unknown & unknown & unknown & unknown & unknown & unknown & unknown);
        /** @description 取消意圖落盤前已阻擋舊寫入。只回停止中或待對帳，停止與回收證據由 readTask 取得。 */
        CancellationReceipt: components["schemas"]["ActionReceipt"] & {
            /** @enum {unknown} */
            state?: "stopping" | "reconciling";
            /** @enum {unknown} */
            control?: "paused" | "awaiting_human" | "manual_takeover" | "blocked";
            recovery?: {
                /** @enum {unknown} */
                phase?: "claimed" | "sent_unknown" | "stopping";
            };
        };
        /** @description 控制版本在取消前遞增。stopping 及 reconciling 均不可發布或重派。 */
        ActionReceipt: {
            /** Format: uuid */
            operationId: string;
            /** Format: uuid */
            receiptId: string;
            /** Format: uuid */
            resourceId: string;
            /** Format: uuid */
            ticketId: string;
            sourceRevision: string;
            inputRevision: string;
            controlVersion: number;
            round: number;
            /** @enum {string} */
            control: "active" | "paused" | "awaiting_human" | "manual_takeover" | "blocked";
            /** @enum {string} */
            state: "recorded" | "accepted" | "stopping" | "reconciling";
            recovery?: components["schemas"]["Recovery"];
        } & (unknown & unknown & unknown);
        /** @description 整單驗收沿用 readTicket 強 ETag。help 不接受範圍，局部退回須附理由。 */
        AcceptanceInput: {
            /** @description 僅 unresolved 可指定本單本輪可見的公開成果，伺服器重驗後對應內部退回範圍。 */
            publicResultIds?: components["schemas"]["SdlcIds"];
            /** @enum {string} */
            outcome: "resolved" | "unresolved" | "help";
            comment?: string;
        };
        /** @description 此入口的 takeover 明確接手整單。單卡預設使用 actOnWorkItem。流程要求人工成果時 request_confirmation 必須帶 delivery。 */
        Control: {
            /** @enum {string} */
            action: "assign";
            /** Format: uuid */
            assigneeId: string;
        } | {
            /** @enum {string} */
            action: "claim";
        } | {
            /** @enum {string} */
            action: "handoff";
            /** Format: uuid */
            assigneeId: string;
            body: string;
        } | {
            /** @enum {string} */
            action: "request_confirmation";
            body: string;
            delivery?: components["schemas"]["ManualDelivery"];
            /** @description 工程師禁止本單逾期自動結案。省略時沿用既有設定。 */
            preventAutoClose?: boolean;
        } | {
            /** @enum {string} */
            action: "close";
        } | {
            /** @enum {string} */
            action: "reopen";
        } | {
            /** @enum {string} */
            action: "share";
            shared: boolean;
        } | {
            /** @enum {string} */
            action: "takeover" | "return_ai" | "pause" | "cancel" | "analyze";
        } | {
            /** @constant */
            action: "guide";
            body: string;
        } | {
            /** @constant */
            action: "classify";
            /** @enum {string} */
            severity: "S1" | "S2" | "S3" | "S4";
            /** @enum {string} */
            priority: "P0" | "P1" | "P2" | "P3";
            reason: string;
        } | {
            /** @constant */
            action: "retry";
            /** Format: uuid */
            operationId: string;
        } | {
            /** @enum {string} */
            action: "approve" | "reject" | "request_changes";
            /** Format: uuid */
            planId: string;
            planRevision: string;
            inputRevision: string;
            policyRevision: string;
            bases: {
                /** Format: uuid */
                repositoryId: string;
                revision: string;
            }[];
            reason: string;
        } | {
            /** @constant */
            action: "reconcile";
        };
        Recovery: {
            /** @enum {string} */
            phase: "claimed" | "sent_unknown" | "stopping";
            /** @constant */
            retryAllowed: false;
        } | {
            /** @constant */
            phase: "committed_unacked";
            /** @constant */
            retryAllowed: false;
            /** Format: uuid */
            replayReceiptId: string;
        } | {
            /** @constant */
            phase: "not_sent";
            /** @constant */
            retryAllowed: true;
            /** Format: uuid */
            reconciliationId: string;
        } | {
            /** @constant */
            phase: "released";
            /** @constant */
            retryAllowed: true;
            /** Format: uuid */
            reconciliationId: string;
            /** Format: uuid */
            stopReceiptId: string;
            /** Format: uuid */
            releaseReceiptId: string;
        };
        /** @description 發送前重驗原單、訂閱及端點。重送沿用事件識別。不得攜帶憑證、原文或內部判斷。 */
        StatusNotification: {
            /** Format: uuid */
            eventId: string;
            /** Format: uuid */
            ticketId: string;
            displayKey: string;
            visibleRevision: string;
            /** Format: date-time */
            occurredAt: string;
        };
        AgentInput_text: string;
        AgentInput_list: components["schemas"]["AgentInput_text"][];
        AgentInput_refs: components["schemas"]["AgentInput_list"];
        AgentInput: {
            /** @constant */
            schema_version: "1.0";
            /** @enum {unknown} */
            role: "pm" | "rd" | "reviewer" | "qa";
            ticket_ref: components["schemas"]["AgentInput_text"];
            input_revision: components["schemas"]["AgentInput_text"];
            summary: components["schemas"]["AgentInput_text"];
            evidence_refs: components["schemas"]["AgentInput_list"];
            task_ref: components["schemas"]["AgentInput_text"];
            attempt_ref: components["schemas"]["AgentInput_text"];
            policy_revision: components["schemas"]["AgentInput_text"];
            instruction_revision: components["schemas"]["AgentInput_text"];
        } & ({
            /** @constant */
            role?: "pm";
            rounds_used?: number;
        } | {
            /** @constant */
            role?: "rd";
            repositories: components["schemas"]["AgentInput_refs"];
            acceptance_criteria: components["schemas"]["AgentInput_list"];
            /** @enum {unknown} */
            stage: "analysis" | "repair";
            approval_ref?: components["schemas"]["AgentInput_text"];
        } | {
            /** @constant */
            role?: "reviewer";
            requirement_ref: components["schemas"]["AgentInput_text"];
            diff_refs: components["schemas"]["AgentInput_refs"];
            verification_refs: components["schemas"]["AgentInput_list"];
        } | {
            /** @constant */
            role?: "qa";
            acceptance_criteria: components["schemas"]["AgentInput_refs"];
            run_refs: components["schemas"]["AgentInput_list"];
            deployment_ref?: components["schemas"]["AgentInput_text"];
        });
        AgentResult_factor: {
            score: number;
            reason: components["schemas"]["AgentResult_text"];
            evidence_refs: components["schemas"]["AgentResult_list"];
        };
        AgentResult_assessment: {
            cause_or_requirement: components["schemas"]["AgentResult_factor"];
            implementation: components["schemas"]["AgentResult_factor"];
            impact: components["schemas"]["AgentResult_factor"];
            scope_and_checks: components["schemas"]["AgentResult_factor"];
            verification: components["schemas"]["AgentResult_factor"];
        };
        AgentResult_text: string;
        AgentResult_list: components["schemas"]["AgentResult_text"][];
        AgentResult_nonempty: components["schemas"]["AgentResult_text"][];
        AgentResult: {
            /** @constant */
            schema_version: "1.0";
            input_revision: components["schemas"]["AgentResult_text"];
            /** @enum {unknown} */
            role: "pm" | "rd" | "reviewer" | "qa";
            summary: components["schemas"]["AgentResult_text"];
            evidence_refs: components["schemas"]["AgentResult_list"];
            task_ref: components["schemas"]["AgentResult_text"];
            attempt_ref: components["schemas"]["AgentResult_text"];
            policy_revision: components["schemas"]["AgentResult_text"];
            instruction_revision: components["schemas"]["AgentResult_text"];
        } & (({
            /** @constant */
            role?: "pm";
            /** @enum {unknown} */
            classification: "explanation" | "needs_information" | "bug" | "change_request" | "environment" | "data" | "duplicate" | "unclassified";
            questions: components["schemas"]["AgentResult_list"];
            /** @enum {unknown} */
            next_action: "reply" | "ask" | "technical_analysis" | "handoff";
            reply_draft?: components["schemas"]["AgentResult_text"];
            title?: components["schemas"]["AgentResult_text"];
            expected?: components["schemas"]["AgentResult_text"];
            actual?: components["schemas"]["AgentResult_text"];
            impact?: components["schemas"]["AgentResult_text"];
            urgency?: components["schemas"]["AgentResult_text"];
            steps?: components["schemas"]["AgentResult_list"];
            missing?: components["schemas"]["AgentResult_list"];
            suggested_repositories?: components["schemas"]["AgentResult_list"];
        } & unknown) | {
            /** @constant */
            role?: "rd";
            assessment: components["schemas"]["AgentResult_assessment"];
            acceptance_criteria?: components["schemas"]["AgentResult_list"];
            pending_decisions?: components["schemas"]["AgentResult_list"];
            /** @enum {unknown} */
            risk_level: "R0" | "R1" | "R2" | "R3" | "R4";
            repositories: components["schemas"]["AgentResult_list"];
            root_cause?: components["schemas"]["AgentResult_text"];
            proposed_changes: components["schemas"]["AgentResult_list"];
            verification_plan: components["schemas"]["AgentResult_list"];
            diff_refs?: components["schemas"]["AgentResult_list"];
            /** @enum {unknown} */
            stage: "analysis" | "repair";
        } | {
            /** @constant */
            role?: "reviewer";
            /** @enum {unknown} */
            verdict: "pass" | "changes_requested" | "blocked";
            findings: components["schemas"]["AgentResult_list"];
            diff_refs: components["schemas"]["AgentResult_nonempty"];
        } | {
            /** @constant */
            role?: "qa";
            /** @enum {unknown} */
            outcome: "passed" | "failed" | "inconclusive" | "plan";
            coverage: components["schemas"]["AgentResult_list"];
            gaps: components["schemas"]["AgentResult_list"];
            run_refs?: components["schemas"]["AgentResult_list"];
        });
        ClaimArguments: {
            /** @constant */
            name: "task_list";
            arguments: {
                cursor: string;
            };
        } | {
            /** @constant */
            name: "task_claim";
            arguments: {
                taskId: string;
                operationKey: string;
            };
        } | {
            /** @constant */
            name: "task_heartbeat";
            arguments: {
                attemptId: string;
                leaseToken: number;
            };
        } | {
            /** @constant */
            name: "task_tool_call";
            arguments: {
                attemptId: string;
                leaseToken: number;
                operationKey: string;
                tool: string;
                arguments: Record<string, never>;
            };
        } | {
            /** @constant */
            name: "task_submit";
            arguments: {
                attemptId: string;
                leaseToken: number;
                operationKey: string;
                result: components["schemas"]["AgentResult"];
            };
        };
        ClaimResult: {
            taskIds: string[];
            cursor: string;
        } | {
            attemptId: string;
            leaseToken: number;
            /** Format: date-time */
            expiresAt: string;
            /** Format: date-time */
            deadline: string;
            tools: string[];
            instructionId: string;
            input: components["schemas"]["AgentInput"];
        } | {
            /** Format: date-time */
            expiresAt: string;
            /** @enum {string} */
            decision: "continue" | "stop";
        } | {
            evidenceRefs: string[];
        } | {
            receiptId: string;
            /** @enum {string} */
            state: "validating";
        };
        /** @description 受信轉接器正規化後只提示重讀。按組織、工作區、綁定及事件識別去重，異內容 409。同綁定及 externalId 只建一單，舊修訂不得倒寫。ticket.imported 限歷史匯入，禁止自動建卡及派工。 */
        SourceEvent: {
            /** @constant */
            schemaVersion: "1.0";
            eventId: string;
            /** Format: uuid */
            organizationId: string;
            /** Format: uuid */
            workspaceId: string;
            /** Format: uuid */
            bindingId: string;
            externalId: string;
            /** Format: date-time */
            occurredAt: string;
            sourceRevision: string;
            /** @enum {string} */
            kind: "ticket.imported" | "ticket.created" | "ticket.updated" | "ticket.closed" | "ticket.reopened" | "ticket.deleted" | "comment.created" | "comment.updated" | "comment.deleted" | "analysis.requested";
            commentId?: string;
        };
        WorkflowEvent: {
            /** @constant */
            schemaVersion: "1.0";
            /** Format: uuid */
            eventId: string;
            /** Format: uuid */
            organizationId: string;
            /** Format: uuid */
            workspaceId: string;
            /** Format: uuid */
            bindingId: string;
            externalId: string;
            /** Format: date-time */
            occurredAt: string;
            sourceRevision: string;
            inputRevision: string;
            controlVersion: number;
            round: number;
            /** Format: uuid */
            ticketId: string;
            /** Format: uuid */
            operationId: string;
            /** Format: uuid */
            receiptId: string;
            /** @enum {string} */
            kind: "ticket.accepted" | "input.changed" | "acceptance.confirmed" | "acceptance.expired" | "ticket.reopened";
        } | {
            /** @constant */
            schemaVersion: "1.0";
            /** Format: uuid */
            eventId: string;
            /** Format: uuid */
            organizationId: string;
            /** Format: uuid */
            workspaceId: string;
            /** Format: uuid */
            bindingId: string;
            externalId: string;
            /** Format: date-time */
            occurredAt: string;
            sourceRevision: string;
            inputRevision: string;
            controlVersion: number;
            round: number;
            /** Format: uuid */
            ticketId: string;
            /** Format: uuid */
            operationId: string;
            /** Format: uuid */
            receiptId: string;
            /** @constant */
            kind: "control.blocked";
            /** @enum {string} */
            control: "paused" | "awaiting_human" | "manual_takeover" | "blocked";
        } | {
            /** @constant */
            schemaVersion: "1.0";
            /** Format: uuid */
            eventId: string;
            /** Format: uuid */
            organizationId: string;
            /** Format: uuid */
            workspaceId: string;
            /** Format: uuid */
            bindingId: string;
            externalId: string;
            /** Format: date-time */
            occurredAt: string;
            sourceRevision: string;
            inputRevision: string;
            controlVersion: number;
            round: number;
            /** Format: uuid */
            ticketId: string;
            /** Format: uuid */
            operationId: string;
            /** Format: uuid */
            receiptId: string;
            /** @constant */
            kind: "task.changed";
            /** Format: uuid */
            taskId: string;
            stage: string;
            target: string;
            attempt: number;
            status: components["schemas"]["TaskState"];
        } | {
            /** @constant */
            schemaVersion: "1.0";
            /** Format: uuid */
            eventId: string;
            /** Format: uuid */
            organizationId: string;
            /** Format: uuid */
            workspaceId: string;
            /** Format: uuid */
            bindingId: string;
            externalId: string;
            /** Format: date-time */
            occurredAt: string;
            sourceRevision: string;
            inputRevision: string;
            controlVersion: number;
            round: number;
            /** Format: uuid */
            ticketId: string;
            /** Format: uuid */
            operationId: string;
            /** Format: uuid */
            receiptId: string;
            /** @constant */
            kind: "operation.recovered";
            recovery: components["schemas"]["Recovery"];
        };
        VisibleTask: {
            /** Format: uuid */
            taskId: string;
            /** @constant */
            state: "queued";
            /** Format: date-time */
            dispatchedAt: string;
        } | {
            /** Format: uuid */
            taskId: string;
            /** @constant */
            state: "running";
            /** Format: date-time */
            startedAt: string;
            /** @constant */
            executionConfirmed: true;
        } | {
            /** Format: uuid */
            taskId: string;
            /** @enum {string} */
            state: "stopping" | "reconciling";
            /** @constant */
            blocked: true;
        } | {
            /** Format: uuid */
            taskId: string;
            /** @constant */
            state: "stopped";
            /** @constant */
            blocked: true;
            /** Format: uuid */
            stopReceiptId: string;
            /** Format: uuid */
            releaseReceiptId: string;
        } | {
            /** Format: uuid */
            taskId: string;
            /** @enum {string} */
            state: "completed" | "failed";
            /** Format: uuid */
            receiptId: string;
        };
        /**
         * Format: uri
         * @description 預先登記的精確 loopback IP 與路徑，只允許實際監聽埠 1–65535。
         */
        DesktopRedirectUri: string;
        /** @description 僅版本清單中的相對路徑，禁止穿越及外部 URL。伺服器另須逐筆核對版本清單。 */
        ArtifactRelativePath: string;
        /** @description 只公布已掛載且可用的登入與能力。名稱如 desktopGrant.v1、receiptLookup.v1、thread.v1、followUp.v1、events.v1、artifacts.v1、feedback.v1、review.v1。能力不授權。 protocolMajor 依實際業務路由判定，僅 v1 時固定 1 且 features 為空，與 info.version 無關。 */
        ClientCapabilities: {
            /** @enum {integer} */
            protocolMajor: 1 | 2;
            loginMethods: ("local" | "oidc")[];
            features: string[];
            minimumClientVersion: string;
        };
        OAuthError: {
            /** @enum {string} */
            error: "invalid_request" | "unauthorized_client" | "access_denied" | "unsupported_response_type" | "invalid_scope" | "server_error" | "temporarily_unavailable" | "invalid_client" | "invalid_grant" | "unsupported_grant_type";
        };
        DesktopTokenExchange: {
            /** @constant */
            grant_type: "authorization_code";
            /** @constant */
            client_id: "duke-desktop";
            code: components["schemas"]["WorkText"];
            redirect_uri: components["schemas"]["DesktopRedirectUri"];
            code_verifier: string;
        };
        /** @description 短效獨立真人會話，期限以秒計，不簽發 refresh token。只留原生程序記憶體，另讀 readSessionV2 取得版本。 */
        DesktopToken: {
            access_token: components["schemas"]["WorkText"];
            /** @constant */
            token_type: "Bearer";
            expires_in: components["schemas"]["SdlcRevision"];
        };
        DesktopGrant: {
            transactionId: components["schemas"]["SdlcId"];
            /** Format: uri */
            issuer: string;
            account: components["schemas"]["WorkText"];
            deviceName: components["schemas"]["WorkText"];
            /** @constant */
            clientId: "duke-desktop";
            /** @constant */
            scope: "duke.session";
            /** Format: date-time */
            expiresAt: string;
        };
        DesktopConsent: {
            transactionId: components["schemas"]["SdlcId"];
            /** @enum {string} */
            choice: "approve" | "deny";
        };
        DeviceSession: {
            deviceSessionId: components["schemas"]["SdlcId"];
            /** @enum {string} */
            clientType: "web" | "desktop" | "cli";
            displayName: components["schemas"]["WorkText"];
            /** Format: date-time */
            createdAt: string;
            /** Format: date-time */
            lastUsedAt: string;
            /** Format: date-time */
            expiresAt: string;
            current: boolean;
            etag: string;
        };
        DeviceSessionPage: {
            items: components["schemas"]["DeviceSession"][];
            nextCursor?: components["schemas"]["WorkText"];
        };
        /** @description targetId 取原路徑最末資源 ID。成果版本取 artifactId，並重驗收據原綁定的 revision、卡片和造訪。 */
        OperationReceiptLookup: {
            /** @enum {string} */
            operation: "actOnWorkItemV2" | "voteDecisionV2" | "reconcileOperationV2" | "decideDeliveryV2" | "postMessageV2" | "editMessageV2" | "withdrawMessageV2" | "acceptTicketV2" | "supplementTicketV2" | "postThreadMessage" | "createAnnotation" | "importAnnotations" | "updateAnnotation" | "withdrawAnnotation" | "actOnAnnotation" | "replaceReviewProgress";
            targetId: components["schemas"]["SdlcId"];
            idempotencyKey: string;
        };
        OperationReceiptMatch: {
            receiptId: components["schemas"]["SdlcId"];
            operationId: components["schemas"]["SdlcId"];
            /** @enum {string} */
            state: "pending" | "accepted" | "recorded" | "stopping" | "reconciling" | "failed";
        };
        FeedbackRef: {
            annotationId: components["schemas"]["SdlcId"];
            revision: components["schemas"]["SdlcRevision"];
            artifactId: components["schemas"]["SdlcId"];
            artifactRevision: components["schemas"]["SdlcRevision"];
        };
        ThreadActor: {
            /** @enum {string} */
            kind: "human" | "agent" | "system";
            actorId?: components["schemas"]["SdlcId"];
            displayName?: components["schemas"]["WorkText"];
        };
        /** @description 單卡序號唯一，保留來源及當時修訂，只回目前有權的引用和內容。 */
        ThreadEntry: {
            entryId: components["schemas"]["SdlcId"];
            seq: components["schemas"]["SdlcRevision"];
            /** @enum {string} */
            kind: "message" | "decision" | "action" | "artifact" | "annotation" | "run" | "system";
            actor: components["schemas"]["ThreadActor"];
            /** Format: date-time */
            at: string;
            visitId: components["schemas"]["SdlcId"];
            source: components["schemas"]["WorkText"];
            body?: components["schemas"]["WorkText"];
            replyTo?: components["schemas"]["SdlcId"];
            annotationRefs?: components["schemas"]["FeedbackRef"][];
            feedbackRefs?: components["schemas"]["FeedbackRef"][];
            decisionRef?: components["schemas"]["DecisionRef"];
            operationId?: components["schemas"]["SdlcId"];
            runId?: components["schemas"]["SdlcId"];
            resultVersion?: components["schemas"]["ResultVersion"];
            artifactId?: components["schemas"]["SdlcId"];
            artifactRevision?: components["schemas"]["SdlcRevision"];
        };
        /** @description 最新一段按 seq 遞增。nextCursor 供 before 取更早一頁，末頁省略。 */
        WorkItemThread: {
            threadId: components["schemas"]["SdlcId"];
            visitId: components["schemas"]["SdlcId"];
            entries: components["schemas"]["ThreadEntry"][];
            nextCursor?: components["schemas"]["WorkText"];
        };
        ThreadMessage: {
            visitId: components["schemas"]["SdlcId"];
            body: components["schemas"]["WorkText"];
            replyTo?: components["schemas"]["SdlcId"];
            annotationRefs?: components["schemas"]["FeedbackRef"][];
            includeThread?: boolean;
        };
        ThreadMessageResult: {
            entryId: components["schemas"]["SdlcId"];
            receipt: components["schemas"]["SdlcReceipt"];
            thread?: components["schemas"]["WorkItemThread"];
        };
        /** @description 受理須有相同嘗試與輸入的受信證據。結果僅列仍有效、已採用且可見的版本。未知為客戶端待查，禁止推定成功。 */
        OperationFollowUp: {
            receiptId: components["schemas"]["SdlcId"];
            /** @enum {string} */
            routeState: "recorded" | "waiting_human" | "queued" | "accepted" | "running" | "result_ready" | "held" | "rejected" | "cancelled";
            inputRevision: string;
            /** Format: date-time */
            updatedAt: string;
            attemptId?: components["schemas"]["SdlcId"];
            runId?: components["schemas"]["SdlcId"];
            acceptanceReceiptId?: components["schemas"]["SdlcId"];
            resultVersion?: components["schemas"]["ResultVersion"];
            reasonCode?: components["schemas"]["WorkText"];
            feedbackSetId?: components["schemas"]["SdlcId"];
        } & (unknown & unknown);
        /** @description invalidate 事件的 JSON data。未選區僅摘要，單區重驗後才附不透明 ref，不傳姓名、問題、計數、路徑或憑證。 */
        InvalidationHint: {
            /** @constant */
            schema: 1;
            /** @enum {string} */
            resource: "overview" | "inbox" | "thread" | "decision" | "artifact" | "follow_up" | "access";
            ref?: components["schemas"]["WorkText"];
        };
        WorkItemActionV2: {
            ticket: components["schemas"]["TicketWorkflow"];
            expected: components["schemas"]["WorkItemVersion"];
            includeThread?: boolean;
        } & ({
            /** @constant */
            action: "submit";
            result: components["schemas"]["ManualResult"];
            feedbackRefs?: components["schemas"]["FeedbackRef"][];
        } | {
            /** @constant */
            action: "answer";
            decision?: components["schemas"]["DecisionRef"];
            answer: components["schemas"]["WorkText"];
            feedbackRefs?: components["schemas"]["FeedbackRef"][];
        } | {
            /** @enum {string} */
            action: "pause" | "takeover" | "terminate" | "reconcile" | "resume";
            decision?: components["schemas"]["DecisionRef"];
            reason: components["schemas"]["WorkText"];
        });
        WorkItemDecisionActionV2: {
            ticket: components["schemas"]["TicketWorkflow"];
            expected: components["schemas"]["WorkItemVersion"];
            includeThread?: boolean;
        } & ({
            /** @constant */
            action: "help";
            help: components["schemas"]["HelpRequest"];
        } | {
            /** @constant */
            action: "assign";
            decision: components["schemas"]["DecisionRef"];
            assignee: components["schemas"]["DecisionTarget"];
        } | {
            /** @constant */
            action: "choose";
            decision: components["schemas"]["DecisionRef"];
            option: components["schemas"]["WorkText"];
            feedbackRefs?: components["schemas"]["FeedbackRef"][];
        } | {
            /** @enum {string} */
            action: "supplement" | "request_evidence";
            decision: components["schemas"]["DecisionRef"];
            reason: components["schemas"]["WorkText"];
            evidenceIds?: components["schemas"]["SdlcIds"];
            feedbackRefs?: components["schemas"]["FeedbackRef"][];
        } | {
            /** @constant */
            action: "return_ai";
            decision?: components["schemas"]["DecisionRef"];
            reason: components["schemas"]["WorkText"];
        });
        /** @description 僅真人。由登入身分認定投票人，不接受代投或客端票數。缺證時只能要求補件或退回。 */
        DecisionVoteV2: {
            expected: components["schemas"]["DecisionBinding"];
            /** @enum {string} */
            vote: "approve" | "reject" | "return" | "request_evidence";
            reason: components["schemas"]["WorkText"];
            includeThread?: boolean;
            feedbackRefs?: components["schemas"]["FeedbackRef"][];
        };
        /** @description 以操作、卡片、造訪、輸入及逐筆版本凍結。後續編修不得改寫已送集合。 */
        FeedbackSet: {
            feedbackSetId: components["schemas"]["SdlcId"];
            operationId: components["schemas"]["SdlcId"];
            visitId: components["schemas"]["SdlcId"];
            inputRevision: string;
            feedbackRefs: components["schemas"]["FeedbackRef"][];
        };
        WorkItemResultV2: {
            item: components["schemas"]["WorkItem"];
            receipt: components["schemas"]["SdlcReceipt"];
            thread?: components["schemas"]["WorkItemThread"];
            feedbackSet?: components["schemas"]["FeedbackSet"];
        };
        DecisionVoteResultV2: {
            decision: components["schemas"]["DecisionDetail"];
            receipt: components["schemas"]["SdlcReceipt"];
            thread?: components["schemas"]["WorkItemThread"];
            feedbackSet?: components["schemas"]["FeedbackSet"];
        };
        TestCaseRef: {
            runId: components["schemas"]["SdlcId"];
            caseId: components["schemas"]["WorkText"];
        };
        ReviewFile: {
            path: components["schemas"]["ArtifactRelativePath"];
            /** @description SHA-256 小寫十六進位 */
            fingerprint: string;
        };
        ReviewSnapshot: {
            snapshotId: components["schemas"]["SdlcId"];
            repo: components["schemas"]["SdlcId"];
            base: components["schemas"]["WorkText"];
            head: components["schemas"]["WorkText"];
        };
        /** @description 依清單解析 src，拒絕尺寸不符及越界。保留原像素，1×1 視為點。x、w 除原寬，y、h 除原高。 */
        ImageRegion: {
            /** @constant */
            v: 1;
            src: components["schemas"]["ArtifactRelativePath"];
            sourceLine: components["schemas"]["SdlcRevision"];
            naturalWidth: components["schemas"]["SdlcRevision"];
            naturalHeight: components["schemas"]["SdlcRevision"];
            box: {
                x: number;
                y: number;
                w: components["schemas"]["SdlcRevision"];
                h: components["schemas"]["SdlcRevision"];
            };
        };
        /** @description 伺服器依指定版本驗算。文字正規化 LF 後以 Unicode scalar 零起點非空半開區間，禁止切開字素群，摘要取節錄 UTF-8。差異行號從 1 起含末行，核對順序與實際範圍。圖片以校正方向原圖為準，限有限值且 x+w、y+h 均不超過 1。 */
        ArtifactAnchor: {
            /** @constant */
            kind: "global";
        } | {
            /** @constant */
            kind: "text";
            start: number;
            end: components["schemas"]["SdlcRevision"];
            /** @description SHA-256 小寫十六進位 */
            excerptDigest: string;
        } | {
            /** @constant */
            kind: "diff";
            repo: components["schemas"]["SdlcId"];
            base: components["schemas"]["WorkText"];
            head: components["schemas"]["WorkText"];
            path: components["schemas"]["ArtifactRelativePath"];
            /** @enum {string} */
            side: "base" | "head";
            startLine: components["schemas"]["SdlcRevision"];
            endLine: components["schemas"]["SdlcRevision"];
        } | {
            /** @constant */
            kind: "file";
            path: components["schemas"]["ArtifactRelativePath"];
        } | {
            /** @constant */
            kind: "image";
            width: components["schemas"]["SdlcRevision"];
            height: components["schemas"]["SdlcRevision"];
            x: number;
            y: number;
            w: number;
            h: number;
        } | {
            /** @constant */
            kind: "test";
            runId: components["schemas"]["SdlcId"];
            caseId: components["schemas"]["WorkText"];
        };
        /** @description 只回目前版本適用的定位範圍。程式碼審閱須附 snapshot 與檔案指紋。 */
        AnchorSpace: {
            kinds: ("text" | "diff" | "image" | "test" | "global" | "file")[];
            scalarLength?: number;
            snapshot?: components["schemas"]["ReviewSnapshot"];
            files?: components["schemas"]["ReviewFile"][];
            images?: {
                src: components["schemas"]["ArtifactRelativePath"];
                width: components["schemas"]["SdlcRevision"];
                height: components["schemas"]["SdlcRevision"];
            }[];
            testCases?: components["schemas"]["TestCaseRef"][];
        };
        /** @description 大小以位元組計。保留原文、rawPatch 與 gitRef，原始內容僅經受權 content 串流提供，禁止物件網址。 */
        ArtifactMetadata: {
            artifactId: components["schemas"]["SdlcId"];
            revision: components["schemas"]["SdlcRevision"];
            visitId: components["schemas"]["SdlcId"];
            /** @enum {string} */
            kind: "plan" | "document" | "diff" | "image" | "test" | "report" | "file";
            resultVersion: components["schemas"]["ResultVersion"];
            mediaType: components["schemas"]["WorkText"];
            size: number;
            /** @description SHA-256 小寫十六進位 */
            digest: string;
            allowedActions: ("preview" | "download" | "annotate" | "import" | "review")[];
            /** @enum {string} */
            previewState: "ready" | "pending" | "unsupported" | "blocked" | "failed";
            source: components["schemas"]["WorkText"];
            gitRef?: components["schemas"]["WorkText"];
            filename?: components["schemas"]["WorkText"];
        };
        ArtifactPage: {
            items: components["schemas"]["ArtifactMetadata"][];
            nextCursor?: components["schemas"]["WorkText"];
        };
        /** @description 不可覆寫修訂歷史，撤回僅留授權摘要。換版顯示上一版，不自動搬移。context 限審閱者，排除計數、摘要、草稿、匯出、正式回饋和 Agent 輸入。 */
        Annotation: {
            annotationId: components["schemas"]["SdlcId"];
            revision: components["schemas"]["SdlcRevision"];
            artifactId: components["schemas"]["SdlcId"];
            artifactRevision: components["schemas"]["SdlcRevision"];
            visitId: components["schemas"]["SdlcId"];
            actor: components["schemas"]["ThreadActor"];
            /** Format: date-time */
            at: string;
            source: components["schemas"]["WorkText"];
            /** @enum {string} */
            role: "feedback" | "context";
            /** @enum {string} */
            state: "open" | "resolved" | "withdrawn";
            /** @enum {string} */
            location: "located" | "unanchored";
            anchor?: components["schemas"]["ArtifactAnchor"];
            /** @enum {string} */
            type: "comment" | "suggestion" | "concern" | "deletion";
            body?: components["schemas"]["WorkText"];
            suggestedCode?: components["schemas"]["WorkText"];
            originalText?: components["schemas"]["WorkText"];
            imageRegion?: components["schemas"]["ImageRegion"];
            testCaseRef?: components["schemas"]["TestCaseRef"];
            inReplyTo?: components["schemas"]["SdlcId"];
            frozen: boolean;
            reason?: components["schemas"]["WorkText"];
            attachmentIds?: components["schemas"]["SdlcId"][];
        } & unknown;
        AnnotationCollection: {
            annotations: components["schemas"]["Annotation"][];
            version: number;
        };
        ArtifactView: {
            metadata: components["schemas"]["ArtifactMetadata"];
            anchorSpace: components["schemas"]["AnchorSpace"];
            annotations: components["schemas"]["Annotation"][];
            version: number;
        };
        CreateAnnotation: {
            visitId: components["schemas"]["SdlcId"];
            anchor: components["schemas"]["ArtifactAnchor"];
            body: components["schemas"]["WorkText"];
            testCaseRef?: components["schemas"]["TestCaseRef"];
            inReplyTo?: components["schemas"]["SdlcId"];
        };
        AnnotationResult: {
            annotationId: components["schemas"]["SdlcId"];
            revision: components["schemas"]["SdlcRevision"];
            receipt: components["schemas"]["SdlcReceipt"];
        };
        AnnotationAction: {
            /** @enum {string} */
            action: "resolve" | "reopen";
            reason: components["schemas"]["WorkText"];
        };
        /** @description text 更新 body。只追加新修訂，不變更作者、來源、role、父項或成果綁定。 */
        AnnotationPatch: {
            text?: components["schemas"]["WorkText"];
            suggestedCode?: components["schemas"]["WorkText"];
        };
        /** @description 允許 external 區塊與零位移。選文只接受唯一精確匹配作定位，無匹配、多處或未支援圖表列待定位。GLOBAL_COMMENT 不需選文，刪除建議不改原文。 */
        PlanAnnotationImport: {
            source: components["schemas"]["WorkText"];
            id?: components["schemas"]["WorkText"];
            /**
             * @default feedback
             * @enum {unknown}
             */
            role: "feedback" | "context";
            text: components["schemas"]["WorkText"];
            filePath?: components["schemas"]["ArtifactRelativePath"];
            inReplyTo?: components["schemas"]["WorkText"];
            attachmentIds?: components["schemas"]["SdlcId"][];
            /** @enum {string} */
            type: "GLOBAL_COMMENT" | "COMMENT" | "DELETION";
            originalText?: components["schemas"]["WorkText"];
            imageRegion?: components["schemas"]["ImageRegion"];
            startOffset?: number;
            endOffset?: number;
            blockId?: components["schemas"]["WorkText"];
            /** @description 不解析，僅顯示待定位提示。 */
            diagramAnchor?: Record<string, never>;
        } & (unknown & unknown);
        /** @description 核對行序與實際差異。old/new 分別映射 base/head。general 不定位，file 只定位檔案。建議碼只供顯示。 */
        CodeAnnotationImport: ({
            source: components["schemas"]["WorkText"];
            id?: components["schemas"]["WorkText"];
            /**
             * @default feedback
             * @enum {unknown}
             */
            role: "feedback" | "context";
            text?: components["schemas"]["WorkText"];
            filePath?: components["schemas"]["ArtifactRelativePath"];
            inReplyTo?: components["schemas"]["WorkText"];
            attachmentIds?: components["schemas"]["SdlcId"][];
            /**
             * @default line
             * @enum {unknown}
             */
            scope: "line" | "file" | "general";
            /**
             * @default comment
             * @enum {unknown}
             */
            type: "comment" | "suggestion" | "concern";
            lineStart?: components["schemas"]["SdlcRevision"];
            lineEnd?: components["schemas"]["SdlcRevision"];
            /**
             * @default new
             * @enum {unknown}
             */
            side: "old" | "new";
            suggestedCode?: components["schemas"]["WorkText"];
        } & (unknown & unknown & unknown)) | unknown | unknown;
        /** @description 最大 262144 位元組。source 只作標籤，作者依認證。來源會話、工作區、來源 ID 與不可變版本共同映射。只准同範圍已知附件與父項，拒絕缺失、自指、跨串和循環引用。 */
        AnnotationImport: {
            visitId: components["schemas"]["SdlcId"];
            /** @constant */
            mode: "plan";
            /** @constant */
            profile: "duke-plannotator-1";
            payload: components["schemas"]["PlanAnnotationImport"] | {
                annotations: components["schemas"]["PlanAnnotationImport"][];
            };
        } | {
            visitId: components["schemas"]["SdlcId"];
            /** @constant */
            mode: "review";
            /** @constant */
            profile: "duke-plannotator-1";
            payload: components["schemas"]["CodeAnnotationImport"] | {
                annotations: components["schemas"]["CodeAnnotationImport"][];
            };
        };
        /** @description 依輸入順序逐一映射，index 從零起算，來源未提供 ID 時省略 sourceId。 */
        AnnotationImportResult: {
            ids: components["schemas"]["SdlcId"][];
            mapping: {
                index: number;
                sourceId?: components["schemas"]["WorkText"];
                annotationId: components["schemas"]["SdlcId"];
            }[];
            version: components["schemas"]["SdlcRevision"];
            receipt: components["schemas"]["SdlcReceipt"];
        };
        /** @description 依本人、工作區、造訪、程式庫、基準、目標與快照隔離。路徑唯一，指紋改變即取消已閱。 */
        ReviewProgress: {
            snapshotId: components["schemas"]["SdlcId"];
            viewedFiles: components["schemas"]["ReviewFile"][];
        };
        ReviewProgressResult: {
            progress: components["schemas"]["ReviewProgress"];
            receipt: components["schemas"]["SdlcReceipt"];
        };
        /** @description 伺服器由原操作凍結派工輸入，無選取時仍綁不可變空集合。核對 ticket.inputRevision、reservation.attemptId 與當前造訪。同一次嘗試不得更換關聯。 */
        DispatchInputV2: {
            operationId: components["schemas"]["SdlcId"];
            inputRevision: string;
            feedbackSetId: components["schemas"]["SdlcId"];
            attemptId: components["schemas"]["SdlcId"];
        };
        /** @description ETag 涵蓋造訪、政策、綁定與嘗試。未受理不可視為執行中。結果不明保留原預留，依查詢能力對帳或人工查核。 */
        ClaimViewV2: {
            contextBlockers?: components["schemas"]["ContextBlocker"][];
            synthetic: boolean;
            context: components["schemas"]["DispatchContext"];
            candidates: components["schemas"]["StageEligibility"][];
            decision?: components["schemas"]["ClaimDecision"];
            acceptance?: components["schemas"]["AdapterAcceptanceV2"];
            dispatchInput?: components["schemas"]["DispatchInputV2"];
            leaseId?: components["schemas"]["SdlcId"];
        } & (unknown & unknown);
        /** @description 混合節點允許多種來源競爭，實際一次只有一種。Push 限調度端，Pull 限該實例，指定限有權工程師。能力、技能、容量、費用和拆分深度由服務端重算。 */
        ClaimWorkItemV2: {
            synthetic: boolean;
            expected: components["schemas"]["DispatchContext"];
            /** @enum {unknown} */
            mode: "push" | "pull" | "manual";
            instanceId: components["schemas"]["SdlcId"];
            key: components["schemas"]["AgentCatalogKey"];
        };
        ConfirmAcceptanceV2: {
            synthetic: boolean;
            expected: components["schemas"]["DispatchContext"];
            acceptance: components["schemas"]["AdapterAcceptanceV2"];
            dispatchInput: components["schemas"]["DispatchInputV2"];
            leaseId: components["schemas"]["SdlcId"];
        };
        /** @description 租約識別不作憑證。原嘗試序號嚴格遞增，舊租約僅可在獨立查核權限下提交 probe 或 cleanup 證據，不續租、不採用過期成果。 */
        ReportRunEventV2: {
            synthetic: boolean;
            expected: components["schemas"]["DispatchContext"];
            reservation: components["schemas"]["ClaimReservation"];
            leaseId: components["schemas"]["SdlcId"];
            sequence: components["schemas"]["SdlcRevision"];
            signal: components["schemas"]["RunSignalV2"];
            dispatchInput: components["schemas"]["DispatchInputV2"];
        };
        /** @description 原預留及造訪供定位。待查留原列，僅已核銷且重新驗權通過才可重派。 */
        RunSummaryV2: {
            synthetic: boolean;
            context: components["schemas"]["DispatchContext"];
            reservation: components["schemas"]["ClaimReservation"];
            revision: components["schemas"]["SdlcRevision"];
            state: components["schemas"]["RunState"];
            /** @enum {unknown} */
            health: "online" | "busy" | "offline" | "unknown" | "revoked";
            usage: components["schemas"]["RunUsage"];
            clock?: components["schemas"]["RunClock"];
            incident?: components["schemas"]["RunIncident"];
            decision?: components["schemas"]["DecisionRef"];
            stop?: components["schemas"]["StopCheck"];
            allowedActions: components["schemas"]["RunAction"][];
            dispatchInput: components["schemas"]["DispatchInputV2"];
        } & (unknown & unknown & unknown & unknown);
        ClaimOutcomeV2: {
            decision: components["schemas"]["ClaimDecision"];
            receipt: components["schemas"]["SdlcReceipt"];
            dispatchInput?: components["schemas"]["DispatchInputV2"];
            leaseId?: components["schemas"]["SdlcId"];
        } & unknown;
        /** @description 受理證據須綁原實例、預留、嘗試、操作、輸入修訂及凍結集合。acceptedInput 必須等於原 dispatchInput，無法驗證維持 sent_unknown。 */
        AdapterAcceptanceV2: ({
            attemptId: components["schemas"]["SdlcId"];
            instanceId: components["schemas"]["SdlcId"];
            reservationId: components["schemas"]["SdlcId"];
            key: components["schemas"]["AgentCatalogKey"];
            /** @enum {unknown} */
            state: "accepted" | "sent_unknown";
            externalWorkId?: string;
            acceptanceVersion?: components["schemas"]["SdlcRevision"];
            acceptedInput?: components["schemas"]["DispatchInputV2"];
            acceptanceReceiptId?: components["schemas"]["SdlcId"];
            evidenceId?: components["schemas"]["SdlcId"];
        } & unknown) & ({
            /** @constant */
            state: "accepted";
            externalWorkId: string;
            acceptanceVersion: components["schemas"]["SdlcRevision"];
        } | {
            /** @constant */
            state: "sent_unknown";
            externalWorkId?: never;
            acceptanceVersion?: never;
        });
        AcceptanceOutcomeV2: {
            acceptance: components["schemas"]["AdapterAcceptanceV2"];
            receipt: components["schemas"]["SdlcReceipt"];
        };
        /** @description 限受信轉接器。結果逐筆核對原受理收據與有效輸入，COMPLETED 必須綁成果版本。心跳只供租約，probe 與 cleanup 只供查核。 */
        RunSignalV2: {
            /** @constant */
            kind: "heartbeat";
        } | {
            /** @constant */
            kind: "progress";
            /** @enum {unknown} */
            source: "stage" | "tool" | "test" | "artifact" | "checkpoint";
            evidenceId: components["schemas"]["SdlcId"];
        } | ({
            /** @constant */
            kind: "result";
            /** @enum {unknown} */
            result: "COMPLETED" | "NEEDS_INPUT" | "NEEDS_DECISION" | "NEEDS_APPROVAL" | "BLOCKED" | "VALIDATION_FAILED" | "FAILED" | "CANCELLED";
            reasonId: components["schemas"]["SdlcId"];
            evidenceId: components["schemas"]["SdlcId"];
            receiptId: components["schemas"]["SdlcId"];
            acceptanceReceiptId: components["schemas"]["SdlcId"];
            resultVersion?: components["schemas"]["ResultVersion"];
        } & unknown) | {
            /** @constant */
            kind: "error";
            errorId: components["schemas"]["SdlcId"];
            evidenceId: components["schemas"]["SdlcId"];
        } | {
            /** @constant */
            kind: "probe";
            queryId: components["schemas"]["SdlcId"];
            /** @enum {unknown} */
            status: "running" | "completed" | "stopped" | "unknown";
            evidenceId: components["schemas"]["SdlcId"];
        } | {
            /** @constant */
            kind: "cleanup";
            queryId: components["schemas"]["SdlcId"];
            stopReceiptId: components["schemas"]["SdlcId"];
            releaseReceiptId: components["schemas"]["SdlcId"];
            reconciliationId: components["schemas"]["SdlcId"];
        };
        RunTimelineEventV2: {
            revision: components["schemas"]["SdlcRevision"];
            /** Format: date-time */
            recordedAt: string;
            /** @constant */
            kind: "report";
            sequence: components["schemas"]["SdlcRevision"];
            signal: components["schemas"]["RunSignalV2"];
            effectiveProgress: boolean;
        } | {
            revision: components["schemas"]["SdlcRevision"];
            /** Format: date-time */
            recordedAt: string;
            /** @enum {unknown} */
            kind: "warning" | "restart_reconcile" | "fenced" | "stop_requested" | "released";
            evidenceId: components["schemas"]["SdlcId"];
        } | {
            revision: components["schemas"]["SdlcRevision"];
            /** Format: date-time */
            recordedAt: string;
            /** @constant */
            kind: "notified";
            /** @enum {unknown} */
            reason: "no_progress" | "reconciliation_required" | "human_required";
            notificationId: components["schemas"]["SdlcId"];
        } | {
            revision: components["schemas"]["SdlcRevision"];
            /** Format: date-time */
            recordedAt: string;
            /** @enum {unknown} */
            kind: "probe_requested" | "cleanup_requested";
            queryId: components["schemas"]["SdlcId"];
        } | {
            revision: components["schemas"]["SdlcRevision"];
            /** Format: date-time */
            recordedAt: string;
            /** @constant */
            kind: "incident";
            incident: components["schemas"]["RunIncident"];
        } | {
            revision: components["schemas"]["SdlcRevision"];
            /** Format: date-time */
            recordedAt: string;
            /** @constant */
            kind: "control";
            action: components["schemas"]["RunAction"];
        };
        /** @description 依 revision 遞增。leaseId 僅原受信轉接器可見。最新有效證據供中斷交接，重讀時逐項重驗來源。 */
        RunDetailV2: {
            run: components["schemas"]["RunSummaryV2"];
            policy: components["schemas"]["RunPolicy"];
            lastSequence: number;
            events: components["schemas"]["RunTimelineEventV2"][];
            leaseId?: components["schemas"]["SdlcId"];
            latestEvidenceId?: components["schemas"]["SdlcId"];
        };
        RunOutcomeV2: {
            run: components["schemas"]["RunSummaryV2"];
            receipt: components["schemas"]["SdlcReceipt"];
        };
        /** @description 未選工作區時省略 organizationId 與 workspaceId，選定後或工作區限定憑證須同時回傳兩者。 */
        SessionPrincipalV2: {
            /** Format: uuid */
            userId: string;
            /** Format: uuid */
            organizationId?: string;
            /** Format: uuid */
            workspaceId?: string;
            displayName: string;
            /** @constant */
            kind: "human";
            platformAdmin: boolean;
            issuer?: string;
            subject?: string;
            deviceSessionId: components["schemas"]["SdlcId"];
        };
    };
    responses: {
        /** @description too_large */
        Error413: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                "application/json": {
                    /** @constant */
                    code: "too_large";
                    message: string;
                    /** Format: uuid */
                    requestId: string;
                };
            };
        };
        /** @description bad_request */
        Error400: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                "application/json": {
                    /** @constant */
                    code: "bad_request";
                    message: string;
                    /** Format: uuid */
                    requestId: string;
                };
            };
        };
        /** @description unauthenticated */
        Error401: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                "application/json": {
                    /** @constant */
                    code: "unauthenticated";
                    message: string;
                    /** Format: uuid */
                    requestId: string;
                };
            };
        };
        /** @description denied */
        Error403: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                "application/json": {
                    /** @constant */
                    code: "denied";
                    message: string;
                    /** Format: uuid */
                    requestId: string;
                };
            };
        };
        /** @description hidden */
        Error404: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                "application/json": {
                    /** @constant */
                    code: "hidden";
                    message: string;
                    /** Format: uuid */
                    requestId: string;
                };
            };
        };
        /** @description conflict */
        Error409: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                "application/json": {
                    /** @enum {string} */
                    code: "conflict" | "lease_lost" | "reconciliation_required";
                    message: string;
                    /** Format: uuid */
                    requestId: string;
                };
            };
        };
        /** @description stale */
        Error412: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                "application/json": {
                    /** @constant */
                    code: "stale";
                    message: string;
                    /** Format: uuid */
                    requestId: string;
                };
            };
        };
        /** @description invalid */
        Error422: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                "application/json": {
                    /** @constant */
                    code: "invalid";
                    message: string;
                    /** Format: uuid */
                    requestId: string;
                };
            };
        };
        /** @description precondition_required */
        Error428: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                "application/json": {
                    /** @constant */
                    code: "precondition_required";
                    message: string;
                    /** Format: uuid */
                    requestId: string;
                };
            };
        };
        /** @description rate_limited */
        Error429: {
            headers: {
                "Retry-After"?: number;
                [name: string]: unknown;
            };
            content: {
                "application/json": {
                    /** @constant */
                    code: "rate_limited";
                    message: string;
                    /** Format: uuid */
                    requestId: string;
                };
            };
        };
        /** @description unavailable */
        Error503: {
            headers: {
                "Retry-After"?: number;
                [name: string]: unknown;
            };
            content: {
                "application/json": {
                    /** @constant */
                    code: "unavailable";
                    message: string;
                    /** Format: uuid */
                    requestId: string;
                };
            };
        };
        /** @description 已落盤的資源 ID */
        RegistryCreated: {
            headers: {
                "Cache-Control": "no-store";
                [name: string]: unknown;
            };
            content: {
                "application/json": components["schemas"]["RegistryResource"];
            };
        };
        /** @description 不含憑證 */
        AnalysisRepository: {
            headers: {
                ETag: string;
                "Cache-Control": "no-store";
                [name: string]: unknown;
            };
            content: {
                "application/json": components["schemas"]["AnalysisRepository"];
            };
        };
        /** @description 目前設定 */
        AnalysisPolicy: {
            headers: {
                ETag: string;
                "Cache-Control": "no-store";
                [name: string]: unknown;
            };
            content: {
                "application/json": components["schemas"]["AnalysisPolicyView"];
            };
        };
        /** @description too_large */
        Error413V2: {
            headers: {
                "Cache-Control": "no-store";
                [name: string]: unknown;
            };
            content: {
                "application/json": {
                    /** @constant */
                    code: "too_large";
                    message: string;
                    /** Format: uuid */
                    requestId: string;
                };
            };
        };
        /** @description bad_request */
        Error400V2: {
            headers: {
                "Cache-Control": "no-store";
                [name: string]: unknown;
            };
            content: {
                "application/json": {
                    /** @constant */
                    code: "bad_request";
                    message: string;
                    /** Format: uuid */
                    requestId: string;
                };
            };
        };
        /** @description unauthenticated */
        Error401V2: {
            headers: {
                "Cache-Control": "no-store";
                [name: string]: unknown;
            };
            content: {
                "application/json": {
                    /** @constant */
                    code: "unauthenticated";
                    message: string;
                    /** Format: uuid */
                    requestId: string;
                };
            };
        };
        /** @description denied */
        Error403V2: {
            headers: {
                "Cache-Control": "no-store";
                [name: string]: unknown;
            };
            content: {
                "application/json": {
                    /** @constant */
                    code: "denied";
                    message: string;
                    /** Format: uuid */
                    requestId: string;
                };
            };
        };
        /** @description hidden */
        Error404V2: {
            headers: {
                "Cache-Control": "no-store";
                [name: string]: unknown;
            };
            content: {
                "application/json": {
                    /** @constant */
                    code: "hidden";
                    message: string;
                    /** Format: uuid */
                    requestId: string;
                };
            };
        };
        /** @description conflict */
        Error409V2: {
            headers: {
                "Cache-Control": "no-store";
                [name: string]: unknown;
            };
            content: {
                "application/json": {
                    /** @enum {string} */
                    code: "conflict" | "lease_lost" | "reconciliation_required";
                    message: string;
                    /** Format: uuid */
                    requestId: string;
                };
            };
        };
        /** @description stale */
        Error412V2: {
            headers: {
                "Cache-Control": "no-store";
                [name: string]: unknown;
            };
            content: {
                "application/json": {
                    /** @constant */
                    code: "stale";
                    message: string;
                    /** Format: uuid */
                    requestId: string;
                };
            };
        };
        /** @description invalid */
        Error422V2: {
            headers: {
                "Cache-Control": "no-store";
                [name: string]: unknown;
            };
            content: {
                "application/json": {
                    /** @constant */
                    code: "invalid";
                    message: string;
                    /** Format: uuid */
                    requestId: string;
                };
            };
        };
        /** @description precondition_required */
        Error428V2: {
            headers: {
                "Cache-Control": "no-store";
                [name: string]: unknown;
            };
            content: {
                "application/json": {
                    /** @constant */
                    code: "precondition_required";
                    message: string;
                    /** Format: uuid */
                    requestId: string;
                };
            };
        };
        /** @description rate_limited */
        Error429V2: {
            headers: {
                /** @description 建議等待秒數，結果不明仍須先對帳 */
                "Retry-After"?: number;
                "Cache-Control": "no-store";
                [name: string]: unknown;
            };
            content: {
                "application/json": {
                    /** @constant */
                    code: "rate_limited";
                    message: string;
                    /** Format: uuid */
                    requestId: string;
                };
            };
        };
        /** @description unavailable */
        Error503V2: {
            headers: {
                /** @description 建議等待秒數，結果不明仍須先對帳 */
                "Retry-After"?: number;
                "Cache-Control": "no-store";
                [name: string]: unknown;
            };
            content: {
                "application/json": {
                    /** @constant */
                    code: "unavailable";
                    message: string;
                    /** Format: uuid */
                    requestId: string;
                };
            };
        };
        /** @description 續讀窗已過，清除游標後完整重建 */
        Error410V2: {
            headers: {
                "Cache-Control": "no-store";
                [name: string]: unknown;
            };
            content: {
                "application/json": {
                    /** @constant */
                    code: "cursor_expired";
                    message: string;
                    /** Format: uuid */
                    requestId: string;
                };
            };
        };
        /** @description 內容範圍無效 */
        Error416V2: {
            headers: {
                "Cache-Control": "no-store";
                "Content-Range": string;
                [name: string]: unknown;
            };
            content: {
                "application/json": {
                    /** @constant */
                    code: "range_not_satisfiable";
                    message: string;
                    /** Format: uuid */
                    requestId: string;
                };
            };
        };
    };
    parameters: {
        decisionId: components["schemas"]["SdlcId"];
        runId: components["schemas"]["SdlcId"];
        workItemId: components["schemas"]["SdlcId"];
        providerId: string;
        taskId: string;
        ticketId: string;
        operationId: string;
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
        Reportingcursor: string;
        Reportinglimit: number;
        ReportingworkspaceId: string;
        ReportingticketId: string;
        ReportingcommentId: string;
        ReportingattachmentId: string;
        "ReportingUpload-Token": string;
        ReportingdraftId: string;
        RegistryWorkspace: components["schemas"]["RegistryId"];
        RegistryId: components["schemas"]["RegistryId"];
        AnalysisWorkspace: components["schemas"]["AnalysisID"];
        AnalysisTicket: components["schemas"]["AnalysisID"];
    };
    requestBodies: {
        AnalysisRepository: {
            content: {
                "application/json": components["schemas"]["AnalysisRepositoryInput"];
            };
        };
    };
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
                unread?: boolean;
                replyNeeded?: boolean;
                /** @description 原單報案人經可信身分對應後為目前主體。僅受派、代匯入或無法確認對應均不算。 */
                reportedByMe?: boolean;
                /** @description 尚未解決、結案或取消，且伺服器查詢時間已晚於目前有效的處理期限。無期限、剛好到期或已逾期結案均不算。 */
                overdue?: boolean;
                /** @description 嚴重度為 S1 或符合 overdue 的有效逾期條件。P0 不代表 S1。false 表示兩者皆不符合。與其他篩選取交集，逐單驗權後、分頁前判斷。 */
                criticalOrOverdue?: boolean;
                /** @description 本輪仍有可見且有效的待接手、人工審查或核准事項。單純暫停、已接手處理或等待報案人補件、確認均不足以符合。 */
                awaitingHuman?: boolean;
                sourceKind?: "builtin" | "jira" | "gitlab";
                connectionId?: string;
                projectRef?: string;
                status?: "new" | "open" | "in_progress" | "waiting" | "resolved" | "closed" | "cancelled";
                sourceState?: string;
                /** @description 精確比對控制狀態。awaiting_human 表示等待人工接手，與涵蓋可見待審或待核准事項的 awaitingHuman 布林條件各自判斷。 */
                control?: "active" | "paused" | "awaiting_human" | "blocked" | "manual_takeover" | "cancelled" | "reconciling";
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
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        items: (components["schemas"]["TicketSummary"] | components["schemas"]["PublicTicket"])[];
                        nextCursor?: string;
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
        };
    };
    createTicket: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
            };
            path: {
                workspaceId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["CreateTicket"];
            };
        };
        responses: {
            /** @description 已持久受理，依操作識別查收據 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["TicketReceipt"];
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
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["TicketDetail"] | components["schemas"]["PublicTicket"];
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
    deleteTicket: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["ReportingworkspaceId"];
                ticketId: components["parameters"]["ReportingticketId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 同步完成，state 為 recorded */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ReportingReceipt"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    updateTicket: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["ReportingworkspaceId"];
                ticketId: components["parameters"]["ReportingticketId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ReportingReport"];
            };
        };
        responses: {
            /** @description 同步完成，state 為 recorded */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ReportingReceipt"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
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
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        items: components["schemas"]["ReportingMessage"][];
                        nextCursor?: string;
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
        };
    };
    postMessage: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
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
            /** @description 已持久受理，依操作識別查收據 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ActionReceipt"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listAcceptances: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["Reportingcursor"];
                limit?: components["parameters"]["Reportinglimit"];
            };
            header?: never;
            path: {
                workspaceId: components["parameters"]["ReportingworkspaceId"];
                ticketId: components["parameters"]["ReportingticketId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ReportingAcceptancePage"];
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
    acceptTicket: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: string;
                ticketId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["AcceptanceInput"];
            };
        };
        responses: {
            /** @description 已持久受理，依操作識別查收據 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ActionReceipt"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    assistTicket: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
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
                    kind: "analysis" | "draft";
                };
            };
        };
        responses: {
            /** @description 僅供內部參考 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** @enum {unknown} */
                        kind: "analysis" | "draft";
                        /** @constant */
                        method: "local_rules";
                        inputRevision: string;
                        body: string;
                    };
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    controlTicket: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: string;
                ticketId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["Control"];
            };
        };
        responses: {
            /** @description 已持久受理，依操作識別查收據 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ActionReceipt"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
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
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Task"];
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
    cancelTask: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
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
            /** @description 已持久受理，依操作識別查收據 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["CancellationReceipt"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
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
                    ETag: string;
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
            409: components["responses"]["Error409"];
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
            413: components["responses"]["Error413"];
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
            409: components["responses"]["Error409"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    updateSource: {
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
            413: components["responses"]["Error413"];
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
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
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
            413: components["responses"]["Error413"];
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
            413: components["responses"]["Error413"];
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
            409: components["responses"]["Error409"];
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
                    ETag: string;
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
            409: components["responses"]["Error409"];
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
                    ETag: string;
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
            409: components["responses"]["Error409"];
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
                    ETag: string;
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
            409: components["responses"]["Error409"];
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
                    ETag: string;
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
            409: components["responses"]["Error409"];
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
            409: components["responses"]["Error409"];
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
            413: components["responses"]["Error413"];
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
            413: components["responses"]["Error413"];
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
            413: components["responses"]["Error413"];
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
                    "Cache-Control": "no-store";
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
            409: components["responses"]["Error409"];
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
                    "Cache-Control": "no-store";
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
            409: components["responses"]["Error409"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    logout: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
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
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    switchWorkspace: {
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
                "application/json": components["schemas"]["SwitchWorkspaceInput"];
            };
        };
        responses: {
            /** @description 已切換工作區 */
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
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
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
                    "Cache-Control": "no-store";
                    ETag: string;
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
            409: components["responses"]["Error409"];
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
                    "Cache-Control": "no-store";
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
            413: components["responses"]["Error413"];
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
                    "Cache-Control": "no-store";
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
    updateOrganization: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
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
                    "Cache-Control": "no-store";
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
            413: components["responses"]["Error413"];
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
                    "Cache-Control": "no-store";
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
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readAccessMatrix: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
                search?: string;
                groupId?: components["schemas"]["SdlcId"];
                workspaceIds?: components["schemas"]["SdlcId"][];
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
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AccessMatrix"];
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
    listOrganizationGroups: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
                search?: string;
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
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["OrganizationGroupPage"];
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
    createOrganizationGroup: {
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
                "application/json": components["schemas"]["OrganizationGroupInput"];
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
                    "application/json": components["schemas"]["CreatedGroupReceipt"];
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
    readOrganizationGroup: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                organizationId: components["parameters"]["organizationId"];
                groupId: components["schemas"]["SdlcId"];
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
                    "application/json": components["schemas"]["OrganizationGroup"];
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
    replaceOrganizationGroup: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                organizationId: components["parameters"]["organizationId"];
                groupId: components["schemas"]["SdlcId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["OrganizationGroupInput"];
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
                    "application/json": components["schemas"]["ReplacedGroupReceipt"];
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
    deleteOrganizationGroup: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                organizationId: components["parameters"]["organizationId"];
                groupId: components["schemas"]["SdlcId"];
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
                    "application/json": components["schemas"]["DeletedGroupReceipt"];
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
    lookupOrganizationGroupReceipt: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                organizationId: components["parameters"]["organizationId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["OrganizationGroupReceiptLookup"];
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
                    "application/json": components["schemas"]["OrganizationGroupReceipt"];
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
    lookupOrganizationMembershipReceipt: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                organizationId: components["parameters"]["organizationId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["OrganizationMembershipReceiptLookup"];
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
                    "application/json": components["schemas"]["OrganizationMembershipReceipt"];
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
                    "Cache-Control": "no-store";
                    ETag: string;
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
            409: components["responses"]["Error409"];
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
                    "Cache-Control": "no-store";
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
            409: components["responses"]["Error409"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    putOrganizationMember: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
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
                    "Cache-Control": "no-store";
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
            413: components["responses"]["Error413"];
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
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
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
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    lookupWorkspaceMembershipReceipt: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["WorkspaceMembershipReceiptLookup"];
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
                    "application/json": components["schemas"]["WorkspaceMembershipReceipt"];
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
                    "Cache-Control": "no-store";
                    ETag: string;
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
            409: components["responses"]["Error409"];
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
                    "Cache-Control": "no-store";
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
            409: components["responses"]["Error409"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    putWorkspaceMember: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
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
                    "Cache-Control": "no-store";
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
            413: components["responses"]["Error413"];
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
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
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
            413: components["responses"]["Error413"];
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
                    "Cache-Control": "no-store";
                    ETag: string;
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
            409: components["responses"]["Error409"];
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
                    "Cache-Control": "no-store";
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
            413: components["responses"]["Error413"];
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
                    "Cache-Control": "no-store";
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
    updateServiceAccount: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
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
                    "Cache-Control": "no-store";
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
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readOverview: {
        parameters: {
            query?: {
                include?: "alerts";
                /** @description 省略取全部，依首要責任篩選，不改側欄或總數 */
                kind?: "direct" | "escalated" | "required_vote" | "reply" | "execute" | "review";
                limit?: number;
                cursor?: components["schemas"]["OverviewCursor"];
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
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["WorkspaceOverview"];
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
    readFavorites: {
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
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["WorkspaceFavorites"];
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
    replaceFavorites: {
        parameters: {
            query?: never;
            header: {
                "If-Match": components["parameters"]["If-Match"];
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
            };
            path: {
                organizationId: components["parameters"]["organizationId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ReplaceFavoritesInput"];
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
                    "application/json": components["schemas"]["FavoritesReceipt"];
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
    lookupFavoritesReceipt: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                organizationId: components["parameters"]["organizationId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["FavoritesReceiptLookup"];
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
                    "application/json": components["schemas"]["FavoritesReceipt"];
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
                    "Cache-Control": "no-store";
                    ETag: string;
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
            409: components["responses"]["Error409"];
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
                    "Cache-Control": "no-store";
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
            413: components["responses"]["Error413"];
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
                    "Cache-Control": "no-store";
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
    updateWorkspace: {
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
                "application/json": components["schemas"]["UpdateWorkspace"];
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
                    "application/json": components["schemas"]["Workspace"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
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
                    "Cache-Control": "no-store";
                    ETag: string;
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
            409: components["responses"]["Error409"];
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
                    "Cache-Control": "no-store";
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
            413: components["responses"]["Error413"];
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
                    "Cache-Control": "no-store";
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
    unbindExternalAccount: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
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
            413: components["responses"]["Error413"];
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
                    "Cache-Control": "no-store";
                    ETag: string;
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
            409: components["responses"]["Error409"];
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
            413: components["responses"]["Error413"];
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
                    "Cache-Control": "no-store";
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
            409: components["responses"]["Error409"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    revokeToken: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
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
            413: components["responses"]["Error413"];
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
                    "Cache-Control": "no-store";
                    ETag: string;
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
            409: components["responses"]["Error409"];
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
                    "Cache-Control": "no-store";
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
                    "Cache-Control": "no-store";
                    ETag: string;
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
            409: components["responses"]["Error409"];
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
                    "Cache-Control": "no-store";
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
            413: components["responses"]["Error413"];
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
                    "Cache-Control": "no-store";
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
    updateConnection: {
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
        requestBody: {
            content: {
                "application/json": components["schemas"]["UpdateConnection"];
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
                    "application/json": components["schemas"]["Connection"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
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
                    "Cache-Control": "no-store";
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
            413: components["responses"]["Error413"];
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
                    "Cache-Control": "no-store";
                    ETag: string;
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
            409: components["responses"]["Error409"];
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
                    "Cache-Control": "no-store";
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
            413: components["responses"]["Error413"];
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
                    "Cache-Control": "no-store";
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
    revokeConnectionGrant: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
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
            413: components["responses"]["Error413"];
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
                    "Cache-Control": "no-store";
                    ETag: string;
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
            409: components["responses"]["Error409"];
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
                    "Cache-Control": "no-store";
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
            413: components["responses"]["Error413"];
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
                    "Cache-Control": "no-store";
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
                    "Cache-Control": "no-store";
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
            413: components["responses"]["Error413"];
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
                    "Cache-Control": "no-store";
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
                    "Cache-Control": "no-store";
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
            413: components["responses"]["Error413"];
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
                    "Cache-Control": "no-store";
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
            413: components["responses"]["Error413"];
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
            413: components["responses"]["Error413"];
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
            413: components["responses"]["Error413"];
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
            413: components["responses"]["Error413"];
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
            409: components["responses"]["Error409"];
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
            409: components["responses"]["Error409"];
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
            409: components["responses"]["Error409"];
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
            413: components["responses"]["Error413"];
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
            413: components["responses"]["Error413"];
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
            413: components["responses"]["Error413"];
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
            413: components["responses"]["Error413"];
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
            409: components["responses"]["Error409"];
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
            409: components["responses"]["Error409"];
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
            409: components["responses"]["Error409"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readChanges: {
        parameters: {
            query?: {
                cursor?: string;
            };
            header?: never;
            path: {
                workspaceId: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權後的現況 */
            200: {
                headers: {
                    ETag: string;
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        changes: {
                            publicProgress?: components["schemas"]["PublicProgress"];
                            eventId: string;
                            /** Format: uuid */
                            ticketId: string;
                            sourceRevision: string;
                            /** @enum {unknown} */
                            kind: "ticket.created" | "ticket.updated" | "ticket.reopened" | "ticket.closed" | "ticket.deleted" | "comment.created" | "comment.updated" | "comment.deleted" | "analysis.requested";
                            /** Format: date-time */
                            occurredAt: string;
                            commentId?: string;
                        }[];
                        nextCursor: string;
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
        };
    };
    startPublicReport: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
            };
            path: {
                workspaceId: components["parameters"]["ReportingworkspaceId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 僅首次顯示，禁止記錄或快取 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ReportingCredential"];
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
    createPublicTicket: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
            };
            path: {
                workspaceId: components["parameters"]["ReportingworkspaceId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["DirectReport"];
            };
        };
        responses: {
            /** @description 已持久受理，依操作識別查收據 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["PublicTicketReceipt"];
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
    markRead: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["ReportingworkspaceId"];
                ticketId: components["parameters"]["ReportingticketId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ReportingReadPosition"];
            };
        };
        responses: {
            /** @description 同步完成，state 為 recorded */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ReportingReceipt"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listHandoffs: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["Reportingcursor"];
                limit?: components["parameters"]["Reportinglimit"];
            };
            header?: never;
            path: {
                workspaceId: components["parameters"]["ReportingworkspaceId"];
                ticketId: components["parameters"]["ReportingticketId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ReportingHandoffPage"];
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
    withdrawMessage: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["ReportingworkspaceId"];
                ticketId: components["parameters"]["ReportingticketId"];
                commentId: components["parameters"]["ReportingcommentId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 同步完成，state 為 recorded */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ReportingReceipt"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    editMessage: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["ReportingworkspaceId"];
                ticketId: components["parameters"]["ReportingticketId"];
                commentId: components["parameters"]["ReportingcommentId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ReportingEditMessage"];
            };
        };
        responses: {
            /** @description 同步完成，state 為 recorded */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ReportingReceipt"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    startUpload: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
            };
            path: {
                workspaceId: components["parameters"]["ReportingworkspaceId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ReportingUploadInput"];
            };
        };
        responses: {
            /** @description 僅首次顯示，禁止記錄或快取 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ReportingUpload"];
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
    readUpload: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["ReportingworkspaceId"];
                attachmentId: components["parameters"]["ReportingattachmentId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ReportingUploadState"];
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
    uploadContent: {
        parameters: {
            query?: never;
            header: {
                "Upload-Token": components["parameters"]["ReportingUpload-Token"];
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["ReportingworkspaceId"];
                attachmentId: components["parameters"]["ReportingattachmentId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/octet-stream": string;
            };
        };
        responses: {
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ReportingUploadState"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    completeUpload: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["ReportingworkspaceId"];
                attachmentId: components["parameters"]["ReportingattachmentId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ReportingCompleteUpload"];
            };
        };
        responses: {
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ReportingUploadState"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listAttachments: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["Reportingcursor"];
                limit?: components["parameters"]["Reportinglimit"];
            };
            header?: never;
            path: {
                workspaceId: components["parameters"]["ReportingworkspaceId"];
                ticketId: components["parameters"]["ReportingticketId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ReportingAttachmentPage"];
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
    downloadAttachment: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["ReportingworkspaceId"];
                ticketId: components["parameters"]["ReportingticketId"];
                attachmentId: components["parameters"]["ReportingattachmentId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/octet-stream": string;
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
    listDrafts: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["Reportingcursor"];
                limit?: components["parameters"]["Reportinglimit"];
            };
            header?: never;
            path: {
                workspaceId: components["parameters"]["ReportingworkspaceId"];
                ticketId: components["parameters"]["ReportingticketId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ReportingDraftPage"];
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
    createDraft: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["ReportingworkspaceId"];
                ticketId: components["parameters"]["ReportingticketId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ReportingDraftInput"];
            };
        };
        responses: {
            /** @description 同步完成，state 為 recorded */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ReportingReceipt"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    updateDraft: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["ReportingworkspaceId"];
                ticketId: components["parameters"]["ReportingticketId"];
                draftId: components["parameters"]["ReportingdraftId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ReportingDraftInput"];
            };
        };
        responses: {
            /** @description 同步完成，state 為 recorded */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ReportingReceipt"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    actOnDraft: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["ReportingworkspaceId"];
                ticketId: components["parameters"]["ReportingticketId"];
                draftId: components["parameters"]["ReportingdraftId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ReportingDraftAction"];
            };
        };
        responses: {
            /** @description 同步完成，state 為 recorded */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ReportingReceipt"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    inspectTickets: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["Reportingcursor"];
                limit?: components["parameters"]["Reportinglimit"];
            };
            header?: never;
            path: {
                workspaceId: components["parameters"]["ReportingworkspaceId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ReportingInspectionPage"];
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
    inspectTicketAction: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["ReportingworkspaceId"];
                ticketId: components["parameters"]["ReportingticketId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ReportingInspectionAction"];
            };
        };
        responses: {
            /** @description 同步完成，state 為 recorded */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ReportingReceipt"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    reportMcp: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ReportingMcpRequest"];
            };
        };
        responses: {
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ReportingMcpResponse"];
                };
            };
            /** @description 僅 initialized 通知，無本文 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content?: never;
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    receivejira: {
        parameters: {
            query?: never;
            header?: {
                "X-Atlassian-Webhook-Identifier"?: string;
            };
            path: {
                connectionId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": {
                    /** @enum {unknown} */
                    webhookEvent: "jira:issue_created" | "jira:issue_updated" | "jira:issue_deleted" | "comment_created" | "comment_updated" | "comment_deleted";
                    /** @description 毫秒時間戳。刪單或缺少對應事件時間時必填。 */
                    timestamp?: number;
                    issue: {
                        fields: {
                            project: {
                                id: number | string;
                            } | {
                                key: string;
                            };
                        };
                        id: number | string;
                    } & {
                        [key: string]: unknown;
                    };
                    comment?: {
                        id: number | string;
                    } & {
                        [key: string]: unknown;
                    };
                } & {
                    [key: string]: unknown;
                };
            };
        };
        responses: {
            /** @description 已持久化受理，不代表後續完成 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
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
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    receivegitlab: {
        parameters: {
            query?: never;
            header: {
                "X-Gitlab-Event": "Issue Hook" | "Note Hook";
                "X-Gitlab-Event-UUID"?: string;
            };
            path: {
                connectionId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": ({
                    /** @constant */
                    object_kind: "issue";
                    project: {
                        id: number | string;
                    } & {
                        [key: string]: unknown;
                    };
                    object_attributes: {
                        updated_at: string;
                        id: number | string;
                        iid: number | string;
                        /** @enum {unknown} */
                        action: "open" | "update" | "close" | "reopen";
                    } & {
                        [key: string]: unknown;
                    };
                } & {
                    [key: string]: unknown;
                }) | ({
                    /** @constant */
                    object_kind: "note";
                    project: {
                        id: number | string;
                    } & {
                        [key: string]: unknown;
                    };
                    object_attributes: {
                        updated_at: string;
                        /** @enum {unknown} */
                        action?: "create" | "update" | "" | null;
                        id: number | string;
                        /** @constant */
                        noteable_type: "Issue";
                    } & {
                        [key: string]: unknown;
                    };
                    issue: {
                        id: number | string;
                        iid: number | string;
                    } & {
                        [key: string]: unknown;
                    };
                } & {
                    [key: string]: unknown;
                });
            };
        };
        responses: {
            /** @description 已持久化受理，不代表後續完成 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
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
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    pullDeliveries: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                connectionId: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權後的現況 */
            200: {
                headers: {
                    ETag: string;
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        items: {
                            /** Format: uuid */
                            deliveryId: string;
                            /** @enum {unknown} */
                            provider: "jira" | "gitlab";
                            /** @description 僅傳 NativeHint。消費端另驗 components.schemas.NativeHint，禁止原文、憑證與授權旗標。 */
                            payload: Record<string, never>;
                            eventId: string;
                            /** @description 不透明租約識別，續領時須輪替。 */
                            leaseToken: string;
                            /** Format: date-time */
                            leaseUntil: string;
                        }[] & unknown;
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
        };
    };
    ackDelivery: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
            };
            path: {
                connectionId: string;
                deliveryId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": {
                    /** Format: uuid */
                    receiptId: string;
                    /** @description 不透明租約識別，續領時須輪替。 */
                    leaseToken: string;
                };
            };
        };
        responses: {
            /** @description 已持久化受理，不代表後續完成 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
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
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readDelivery: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                connectionId: string;
                deliveryId: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 去敏中繼狀態 */
            200: {
                headers: {
                    ETag: string;
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uuid */
                        deliveryId: string;
                        eventId: string;
                        /** @enum {unknown} */
                        state: "pending" | "leased" | "quarantined" | "acked" | "expired";
                        /** Format: date-time */
                        expiresAt: string;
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
        };
    };
    quarantineDelivery: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                connectionId: string;
                deliveryId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": {
                    /** @enum {unknown} */
                    reason: "invalid_hint" | "unverifiable" | "retry_exhausted";
                };
            };
        };
        responses: {
            /** @description 已持久化受理，不代表後續完成 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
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
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    replayDelivery: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                connectionId: string;
                deliveryId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": {
                    /** @enum {unknown} */
                    reason: "reviewed";
                };
            };
        };
        responses: {
            /** @description 已持久化受理，不代表後續完成 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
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
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listAgentRegistry: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["RegistryWorkspace"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 工作區登記清單，執行前須重驗授權。 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["RegistryRegistry"];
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
    defineAgent: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
            };
            path: {
                workspaceId: components["parameters"]["RegistryWorkspace"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["RegistryDefinitionInput"];
            };
        };
        responses: {
            200: components["responses"]["RegistryCreated"];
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
    readAgentDefinition: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["RegistryWorkspace"];
                id: components["parameters"]["RegistryId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 不可變角色定義 */
            200: {
                headers: {
                    ETag: string;
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["RegistryDefinition"];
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
    issueAgentPairing: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["RegistryWorkspace"];
                id: components["parameters"]["RegistryId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["RegistryPairing"];
            };
        };
        responses: {
            /** @description 新實例及僅首次回傳的配對碼 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["RegistryIssued"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    exchangeAgentPairing: {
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
                "application/json": components["schemas"]["RegistryExchange"];
            };
        };
        responses: {
            /** @description 僅回傳該實例憑證 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["RegistryCredential"];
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
    readAgentInstance: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["RegistryWorkspace"];
                id: components["parameters"]["RegistryId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 實例狀態 */
            200: {
                headers: {
                    ETag: string;
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["RegistryInstance"];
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
    revokeAgentInstance: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["RegistryWorkspace"];
                id: components["parameters"]["RegistryId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            200: components["responses"]["RegistryCreated"];
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readAnalysis: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["AnalysisWorkspace"];
                ticketId: components["parameters"]["AnalysisTicket"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 尚未取得成果時省略相應階段 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AnalysisAnalysis"];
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
    readAnalysisPolicy: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["AnalysisWorkspace"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            200: components["responses"]["AnalysisPolicy"];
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
    replaceAnalysisPolicy: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["AnalysisWorkspace"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["AnalysisPolicy"];
            };
        };
        responses: {
            200: components["responses"]["AnalysisPolicy"];
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listRepositories: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["AnalysisWorkspace"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 含已停用規則的程式庫 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AnalysisRepository"][];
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
    createRepository: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
            };
            path: {
                workspaceId: components["parameters"]["AnalysisWorkspace"];
            };
            cookie?: never;
        };
        requestBody: components["requestBodies"]["AnalysisRepository"];
        responses: {
            201: components["responses"]["AnalysisRepository"];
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
    readRepository: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["AnalysisWorkspace"];
                repositoryId: components["schemas"]["AnalysisID"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            200: components["responses"]["AnalysisRepository"];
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
    replaceRepository: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["AnalysisWorkspace"];
                repositoryId: components["schemas"]["AnalysisID"];
            };
            cookie?: never;
        };
        requestBody: components["requestBodies"]["AnalysisRepository"];
        responses: {
            200: components["responses"]["AnalysisRepository"];
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readResolution: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["AnalysisWorkspace"];
                ticketId: components["parameters"]["AnalysisTicket"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 工程師依原單授權取得的投影 */
            200: {
                headers: {
                    ETag: string;
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ResolutionResolution"];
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
    changeCaseLink: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["AnalysisWorkspace"];
                ticketId: components["parameters"]["AnalysisTicket"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ResolutionLink"];
            };
        };
        responses: {
            /** @description 持久受理，resourceId 指原單 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AnalysisReceipt"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    verifyDeployment: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["AnalysisWorkspace"];
                ticketId: components["parameters"]["AnalysisTicket"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ResolutionVerify"];
            };
        };
        responses: {
            /** @description 持久受理，resourceId 指原單 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AnalysisReceipt"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    inviteAcceptance: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["AnalysisWorkspace"];
                ticketId: components["parameters"]["AnalysisTicket"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ResolutionInvitation"];
            };
        };
        responses: {
            /** @description 持久受理，resourceId 指原單 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AnalysisReceipt"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    supplementTicket: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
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
                    attachmentIds?: string[];
                };
            };
        };
        responses: {
            /** @description 已持久受理，依操作識別查收據 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ActionReceipt"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    reconcileOperation: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: string;
                operationId: string;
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
            /** @description 已持久受理，依操作識別查收據 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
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
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    createSubscription: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
            };
            path: {
                workspaceId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": {
                    /** Format: uuid */
                    endpointRef: string;
                };
            };
        };
        responses: {
            /** @description 已持久受理，依操作識別查收據 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uuid */
                        subscriptionId: string;
                        /** Format: uuid */
                        endpointRef: string;
                        enabled: boolean;
                    };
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
    readSubscription: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: string;
                subscriptionId: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uuid */
                        subscriptionId: string;
                        /** Format: uuid */
                        endpointRef: string;
                        enabled: boolean;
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
        };
    };
    revokeSubscription: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: string;
                subscriptionId: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 已持久受理，依操作識別查收據 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uuid */
                        operationId: string;
                        /** Format: uuid */
                        receiptId: string;
                        /** Format: uuid */
                        resourceId: string;
                    };
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listNotifications: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
            };
            header?: never;
            path: {
                workspaceId: string;
                subscriptionId: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        items: {
                            /** Format: uuid */
                            eventId: string;
                            /** @enum {string} */
                            state: "pending" | "delivered" | "quarantined";
                            sourceEventIds?: components["schemas"]["NotificationSources"];
                            attempts: number;
                        }[];
                        nextCursor?: string;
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
        };
    };
    replayNotification: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: string;
                subscriptionId: string;
                eventId: string;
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
            /** @description 已持久受理，依操作識別查收據 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uuid */
                        operationId: string;
                        /** Format: uuid */
                        receiptId: string;
                        /** Format: uuid */
                        resourceId: string;
                    };
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    searchKnowledge: {
        parameters: {
            query?: {
                keyword?: string;
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
            };
            header?: never;
            path: {
                workspaceId: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        items: {
                            /** Format: uuid */
                            knowledgeId: string;
                            revision: string;
                            title: string;
                            body: string;
                            sourceRefs: string[];
                            /** @enum {string} */
                            state: "candidate" | "confirmed" | "rejected";
                        }[];
                        nextCursor?: string;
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
        };
    };
    proposeKnowledge: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
            };
            path: {
                workspaceId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": {
                    title: string;
                    body: string;
                    sourceRefs: string[];
                };
            };
        };
        responses: {
            /** @description 已持久受理，依操作識別查收據 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uuid */
                        knowledgeId: string;
                        revision: string;
                        title: string;
                        body: string;
                        sourceRefs: string[];
                        /** @enum {string} */
                        state: "candidate" | "confirmed" | "rejected";
                    };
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
    readKnowledge: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: string;
                knowledgeId: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uuid */
                        knowledgeId: string;
                        revision: string;
                        title: string;
                        body: string;
                        sourceRefs: string[];
                        /** @enum {string} */
                        state: "candidate" | "confirmed" | "rejected";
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
        };
    };
    reviewKnowledge: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: string;
                knowledgeId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": {
                    /** @enum {string} */
                    action: "confirm" | "reject" | "edit";
                    body?: string;
                    reason: string;
                };
            };
        };
        responses: {
            /** @description 已持久受理，依操作識別查收據 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uuid */
                        knowledgeId: string;
                        revision: string;
                        title: string;
                        body: string;
                        sourceRefs: string[];
                        /** @enum {string} */
                        state: "candidate" | "confirmed" | "rejected";
                    };
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listCases: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
            };
            header?: never;
            path: {
                workspaceId: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        items: {
                            /** Format: uuid */
                            caseId: string;
                            ticketIds: string[];
                        }[];
                        nextCursor?: string;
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
        };
    };
    createCase: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
            };
            path: {
                workspaceId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": {
                    ticketIds: string[];
                    reason: string;
                };
            };
        };
        responses: {
            /** @description 已持久受理，依操作識別查收據 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uuid */
                        operationId: string;
                        /** Format: uuid */
                        receiptId: string;
                        /** Format: uuid */
                        resourceId: string;
                    };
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
    listDecisions: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
                sort?: "workspace" | "urgency" | "waiting" | "blocked";
                decisionKind?: components["schemas"]["DecisionKind"];
                /** @description todo 限本人追蹤，保留實際決策類型。handover 為待介入，review 為待審查。 */
                kind?: "todo" | "handover" | "review";
            };
            header?: never;
            path: {
                workspaceId: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        items: {
                            decision?: components["schemas"]["DecisionSummary"];
                            /** Format: uuid */
                            ticketId: string;
                            background: string;
                            suggestion: string;
                            reason: string;
                            risk: string;
                            impact: string;
                            /** @enum {string} */
                            kind: "todo" | "handover" | "review";
                        }[];
                        nextCursor?: string;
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
        };
    };
    listTasks: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
            };
            header?: never;
            path: {
                workspaceId: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        items: components["schemas"]["Task"][];
                        nextCursor?: string;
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
        };
    };
    readReport: {
        parameters: {
            query: {
                from: string;
                until: string;
                /** @description S9 後端掛載後，true 加回 sdlc。省略或 false 沿用原報表。 */
                includeSdlc?: boolean;
            };
            header?: never;
            path: {
                workspaceId: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        sdlc?: components["schemas"]["SdlcReport"];
                        /** Format: date-time */
                        from: string;
                        /** Format: date-time */
                        until: string;
                        timeZone: string;
                        /** @description 各項共用工作區時區的 [from, until) 期間，無證據或分母為零時 value 為 null。 */
                        metrics: {
                            name: string;
                            group: string;
                            value: number | null;
                            unit: string;
                            numerator: number | null;
                            denominator: number | null;
                            coverage: number | null;
                        }[];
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
        };
    };
    readAudit: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
            };
            header?: never;
            path: {
                workspaceId: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        items: {
                            /** Format: uuid */
                            operationId: string;
                            action: string;
                            /** Format: date-time */
                            at: string;
                            /** @description 只回目前仍獲准的工作區內化名，禁止回傳原始識別與內容。 */
                            sdlc?: {
                                eventRef: string;
                                workItemRef?: string;
                                visitRef?: string;
                                runRef?: string;
                            };
                            actorRef: string;
                        }[];
                        nextCursor?: string;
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
        };
    };
    readBudget: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        currency: string;
                        maxCost: number;
                        maxTokens: number;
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
        };
    };
    replaceBudget: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": {
                    currency: string;
                    maxCost: number;
                    maxTokens: number;
                };
            };
        };
        responses: {
            /** @description 已持久受理，依操作識別查收據 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        currency: string;
                        maxCost: number;
                        maxTokens: number;
                    };
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readRetention: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        days: number;
                        holds: string[];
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
        };
    };
    setRetention: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": {
                    days: number;
                };
            };
        };
        responses: {
            /** @description 已持久受理，依操作識別查收據 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uuid */
                        operationId: string;
                        /** Format: uuid */
                        receiptId: string;
                        /** Format: uuid */
                        resourceId: string;
                    };
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    setOrganizationRetention: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": {
                    days: number;
                };
            };
        };
        responses: {
            /** @description 已持久受理，依操作識別查收據 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uuid */
                        operationId: string;
                        /** Format: uuid */
                        receiptId: string;
                        /** Format: uuid */
                        resourceId: string;
                    };
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    holdResource: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": {
                    /** Format: uuid */
                    resourceId: string;
                    held: boolean;
                };
            };
        };
        responses: {
            /** @description 已持久受理，依操作識別查收據 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uuid */
                        operationId: string;
                        /** Format: uuid */
                        receiptId: string;
                        /** Format: uuid */
                        resourceId: string;
                    };
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    previewCleanup: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": {
                    /** Format: date-time */
                    before: string;
                };
            };
        };
        responses: {
            /** @description 回傳預覽識別碼與候選數量，尚未執行清理 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uuid */
                        previewId: string;
                        count: number;
                    };
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    executeCleanup: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": {
                    /** Format: uuid */
                    previewId: string;
                };
            };
        };
        responses: {
            /** @description 已持久受理，依操作識別查收據 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uuid */
                        operationId: string;
                        /** Format: uuid */
                        receiptId: string;
                        /** Format: uuid */
                        resourceId: string;
                    };
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    claimMcp: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": {
                    /** @enum {string} */
                    jsonrpc: "2.0";
                    id: string | number;
                    /** @enum {string} */
                    method: "initialize";
                    params: {
                        /** @enum {string} */
                        protocolVersion: "2025-06-18";
                        clientInfo: {
                            name: string;
                            version: string;
                        };
                        capabilities: Record<string, never>;
                    };
                } | {
                    /** @enum {string} */
                    jsonrpc: "2.0";
                    /** @enum {string} */
                    method: "notifications/initialized";
                    params?: Record<string, never>;
                } | {
                    /** @enum {string} */
                    jsonrpc: "2.0";
                    id: string | number;
                    /** @enum {string} */
                    method: "tools/list";
                } | {
                    /** @constant */
                    jsonrpc: "2.0";
                    id: string | number;
                    /** @constant */
                    method: "tools/call";
                    params: components["schemas"]["ClaimArguments"];
                };
            };
        };
        responses: {
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** @constant */
                        jsonrpc: "2.0";
                        id: string | number;
                        result: {
                            content: {
                                /** @constant */
                                type: "text";
                                text: string;
                            }[];
                            structuredContent: components["schemas"]["ClaimResult"];
                        };
                    } | {
                        /** @constant */
                        jsonrpc: "2.0";
                        id: string | number;
                        error: {
                            code: number;
                            message: string;
                        };
                    } | {
                        /** @constant */
                        jsonrpc: "2.0";
                        id: string | number;
                        result: {
                            tools: {
                                /** @enum {string} */
                                name: "task_list" | "task_claim" | "task_heartbeat" | "task_tool_call" | "task_submit";
                                inputSchema: Record<string, never>;
                            }[];
                        };
                    } | {
                        /** @constant */
                        jsonrpc: "2.0";
                        id: string | number;
                        result: {
                            protocolVersion: string;
                            serverInfo: {
                                name: string;
                                version: string;
                            };
                            capabilities: Record<string, never>;
                        };
                    };
                };
            };
            /** @description 初始化通知已收件 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content?: never;
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    reportCleanup: {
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
                "application/json": {
                    /** Format: uuid */
                    attemptId: string;
                    leaseToken: number;
                    stopRef: string;
                    releaseRef: string;
                    exitCode: number;
                };
            };
        };
        responses: {
            /** @description 已持久受理，依操作識別查收據 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uuid */
                        receiptId: string;
                        /** @constant */
                        state: "reconciling";
                    };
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
    readRetentionForReceiver: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                routeId: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        days: number;
                        enabled: boolean;
                        holds: string[];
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
        };
    };
    setRetentionForReceiver: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                routeId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": {
                    days: number;
                    /** @default false */
                    enabled?: boolean;
                };
            };
        };
        responses: {
            /** @description 已持久受理，依操作識別查收據 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uuid */
                        operationId: string;
                        /** Format: uuid */
                        receiptId: string;
                        /** Format: uuid */
                        resourceId: string;
                    };
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    holdResourceForReceiver: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                routeId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": {
                    /** Format: uuid */
                    resourceId: string;
                    held: boolean;
                };
            };
        };
        responses: {
            /** @description 已持久受理，依操作識別查收據 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uuid */
                        operationId: string;
                        /** Format: uuid */
                        receiptId: string;
                        /** Format: uuid */
                        resourceId: string;
                    };
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    previewCleanupForReceiver: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                routeId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": {
                    /** Format: date-time */
                    before: string;
                };
            };
        };
        responses: {
            /** @description 回傳預覽識別碼與候選數量，尚未執行清理 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uuid */
                        previewId: string;
                        count: number;
                    };
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    executeCleanupForReceiver: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                routeId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": {
                    /** Format: uuid */
                    previewId: string;
                };
            };
        };
        responses: {
            /** @description 已持久受理，依操作識別查收據 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uuid */
                        operationId: string;
                        /** Format: uuid */
                        receiptId: string;
                        /** Format: uuid */
                        resourceId: string;
                    };
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readWorkflowDraft: {
        parameters: {
            query?: {
                compareVersionId?: components["schemas"]["SdlcId"];
            };
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權範圍內的投影 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["WorkflowEditor"];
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
    saveWorkflowDraft: {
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
                "application/json": components["schemas"]["SaveWorkflowDraft"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["SavedWorkflowDraft"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    validateWorkflowDraft: {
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
                "application/json": components["schemas"]["ValidateWorkflowDraft"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["WorkflowValidation"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    publishWorkflowVersion: {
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
                "application/json": components["schemas"]["PublishWorkflowVersion"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            201: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["PublishedWorkflowVersion"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    previewWorkflowTransfer: {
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
                "application/json": components["schemas"]["PreviewWorkflowTransfer"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["WorkflowTransferPreview"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    transferTicketWorkflow: {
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
                "application/json": components["schemas"]["TransferTicketWorkflow"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["WorkflowTransferResult"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readBoard: {
        parameters: {
            query?: {
                filter?: "all" | "mine" | "exception" | "requires_me";
                /** @description 單一逗號分隔清單，空值、未知值、重複項或重複參數回 400。 */
                include?: ("responsibility" | "health")[];
                search?: string;
            };
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權範圍內的投影 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["WorkItemBoard"];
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
    readDecision: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["decisionId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權範圍內的投影 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["DecisionDetail"];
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
    readWorkItem: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["workItemId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權範圍內的投影 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["WorkItem"];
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
    createWorkItem: {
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
                "application/json": components["schemas"]["CreateWorkItem"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            201: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["WorkItemResult"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    transitionWorkItem: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["workItemId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["TransitionWorkItem"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["WorkItemResult"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    actOnWorkItem: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["workItemId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["WorkItemAction"] | components["schemas"]["WorkItemDecisionAction"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["WorkItemResult"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    voteDecision: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["decisionId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["DecisionVote"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["DecisionVoteResult"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readAgentResources: {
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
            /** @description 授權範圍內的投影 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AgentResources"];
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
    previewAgentChange: {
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
                "application/json": components["schemas"]["AgentChange"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AgentImpact"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    applyAgentChange: {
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
                "application/json": components["schemas"]["ConfirmAgentChange"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AppliedAgentChange"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listSkills: {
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
            /** @description 授權範圍內的投影 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["SkillCatalog"];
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
    createSkillVersion: {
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
                "application/json": components["schemas"]["SkillDraft"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["CreatedSkillVersion"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    trialAgentBinding: {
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
                "application/json": components["schemas"]["BindingTrial"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AgentTrialReport"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readAgentClaim: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["workItemId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權範圍內的投影 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ClaimView"];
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
    claimWorkItem: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["workItemId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ClaimWorkItem"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ClaimOutcome"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    confirmAgentAcceptance: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["workItemId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ConfirmAcceptance"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AcceptanceOutcome"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listRuns: {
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
            /** @description 授權範圍內的投影 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["RunList"];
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
    readRun: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["runId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權範圍內的投影 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["RunDetail"];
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
    reportRunEvent: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["runId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ReportRunEvent"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["RunOutcome"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    controlRun: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["runId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ControlRun"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["RunOutcome"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readRules: {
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
            /** @description 授權範圍內的投影 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["RuleCatalog"];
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
    previewRuleChange: {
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
                "application/json": components["schemas"]["PreviewRuleChange"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["RulePreview"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    applyRuleChange: {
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
                "application/json": components["schemas"]["ApplyRuleChange"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["VersionOutcome"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readMemory: {
        parameters: {
            query?: {
                view?: "search" | "review";
                q?: string;
            };
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權範圍內的投影 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["MemoryCatalog"];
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
    proposeMemory: {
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
                "application/json": components["schemas"]["ProposeMemory"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["VersionOutcome"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    reviewMemory: {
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
                "application/json": components["schemas"]["ReviewMemory"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["VersionOutcome"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listMarkdownSources: {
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
            /** @description 授權範圍內的投影 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["MarkdownSources"];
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
    exportMarkdown: {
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
                "application/json": components["schemas"]["ExportMarkdown"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["MarkdownExport"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readRunContext: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["runId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權範圍內的投影 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["RunContextHistory"];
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
    supplementRunContext: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["runId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["SupplementRunContext"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["VersionOutcome"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readRunHandoff: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["runId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權範圍內的投影 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["RunHandoffView"];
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
    recordRunHandoff: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["runId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["RecordRunHandoff"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["VersionOutcome"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readDeliveries: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                ticketId: components["parameters"]["AnalysisTicket"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權範圍內的投影 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["DeliveryView"];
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
    planDelivery: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                ticketId: components["parameters"]["AnalysisTicket"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["PlanDelivery"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["VersionOutcome"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    actOnDelivery: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                ticketId: components["parameters"]["AnalysisTicket"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["DeliveryAction"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["VersionOutcome"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    decideDelivery: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                ticketId: components["parameters"]["AnalysisTicket"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["DeliveryDecision"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["VersionOutcome"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    reportDeliveryEvidence: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                ticketId: components["parameters"]["AnalysisTicket"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["DeliveryReport"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["VersionOutcome"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readNotificationPreferences: {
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
            /** @description 授權範圍內的投影 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["NotificationPreferences"];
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
    setNotificationPreferences: {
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
                "application/json": components["schemas"]["SetNotificationPreferences"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["VersionOutcome"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            409: components["responses"]["Error409"];
            412: components["responses"]["Error412"];
            413: components["responses"]["Error413"];
            422: components["responses"]["Error422"];
            428: components["responses"]["Error428"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listInbox: {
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
            /** @description 授權範圍內的投影 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["InboxPage"];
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
    readClientCapabilities: {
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
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    /**
                     * @example {
                     *       "protocolMajor": 1,
                     *       "loginMethods": [
                     *         "local",
                     *         "oidc"
                     *       ],
                     *       "features": [],
                     *       "minimumClientVersion": "1.0.0"
                     *     }
                     */
                    "application/json": components["schemas"]["ClientCapabilities"];
                };
            };
            400: components["responses"]["Error400V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    authorizeDesktop: {
        parameters: {
            query: {
                response_type: "code";
                client_id: "duke-desktop";
                redirect_uri: components["schemas"]["DesktopRedirectUri"];
                state: components["schemas"]["WorkText"];
                code_challenge: string;
                code_challenge_method: "S256";
                scope: "duke.session";
            };
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 成功 */
            302: {
                headers: {
                    "Cache-Control": "no-store";
                    /** @description 同源授權頁，識別交易而不攜帶會話 */
                    Location: string;
                    "Referrer-Policy": "no-referrer";
                    /** @description desktop_transaction，Secure、HttpOnly、SameSite=Lax */
                    "Set-Cookie": string;
                    [name: string]: unknown;
                };
                content?: never;
            };
            /** @description OAuth 錯誤，禁止回顯敏感輸入 */
            400: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["OAuthError"];
                };
            };
            /** @description OAuth 錯誤，禁止回顯敏感輸入 */
            429: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["OAuthError"];
                };
            };
            /** @description OAuth 錯誤，禁止回顯敏感輸入 */
            503: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["OAuthError"];
                };
            };
        };
    };
    exchangeDesktopCode: {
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
                "application/x-www-form-urlencoded": components["schemas"]["DesktopTokenExchange"];
            };
        };
        responses: {
            /** @description 成功 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    Pragma: "no-cache";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["DesktopToken"];
                };
            };
            /** @description OAuth 錯誤，禁止回顯敏感輸入 */
            400: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["OAuthError"];
                };
            };
            /** @description OAuth 錯誤，禁止回顯敏感輸入 */
            409: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["OAuthError"];
                };
            };
            /** @description OAuth 錯誤，禁止回顯敏感輸入 */
            413: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["OAuthError"];
                };
            };
            /** @description OAuth 錯誤，禁止回顯敏感輸入 */
            422: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["OAuthError"];
                };
            };
            /** @description OAuth 錯誤，禁止回顯敏感輸入 */
            429: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["OAuthError"];
                };
            };
            /** @description OAuth 錯誤，禁止回顯敏感輸入 */
            503: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["OAuthError"];
                };
            };
        };
    };
    readDesktopGrant: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                transactionId: components["schemas"]["SdlcId"];
            };
            cookie: {
                desktop_transaction: components["schemas"]["WorkText"];
            };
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
                    "application/json": components["schemas"]["DesktopGrant"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    decideDesktopGrant: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path?: never;
            cookie: {
                desktop_transaction: components["schemas"]["WorkText"];
            };
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["DesktopConsent"];
            };
        };
        responses: {
            /** @description 同源授權頁指定 Accept 為 application/json 時回傳一次性回呼，避免 fetch 自動跟隨跨源導向。限已驗證的原 loopback URI，頁面核對後立即導向。 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    "Referrer-Policy": "no-referrer";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** Format: uri */
                        redirectUri: string;
                    };
                };
            };
            /** @description 成功 */
            303: {
                headers: {
                    "Cache-Control": "no-store";
                    /** @description 僅原回呼，帶原 state 和發行者 iss，以及一次性 code（最多 60 秒）或 error=access_denied。客戶端核對 Host、路徑、state、iss，隨即關閉監聽。 */
                    Location: string;
                    "Referrer-Policy": "no-referrer";
                    [name: string]: unknown;
                };
                content?: never;
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            412: components["responses"]["Error412V2"];
            413: components["responses"]["Error413V2"];
            422: components["responses"]["Error422V2"];
            428: components["responses"]["Error428V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    listDevices: {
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
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["DeviceSessionPage"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    revokeDevice: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                deviceSessionId: components["schemas"]["SdlcId"];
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
                    "application/json": components["schemas"]["SdlcReceipt"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            412: components["responses"]["Error412V2"];
            413: components["responses"]["Error413V2"];
            422: components["responses"]["Error422V2"];
            428: components["responses"]["Error428V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    loginLocalV2: {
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
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            413: components["responses"]["Error413V2"];
            422: components["responses"]["Error422V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    startOidcV2: {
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
                    /** @description 與桌面交易分離的 OIDC 瀏覽器交易 cookie，Secure、HttpOnly、SameSite=Lax */
                    "Set-Cookie": string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["OidcChallenge"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            413: components["responses"]["Error413V2"];
            422: components["responses"]["Error422V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    finishOidcV2: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
            };
            path?: never;
            cookie: {
                oidc_transaction: components["schemas"]["WorkText"];
            };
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
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            413: components["responses"]["Error413V2"];
            422: components["responses"]["Error422V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    readSessionV2: {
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
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["SessionPrincipalV2"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            422: components["responses"]["Error422V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    logoutV2: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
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
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Receipt"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            412: components["responses"]["Error412V2"];
            413: components["responses"]["Error413V2"];
            422: components["responses"]["Error422V2"];
            428: components["responses"]["Error428V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    switchWorkspaceV2: {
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
                "application/json": components["schemas"]["SwitchWorkspaceInput"];
            };
        };
        responses: {
            /** @description 已切換工作區 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Session"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            412: components["responses"]["Error412V2"];
            413: components["responses"]["Error413V2"];
            422: components["responses"]["Error422V2"];
            428: components["responses"]["Error428V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    listOrganizationsV2: {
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
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["OrganizationPage"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            422: components["responses"]["Error422V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    listWorkspacesV2: {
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
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["WorkspaceSummaryPage"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            422: components["responses"]["Error422V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    readWorkspaceV2: {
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
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Workspace"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            422: components["responses"]["Error422V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    lookupOperationReceipt: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["OperationReceiptLookup"];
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
                    "application/json": components["schemas"]["OperationReceiptMatch"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    readOverviewV2: {
        parameters: {
            query?: {
                include?: "alerts";
                /** @description 省略取全部，依首要責任篩選，不改側欄或總數 */
                kind?: "direct" | "escalated" | "required_vote" | "reply" | "execute" | "review";
                limit?: number;
                cursor?: components["schemas"]["OverviewCursor"];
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
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["WorkspaceOverview"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            422: components["responses"]["Error422V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    readBoardV2: {
        parameters: {
            query?: {
                filter?: "all" | "mine" | "exception" | "requires_me";
                /** @description 單一逗號分隔清單，空值、未知值、重複項或重複參數回 400。 */
                include?: ("responsibility" | "health")[];
                search?: string;
            };
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權範圍內的投影 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["WorkItemBoard"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            422: components["responses"]["Error422V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    listInboxV2: {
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
            /** @description 授權範圍內的投影 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["InboxPage"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            422: components["responses"]["Error422V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    listDecisionsV2: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
                sort?: "workspace" | "urgency" | "waiting" | "blocked";
                decisionKind?: components["schemas"]["DecisionKind"];
                /** @description todo 限本人追蹤，保留實際決策類型。handover 為待介入，review 為待審查。 */
                kind?: "todo" | "handover" | "review";
            };
            header?: never;
            path: {
                workspaceId: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        items: {
                            decision?: components["schemas"]["DecisionSummary"];
                            /** Format: uuid */
                            ticketId: string;
                            background: string;
                            suggestion: string;
                            reason: string;
                            risk: string;
                            impact: string;
                            /** @enum {string} */
                            kind: "todo" | "handover" | "review";
                        }[];
                        nextCursor?: string;
                    };
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            422: components["responses"]["Error422V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    readDecisionV2: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["decisionId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權範圍內的投影 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["DecisionDetail"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            422: components["responses"]["Error422V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    readWorkItemV2: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["workItemId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權範圍內的投影 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["WorkItem"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            422: components["responses"]["Error422V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    actOnWorkItemV2: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["workItemId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["WorkItemActionV2"] | components["schemas"]["WorkItemDecisionActionV2"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["WorkItemResultV2"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            412: components["responses"]["Error412V2"];
            413: components["responses"]["Error413V2"];
            422: components["responses"]["Error422V2"];
            428: components["responses"]["Error428V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    voteDecisionV2: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["decisionId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["DecisionVoteV2"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["DecisionVoteResultV2"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            412: components["responses"]["Error412V2"];
            413: components["responses"]["Error413V2"];
            422: components["responses"]["Error422V2"];
            428: components["responses"]["Error428V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    readOperationV2: {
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
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            422: components["responses"]["Error422V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    reconcileOperationV2: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: string;
                operationId: string;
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
            /** @description 已持久受理，依操作識別查收據 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["OperationReceipt"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            412: components["responses"]["Error412V2"];
            413: components["responses"]["Error413V2"];
            422: components["responses"]["Error422V2"];
            428: components["responses"]["Error428V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    readDeliveriesV2: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                ticketId: components["parameters"]["AnalysisTicket"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權範圍內的投影 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["DeliveryView"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            422: components["responses"]["Error422V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    decideDeliveryV2: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                ticketId: components["parameters"]["AnalysisTicket"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["DeliveryDecision"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["VersionOutcome"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            412: components["responses"]["Error412V2"];
            413: components["responses"]["Error413V2"];
            422: components["responses"]["Error422V2"];
            428: components["responses"]["Error428V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    readTicketV2: {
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
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["TicketDetail"] | components["schemas"]["PublicTicket"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            422: components["responses"]["Error422V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    listMessagesV2: {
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
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        items: components["schemas"]["ReportingMessage"][];
                        nextCursor?: string;
                    };
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            422: components["responses"]["Error422V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    postMessageV2: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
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
            /** @description 已持久受理，依操作識別查收據 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ActionReceipt"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            412: components["responses"]["Error412V2"];
            413: components["responses"]["Error413V2"];
            422: components["responses"]["Error422V2"];
            428: components["responses"]["Error428V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    withdrawMessageV2: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["ReportingworkspaceId"];
                ticketId: components["parameters"]["ReportingticketId"];
                commentId: components["parameters"]["ReportingcommentId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 同步完成，state 為 recorded */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ReportingReceipt"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            412: components["responses"]["Error412V2"];
            413: components["responses"]["Error413V2"];
            422: components["responses"]["Error422V2"];
            428: components["responses"]["Error428V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    editMessageV2: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["ReportingworkspaceId"];
                ticketId: components["parameters"]["ReportingticketId"];
                commentId: components["parameters"]["ReportingcommentId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ReportingEditMessage"];
            };
        };
        responses: {
            /** @description 同步完成，state 為 recorded */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ReportingReceipt"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            412: components["responses"]["Error412V2"];
            413: components["responses"]["Error413V2"];
            422: components["responses"]["Error422V2"];
            428: components["responses"]["Error428V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    supplementTicketV2: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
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
                    attachmentIds?: string[];
                };
            };
        };
        responses: {
            /** @description 已持久受理，依操作識別查收據 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ActionReceipt"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            412: components["responses"]["Error412V2"];
            413: components["responses"]["Error413V2"];
            422: components["responses"]["Error422V2"];
            428: components["responses"]["Error428V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    acceptTicketV2: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: string;
                ticketId: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["AcceptanceInput"];
            };
        };
        responses: {
            /** @description 已持久受理，依操作識別查收據 */
            202: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ActionReceipt"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            412: components["responses"]["Error412V2"];
            413: components["responses"]["Error413V2"];
            422: components["responses"]["Error422V2"];
            428: components["responses"]["Error428V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    readWorkItemThread: {
        parameters: {
            query?: {
                before?: components["schemas"]["WorkText"];
                limit?: components["parameters"]["limit"];
            };
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["workItemId"];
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
                    "application/json": components["schemas"]["WorkItemThread"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    postThreadMessage: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["workItemId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ThreadMessage"];
            };
        };
        responses: {
            /** @description 已建立並記錄收據 */
            201: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ThreadMessageResult"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            412: components["responses"]["Error412V2"];
            413: components["responses"]["Error413V2"];
            422: components["responses"]["Error422V2"];
            428: components["responses"]["Error428V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    readOperationFollowUp: {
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
                    "application/json": components["schemas"]["OperationFollowUp"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    streamMyEvents: {
        parameters: {
            query?: never;
            header?: {
                "Last-Event-ID"?: components["schemas"]["WorkText"];
            };
            path: {
                organizationId: components["parameters"]["organizationId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description SSE，按空行分隔並合併多行 data。reset 不帶私有資料。 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    "X-Accel-Buffering": "no";
                    [name: string]: unknown;
                };
                content: {
                    "text/event-stream": string;
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            410: components["responses"]["Error410V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    listArtifacts: {
        parameters: {
            query: {
                visitId: components["schemas"]["SdlcId"];
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
            };
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["workItemId"];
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
                    "application/json": components["schemas"]["ArtifactPage"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    readArtifactVersion: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["workItemId"];
                artifactId: components["schemas"]["SdlcId"];
                revision: components["schemas"]["SdlcRevision"];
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
                    "application/json": components["schemas"]["ArtifactView"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    readArtifactContent: {
        parameters: {
            query?: never;
            header?: {
                Range?: string;
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["workItemId"];
                artifactId: components["schemas"]["SdlcId"];
                revision: components["schemas"]["SdlcRevision"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 完整內容 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    "Accept-Ranges": "bytes";
                    "Content-Length": number;
                    "X-Content-Type-Options": "nosniff";
                    [name: string]: unknown;
                };
                content: {
                    "application/octet-stream": string;
                };
            };
            /** @description 單一範圍 */
            206: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    "Accept-Ranges": "bytes";
                    "Content-Length": number;
                    "X-Content-Type-Options": "nosniff";
                    "Content-Range": string;
                    [name: string]: unknown;
                };
                content: {
                    "application/octet-stream": string;
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            413: components["responses"]["Error413V2"];
            416: components["responses"]["Error416V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    listAnnotations: {
        parameters: {
            query?: {
                since?: number;
            };
            header?: {
                "If-None-Match"?: string;
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["workItemId"];
                artifactId: components["schemas"]["SdlcId"];
                revision: components["schemas"]["SdlcRevision"];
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
                    "application/json": components["schemas"]["AnnotationCollection"];
                };
            };
            /** @description 授權與集合未變，無本文 */
            304: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content?: never;
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    createAnnotation: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["workItemId"];
                artifactId: components["schemas"]["SdlcId"];
                revision: components["schemas"]["SdlcRevision"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["CreateAnnotation"];
            };
        };
        responses: {
            /** @description 已建立並記錄收據 */
            201: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AnnotationResult"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            412: components["responses"]["Error412V2"];
            413: components["responses"]["Error413V2"];
            422: components["responses"]["Error422V2"];
            428: components["responses"]["Error428V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    importAnnotations: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["workItemId"];
                artifactId: components["schemas"]["SdlcId"];
                revision: components["schemas"]["SdlcRevision"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["AnnotationImport"];
            };
        };
        responses: {
            /** @description 已建立並記錄收據 */
            201: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AnnotationImportResult"];
                };
            };
            /** @description 結構或錨點錯誤，index 從零起，外層或單筆錯誤為 0 */
            400: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        /** @constant */
                        code: "bad_request";
                        message: string;
                        /** Format: uuid */
                        requestId: string;
                        index: number;
                    };
                };
            };
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            412: components["responses"]["Error412V2"];
            413: components["responses"]["Error413V2"];
            422: components["responses"]["Error422V2"];
            428: components["responses"]["Error428V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    readAnnotation: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["workItemId"];
                annotationId: components["schemas"]["SdlcId"];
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
                    "application/json": components["schemas"]["Annotation"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    withdrawAnnotation: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["workItemId"];
                annotationId: components["schemas"]["SdlcId"];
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
                    "application/json": components["schemas"]["AnnotationResult"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            412: components["responses"]["Error412V2"];
            413: components["responses"]["Error413V2"];
            422: components["responses"]["Error422V2"];
            428: components["responses"]["Error428V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    updateAnnotation: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["workItemId"];
                annotationId: components["schemas"]["SdlcId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["AnnotationPatch"];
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
                    "application/json": components["schemas"]["AnnotationResult"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            412: components["responses"]["Error412V2"];
            413: components["responses"]["Error413V2"];
            422: components["responses"]["Error422V2"];
            428: components["responses"]["Error428V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    actOnAnnotation: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["workItemId"];
                annotationId: components["schemas"]["SdlcId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["AnnotationAction"];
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
                    "application/json": components["schemas"]["AnnotationResult"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            412: components["responses"]["Error412V2"];
            413: components["responses"]["Error413V2"];
            422: components["responses"]["Error422V2"];
            428: components["responses"]["Error428V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    readReviewProgress: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["workItemId"];
                artifactId: components["schemas"]["SdlcId"];
                revision: components["schemas"]["SdlcRevision"];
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
                    "application/json": components["schemas"]["ReviewProgress"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    replaceReviewProgress: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["workItemId"];
                artifactId: components["schemas"]["SdlcId"];
                revision: components["schemas"]["SdlcRevision"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ReviewProgress"];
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
                    "application/json": components["schemas"]["ReviewProgressResult"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            412: components["responses"]["Error412V2"];
            413: components["responses"]["Error413V2"];
            422: components["responses"]["Error422V2"];
            428: components["responses"]["Error428V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    readRunV2: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["runId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權範圍內的投影 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["RunDetailV2"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            422: components["responses"]["Error422V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    readRunContextV2: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["runId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權範圍內的投影 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["RunContextHistory"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            422: components["responses"]["Error422V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    readRunHandoffV2: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["runId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權範圍內的投影 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["RunHandoffView"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            422: components["responses"]["Error422V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    readAgentClaimV2: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["workItemId"];
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description 授權範圍內的投影 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ClaimViewV2"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            422: components["responses"]["Error422V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    claimWorkItemV2: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["workItemId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ClaimWorkItemV2"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ClaimOutcomeV2"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            412: components["responses"]["Error412V2"];
            413: components["responses"]["Error413V2"];
            422: components["responses"]["Error422V2"];
            428: components["responses"]["Error428V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    confirmAgentAcceptanceV2: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["workItemId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ConfirmAcceptanceV2"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AcceptanceOutcomeV2"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            412: components["responses"]["Error412V2"];
            413: components["responses"]["Error413V2"];
            422: components["responses"]["Error422V2"];
            428: components["responses"]["Error428V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    reportRunEventV2: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                id: components["parameters"]["runId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ReportRunEventV2"];
            };
        };
        responses: {
            /** @description 已記錄結果及收據 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["RunOutcomeV2"];
                };
            };
            400: components["responses"]["Error400V2"];
            401: components["responses"]["Error401V2"];
            403: components["responses"]["Error403V2"];
            404: components["responses"]["Error404V2"];
            409: components["responses"]["Error409V2"];
            412: components["responses"]["Error412V2"];
            413: components["responses"]["Error413V2"];
            422: components["responses"]["Error422V2"];
            428: components["responses"]["Error428V2"];
            429: components["responses"]["Error429V2"];
            503: components["responses"]["Error503V2"];
        };
    };
    notifyTicketStatus: {
        parameters: {
            query?: never;
            header: {
                "X-Timestamp": string;
            };
            path?: never;
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["StatusNotification"];
            };
        };
        responses: {
            /** @description 已落盤 */
            204: {
                headers: {
                    [name: string]: unknown;
                };
                content?: never;
            };
            /** @description 簽章或時間窗無效 */
            403: {
                headers: {
                    [name: string]: unknown;
                };
                content?: never;
            };
            /** @description 同事件異內容 */
            409: {
                headers: {
                    [name: string]: unknown;
                };
                content?: never;
            };
        };
    };
}

export type CreateTicket = operations['createTicket']['requestBody']['content']['application/json']
export type DirectReport = components['schemas']['DirectReport']
export type ExternalReference = components['schemas']['ExternalReference']
export type SourceEvent = components['schemas']['SourceEvent']
export type WorkflowEvent = components['schemas']['WorkflowEvent']
export const externalReferenceExample = {
  "connectionId": "01900000-0000-7000-8000-000000000011",
  "externalId": "17",
  "sourceRevision": "r2"
} satisfies ExternalReference
export const createTicketExample = {
  "summary": "匯出空白",
  "description": "選擇本月後沒有資料"
} satisfies CreateTicket

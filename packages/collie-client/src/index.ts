// Generated from contracts/collie/openapi.yaml. Do not edit.
// SHA-256: 0d2345a3ed352f494fa7851daeb8102f231cee61ff91776e1f3f69af4bee8e2a
export interface paths {
    "/api/v1/workspaces/{workspaceId}/tickets": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 建立原單或接入外部原單 */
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
        /** 讀取授權工單 */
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
        get?: never;
        put?: never;
        /** 新增留言或內部討論 */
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
        /** 回報驗收結果 */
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
        /** 人工控制及審查 */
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
        /** 取得任務執行狀態 */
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
        /** 要求停止任務 */
        post: operations["cancelTask"];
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
        /** 組織管理員唯讀探測核准端點，不建立工單 */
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
            mode: "hosted_llm" | "mcp_bridge" | "corgi_a2a";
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
            name: string;
            /** @enum {string} */
            kind: "airedale" | "jira" | "gitlab" | "git" | "llm" | "mcp" | "bridge" | "corgi" | "whippet";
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
            /** Format: uuid */
            connectionId: string;
            name: string;
            /** @enum {string} */
            kind: "airedale" | "jira" | "gitlab" | "git" | "llm" | "mcp" | "bridge" | "corgi" | "whippet";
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
        };
        UpdateConnection: {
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
            actions: ("read" | "webhook" | "sync" | "comment" | "update" | "push" | "merge_request" | "invoke")[];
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
            resourceRef: string;
            actions: ("read" | "webhook" | "sync" | "comment" | "update" | "push" | "merge_request" | "invoke")[];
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
    };
    responses: {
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
                    };
                };
            };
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
}

export type CreateTicket = operations['createTicket']['requestBody']['content']['application/json']
export const createTicketExample = {
  "summary": "儲存失敗",
  "description": "送出後一直轉圈",
  "issueType": "bug"
} satisfies CreateTicket

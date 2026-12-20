// Generated from contracts/airedale/openapi.yaml. Do not edit.
// SHA-256: 8c1737b6186021fa12755f95cad11ad4b06f9c7ad101c33f560072082b3e592b
export interface paths {
    "/api/v1/workspaces/{workspaceId}/tickets": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 清單與看板共用，逐單驗權後分頁，只計可見附件與留言 */
        get: operations["listTickets"];
        put?: never;
        /** 登入或具報案授權者建立原單，公開報案階段限走 createPublicTicket */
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
        /** 排除已收回、未發布及無權內容，不混入狀態紀錄 */
        get: operations["listMessages"];
        put?: never;
        /** 新增留言或內部討論，internal 限團隊，公開留言不可引用私有附件 */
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
        /** 限原單報案人回報驗收結果 */
        post: operations["acceptTicket"];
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
    "/api/v1/auth/local": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 本機帳號登入，操作鍵依登入交易隔離 */
        post: operations["login"];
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
        /** 讀取本人工作階段 */
        get: operations["readSession"];
        put?: never;
        post?: never;
        /** 立即撤銷目前工作階段 */
        delete: operations["logout"];
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 列出本人獲授權的專案 */
        get: operations["listProjects"];
        put?: never;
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
        get?: never;
        put?: never;
        /** 組織管理員建立專案 */
        post: operations["createProject"];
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
        /** 讀取專案與本人角色 */
        get: operations["readProject"];
        /** 管理員設定專案與公開入口 */
        put: operations["updateProject"];
        post?: never;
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
        /** 團隊查詢可指派成員 */
        get: operations["listMembers"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/workspaces/{workspaceId}/members/{memberId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 管理員讀取本組織成員及版本 */
        get: operations["readMember"];
        /** 管理員授權或停用成員，保留最後管理員 */
        put: operations["setMember"];
        post?: never;
        delete?: never;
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
        /** 列出本人或獲准管理的服務權杖 */
        get: operations["listTokens"];
        put?: never;
        /** 互動登入者為本人簽發，服務成員限管理員指定 */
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
        /** 讀取權杖中繼資料 */
        get: operations["readToken"];
        put?: never;
        post?: never;
        /** 立即撤權並阻擋舊寫入 */
        delete: operations["revokeToken"];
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
        /** 限開放專案，限流簽發短效單次報案與暫存上傳 Bearer */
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
        /** 限公開報案階段，原子認領本人附件並換發單案 Bearer */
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
         * 團隊指派、交接、接手、交回、分享、請求確認或重開，結案限報案人或管理員
         * @description claim 只認領無負責人的原單，assign 與 handoff 限同專案有效團隊成員，交接註記只進團隊紀錄。
         *     takeover 與 release 獨立控制人工接手，不因認領或指派自動改變。重開不沿用舊授權。
         *     share 僅允許授權範圍內分享，不開放匿名查詢。
         */
        post: operations["actOnTicket"];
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
}
export type webhooks = Record<string, never>;
export interface components {
    schemas: {
        Error: {
            code: string;
            message: string;
            requestId: string;
        };
        Receipt: {
            /** Format: uuid */
            operationId: string;
            /** Format: uuid */
            resourceId: string;
            /** @enum {unknown} */
            state: "accepted" | "recorded" | "reconciling";
        };
        Login: {
            login: string;
            password: string;
        };
        Session: {
            /** Format: uuid */
            userId: string;
            displayName: string;
            /** Format: date-time */
            expiresAt: string;
        };
        Credential: {
            accessToken: string;
            /** Format: date-time */
            expiresAt: string;
        };
        ProjectInput: {
            name: string;
            slug: string;
            keyPrefix: string;
            publicReporting: boolean;
            /** @enum {string} */
            state: "active" | "disabled" | "suspended";
        };
        Project: {
            /** Format: uuid */
            workspaceId: string;
            /** Format: uuid */
            organizationId: string;
            name: string;
            slug: string;
            keyPrefix: string;
            publicReporting: boolean;
            /** @enum {string} */
            state: "active" | "disabled" | "suspended";
            roles?: ("workspace_admin" | "developer" | "reviewer" | "viewer" | "reporter")[];
        };
        Member: {
            /** Format: uuid */
            memberId: string;
            displayName: string;
            roles: ("workspace_admin" | "developer" | "reviewer" | "viewer" | "reporter")[];
            /** @enum {string} */
            state: "active" | "disabled" | "suspended";
        };
        Membership: {
            roles: ("workspace_admin" | "developer" | "reviewer" | "viewer" | "reporter")[];
            /** @enum {string} */
            state: "active" | "disabled" | "suspended";
        };
        TokenInput: {
            /** @enum {string} */
            kind: "api" | "cli";
            scopes: ("tickets:read" | "tickets:write" | "messages:write" | "attachments:write" | "mcp")[];
            /** Format: date-time */
            expiresAt: string;
        } | {
            /** @enum {string} */
            kind: "inspection";
            scopes: ("inspection:read" | "inspection:reply" | "inspection:confirm")[];
            /** Format: date-time */
            expiresAt: string;
        } | {
            /** @enum {string} */
            kind: "service";
            /** Format: uuid */
            memberId: string;
            scopes: ("changes:read" | "tickets:read" | "messages:write")[];
            /** Format: date-time */
            expiresAt: string;
        };
        Token: {
            /** Format: uuid */
            tokenId: string;
            /** Format: uuid */
            memberId: string;
            grant: {
                /** @enum {string} */
                kind: "api" | "cli";
                scopes: ("tickets:read" | "tickets:write" | "messages:write" | "attachments:write" | "mcp")[];
                /** Format: date-time */
                expiresAt: string;
            } | {
                /** @enum {string} */
                kind: "inspection";
                scopes: ("inspection:read" | "inspection:reply" | "inspection:confirm")[];
                /** Format: date-time */
                expiresAt: string;
            } | {
                /** @enum {string} */
                kind: "service";
                /** Format: uuid */
                memberId: string;
                scopes: ("changes:read" | "tickets:read" | "messages:write")[];
                /** Format: date-time */
                expiresAt: string;
            };
            /** Format: date-time */
            createdAt: string;
            /** Format: date-time */
            revokedAt?: string;
            /** Format: date-time */
            lastUsedAt?: string;
        };
        IssuedToken: {
            /** Format: uuid */
            tokenId: string;
            accessToken: string;
            /** Format: date-time */
            expiresAt: string;
        };
        Report: {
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
        };
        PublicReceipt: {
            /** Format: uuid */
            ticketId: string;
            displayKey: string;
            ticketToken: string;
            /** Format: date-time */
            expiresAt: string;
        };
        TicketRow: {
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
            status: "open" | "in_progress" | "waiting" | "resolved" | "closed" | "reopened";
            unread: boolean;
            replyNeeded: boolean;
            /** Format: date-time */
            latestActivityAt: string;
            /** Format: date-time */
            createdAt: string;
            /** Format: date-time */
            updatedAt: string;
            shared: boolean;
            attachmentCount: number;
            messageCount: number;
            attachmentIds: string[];
            issueType?: string;
            priority?: string;
            labels?: string[];
            environment?: {
                name: string;
                version: string;
            };
            reporterName?: string;
            category?: string;
            /** Format: uri */
            pageUrl?: string;
            /** Format: uuid */
            assigneeId?: string;
            assigneeName?: string;
            /** Format: date-time */
            completedAt?: string;
        };
        Message: {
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
        };
        EditMessage: {
            body: string;
        };
        UploadInput: {
            name: string;
            size: number;
            mediaType: string;
            digest: string;
        };
        Upload: {
            /** Format: uuid */
            attachmentId: string;
            uploadToken: string;
            /** Format: date-time */
            expiresAt: string;
        };
        UploadState: {
            /** Format: uuid */
            attachmentId: string;
            /** @enum {string} */
            state: "pending" | "available" | "quarantined" | "failed";
            /** Format: date-time */
            expiresAt: string;
        };
        CompleteUpload: {
            digest: string;
        };
        Attachment: {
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
        DraftInput: {
            body: string;
            attachmentIds: string[];
        };
        Draft: {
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
        DraftAction: {
            /** @enum {string} */
            action: "publish" | "discard";
        };
        ReadPosition: {
            /** Format: date-time */
            through: string;
        };
        Handoff: {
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
        TicketAction: {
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
            action: "takeover";
        } | {
            /** @enum {string} */
            action: "release";
        } | {
            /** @enum {string} */
            action: "request_confirmation";
            body: string;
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
        };
        Acceptance: {
            /** @enum {string} */
            outcome: "resolved" | "unresolved" | "help";
            reporterRef: string;
            revision: string;
            /** Format: date-time */
            occurredAt: string;
            comment?: string;
        };
        Inspection: {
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
        InspectionAction: {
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
        ProjectPage: {
            items: components["schemas"]["Project"][];
            nextCursor: string | null;
        };
        MemberPage: {
            items: components["schemas"]["Member"][];
            nextCursor: string | null;
        };
        TokenPage: {
            items: components["schemas"]["Token"][];
            nextCursor: string | null;
        };
        TicketRowPage: {
            items: components["schemas"]["TicketRow"][];
            nextCursor: string | null;
        };
        HandoffPage: {
            items: components["schemas"]["Handoff"][];
            nextCursor: string | null;
        };
        AcceptancePage: {
            items: components["schemas"]["Acceptance"][];
            nextCursor: string | null;
        };
        MessagePage: {
            items: components["schemas"]["Message"][];
            nextCursor: string | null;
        };
        AttachmentPage: {
            items: components["schemas"]["Attachment"][];
            nextCursor: string | null;
        };
        DraftPage: {
            items: components["schemas"]["Draft"][];
            nextCursor: string | null;
        };
        InspectionPage: {
            items: components["schemas"]["Inspection"][];
            nextCursor: string | null;
        };
        McpRequest: {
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
                    report: components["schemas"]["Report"];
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
                    acceptance: {
                        /** @enum {unknown} */
                        outcome: "resolved" | "unresolved" | "help";
                        comment?: string;
                    };
                };
            };
        };
        McpResponse: {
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
                    name: "create_ticket" | "read_ticket" | "list_messages" | "post_message" | "edit_message" | "withdraw_message" | "request_confirmation" | "accept_ticket";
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
    };
    responses: {
        /** @description 格式錯誤或重複鍵 */
        Error400: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                "application/json": components["schemas"]["Error"];
            };
        };
        /** @description 未驗證、憑證失效或用途不符 */
        Error401: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                "application/json": components["schemas"]["Error"];
            };
        };
        /** @description 已知資源無操作權 */
        Error403: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                "application/json": components["schemas"]["Error"];
            };
        };
        /** @description 不存在、不可見或已收回 */
        Error404: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                "application/json": components["schemas"]["Error"];
            };
        };
        /** @description 操作鍵內容不同、已領取憑證或狀態衝突 */
        Error409: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                "application/json": components["schemas"]["Error"];
            };
        };
        /** @description 版本過期 */
        Error412: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                "application/json": components["schemas"]["Error"];
            };
        };
        /** @description 超出上傳限制 */
        Error413: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                "application/json": components["schemas"]["Error"];
            };
        };
        /** @description 語意、內容或摘要不符 */
        Error422: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                "application/json": components["schemas"]["Error"];
            };
        };
        /** @description 缺少 If-Match */
        Error428: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                "application/json": components["schemas"]["Error"];
            };
        };
        /** @description 限流 */
        Error429: {
            headers: {
                "Retry-After"?: number;
                [name: string]: unknown;
            };
            content: {
                "application/json": components["schemas"]["Error"];
            };
        };
        /** @description 暫時無法服務 */
        Error503: {
            headers: {
                "Retry-After"?: number;
                [name: string]: unknown;
            };
            content: {
                "application/json": components["schemas"]["Error"];
            };
        };
    };
    parameters: {
        cursor: string;
        limit: number;
        "Idempotency-Key": string;
        "If-Match": string;
        organizationId: string;
        workspaceId: string;
        memberId: string;
        tokenId: string;
        statusFilter: "open" | "in_progress" | "waiting" | "resolved" | "closed" | "reopened";
        keyword: string;
        assigneeId: string;
        unread: boolean;
        replyNeeded: boolean;
        ticketId: string;
        commentId: string;
        attachmentId: string;
        "Upload-Token": string;
        draftId: string;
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
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
                status?: components["parameters"]["statusFilter"];
                keyword?: components["parameters"]["keyword"];
                assigneeId?: components["parameters"]["assigneeId"];
                unread?: components["parameters"]["unread"];
                replyNeeded?: components["parameters"]["replyNeeded"];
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
                    "application/json": components["schemas"]["TicketRowPage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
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
                    reporterName?: string;
                    category?: string;
                    /** Format: uri */
                    pageUrl?: string;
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
                        /** @enum {string} */
                        status?: "open" | "in_progress" | "waiting" | "resolved" | "closed" | "reopened";
                        unread?: boolean;
                        replyNeeded?: boolean;
                        /** Format: date-time */
                        latestActivityAt?: string;
                        /** Format: date-time */
                        createdAt?: string;
                        /** Format: date-time */
                        updatedAt?: string;
                        shared?: boolean;
                        attachmentCount?: number;
                        messageCount?: number;
                        /** Format: uuid */
                        assigneeId?: string;
                        assigneeName?: string;
                        /** Format: date-time */
                        completedAt?: string;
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
    deleteTicket: {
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
        requestBody?: never;
        responses: {
            /** @description 同步完成，state 為 recorded */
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
    updateTicket: {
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
                "application/json": components["schemas"]["Report"];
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
    listMessages: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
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
                    "application/json": components["schemas"]["MessagePage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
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
    listAcceptances: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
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
                    "application/json": components["schemas"]["AcceptancePage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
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
                    /** @description 強版本標籤 */
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": {
                        changes: {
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
    login: {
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
                "application/json": components["schemas"]["Login"];
            };
        };
        responses: {
            /** @description 僅首次顯示，禁止記錄或快取 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Credential"];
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
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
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
            /** @description 同步完成，state 為 recorded */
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
    listProjects: {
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
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ProjectPage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    createProject: {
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
                "application/json": components["schemas"]["ProjectInput"];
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
                    "application/json": components["schemas"]["Project"];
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
    readProject: {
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
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Project"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    updateProject: {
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
                "application/json": components["schemas"]["ProjectInput"];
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
                    "application/json": components["schemas"]["Project"];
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
    listMembers: {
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
            /** @description 授權結果 */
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
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    readMember: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                memberId: components["parameters"]["memberId"];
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
                    "application/json": components["schemas"]["Member"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    setMember: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                memberId: components["parameters"]["memberId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["Membership"];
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
            /** @description 授權結果 */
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
                "application/json": components["schemas"]["TokenInput"];
            };
        };
        responses: {
            /** @description 僅首次顯示，禁止記錄或快取 */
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
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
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
            /** @description 同步完成，state 為 recorded */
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
    startPublicReport: {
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
        requestBody?: never;
        responses: {
            /** @description 僅首次顯示，禁止記錄或快取 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Credential"];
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
    createPublicTicket: {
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
                "application/json": components["schemas"]["Report"];
            };
        };
        responses: {
            /** @description 僅首次顯示，禁止記錄或快取 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["PublicReceipt"];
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
    markRead: {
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
                "application/json": components["schemas"]["ReadPosition"];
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
    actOnTicket: {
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
                "application/json": components["schemas"]["TicketAction"];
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
    listHandoffs: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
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
                    "application/json": components["schemas"]["HandoffPage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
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
                workspaceId: components["parameters"]["workspaceId"];
                ticketId: components["parameters"]["ticketId"];
                commentId: components["parameters"]["commentId"];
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
    editMessage: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                ticketId: components["parameters"]["ticketId"];
                commentId: components["parameters"]["commentId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["EditMessage"];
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
    startUpload: {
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
            /** @description 僅首次顯示，禁止記錄或快取 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Upload"];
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
                workspaceId: components["parameters"]["workspaceId"];
                attachmentId: components["parameters"]["attachmentId"];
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
                    "application/json": components["schemas"]["UploadState"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
            413: components["responses"]["Error413"];
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    uploadContent: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
                "Upload-Token": components["parameters"]["Upload-Token"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                attachmentId: components["parameters"]["attachmentId"];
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
                    "application/json": components["schemas"]["UploadState"];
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
                workspaceId: components["parameters"]["workspaceId"];
                attachmentId: components["parameters"]["attachmentId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["CompleteUpload"];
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
                    "application/json": components["schemas"]["UploadState"];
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
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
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
                    "application/json": components["schemas"]["AttachmentPage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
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
            429: components["responses"]["Error429"];
            503: components["responses"]["Error503"];
        };
    };
    listDrafts: {
        parameters: {
            query?: {
                cursor?: components["parameters"]["cursor"];
                limit?: components["parameters"]["limit"];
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
                    "application/json": components["schemas"]["DraftPage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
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
                workspaceId: components["parameters"]["workspaceId"];
                ticketId: components["parameters"]["ticketId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["DraftInput"];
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
    updateDraft: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                ticketId: components["parameters"]["ticketId"];
                draftId: components["parameters"]["draftId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["DraftInput"];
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
    actOnDraft: {
        parameters: {
            query?: never;
            header: {
                "Idempotency-Key": components["parameters"]["Idempotency-Key"];
                "If-Match": components["parameters"]["If-Match"];
            };
            path: {
                workspaceId: components["parameters"]["workspaceId"];
                ticketId: components["parameters"]["ticketId"];
                draftId: components["parameters"]["draftId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["DraftAction"];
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
    inspectTickets: {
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
            /** @description 授權結果 */
            200: {
                headers: {
                    "Cache-Control": "no-store";
                    ETag: string;
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["InspectionPage"];
                };
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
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
                workspaceId: components["parameters"]["workspaceId"];
                ticketId: components["parameters"]["ticketId"];
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["InspectionAction"];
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
    reportMcp: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["McpRequest"];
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
                    "application/json": components["schemas"]["McpResponse"];
                };
            };
            /** @description 僅 initialized 通知，無本文 */
            202: {
                headers: {
                    [name: string]: unknown;
                };
                content?: never;
            };
            400: components["responses"]["Error400"];
            401: components["responses"]["Error401"];
            403: components["responses"]["Error403"];
            404: components["responses"]["Error404"];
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

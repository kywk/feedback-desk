// Generated from contracts/collie/openapi.yaml. Do not edit.
// SHA-256: d98e56bdfef5cdbfe7a87eb34881f684bd38ed18670f90a07b84b933c64dd828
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
}
export type webhooks = Record<string, never>;
export interface components {
    schemas: never;
    responses: never;
    parameters: never;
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
}

export type CreateTicket = operations['createTicket']['requestBody']['content']['application/json']
export const createTicketExample = {
  "summary": "儲存失敗",
  "description": "送出後一直轉圈",
  "issueType": "bug"
} satisfies CreateTicket

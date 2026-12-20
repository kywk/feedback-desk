# R8 遠端庫執行與審查

沿用 [worker 設定](README.md)及 [inspection 鏡像契約](../../cmd/collie-inspect/README.md)。部署端先驗證上游來源、更新鏡像並唯讀掛載。兩階段固定相同的 Plan、Binding、Proofs、庫 ID、Branch、Approval 與 COLLIE_REPOSITORY_MIRRORS。每個遠端庫僅一筆，Mode 為 remote，Authority 為有效的 Git 讀取 grant ID，Base 為完整核准 OID。

- execute 的遠端目標同時填入登錄的 Locator 與 Directory。Directory 須為展開後的實體絕對路徑 `$COLLIE_REPOSITORY_ROOT/<庫 UUID>`，另填 Summary、DiffRefs。程序只查鏡像，不抓取上游。掛載後的上游變動須由部署端監控。
- execute 的 local 目標只填原 Directory，省略 Locator。local 不能進入遠端交付，整組要走 review 時每庫都須從 remote 開始。
- review 每庫填 Locator、Branch、Approval 與 [Delivery](README.md#t21-review)，全組設定 ReviewSummary、ReviewerPrincipal 及原 COLLIE_REPAIR_ROOT。Locator 使用 GitLab 專案 HTTPS 位址。命令從部署端維護的唯讀副本查基底，交付時由 Git 路由另查上游。省略 Delivery 或基底不符即停止。

每庫取最新分析輸入且經 RD 引用的唯一 inspection ID。Proofs 只放原簽發的 ID 與摘要。兩階段含 local 都在授權交易內重驗來源、權限、規則、依序核准的路徑與檔案。缺 repository_origin、收據過期或內容漂移即停止，須重新檢查與核准。鏡像不取代隔離副本、補丁驗證或條件推送。

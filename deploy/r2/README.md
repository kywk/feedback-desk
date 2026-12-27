# R2 三庫回歸資料（舊部署已退役）

R2 曾為 Airedale、Collie、Receiver 分設獨立 PostgreSQL、Compose 專案與資料卷。三庫初始化及產生 manifest 的入口已退役。歷史流程見 Git 基準 `fcd6a7d` 的同一路徑。保留既有資料、卷及憑證，勿用舊環境初始化新版。

[原始驗收](../acceptance/airedale/README.md)與 [R3 測試](../../tests/e2e/README.md)仍引用下列檔案。

- [init-roles.sh](init-roles.sh) 在全新隔離測試庫建立角色，只能使用合成憑證。
- [preflight.sql](preflight.sql) 唯讀分類 PostgreSQL 版本、空庫、既有歷史及未受管理的物件。偵測到歷史仍須另驗版本、指紋、結構與權限。

依 [ADR 0022](../../docs/adr/0022-modular-airedale.md)，[V1 部署](../v1/README.md)採單一 Airedale 主庫，選用 DMZ Receiver 時另設接收庫。每庫只有一份 Flyway V1，限空庫新裝或同版復工，檢查不符即停止並保留現場。

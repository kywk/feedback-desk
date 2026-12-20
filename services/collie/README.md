# Collie V1.0

請從儲存庫根目錄依 [V1.0 開發預覽](../../README.md#v10-開發預覽)安裝工具、建置與驗證。首次初始化或同版復工請遵循[三庫隔離部署](../../deploy/r2/README.md)，僅驗 Collie 時指定 `SERVICE=collie`。

[共用契約](../../contracts/README.md)與 [Collie OpenAPI](../../contracts/collie/openapi.yaml) 由根目錄維護。執行 `node contracts/verify.cjs` 可驗證契約與範例。

舊 C1 部署流程已退役。請保留既有環境與資料，勿沿用舊設定或資料卷初始化 V1。

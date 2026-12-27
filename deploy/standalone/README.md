# 獨立報案站（已退役）

舊站曾以 Linux amd64 壓縮包交付 API 和靜態網站，透過外層代理提供 `/airedale/`。建置、部署與代理設定已退役。原始操作和限制見 Git 基準 `fcd6a7d` 的同一路徑。保留既有環境與資料。

[唯讀預檢](preflight.py) 只辨識舊站的 REVISION、SHA256SUMS 與私有設定格式。[回歸測試](test_preflight.py) 使用合成檔案，檢查身分、檔案權限、庫名、版本、摘要與清單，並確認拒絕部署動作。執行前將 TMPDIR 指向工作區內的專用測試目錄。

```sh
python3 -I -B deploy/standalone/test_preflight.py
```

依 [ADR 0023](../../docs/adr/0023-unified-release.md)，舊站結果僅供回歸。整併版 Linux arm64 單包依 [V1 部署契約](../v1/README.md)及[發行清單](../v1/layout.json)驗收。

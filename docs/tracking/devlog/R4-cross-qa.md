# R4-QA｜R3 Airedale × R4 Collie 來源互通

2026-12-20 · PM 獨立跨批 QA · V09 來源互通子情境

**修正版複驗通過（8/8）。** 原版五個失敗子情境均取得通過證據，含正式 Outbox 同鍵對帳。

## 受測版本與環境

| 項目 | 固定版本 |
| --- | --- |
| R3 Airedale | `396e7f8086940f58375c1d3bd38d8699f6af6702` |
| R4 初驗基準 | `6615ac8b7b15626c22aeb0198fcc95208785e434` |
| R4 修正版 | `69c3f04164914e5adcc173460c5c8a902ae3d68a` |
| OpenAPI 3.1.0 | R3 Airedale 1.1.0、R4 Airedale 1.0.0、R4 Collie 1.0.0 |
| Go | 1.27.4，darwin/arm64 離線編譯 linux/arm64 |
| PostgreSQL | 16.11-alpine，`sha256:4327b9fd295502f326f44153a1045a7170ddbfffed1c3829798328556cfd09e2` |
| Flyway | 13.13.0，`sha256:53b3979ee3928ffab3019aadac89704dc939d54489e02dc3a600d86a4afb110c` |

- 各次使用 `git archive` 展開至 0700 私人暫存區，Go overlay 僅新增 QA 橋接及測例。使用 R3 原版 handler 與各版 R4 adapter、Sync，修正版另走 Collie 正式 HTTP API／queue.Store。
- 每次新建 PG 容器，`--network none`、無發布埠，TLS loopback 使用預設 HTTPS transport 與測試信任錨。兩庫各自 V1、獨立角色及原版 manifest 驗庫通過，Flyway checksum 為 10224274、-2069304501。修正版契約、V1、manifest、dbcheck 維持一致。
- R3 由 bootstrap 及 API 建立合成報案人、管理員及 service Token。Collie 空庫預置合成已驗證身分、grant、manual trigger，複驗另預置管理員 session。所有原單、補件、留言經真實 API 產生。

## 原版初驗

**未通過（6/11）。** R3 的 body version 是來源修訂，強 ETag 另以可見內容與 row_version 計算。R4 [reader.go](../../../services/collie/internal/integration/airedale/reader.go#L82) 要求兩者相等，且以來源修訂設定 If-Match，導致合法讀取與回寫失敗。

| 子案例 | 實測證據 |
| --- | --- |
| 變更讀取、補件變更（2 通過） | HTTP 200，修訂 1 同起點事件一致、下一頁空。原單 PATCH 200、公開留言 202，續讀修訂 2、3，commentId 與原單收據一致。 |
| 取單、補件重讀（2 失敗） | GET 200，version=1／3，強 ETag 長 66 字元，adapter 回 source.Hidden。 |
| 取件、補件落盤（2 失敗） | Sync.Pull 回 source.Hidden，工單／版本／事件／收據／游標均為 0。 |
| 正常留言與同鍵重取（1 失敗） | Post、Lookup 均 412 → source.Hidden，來源可見留言 1→1。 |
| 強 ETag 方法診斷（1 通過） | 獨立 GET 取得 ETag，解引號填入舊版 Comment.Version，Post、Lookup 均 202、同一 operationId。留言 1→2、一筆關聯 comment.created、下一頁空。同鍵異本文 409、新鍵舊 ETag 412。 |
| 接手、兩側撤權（3 通過） | 來源接手後新寫與舊鍵重取均 409。Collie grant 撤銷後 Pull 回 source.Hidden，來源 HTTPS 0。來源交回並撤 Token 後 Read／Changes／Post／Lookup 均 401，Changes → source.Unknown，留言筆數維持。 |

## 修正版複驗

**通過（8/8）。** 實際 GET 的原始含引號強 ETag 存於 Snapshot.ETag、Comment.ETag，業務修訂存於 Version。正式 Outbox 分別保存 sourceRevision 與 sourceETag。

| 子案例 | 實測證據 |
| --- | --- |
| 讀單、變更、取件及重送 | 兩側 GET 200，來源 version=1、強 ETag 長 66，精確匹配各自欄位。同事件及收件收據重送一致，工單／版本／事件／收據／游標各 1 筆。 |
| 同修訂、ETag 變更 | R3 內部留言後 version 仍為 1、強 ETag 改變、公開變更頁空。舊 ETag 的 Outbox 遭 queue.ErrFenced，failed／attempts=1，來源 POST 0。 |
| 補件及過期操作 | 原單 PATCH、公開留言使來源修訂 1→2→3、Collie 輸入 i1→i2→i3。同步前 worker 拒絕舊留言，同步後 StopVersion 標另一待送留言 failed／attempts=0，後續投遞 0 HTTPS。 |
| 正式 Outbox 同鍵重取 | Collie POST 202，同客戶鍵重送僅一個本地收據、留言及 Outbox，保存 sourceRevision=3 與原始強 ETag。R3 真正提交 202 後由 QA 截斷首次回應，來源修訂 4、Collie reconciling／attempts=1。自然退避後重建 worker Store，Lookup 的原鍵、本文 SHA-256、原始 ETag 均一致，取得同 operationId、commentId，Outbox recorded／attempts=2／delivered。來源留言 1→2、單一關聯事件，續讀後 Collie 公開收據對帳成功。異本文同鍵 409、新鍵舊 ETag 412。 |
| 來源接手 | manual_takeover（修訂 5）時，尚未同步即封鎖待送留言，來源 POST 0。新寫與舊成功鍵重取均 409。來源交回修訂 6、兩筆變更收件成功。 |
| Collie 接手 | 第二張真實來源單，接手 HTTP 202、manual_takeover、待送留言 failed／attempts=0。無可送件、新寫 409、來源公開留言 0。 |
| 來源 Token 撤銷 | 已排留言讀來源 401、failed／attempts=1、來源 POST 0。直接讀單／Pull／新寫／舊鍵重取均 401，Pull 紀錄筆數維持。Collie 讀單、舊收據查詢、原客戶鍵重送均 404。 |
| Collie grant 撤銷 | 兩筆待送留言於撤權前置入，前一筆驗來源撤權。正式 grant DELETE 200，第二筆因本地 epoch 封鎖 failed／attempts=1，Pull 拒絕、讀單 404、來源 HTTPS 0。 |

## 重現與去敏證據

```sh
bash docs/tracking/devlog/r4-cross-qa/reproduce.sh baseline
bash docs/tracking/devlog/r4-cross-qa/reproduce.sh fixed
```

[重現腳本](r4-cross-qa/reproduce.sh) 使用已快取工具鏈、映像與固定 SHA，每次建立全新隔離 PG。測例為 [fixture.go](r4-cross-qa/fixture.go)、[probe_test.go](r4-cross-qa/probe_test.go)、[probe_fixed_test.go](r4-cross-qa/probe_fixed_test.go)。

| 版本 | 實測 | 私人證據目錄（`$TMPDIR` 下） |
| --- | --- | --- |
| baseline | exit 1，6 通過／5 失敗 | `air-r4-cross-qa.BbWhBUx0` |
| fixed | exit 0，8/8 通過，1.75s | `air-r4-cross-qa.n1B6UQ9H` |

各目錄保留 versions.log、build.log、兩個 Flyway log、probe.log。去敏證據僅記狀態、等值判定、修訂及筆數。所有本次新建 PG 容器已停止，隔離卷保留，實際外送 0。

V09 跨批來源互通子情境可放行。Outbox 已驗真實 HTTP 回應失落後於同一測試程序重建 worker Store、依持久 DB 對帳。完整 worker 程序／PG 重啟、AI 工作租約、V09/V10 其餘案例、UI／CLI、附件及受控實站待各自驗收。

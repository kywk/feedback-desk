# T20 本機隔離轉接器

遵循 [R8 1.0.0](../../../../contracts/agents/R8.md)、[repair.Store](../repair/README.md) 與 [Runner 執行限制](../../../../runtimes/repair-runner/README.md)。限專用本機節點、單一 worker、單次一個 attempt。僅支援明列的 src/*.go 產品檔與固定 unit、regression，不接受萬用字元或測試檔修改。

## cmd 接入

從根目錄以 `unset GOROOT`、`GOPROXY=off go build -o "$PRIVATE/repair-runner" ./runtimes/repair-runner` 建置受信任執行檔。PRIVATE 須為新建私有絕對路徑。依 Runner 說明事先備妥鎖定映像及本機 Docker。cmd 在啟動時注入同一實例，保留既有 Store 的其他相依與 Claim 流程。

```go
// store 為 *repair.Store，objects 實作 repairsandbox.Objects。
root, err := os.MkdirTemp(private, "attempts-")
if err != nil {
    return err
}
adapter, err := repairsandbox.New(root, filepath.Join(private, "repair-runner"), objects)
if err != nil {
    return err
}
store.Runner, store.Sandbox = adapter, adapter
```

- Objects.Resolve 在本機以工作區、庫、基底、RD 任務與完整 diff_refs 核對授權和不可變物件，拒絕缺件或歧義。回傳已去密的完整匯出目錄 Base（與 src 同為 0500，檔案 0400）、原始 Git commit 位元組、單份補丁與可信摘要。所有目錄上層須可信且無其他寫入者。原目錄核對限這份匯出快照。來源工作樹未交給程序。
- Seal 依同一範圍與 attemptId、種類保存不可變位元組，在本機登錄 V1 objects 的 UUIDv7、sha256 摘要與 available 狀態。Read 依同範圍與 ID 回讀。兩者須遵守 context。repair.finish 在採納交易重查物件。禁止外送。此包未提供正式物件後端。
- 授權、租約、預算與失效通知由 repair.Store 和 worker 持有。撤權立即取消 Process 的 context。Run 送 SIGTERM 並等候清理，Inspect 可中止尚未啟動或執行中的嘗試。保留輸入及封存供對帳。程序異常、失聯或回收證據不明時停用該實例，原 attempt 交人工對帳，禁止重跑。
- Runner 不輸出容器 ID 或暫存索引位置。它依完整 ID 回收並自驗索引。轉接器另驗程序群組消失、啟動前與結束後同映像容器均為零，不刪除其他容器。共用節點無法可靠歸屬資源。重啟後不從殘留檔案推定成功。

## 本卡驗證

於本目錄執行，LIVE 只使用本機快取與全新合成資料。

```sh
unset GOROOT
export GOPROXY=off
go vet .
go test -count=1 .
LIVE=1 go test -count=1 -v .
```

基準 64e0dccaf8f543b1ccc443e009d2c8da83d5d2a6 加本卡未提交檔案，darwin/arm64、Go 1.27.4。TestLive 實跑 passed、failed、cancelled、timed_out、blocked，依序 9816、11234、571、4061、116 ms，均驗回收。取消前看見執行中容器，結束後含停止狀態查無該完整 ID。成功案例的 diff、report 摘要與 Runner 文件一致。TestDenied 驗 R4、越界、測試檔、錯誤參照與預置後改權限。TestStrict 驗傳輸，TestEvidence 驗原檔漂移、封存竄改及回讀不符。物件服務使用記憶體替身，未驗正式 cmd、RLS、實際撤權通知與節點故障復原。

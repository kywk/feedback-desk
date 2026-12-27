# U9-01 DMZ 本機隔離驗收

從儲存庫根目錄依 [發行建置](BUILD.md) 準備與 HEAD 相同 SHA 的離線發行包，依[本機安裝](LOCAL.md) 先設定專屬 AIREDALE_DOCKER_ROOT，使用預載映像。

```sh
unset GOROOT
sha=$(git rev-parse HEAD)
scripts/release/build.sh "$sha"
python3 -I scripts/release/dmz.py "dist/v1/$sha/linux-arm64"
```

每次執行由 `local.sh new dmz` 分配新的 bind 目錄、網路、CA 與私有設定。合成 Jira 路由使用新 UUID 及獨立隨機 Webhook、Pull、Ops 憑證。首次 `up` 驗庫後經新 Receiver DB 的 migrator 建立唯一合成路由。

- 合成送件器只連當次 `dmz-edge`，以該 run 的 CA 呼叫真 Receiver，驗 HMAC、專案、202 收據及同事件去重。
- 內網合成取件器僅連當次 `airedale-edge`，由 `dmz-egress` 以 TLS 與 Pull Bearer 領取去敏通知，驗身分拒絕及有效租約。`local.sh up` 同時查驗 IP forwarding 關閉及反向 TCP 連線遭拒（轉接器雙埠、閘道、API、主庫）。
- 停止後再次 `up`，核對原掛載與網路識別、原收據及待取通知跨重啟保存。結束停止自有程序並保留資料。任一驗收失敗立即停止並保存現場。

去敏結果位於 `local/v1/<runId>/evidence/report.json`，編排與維運另有 `local.jsonl`（失敗時）及 `ops.jsonl`。路由與金鑰保存在當次私有設定。合成送件與取件的單次探針容器隨執行結束移除。

完整 Airedale 原生來源重讀、提交收件收據及 ACK、外部來源、其他部署組合、錯版及維運情境仍須各責任卡驗收。

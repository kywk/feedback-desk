# W6 獨立最終整合驗收

2027-01-01（台北）。`w6/qa` 從 `e091f0c356422707606afbde85192db2635f4e08` 快轉至整合 SHA `f9fc666a218edc4380e1ea5a01830d0a1708e7e0`。WA11、WA12 的 Web 合成補驗通過。完整瀏覽器回歸初驗退件，正式樣式修正版 `602071288126a40d0ae19651e10ebb17d0443dea` 通過原退件的定點複驗。[W 任務卡](../tasks/workspace-hub.md) · [W 驗收矩陣](../acceptance-w.md)

## 本機建置與驗證

macOS 27.3 arm64、Node 26.15.1、pnpm 12.31.0、Go 1.27.5。核對 `~/workspace/tests/airedale/w6-qa` 的實際路徑，將其設為 `AIREDALE_QA_RUN_ROOT`，載入 W1 共用環境與離線種子。以 `git archive` 匯出整合 SHA，依序執行下列命令各一次，全部通過。

```sh
export AIREDALE_QA_RUN_ROOT="$HOME/workspace/tests/airedale/w6-qa"
. "$HOME/workspace/tests/airedale/w1-qa/local/env.sh"
make bootstrap OFFLINE=1
make build OFFLINE=1
make verify OFFLINE=1
pnpm --filter @airedale/airedale-web build:preview
```

`make verify` 通過邊界、型別、產生碼、SDK、契約與模組測試。契約共 229 項本機 HTTP 操作及 1 個外送 Webhook，Web 單元 293 項、CLI 5 項通過。另在隔離副本套入 `ebec225bd00798e279b731e97f976904a6170fd9` 的唯一異動檔，於 `apps/airedale-web` 執行一次 `node --test shell.test.mjs`，27 項通過。

## Web 合成回歸

Playwright Core 1.66.1、Chromium Headless Shell 161.0.8219.4、WebKit 27.2，以正式建置、合成預覽及攔截 HTTP 回應驗證。從 `apps/airedale-web` 執行 `node --test --test-reporter=tap --test-concurrency=4 *.test.cjs` 一次。21 檔、375／768／1280px，共 571 項，567 通過、4 失敗、0 略過。失敗計入兩個引擎各一個 375px 子測試及其父測試。[瀏覽器回歸](../../../tests/e2e/README.md)

W1～W5 的清單與看板、嚴格本人待辦、跨區收藏與換證、零卡異常追查、成員確認與原鍵對帳、停用時的接任提示均通過對應瀏覽器案例。D13 雙語、明暗、鍵盤與觸控及合成預覽回歸通過。

| 案例 | Chromium 與 WebKit 各三寬度的觀察 |
| --- | --- |
| WA11 | 在選區頁以純組織管理員開權限矩陣。逐格核對兩頁的直接角色、無授權及停用。換欄時從首頁讀第 5 區，唯讀格沒有切區入口。刪除群組只送一次 DELETE，帶單筆強 ETag 與冪等鍵，矩陣直接角色維持原值。模擬停用及重新啟用後無舊角色。可管理格換證後只重讀一次該區單筆資格，進入 W5 編輯器。 |
| WA12 | 從總覽跨區換證開決策卡。模擬來源撤權後回總覽，待辦 2 → 1，舊卡及詳情清除。同一使用者以檢視者重新登入，核對新角色與重算結果。首輪探針因角色欄含標籤而逾時，改為讀取欄位值後，單獨補驗 WA12 的六組案例均通過。 |

## 原退件與定點複驗

在 375px 的正式畫面登入，前往「文件與規格」`#/{workspaceId}/documents`，切到英文 `Documents and specs`。語言測試第 152 行要求 `.bar` 高度低於 72px，初驗兩個引擎的斷言均為 `false`。同案例在 768、1280px 通過。[語言測試](../../../apps/airedale-web/language.test.cjs)

從 `ebec225` 的隔離副本換入 `6020712` 的唯一異動 `style.css`，以 `make build-airedale-web OFFLINE=1` 重建，再於 `apps/airedale-web` 執行原退件的篩選。Chromium、WebKit 各一個 375px 案例通過。修正版的獨立證據範圍為這兩個案例。

```sh
node --test --test-reporter=tap \
  --test-name-pattern='^(chromium|webkit) 正式頁面即時切換後不殘留中文$' \
  --test-skip-pattern='^(768|1280)$' language.test.cjs
```

## 待驗與清理

- W 系列 R01～R12 的後端授權與交易證據，包括跨租戶群組拒絕、兩會話互撤、回滾及舊憑證失效，由實庫卡驗收。空庫安裝、同版復工、異版停止與復原由安裝卡驗收。[W 系列 RBAC](../../architecture/workspace-rbac.md#最小判定案例)
- 實站的外部身分撤權、來源拒絕與回寫、可信觀測與真實代理離線恢復，以及實機手機仍待驗。
- 已於定點複驗後清除本卡三份隔離副本、建置與預覽產物、離線快取、瀏覽器暫存及一般日誌，核對 `~/workspace/tests/airedale/w6-qa` 已移除。

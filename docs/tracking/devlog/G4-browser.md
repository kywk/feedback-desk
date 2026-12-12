# G4-02 獨立瀏覽器預驗｜2026-12-12

**六組皆通過，未發現可重現的產品錯誤。** 指定前置與受測版本同為 `1b97c2dd12329567bdfca4bee883d7782bbc7d82`（G3 整合，`clean/g4-browser`）。依 [G1 清冊](../../research/clean-baseline.md)、[現行介面](../../architecture/current-interfaces.md) 與 [T2](../../guides/clean-baseline.md) 提前驗收。僅涵蓋 Airedale 網頁及相關人工操作，G4-01 後仍須由 G4-02 核對最終 SHA 與差異，不能據此放行整批。

## 六組實測

Playwright 1.65.1 無頭模式，Chromium 159.0.8154.6、WebKit 27.2。高度 900 CSS px。每組一個新專案，團隊與客戶各用獨立 browser context 及合成共用連結。表內為完整成功輪次，清單兩側結果一致。

| 寬度 | Chromium | WebKit | 清單 clientWidth / scrollWidth | 文件 scrollWidth |
| --- | --- | --- | --- | --- |
| 375 | qa-5 通過 | qa-8 通過 | 341 / 341 | 375 |
| 768 | qa-6 通過 | qa-12 通過 | 718 / 718 | 768 |
| 1280 | qa-11 通過 | qa-13 通過 | 1214 / 1214 | 1280 |

- 用 `getBoundingClientRect()` 量同列控制項，六組搜尋與可見篩選選單均高 40，新增視窗取消／送出 44，清單與看板操作各 32 且同列。詳情附件／送出 36，面板 36，單頁 40。375 單頁附件與送出分列。以文字 Range 檢查新增、雙方清單、團隊看板、詳情、單頁與面板，未見按鈕文字折行。
- 原生分類選單 Tab 至建立者。另用兩張合成單在六組聚焦建立者按 Q，均選中 QA，自動送出 `creator=developer:1`，客戶建立的單從 1 筆變 0 筆。無頭環境的分類選單按 ↓、Enter 未改值，未據此判定系統彈出選單操作通過。
- 客戶依序點三個狀態摘要，href 與對應頁籤一致，使用 `tab=developer|client|completed`，無 `status`。新單各得 1／0／0 筆，團隊送出草稿後「等客戶」1 筆，客戶通過後「已完成」1 筆。

## 同單重跑步驟與證據

1. 客戶新增問題附四張合成 PNG。團隊關閉自動展開的對話，從清單及看板分別點第一張縮圖與 +1，只開燈箱。+1 顯示 one.png，方向鍵 ← 切至 two.png，Esc 關閉。以團隊工作階段 POST 同單舊 adjustment 路徑得 404，向 messages 混送 body 與 adjustment_note 得 422，仍為 new。
2. 團隊從看板開詳情送出附圖留言，轉 needs_input。客戶清單顯示 1 則未讀，進單頁相簿共 5 張，讀後未讀點消失，團隊留言沒有客戶管理選單。客戶單頁附圖補件回 new，團隊清單 1 張單、1 則未讀，開單後清零。
3. 雙方各在單頁編輯自己的留言，再按收回。站內確認視窗含修訂文字。各自操作前後比對 D1 的 status、latest_activity_at 不變。附件原先可讀，收回後雙方各取兩個原網址均得 404。
4. 合成開發者以工單 uploads（purpose=message）上傳 PNG，用 public_id 呼叫 drafts 建立待審留言。團隊單頁、詳情、面板可見，面板相簿 5 張。草稿檔團隊 200、客戶 403。客戶單頁、清單、看板、dialogs、對話清單與單筆 JSON、activity 相簿回應未見草稿文字、檔名、下載路徑或調整重點，未讀仍為零。
5. 團隊在面板送出草稿，客戶新增 1 則未讀。團隊按完成並修改確認留言送出，仍為 needs_input。客戶單頁看見已發布內容與確認留言，按通過直接結案。另於兩引擎 1280 寬以客戶看板「完成」按 Enter，均直接進已完成。
6. 唯讀查隔離 D1，六張主流程單各為 completed，留言可見 2、軟刪除 2、剩餘草稿 0。各 7 筆附件均為 feedback（含收回紀錄），事件種類僅 created、message、status、draft。

## 環境與重跑

Darwin arm64、Node 22.23.2、npm 10.9.8、Wrangler 4.151.1，建置資產 885250b9f6。從乾淨工作樹匯出受測版，僅使用本機 D1、R2 與快取中的瀏覽器執行檔。未接入 Corgi、輪詢或遠端資料。

```sh
D=$(mktemp -d /private/tmp/g4-browser.XXXXXX)
git archive 1b97c2dd12329567bdfca4bee883d7782bbc7d82 | tar -x -C "$D"
cd "$D"
npm ci --prefer-offline --no-audit --no-fund
npm install --prefix pw --prefer-offline --no-audit --no-fund playwright@1.65.1
export PLAYWRIGHT_BROWSERS_PATH="$HOME/Library/Caches/ms-playwright"
export HOME="$D/home" WRANGLER_LOG_PATH="$D/logs" WRANGLER_SEND_METRICS=false
mkdir -p "$HOME"
node dist/d1-local.js "$D/state"
node_modules/.bin/wrangler dev --local -c wrangler.dev.jsonc --persist-to "$D/state" \
  --ip 127.0.0.1 --port 19874 --inspector-port 19875 --no-show-interactive-dev-session
```

暫存目錄 `/private/tmp/g4-browser.V4uXkI`（0700）保留本次合成現場與量測輸出。Wrangler 已停止，瀏覽器已關閉。以下為該目錄內的驗收命令，腳本未納入版控。重跑須將腳本帶到新目錄，只對新建空庫執行一次 seed，使用隨機連結雜湊、合成開發者與兩個分類。從原本的 shell 進入新目錄執行，run.sh 另設測試 HOME。

```sh
python3 seed.py
bash run.sh chromium 375,768,1280 5
bash run.sh webkit 375,768,1280 8
# 本次跨限流視窗後的補跑
bash run.sh chromium 1280 11
bash run.sh webkit 768,1280 12
bash direct.sh
bash keys.sh
python3 check.py
```

- 沙箱內 npm 解析、D1 啟動與 Chromium Mach port 受限，核准後在隔離目錄執行。試跑先關閉自動開啟的面板，草稿建立改用契約指定的 public_id，序號 1 得 422。試跑不計入六組。
- 首輪兩引擎並行，共用本機 IP，達 messages 每分鐘 30 次限制。qa-7、qa-10 混送舊欄位及 qa-9 客戶編輯收到 429。未調低限制或清庫，下一分鐘換 qa-11～13 重跑全流程。重現時建議兩引擎分不同分鐘執行。direct.sh 僅適用本次 qa-7、qa-10 尚未結案時，另跑請改用新未結單。
- 本卡未涵蓋影片、實體裝置、個人帳號矩陣、站外通知、其他介面全套回歸及兩庫安裝稽核。後續由 G4-02 彙整其餘證據。

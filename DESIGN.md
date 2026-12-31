---
design-version: 2.6.0
navigation-pattern: sidebar
---

# Airedale 介面規範

> **共用設計以 [DogStack](https://github.com/kywk/DogStack) 為準。** 任何介面、版型或樣式工作開始前，必須先讀 DogStack 的 [DESIGN.md](https://github.com/kywk/DogStack/blob/main/DESIGN.md)（本機位於 `~/workspace/DogStack`）。嚴格共用層與本檔衝突時，以 DogStack 為準。本專案的 `packages/ui/src/dogstack.css` 由 DogStack 同步，禁止直接修改；共用元件的異動先改 DogStack，再同步回來。主色由本專案的 `--color-brand-*` 覆寫。

本頁只寫 Airedale 自己的規則與保留差異。操作依據為 [S 系列視覺決策](docs/requirements/ai-sdlc-visual.md)及 [U Q21～Q28](docs/requirements/unified-airedale.md#第四輪已定案)，程式接點見 [SHELL](apps/airedale-web/SHELL.md)。登入框架、導覽版型與官網規範由七個產品共用，重大變更須同步更新。

## 原則

1. 任何時候都看得到「現在等誰、我能做什麼」。
2. 原文、AI 內容、團隊草稿與正式回覆一眼可分。
3. 失權時先清空，再說明原因。過期時封鎖寫入，要求重讀。
4. 狀態一律用線性圖示加文字，不靠顏色、動畫、符號字元或虛構百分比。

## 視覺變數

共用元件在 [dogstack.css](packages/ui/src/dogstack.css)，登入框架與側欄尺寸在 [packages/ui](packages/ui/src/style.css)，品牌值與產品元件在 [style.css](apps/airedale-web/src/unified/style.css)。`dogstack.css` 在頁面樣式之後載入，正式登入頁不等待它。字型、字級、間距、圓角與控制項高度依 DogStack。

| 項目 | 值 |
| --- | --- |
| 品牌主色／懸停／淺色 | `#147566`／`#105E52`／`#ECF4F3` |
| 背景／表面／框線 | `#F5F7FA`／`#FFFFFF`／`#DFE5EC` |
| 主要文字／次要文字 | `#1C293B`／`#58677A` |
| 欄位框線／按鈕框線 | `#8998A8`／`#D5DDE5`。工具列內的欄位使用按鈕框線 |
| 焦點環 | `#2169CE` 3px，外距 3px。深色側欄用 `#FFD166` |
| 提示底色／文字 | `#FFF1CD`／`#674503` |
| 未讀點 | 8px 圓點 `#175BB8`，附「未讀」名稱 |
| 側欄 | 底色 `color-mix(in srgb, 主色 34%, #091629)`，目前位置為白色 15% 底 |
| 產品字級 | 導覽 15、導覽分組 12、登入標題 28 |
| 產品尺寸 | 內容外距 24、表單欄位 40、展示列 32、登入欄位 48。800px 以下附件按鈕 44 |

直向堆疊用 `.stack`，為 flex 欄、間距 16，頁面層級 20。子項預設撐滿寬度，單獨的動作按鈕靠左。圖示集中在 [icons.ts](apps/airedale-web/src/unified/icons.ts)，24px 格線、線寬 1.7、圓端。

### 深色主題

預設跟隨系統，選擇由 DogStack 的 `theme.js` 保存與套用。顏色都寫成 `light-dark(淺色, 深色)`，底色、文字與框線引用 `--ds-dark-*`，看板不另設顏色。

| 項目 | 深色值 |
| --- | --- |
| 品牌主色／懸停／淺色 | `#66C6B3`／主色 70% 混白／主色 16% 混面板色。實心按鈕用 `--ds-on-accent` 深字 |
| 欄位框線／按鈕框線 | `--ds-dark-field`／`--ds-dark-card-line`。工具列欄位改用欄位框線 |
| 焦點環／未讀點 | `#7DB4F5`。側欄維持 `#FFD166` |
| 提示底色／文字 | `#3B2E19`／`#EFBB70` |
| 側欄 | `color-mix(in srgb, 主色 6%, #0B1319)`，右側加分隔線，比面板暗 |
| 對話框 | 面板色加 1px 分隔線，詳情與右下面板用頁面底色 |
| 登入插畫 | `.ds-art`，品牌灰 `#9BB3AD`→`#86A099`，深色文字 |

- 主題列在側欄底部「設定」選單，登入、公開報案、限單查詢與選區頁沒有側欄，放在右上角「顯示設定」。兩處由 [preferences.ts](apps/airedale-web/src/unified/preferences.ts) 輸出同一組偏好列，主題在上、語言在下。切換不重新載入，選單保持開啟。
- `theme.js` 位於 `apps/airedale-web/public/`，檔名不含雜湊，由網站根目錄提供並每次重驗。`index.html` 與 `preview.html` 在樣式前載入。發行檢查要求它與原始碼相同。
- 登入頁不等待 `dogstack.css`，因此 `packages/ui/src/style.css` 以 `:where()` 保留一份深色底盤的初始值，測試核對兩者相同。「顯示設定」在共用樣式載入後出現。
- 例外：附件圖片與影片維持原色。官網與內嵌展示固定淺色，內嵌頁以 `data-theme="light"` 指定，沒有主題列。

### 語言

支援繁體中文與英文，預設繁體中文。選擇由 DogStack 的 `theme.js` 保存，介面只讀 [locale.ts](apps/airedale-web/src/locale.ts)。

- 文字集中在 `src/locales/`，依頁面拆檔，登入頁只載入自己用到的部分。`messages(繁中, 英文)` 的兩份鍵值由型別保證相同，測試另查英文是否殘留中文。元件內不寫介面文字。
- 切換時不重新載入，保留輸入、選取與目前頁面。留在畫面上的訊息與狀態存成函式，隨語言改寫。元件的 `key`、頁面、分頁與選項值一律用代碼，不用譯文。
- 句子整句翻譯，值以參數代入。英文數量用 `count()` 處理單複數，日期、數字與列舉依介面語言，時區不變。
- 使用者內容、AI 產出、後端文字、代號與合成案件維持原文。文件標題前綴 `【文件與規格】` 是已存資料，不翻譯。
- 英文較長時調整欄寬或換行，不截斷。只影響英文的樣式用 `:lang(en)`。
- 共用詞依 DogStack 譯法表。產品名詞如下，新增文字沿用。

| 中文 | English | 中文 | English |
| --- | --- | --- | --- |
| 我要報案／我的報案 | New report／My reports | 公開報案 | Public report |
| 限單查詢／限單憑證 | Look up a report／Access credential | 我的待辦／全部工單 | My queue／All tickets |
| 待人工介入 | Needs handoff | 問題案例 | Problem cases |
| AI 任務／執行紀錄 | AI tasks／Runs | 待審查 | Pending review（導覽）、In review（狀態） |
| 問題知識／文件與規格 | Knowledge／Documents and specs | 工作區營運與 AI 成效 | Operations and AI |
| 整合與來源 | Integrations | 系統管理／個人設定 | System admin／Personal settings |
| 接手／交接 | Take over／Hand over | 補件 | Add information |
| 驗收／待驗收 | Confirm／Awaiting confirmation | 結案 | Close／Closed |
| 初判／分級 | Triage／Classification | 對帳／待對帳 | Reconcile／Needs reconciliation |
| 原單 | Original ticket | 授權 | Grant |
| 收據 | Receipt | 派工／領件 | Dispatch／Claim |

時間以本機時區顯示為 `2026/12/29 02:26`。無效時間顯示「時間不明」。稽核與執行紀錄另含秒數。

## 版型與斷點

| 寬度 | 行為 |
| --- | --- |
| 1280px 以上 | 側欄 248px，預設展開 |
| 961～1279px | 側欄 68px，預設收合，保留圖示名稱與選區入口 |
| 960px 以下 | 側欄改為模態抽屜，Esc 關閉並還原焦點。清單列改兩欄，詳情改單欄，進度區置前且預設收合 |
| 800px 以下 | 登入改上下排列，面板內距 16 |
| 752px 以下 | 看板單欄 |

- 外殼為深色側欄、64px 白色頂列與內容區。內容最寬 1180px，表單 690px。頂列依序為側欄切換、組織與工作區、目前頁名、登出。
- 登入頁左側插畫 55%、右側表單 45%。高度低於 600px 隱藏插畫。
- 側欄偏好只存分頁的 sessionStorage，預設首頁依使用者與工作區存 localStorage。

### 產品側欄共用規則 / Product sidebar

- 桌面頂列高 64px。收合鈕位於主內容頂列首位，距側欄右緣 20px，垂直置中。36×36px 按鈕，1px 分隔色框、8px 圓角、表面底色。產品與 Demo 共用 Pointer 原版雙態圖示。展開時用 `panel-close` 左箭頭，按鈕名稱「收合側欄」。收合時用 `panel-open` 右箭頭，按鈕名稱「展開側欄」。SVG 22×22px、`viewBox="0 0 24 24"`、無填色、currentColor 描邊 1.8、圓端圓角。圖示與 `aria-expanded` 同步，手機依抽屜開關狀態切換。
- 展開寬 248px，收合寬 68px。保留品牌、主要導覽與底部功能的圖示、目前位置、鍵盤操作及可讀名稱，滑鼠或鍵盤聚焦時顯示提示。手機保留抽屜。
- 產品品牌圖用品牌底色與側欄區隔，無常駐邊框、白底外框或外圈陰影。保留鍵盤焦點環。
- 展開時底部功能選單彈層左右各內縮 14px（248px 側欄內為 220px），對齊觸發鈕，長內容可捲動。收合時在圖示旁開啟可讀寬度選單，限制在視窗內。支援 Escape 與外部點擊關閉。

- 左上品牌鈕內的 `mark.svg` 固定 38×38px（`flex: none`），圖內青綠色底約 36px。收合時圖示以滑鼠懸停或鍵盤聚焦顯示名稱。品牌與設定固定在兩端，中間導覽獨立捲動。
- 底部「設定」列出本次授權的設定頁與主題列，沒有設定頁就隱藏。彈層為表面底色、主要文字色、分隔色框及藍色內焦點環。展開時位於觸發鈕上方 8px，收合時距側欄右緣 8px，寬 220px。鍵盤開啟聚焦第一項，上下鍵在設定頁間循環，Tab 移至主題列，Escape 回到觸發鈕。手機再按 Escape 關閉抽屜。
- 這些尺寸適用於正式工作區、完整 Demo 和嵌入預覽，官網品牌頂列維持下方官網規格。

## 導覽與權限

| 分組 | 頁面（網址） | 可見身分 |
| --- | --- | --- |
| 我的工作 | 工作總覽 `overview`、所有工作區 `spaces` | 已選區的組織成員本人 |
| 目前工作區 | 首頁 `home` | 所有成員 |
| 報案中心 | 我要報案 `new`、我的報案 `reports` | reporter、developer |
| 日常工作 | 工作看板 `board`、全部工單 `tickets` | developer、reviewer、viewer |
| 日常工作 | 我的待辦 `todo`、待人工介入 `handoffs` | developer |
| 日常工作 | 待審查 `reviews` | reviewer |
| 開發與驗證 | AI 任務 `tasks`、問題案例 `cases` | developer |
| 開發與驗證 | 執行紀錄 `runs` | workspace_admin |
| 開發與驗證 | 文件與規格 `documents` | developer、reviewer、viewer |
| 工作區管理 | 工作流程 `workflow` | workspace_admin |
| 工作區管理 | 規範與記憶 `context` | workspace_admin、developer、reviewer、組織管理員 |
| 工作區管理 | 問題知識 `knowledge`、工作區營運與 AI 成效 `metrics` | developer、reviewer、viewer |
| 設定 | 工作區設定 `settings`、整合與來源 `sources` | workspace_admin |
| 設定 | 系統管理 `system` | 平台管理員、組織管理員 |
| 設定 | 個人設定 `profile` | 所有成員 |

依 [taskMenu](apps/airedale-web/src/unified/routes.ts) 順序過濾，隱藏空群組。多重角色取聯集，頁面可見仍須逐次驗權。基本網址為 `#/{workspaceId}/{page}`。工單與決策頁可附 `/{ticketId}`，工作看板可附 `/{workItemId}` 及 `?filter=all|requires_me|mine|exception`。登入、選區及公開入口為 `#/login`、`#/choose`、`#/public`、`#/lookup`。側欄、首頁捷徑、網址與預設首頁共用 [routes.ts](apps/airedale-web/src/unified/routes.ts) 的同一組規則，無權網址改回首頁。

### 跨區工作台

- 依[工作台 01、04、08](docs/requirements/workspace-hub-visual.md)呈現。「我的工作」顯示同組織待辦總數，工作區依收藏順序、其餘有待辦的名稱與 ID、目前工作區排列，重複只列一次。收合時以代號和名稱提示辨識，所有入口仍可用鍵盤操作。
- 工作總覽按首要責任篩選。每列提供單號、優先度、標題、工作區、節點、狀態、責任、下一步和等待時間。點標題進單卡或指定決策，點區名進工作看板。窄版把欄名移到各值上方。
- 所有工作區可依名稱或代號搜尋、只看收藏、收藏、取消與上移。無案件讀權不顯示數量，載入失敗提供重讀。組織管理入口仍在設定。

## 狀態用語

| 類型 | 顯示 |
| --- | --- |
| 進度 | 已受理、分析中、待補件、待審查、人工處理中、修復中、驗證中、待驗收、已結案 |
| 人工控制（優先顯示） | 已封鎖、等待人工接手、人工處理中、等待人工接單 |
| AI 任務 | AI 排隊中、AI 分析中、AI 停止中、待對帳、AI 分析未完成、AI 分析完成、已停止 |
| 內容出處 | AI 產生、AI 草擬・人工確認、AI 輔助編輯、人工回覆 |

每個狀態在 [controls.ts](apps/airedale-web/src/unified/controls.ts) 定義圖示、文字與色調，由 `badge()` 輸出 `ds-status`。選項與可讀名稱只取文字。

沒有派工、執行確認或收據時顯示待確認或待對帳，不推定完成。等待接手與 AI 停止中可同時出現。工單看板四欄為待處理（灰）、處理中（藍）、等待回覆（琥珀）、已完成（綠），各欄只計本頁。

## 互動與回饋

| 情境 | 行為 |
| --- | --- |
| 同工作區換頁 | 側欄與頂列不動，新頁標題立即出現，舊內容立即清空。超過 250ms 才顯示「載入中…」 |
| 切換組織或工作區、登出 | 整個外殼移除，重新驗權後才顯示 |
| 登入送出 | 表單留在原處，按鈕顯示「登入中…」。失敗保留帳號，清除密碼 |
| 403／404 | 清空案件，關閉對話框，聚焦含「權限已變更」的提示。角色變更或無權進入時回選區 |
| 401 | 清除全部狀態並回登入 |
| 412 | 停用舊操作，提示案件已更新並要求重讀 |
| 503 或離線 | 保留目前頁資料與位置，提供重試 |
| 頁面例外 | 移除該頁內容，提示「此頁面發生錯誤，內容已清除」並提供重新整理。導覽仍可使用 |
| 結果不明 | 沿用同一操作鍵重試，或先核對收據 |
| 空清單 | 說明目前沒有符合條件的案件，篩選列保留 |

- 清單每頁 50 筆，欄位為案件、狀態、來源、最後更新。整列可點。清單與看板用 `ds-switch` 切換，不重新查詢。兩者標記分開，由 [ticket-view.ts](apps/airedale-web/src/unified/ticket-view.ts) 提供給正式版與展示版共用。
- 看板卡片依序為單號、標題、來源、附件、狀態、移動操作與時間。工具列左側是切換鈕，右側是搜尋、篩選、重新整理與查詢，欄位以選項文字或提示文字說明，並保留可讀名稱。
- 詳情有對話框、右下面板及單頁三種檢視。順序為標題與狀態、固定的等待對象與下一步、分頁。團隊分頁為「案件與對話」「AI 分析與修復」「關聯與知識」，報案人只看案件內容。案件分頁依序為可用操作、原文與對話，右側為進度與責任。工程風險或初判風險為 R3、R4 時，下一步列固定顯示危險色狀態與原有風險文字，「AI 分析與修復」分頁另附「高風險」標記，只有讀得到分析的工程師會看到。切換分頁時各面板保留掛載，未送出的輸入不會消失。返回時還原頁次、篩選、捲動與焦點。
- 工作區設定與系統管理的分區使用有網址的 `ds-tabs`，執行紀錄與 AI 任務使用原地切換的 `ds-tabs`。組織成員已在分區內，成員類型改用 `ds-switch`，畫面只留一排分頁。
- 看板可拖放，也可用選單移動，兩者都須確認。高風險操作先展開證據並填寫理由。
- 附件支援貼圖、拖放與選檔，單檔 32 MiB。縮圖接近畫面才載入，左右鍵切換，Esc 先關預覽再關詳情。

## 成員與角色

- 組織管理員可在選區頁或系統管理的成員分區切換組織成員、權限矩陣、群組與服務帳號。矩陣要固定人員欄並逐區對照直接角色，使用產品專屬表格。752px 以下先選人，再逐區列出角色。
- 無授權、已停用、未載入與唯讀分開標示。可管理格先切換工作區並重驗，再開啟該區成員編輯器。群組名冊只供分類，預覽列出成員增減，刪除另行確認。

- 工作區設定的「成員與角色」可篩選已加入的人員。輸入完整使用者 ID 才查詢同組織候選。編輯和預覽都列出範圍名稱與 ID、人員姓名與 ID、目前狀態。
- 直接角色可複選。預覽分列新增與撤銷，並提醒權杖失效、工作交接及本人權限變更。清空角色只提供撤銷成員資格，須另行確認。返回編輯保留選擇，取消或 Esc 捨棄草稿並回到原列或查詢欄。
- 停用或撤銷組織成員若會讓工作區失去最後一位真人管理員，提示組織管理員先在該區指定接任者，並列出阻擋的工作區 ID。
- 異動結果不明時顯示「待對帳」，只提供「查核收據」。現有角色相符仍須核對本人收據。失權時清空名單與編輯內容。

## 兩種看板與決策流程

- **工單**以原單為單位。來源結案、完成、已解決或取消優先歸到已完成。待補件與待驗收進等待回覆，已受理進待處理，其餘進處理中。報案人只依公開進度分欄。每欄保持當頁順序，空欄保留標題、零筆與空狀態。
- **搜尋**在輸入時保留草稿，切清單與看板不重查。送出或改篩選才取第一頁。工單篩選零筆時顯示「清除篩選」，鍵盤可操作。清除後保留檢視方式與頁面身分範圍，焦點回頁碼摘要或結果區。載入失敗及撤權顯示警示，不提供清除篩選捷徑。
- **工作看板**依伺服器回傳的流程節點、處理者及版本分欄，保留舊版欄位。桌面顯示所有欄，752px 以下單欄，篩選時只略過無卡、無健康摘要的非舊版欄。預設按需展開，也可選精簡或摘要，偏好按使用者與工作區保存。卡片可開對話框、浮動面板或完整頁。回原單看各庫交付證據。
- **等我處理**只顯示伺服器確認的本人責任。首次進入此範圍的清單不分組，合併各欄後按優先度、等待起點與工作項目 ID 排序。等待時間未知者排在同級最後。看板與清單都能從責任按鈕開啟首要決策或受派工作。「可操作（含接手）」保留原 `mine`，僅可接手者不計入本人待辦。
- **Agent 服務健康**在欄首及節點群組按版本分列，其他分組與平鋪列只顯示該卡所屬版本。線性圖示搭配狀態文字、池名額、排隊和最後觀測時間。共用池不加總。工作總覽獨立列出離線及部分離線節點，含零卡節點，不計入待辦。
- **工作清單**用 DogStack 的 `ds-switch` 與工作看板切換。只有清單顯示分組選單，其他範圍預設依流程節點，可改依工作狀態、負責人或不分組。群組標題用可收合的按鈕，列出符合篩選的件數。節點組另列處理者、節點 ID 及舊版標示。完成卡留在最後一個業務節點，與看板同欄。
- 工作項目需並列比對流程節點、狀態與下一步，採產品專用表格。每列顯示原單號、優先度、標題、工作項目 ID、節點與版本、狀態與警告、負責人、下一步、節點停留時間和操作。窄版逐列直排並保留欄名。看板與清單皆可用鍵盤開啟詳情或確認移轉。
- **流程編輯**讓列表、流程圖、看板預覽及 YAML 共用草稿。節點屬性分基本設定、代理與技能、規範與脈絡、輸入與成果、路徑與條件、心跳與停損。發布前驗證，既有原單另行預覽移轉。
- **決策與執行**預設並排，也可切換清單。區分看原單、回答決策及查看執行。執行詳情桌面用右側抽屜，960px 以下用彈窗。Esc 逐層關閉，重驗後回原列。停止未確認時保留待對帳提示。

重建時以 [Web 入口](apps/airedale-web/SHELL.md)核對操作，以 [D01～D13](docs/tracking/tasks/ai-sdlc.md)核對結果。下方 01～10 為合成預覽情境，正式功能還須驗證工作看板、流程、決策、執行、記憶與交付。

## 保留差異

| 項目 | 理由 |
| --- | --- |
| 看板移動用卡片內的選單，沒有 Husky 的批次與部署資訊 | 案件移動須先選目標並確認，沒有發佈流程 |
| 工單看板欄首不附說明 | 四欄固定，名稱已足夠 |
| 知識、成員與報表的查詢表單保留可見標籤 | 欄位需輸入 ID 或日期，提示文字不足以說明格式 |
| 表單欄位維持 40px 與較深框線 | 長表單需要清楚的輸入範圍 |
| 展示版主情境的看板不提供移動 | 合成資料沒有寫入收據，情境 11 使用正式工作台 |

## 無障礙與效能

- 目標 WCAG 2.2 AA。換頁後焦點移至 `h1`，標題不畫焦點環。互動元件一律顯示焦點環，獨立的連結與核取方塊至少 24px。狀態變化使用 `status` 或 `alert`。遵循減少動態與強制色彩模式。
- 登入前只下載外殼與登入元件。預算為 JS gzip 60 KB、CSS gzip 5 KB、圖片 100 KB。2026-12-31 實測為 41.70、3.47、68.03 KB，另有 `theme.js` 1 KB。
- 同工作區換頁只等待一輪並行驗權，再讀頁面資料。開啟詳情時，對話與工作區能力同時讀取。
- 靜態檔壓縮並以內容雜湊長期快取，HTML 每次重驗。API 不壓縮，以保留強 ETag。

## 畫面清單

[合成預覽](apps/airedale-web/PREVIEW.md)與正式版共用 Sidebar、報案表單和基礎控制項。情境 01～10 由 `src/preview/app.ts` 自行組合頁面與角色選項，使用 `model.ts` 合成案件與 `operations.ts` 模擬操作。情境 11 另用正式 Desk、permitted 與合成請求。官網內嵌版由 `site/embed/main.js` 掛載相同 Preview，分頁對應 05、04、07、08、03，以記憶體隔離儲存。正式版依實際角色驗權，展示角色無法代表真實授權。下列各列須能操作並觀察結果。預覽不送外部請求，正式包不含模擬入口。

| 畫面 | 操作與觀察 |
| --- | --- |
| 01 登入與公開入口 | 切換登入、限單查詢、公開報案。公開頁無內部導覽。 |
| 02 首頁與我的報案 | 切角色、工作區、預設首頁，從待補件進入正確單號，退回保留清單位置。 |
| 03 新增報案 | 只填標題及描述，貼圖、拖放、移除附件，重送取得同一單號。 |
| 04 詳情與對話 | 排隊轉分析、追問、回覆、要求真人與異議。看見內容出處，不能讀團隊草稿。 |
| 05 處理工作台 | 清單與看板間保留篩選，檢查未讀、分頁、附件、來源與無權空狀態。 |
| 06 AI 分析 | 展開信心、風險、引用與缺證，覆寫優先度，拒絕過期結果。 |
| 07 人工審查 | 接手、檢視停止中、退回方案、交回 AI。高風險不提供快速核准。 |
| 08 任務監控 | 檢視平行任務、失敗、成本未知、待對帳禁止重試。 |
| 09 工作區與 AI | 顯示能力、連線、預算與缺權。停用 AI 仍可人工處理。 |
| 10 知識與報表 | 確認候選、撤權後隱藏引用，分開呈現逾期與確認解決。 |

## 驗收

依[瀏覽器回歸](tests/e2e/README.md)以 Chromium、WebKit 驗 375、768、1280px。版型變更另驗 960、961、1279px、低高度、200% 放大、鍵盤與橫向溢位。合成畫面、實際 API 與實站結果分列。

## 官網設計規範 / Website Design Specification

### 官網排版與預覽 / Website typography and preview

官網共用規格（產品工作台及其預覽內容沿用產品規格）。Shared website rules. Product screens retain their own typography.

- 頂列 / Header: 64px. Mark 34×34px, radius 10px, shadow `0 0 0 1.5px rgb(255 255 255 / 0.70)`, no padding, background or version badge. Brand 20px/700, gap 10px.
- 內文 / Main content: centered, max-width 1280px, 24px minimum gutter per side.
- 字型 / Fonts: `"Inter", "Noto Sans TC", "PingFang TC", "Microsoft JhengHei", system-ui, sans-serif`. Code: `ui-monospace, "SFMono-Regular", Menlo, Consolas, monospace`. Local fonts only. Root 100% (16px default).
- 正文 / Body: 14px/1.6, weight 400. H1: `clamp(1.75rem, 1.2rem + 2vw, 2.65rem)`/1.24, 700, tracking -0.025em. Lead: 0.98rem/1.75, 400. H2: `clamp(1.3rem, 1.05rem + 0.9vw, 1.7rem)`/1.32, 700, tracking -0.02em. H3: 16px/1.4, 700.
- 導覽與按鈕 / Nav and actions: 14px/600. Language switch: 12px/600. Caption 12px/400. Code 13px/1.6.
- 功能分頁 / Feature tabs: horizontal scrolling, 0.35rem gap, 44px minimum height, 0.55rem 0.95rem padding, 0.9rem/600, 3px brand underline on selection. Arrow keys, Home/End and visible focus. Synthetic data only.

主標、章節標題與分頁列對齊內容左緣，只有插圖有外框。範例的 `dt` 沿用 H3，`dd` 沿用正文。

Align the headline, section titles and tabs to the content edge. Frame only the illustration. Use H3 typography for example terms and body typography for descriptions.

### 官網範圍 / Scope

- `node scripts/site/build.mjs` 將 `site/` 的 HTML、CSS、JS 與 `apps/airedale-web/src/brand/` 的品牌資產組裝至 `_site/`。首頁 CSS 與 JS 保留原檔名，網址附加內容雜湊 `?v=`。使用系統字型、同源圖示與腳本。

  The build combines the static site and shared brand assets in `_site/`. Keep CSS and JS filenames and append a content hash in `?v=`. Use system fonts and same-origin assets without external CDNs.
- 預設英文。初始 HTML 與英文詞典的文案、頁名、摘要、替代文字與控制項名稱須一致。`EN`／`繁中` 即時切換並記住偏好。內嵌展示跟隨官網語言，初次以 `?lang=` 帶入，之後就地切換並保留畫面。完整展示沿用產品自己的語言選擇。

  English is the default. Match the initial HTML to the English dictionary, including metadata and accessible names. Remember the locale choice. The product and full demo remain in Traditional Chinese.

### 品牌頂列 / Brand navigation

- 保留 64px 黏附頂列、主色 `#147566`、白字與白色焦點環。直接顯示 `mark.svg` 與 Airedale，不顯示版號。章節連結以 18–20px 行內 SVG 起頭。

  Keep the 64px sticky teal header, white text and focus rings, unframed mark and product name without a version. Lead each single-line section link with an inline SVG.
- 右側依序為語系按鈕組（`aria-pressed`）、Live Demo（`data-nav-demo="true"`）與 [GitHub](https://github.com/kywk/airedale)。低於 1280px 由 `#nav-toggle` 控制深色抽屜，連結、外部點擊或 Escape 可關閉，Escape 還原焦點。

  Place the locale group, Live Demo and GitHub on the right. Below 1280px, move navigation and controls into a dark drawer. Close on link activation, outside click or Escape. Escape returns focus to the toggle.

### 首頁五段 / Homepage order

| 錨點 / Anchor | 繁中 | English |
| --- | --- | --- |
| `#top` | 短標題點出誰接手，一句說明如何整合工單。主動作為線上展示，次動作為快速開始。保留右側品牌插畫。 | Name the next owner in the headline and explain the shared queue in one sentence. Pair Live Demo and Quick Start with the brand illustration. |
| `#core-value` | 用 AD-106 一例呈現報案內容、AI 初判與下一步，最多三點。 | Use one ticket to show the reported issue, AI analysis and next action in three short entries. |
| `#workbench` | 五個功能分頁直接切換 Vue 合成情境，介面跟隨官網語言。切換會重置預覽，保留角色切換、清單／看板與獨立的完整展示入口。 | Five feature tabs reset the embedded Vue demo to the selected scenario. Its interface follows the website language. Keep role selection, list and board views and a separate full demo link. |
| `#principles`、`#status-system`、`#architecture` | 人工審查、狀態與來源權限以原生 `details` 預設收合，直達錨點時展開對應內容。 | Use closed native disclosures for review, status and source permissions. Open the targeted disclosure on direct navigation. |
| `#quickstart` | 分列瀏覽器體驗與本機建置，保留複製指令與文件入口。 | Separate the browser demo from local setup. Keep the copy button and documentation links. |

### 合成展示與驗收 / Demo and verification

- 完整展示連結統一指向 `./preview/preview.html`。Vue 3 合成預覽以 `connect-src 'none'` 限制連線，可在登入頁直選報案人、工程師或管理者。

  All full demo links open the same browser-only Vue 3 preview. Choose a synthetic reporter, engineer or administrator at login.
- 驗收雙語切換、鍵盤操作、錨點與互動預覽。1440×900、390×844 皆須無水平溢位。七產品共用樣式或導覽若有重大異動，須同步檢視各站實作、設計文件與跨解析度回歸。

  Check both locales, keyboard navigation, anchors and preview controls. Prevent horizontal overflow at both sizes. Coordinate major shared style or navigation changes across all seven sites, their design guides and responsive tests.

### 官網共用版心 / Shared website frame v1

- 七站共用同一份 `frame.css`，最後載入。頂列、首屏、各節（含預覽）及頁尾各使用一層 `.site-frame`，背景可滿版。以可用頁寬減 48px，上限 1280px，水平置中，不再加左右內距。1440px 時左右界為 80 / 1360，1280px 時為 24 / 1256。
- 頂列高 64px，34px 品牌圖靠左，導覽與品牌間隔 24px，操作列靠右。低於 1280px 改為右側選單。首屏欄寬 11:9，間隔 48px，900px 以下含 900px 改單欄。產品預覽內部保留原生版型。
- Load the identical frame.css last across all seven sites. Use one centered frame per header, hero, section, preview and footer. Cap content at 1280px with 24px minimum gutters. Align the brand left and controls right in a 64px bar. Collapse navigation below 1280px and stack the 11:9 hero at 900px or narrower. Keep product layouts inside previews.

### 官網文字渲染 / Website text rendering

七站沿用 Husky 的原生文字渲染。共用 frame.css 管理字型、合成字重、平滑方式、字距與行高。品牌 20px/700、字距 -0.025em，導覽和操作連結 14px/600，語系 12px/600，行高均為 1.6。導覽圖示 18px，操作列高 36px，語系按鈕高 30px。不得在個站另設字型平滑或合成策略。驗收須比對最終渲染和相同文字的筆畫。
Use native rasterization and the shared frame.css typography across all seven sites. Check rendered glyphs and computed styles in both languages, including navigation and controls.

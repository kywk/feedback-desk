# PM 派工與接班手冊

## 固定邊界

- 原分支 `main`。R0 規格 `b6e4f081800c2e349eb9713402a6eff1f5e491da`，追蹤設定及整合起點 `6bb783b8c8a44144d0793ec01a94d2a875171cf4`。R2～R11 曾以 `feature/airedale-v1` 整合。2026-12-21 起從 `main` 接續，開工時重新核對實際 HEAD。
- 開始先看[目前交接](current.md)、[批次](../roadmap.md)、[功能票](tickets.md)及當批卡。查 Git 分支、HEAD、工作樹及 Herdr 現有子終端，核對已領取項目後再派。勿重建已存在的分支、工單或執行中的工作。
- GitHub 固定 `kywk/feedback-desk`，公開內容限去敏需求及驗收條件。發布前依 to-tickets 核對使用者同意的切票及阻擋關係。以真實 Issue 編號建立原生相依，不以 T 編號代替。不得變更母 Issue 或 upstream。未授權不推送程式、部署或呼叫真實外部任務。
- 本次使用者授權 PM 逐卡核對提交提案。每個實際建立 commit 的代理都要先讀 smart-commit，核對檔名、忽略規則、內容及完整訊息，候選掃描後只暫存該卡明確路徑，再跑 staged 掃描及差異檢查。遇風險停下，只回報位置。記錄 SHA 和實際作者模型。禁止略過 hooks、改寫歷史或夾帶他人異動。

## 派工順序

1. 找出前置均完成、無其他人領取且可驗收的票。先由唯一負責人凍結共用契約、套件命名、建置輸出與檔案交界。每批記錄起點完整 SHA。獨立項目以同一基準建立 `~/workspace/worktrees/airedale/<批次>-<票>-<角色>` 與專屬 `work/air-<批次>-<票>-<角色>` 分支。相依票改從已整合的前置版本開出。
2. R1 先由建置負責人確認工具版本、根入口及鎖檔，再整合兩個 Web、兩個 CLI 及共用套件。文件人員核對實際指令。R2 後 R3、R4、R6 並行。在 R4 來源邊界固定後，Jira、GitLab 及中繼可並行。R7 使用已驗調度能力，不等 Corgi 實機。其餘順序以路線圖與票據為準。
3. 相同路徑一次只交給一個人。平行子卡先合入該批整合分支，確認每張票可示範，再以快轉方式併入該批指定的整合分支。對分岔分支需建立合併提交時也要讀 smart-commit 並雙掃描，先檢查合併結果再提交。不得強制覆寫衝突。每批整合後依受影響契約和矩陣做必要整合驗證，缺測補齊後才放行。
4. 缺外部實機、權限或秘密只標記受影響能力，記錄解除條件。繼續所有不依賴該項的工作。程式合併與發行簽核分開記錄。依核准的合併範圍核對目標分支，完整 V1.0 簽核仍依 R11 驗收結果決定。只回收本次已合併且乾淨的工作樹及分支，保護未合併成果、資料卷、憑證及其他人的工作。

## Herdr 管理

| 工作 | Codex 模型 | 推理強度 |
| --- | --- | --- |
| 一般命令、部署腳本、環境確認、獨立驗證 | gpt-6.2-sol | max |
| 修改程式、修正缺陷、Sol 執行有誤後接手 | gpt-6.3-astra | medium |

先載入 herdr-workflow、herdr-core。執行 `hc templates`、`hc ls --table`、`herdr-app ls` 及 `hc get <候選ID>`。以工作目錄、對話標題、目前主代理與審批模式交叉確認。環境變數可能指向舊 shell，本機亦曾出現 Space 預設目錄與實際終端不同。嚴禁沿用歷史 ID。核對目前 PM 的有效審批模式，無法查明時先停派。

```bash
# 以下變數必須由當次 PM 查證並設定。approval_mode 為當次工作階段設定。
case "$approval_mode" in
  auto_review) approval_args=(--approve-for-me) ;;
  user) approval_args=(-a on-request -c 'approvals_reviewer="user"') ;;
  *) exit 1 ;;
esac
hc run --bg --parent "$parent" --name "$task" --cwd "$worktree" -- \
  codex --no-daemon "${approval_args[@]}" -m "$model" \
  -c "model_reasoning_effort=\"$effort\"" "$prompt"
```

不加 herdr.space、herdr.tab 或獨立 pane。啟動後核對 hc get 的 parent、模型、審批與 cwd，確認首則任務送達。以 herdr-app ls 的 sub_agents 與私有暫存截圖確認 Agents 區展開及縮排。不得公開截圖。

等待使用 `hc wait --children any "$parent"`，每次只等一個事件。收到狀態後以 `hc read <ID>` 取得結果，必要時 `hc send` 原代理精簡更正。不得替使用者批准。Sol 出錯時保留去敏錯誤與工作樹，Astra 接手前確認原代理已停寫。PM 查驗成果並保存去敏摘要後，逐一 `hc kill <ID>`、`hc rm <ID>`，已退出只需 rm。不要關閉父終端或無關分支。

## 最小派工內容

> 票號與角色｜基準 SHA｜工作樹及唯一寫入範圍｜前置契約連結｜可觀察交付與驗收編號｜必要驗證命令。禁止另派、越界及推送。僅回報差異、驗證、風險、提交提案或 SHA。

不傳整段對話、完整規格或其他代理原始輸出。開發者只測修改路徑。移除無新斷言、與高層測試重複或只驗內部實作的單元測試時，記錄由哪個案例替代。保留授權、租戶、版本、競態及歷史缺陷的有效回歸。獨立 QA 只檢查當批整合與缺口，完整全庫測試集中在 R11。每次交接記錄實際版本、已驗項、剩餘相依、未收回工作樹和本次子終端狀態。

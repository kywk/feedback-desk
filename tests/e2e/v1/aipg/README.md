# R11-01｜Collie 隔離專項

根目錄執行。需 Python 3、Docker、本機 Go 1.27.4 與相依快取、postgres:16.11-bookworm（worker 需 OpenSSL）、flyway/flyway:13.13.0。缺映像或依賴即停止。正式 QA 請用乾淨 RC，記錄完整 SHA、標準輸出、錯誤及退出碼。

```sh
unset GOROOT
qa=tests/e2e/v1/aipg/run.py
python3 "$qa" dry
python3 "$qa" r5
python3 "$qa" r6
python3 "$qa" r7
```

| 驗收 | 可單跑的參數 | 證據範圍 |
| --- | --- | --- |
| V11、V12 | native、worker | 各用新 Flyway 庫及合成組織與密鑰參照，worker 含原生程序與 Jira、GitLab 子案例 |
| V13 | admin、agent、authority、hosted、mcp、bridge | admin 用 Flyway 庫。Agent、授權、兩種代管協定與 MCP 用直接套用 V1 的 PG。mcp 含 Bridge 配對與程序，bridge 單測 runner |
| V14 | corgi | 合成授權、收據、未知結果、跨程序重啟與隔離，無實機或 PG 持久化證明 |
| V15、V16 | api、repository、policy、analysis | analysisapi 與 repository 各用新 Flyway 庫。policy、analysis 各用直接套用 V1 的 PG |

- 全部容器使用新 PG 的斷網命名空間，無主機埠與 Docker socket。只掛唯讀角色腳本及 V1。每批保留新匿名卷與停止的容器，勿分享 inspect 全文、環境或原始日誌。
- 原 Go 測試離線交叉編譯。容器內 go.sh 只提供同版預建的 collie-native、agent-bridge。docker.sh 僅替換測試內建的臨時 Docker 生命週期，每例在新卷中 initdb，串行使用回環埠 55432。這些案例自行建角色、簡化歷史表並執行原 SQL，不能算 Flyway 權限驗證。
- dry 只列頂層案例並探測建庫、遷移與連線。正式模式須退出 0、含指定案例與 PASS，遇 SKIP、缺案或錯誤即停止，後續組待驗。TestReadAfterRestart 僅由 TestHosted 子程序呼叫。輸出只列識別碼、版本、歷史、案例數及必要名稱。
- 未接線或待獨立 QA 驗證的範圍包括四來源全矩陣、實站收送與模型、Corgi 實機停止回收、跨服務完整派工及 RC 簽核。依[驗收矩陣](../../../../docs/tracking/acceptance-matrix.md)另列證據。

## 本卡乾跑索引

基準 19c2b5060cb1532dbe0855cfb37b4e24d5726553，工作樹新增本目錄。arm64、PG 160011、Flyway 13.13.0，歷史 `1|t|-2069304501`。初次編譯因停用工具鏈校驗失敗，恢復校驗後 dry 退出 0。依表順序列案數為 3/5、1/5/2/3/2/1、6、2/2/3/1，共 13 套件 36 項，含子程序專用入口。PG `a9578446e791` 已退出，卷 `34d9b85f6e61` 保留。後補退出狀態檢查、分批與子案例判定，僅核對狀態與合成輸出。未執行正式組。

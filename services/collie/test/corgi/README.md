# C3-05 PM 實機驗收（待驗）

R10 已移除本目錄的 Go 測試。舊版兩個測試及操作程序僅供追溯，可用 `git show 918c8c4cdfe4c492fcf3a305f498612f5f5a28b7:services/collie/test/corgi/live_test.go` 與 `git show 918c8c4cdfe4c492fcf3a305f498612f5f5a28b7:services/collie/test/corgi/README.md` 查閱。

專案負責人仍須依 [Corgi A2A 契約](../../../../docs/integrations/corgi.md)在獲准的隔離環境驗證身分隔離、重複建案、回條、節點停止與回收及跨程序復工。舊版 PM 測試與替身結果均不得充作新版實機證據。

舊版範圍見[接手清單](../../../../docs/history/pre-r0/services/collie/docs/tracking/handoff/current.md)與[驗收紀錄](../../../../docs/history/pre-r0/services/collie/docs/tracking/devlog/C3.md)。

## R13-02 本機合成回歸

在隔離工作樹根目錄，先 unset GOROOT 並將 TMPDIR、GOCACHE、GOMODCACHE、GOPATH 設到本卡隔離目錄，再執行 `go test -race -count=1 ./services/collie/internal/integration/corgi`。使用固定 SDK、回環 HTTP、合成金鑰及跨程序日誌。

| 案例 | 本卡觀察 |
| --- | --- |
| AI02 | TestProbeAndRotation、TestActivationAndCatalog、TestAuthorization 驗唯讀探索、併發啟用、遺失建立回應、換鑰、跨案、移除與兩頁 304。可用目標仍需另核准 |
| AI03 | TestUnknown、TestUnknownMessageRecovery、TestReceipts、TestAmbiguousJSON 驗一次送件、查回、錯身分、簽章與成果變造，保留原始 Unicode 跳脫 |
| AI08 | TestRestart、TestRecoveryIsolation 及取消中的訊息查回驗重啟、拒絕晚到成果、取消成功仍待確認 |

[裝配及另派缺口](../../internal/integration/corgi/README.md)列出 10 的反例。此處未重跑真 Gateway、PG、Worker 或實站。05 的目錄失效與角色裝配、06 的接手及失權交易、10 的完整停止與回收仍待整合驗收。

### 02c 交界驗證

在相同隔離條件執行 `go test -race -count=1 -v -run '^(TestStopLookup|TestUnknownMessageRecovery|TestRestart|TestRecoveryIsolation)$' ./services/collie/internal/integration/corgi`。TestStopLookup 讓 CancelTask 和 GetTask 回傳相同完整觀測，僅後者能通過。另驗錯任務、嘗試、節點、單項缺漏、時間逆序、未來及小數毫秒、未核對副作用或子任務、重啟後原件及對帳變更。僅使用合成的獨立領件及對帳紀錄，未驗實際監督程序、正式 Resolver 或 Store.Apply 交易。

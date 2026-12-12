# C3-05 PM 實機驗收

在服務根目錄執行。未設 `COLLIE_C305_LIVE=1` 時直接跳過。啟用後會建立兩張合成任務、重送第一張並取消第二張。只用已核准的隔離專案、在線節點與已發布的 gateway_verified PM，禁止正式環境。事先在受限紀錄保存核准人、觸發人、兩個獲准身分、目標版本及本次操作鍵。PM 應能直接回傳 1.0 結果，且第二張要有足夠時間觀察 running。

所有變數加上 `COLLIE_C305_` 前綴，透過受控環境注入，勿將金鑰放入命令列或紀錄。

| 變數尾碼 | 內容 |
| --- | --- |
| URL | HTTPS Gateway 根網址，不含 /v1 |
| WORKSPACE、PROJECT、LINEAGE、PROJECT_KEY | 同一專案的 Workspace、Project、金鑰譜系 ID 與有效 Project Key |
| USER、OTHER_USER | 兩個不同的已驗證使用者 ID，均可見相同發布版本 |
| TYPE、TARGET、REVISION | agent 或 group、PM 目標 ID、正整數 publication_revision |
| RUN | 本輪唯一的非敏感識別碼，建議用 UUID |

```sh
COLLIE_C305_LIVE=1 go test -count=1 -v -timeout=7m -run '^TestLivePM$' ./test/corgi
```

1. 以合成工單 tk_12、版本 42 送件。新 client 以原鍵重送須回同一 task。重新查回成功狀態、attempt、租約與釋出參照，再核對 no-store、摘要及 PM 輸出。另一身分查同一 task 必須收到 Gateway 404。
2. 另一張進入 running 後取消，查回相同 attempt 與租約、cancelled 且無待對帳，結果不可用。另向節點核對停止與外部收據，未證實回收不得重派。
3. 紀錄只保留發布版本、租約版本、狀態及 task、attempt、result_ref 的 SHA-256 前 16 碼。用受限端的原始 ID 重算比對。若中斷，先用原身分及相同請求鍵 `c305:<RUN>:pm`、`c305:<RUN>:cancel` 對帳。查回仍在執行的測試任務須取消並確認回收。已取消的任務重跑不會再進入 running，完整新一輪需另用 RUN。

host_reference 需另接受信回呼與私存收據。來源接單、服務中斷、節點回收及其他角色實機驗證另列，見[驗收紀錄](../../docs/tracking/devlog/C3.md)。

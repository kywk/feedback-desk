package agent

import (
	"context"
	"crypto/sha256"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func snapshot(t Task) map[string]any {
	return map[string]any{"route": t.Route, "policyId": t.Policy, "policyRevision": parse(t.Input)["policy_revision"], "inputVersionId": t.Version, "receiptId": t.ReceiptID, "authorizationDigest": t.Authorization, "inputDigest": fmt.Sprintf("%x", sha256.Sum256(t.Input)), "tokenLimit": t.MaxTokens, "costLimit": t.MaxCost, "currency": t.Currency}
}

// Event summaries use only local labels. No provider text or ticket data.
func eventSummary(t Task) map[string]any {
	labels := map[string][3]string{
		"dispatched":    {"已建立派工收據", "等待服務受理", "等待受理"},
		"running":       {"助手執行中", "追蹤執行進度", ""},
		"waiting_input": {"等待補件", "檢查補件要求", "需要補充資料"},
		"reconciling":   {"執行結果待確認", "向原服務查回", "尚未核實執行結果"},
		"cancelling":    {"已要求停止", "請管理員核對停止、回收與外部操作", "停止或回收待確認"},
		"cancelled":     {"已確認停止與回收", "檢視停止紀錄", ""},
		"completed":     {"成果已通過驗證", "檢視成果", ""},
		"failed":        {"已確認執行失敗", "檢查備援條件或交由人工處理", ""},
	}[t.State]
	if t.State == "failed" && t.Reason == "unaccepted" {
		labels = [3]string{"服務未受理派工", "檢查設定並交由人工處理", ""}
	}
	return map[string]any{"summary": labels[0], "nextAction": labels[1], "waitReason": labels[2], "stopVerified": t.Stop != "", "releaseVerified": t.Release != ""}
}

// RecordStopIntent also covers a queue fence installed outside Store.Apply.
func RecordStopIntent(ctx context.Context, tx pgx.Tx, t Task) error {
	if t.State != "cancelling" {
		return ErrConflict
	}
	return journal(ctx, tx, t, Event{Action: "cancel"})
}

// The attempt lock serializes updates to the cumulative meters.
func journal(ctx context.Context, tx pgx.Tx, t Task, e Event) error {
	if t.State == "cancelling" {
		e = Event{Action: "cancel"}
	}
	key := fmt.Sprintf("%s:%x", t.State, sha256.Sum256([]byte(fmt.Sprintf("%s/%s/%s/%d/%d", e.Action, e.Proof, e.OperationKey, t.Tokens, t.Cost))))
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `insert into agent_attempt_events(id,organization_id,workspace_id,attempt_id,event_key,kind,evidence_ref,summary)
 select $1,organization_id,workspace_id,id,$3,$4,receipt_id::text,$5 from agent_attempts where id=$2 on conflict do nothing`, id, t.Attempt, key, t.State, eventSummary(t))
	if err != nil {
		return err
	}
	switch e.Action {
	case "dispatch", "usage", "started", "found", "completed", "found_completed", "failed", "found_failed", "cancelled":
	default:
		return nil
	}
	if t.State == "cancelling" || t.State == "reconciling" {
		return nil
	}
	if err = meter(ctx, tx, t, "tokens", t.Tokens-t.BaseTokens, e.TokenQuality); err != nil {
		return err
	}
	return meter(ctx, tx, t, "cost", t.Cost-t.BaseCost, e.CostQuality)
}

func meter(ctx context.Context, tx pgx.Tx, t Task, unit string, value int64, quality string) error {
	if quality == "" {
		quality = "unknown"
		if value > 0 {
			quality = "measured"
		}
	}
	if quality != "unknown" && quality != "estimated" && quality != "measured" || quality == "unknown" && value != 0 {
		return ErrInvalid
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `insert into agent_usage(id,organization_id,workspace_id,attempt_id,meter_key,source,quality,unit,currency,amount)
 select $1,organization_id,workspace_id,id,$3::text,$4,$5::text,$3,case when $3='cost' and $5<>'unknown' then $6::text end,
 case when $5='unknown' then null when $3='cost' then $7::bigint/100000000::numeric else $7::bigint end
 from agent_attempts where id=$2
 on conflict(organization_id,workspace_id,attempt_id,meter_key) do update
 set amount=excluded.amount,quality=excluded.quality,currency=excluded.currency
 where excluded.quality<>'unknown' and (agent_usage.quality<>'measured' or excluded.quality='measured')
 and (agent_usage.amount,agent_usage.quality) is distinct from (excluded.amount,excluded.quality)`, id, t.Attempt, unit, t.Route.Source, quality, t.Currency, value)
	return err
}

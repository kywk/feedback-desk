package ticket

import (
	"collie/internal/source"
	"errors"
	"github.com/jackc/pgx/v5"
)

func invisible(e error) bool {
	return errors.Is(e, hidden) || errors.Is(e, pgx.ErrNoRows) || errors.Is(e, source.Hidden)
}

const receiptsSQL = `select jsonb_strip_nulls(jsonb_build_object('operationId',r.id,'resourceId',r.target_ref,
 'ticketId',r.result->>'ticketId','actorRef',r.actor_ref,'action',r.action,'state',r.state,
 'eventId',r.result->>'eventId','jobId',r.result->>'jobId','updatedAt',r.updated_at,'checkedAt',r.checked_at,'externalRef',r.external_ref,
 'outboxId',o.id,'deliveryAttempts',o.attempts,'deliveredAt',o.delivered_at))
 from operation_receipts r left join outbox_events o on o.event_key=r.id::text `

func (s *request) receipts() (obj, error) {
	if s.tid != "" {
		if !s.team {
			return nil, hidden
		}
		return s.objects(receiptsSQL+`where r.result->>'ticketId'=$1 and ($2::text='' or r.id::text=$2) order by r.created_at desc,r.id`, "operationId", s.tid, s.r.URL.Query().Get("operationId"))
	}
	var out obj
	e := s.row(receiptsSQL+`where r.id=$1 and r.actor_ref=$2 and r.action in ('controlTicket','acceptTicket','cancelTask','createTicket','postMessage','createAttachment','completeAttachment','createSource','updateSource','deleteSource','importSource')`, s.id, s.user).Scan(&out)
	if e != nil {
		return nil, e
	}
	if tid := str(out, "ticketId"); tid != "" {
		if e = s.load(tid); e != nil {
			return nil, e
		}
		if out["action"] == "controlTicket" {
			var review bool
			if e = s.row("select coalesce(result#>>'{request,action}' in ('approve','reject'),false) from operation_receipts where id=$1", s.id).Scan(&review); e != nil {
				return nil, e
			}
			if review && !s.reviewer || !review && !s.staff {
				return nil, hidden
			}
		}
		if out["action"] == "cancelTask" && !s.staff || out["action"] == "acceptTicket" && !s.reporter() {
			return nil, hidden
		}
		if !s.team && out["action"] == "postMessage" {
			var ok bool
			if e = s.row("select exists(select from ticket_comments where comment_ref=$1 and visibility='public' and deleted_at is null)", s.id).Scan(&ok); e != nil || !ok {
				return nil, hidden
			}
		}
	} else if !one(str(out, "action"), "createAttachment completeAttachment") {
		if !s.manage {
			return nil, hidden
		}
		if out["action"] != "deleteSource" {
			if _, e = s.getBinding(str(out, "resourceId")); e != nil {
				return nil, e
			}
		}
	}
	return out, nil
}

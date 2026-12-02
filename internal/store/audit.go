package store

import (
	"strings"
	"time"
)

// AuditEvent is one security-relevant event. LinkID is 0 for admin or anonymous events and
// deliberately has no foreign key: the trail must outlive the links it describes.
type AuditEvent struct {
	ID     int64     `json:"id"`
	Time   time.Time `json:"time"`
	LinkID int64     `json:"linkId"`
	IP     string    `json:"ip"`
	Event  string    `json:"event"`
	Detail string    `json:"detail"`
	Bytes  int64     `json:"bytes"`
	Actor  string    `json:"actor"` // who did it: "admin" today; empty for customers and the system
}

const maxAuditDetail = 512 // detail often holds customer-supplied file names

func (s *Store) AddAudit(e AuditEvent) error {
	if len(e.Detail) > maxAuditDetail {
		e.Detail = strings.ToValidUTF8(e.Detail[:maxAuditDetail], "")
	}
	if len(e.IP) > 64 {
		e.IP = e.IP[:64]
	}
	if len(e.Actor) > 64 {
		e.Actor = e.Actor[:64]
	}
	_, err := s.db.Exec(`INSERT INTO audit (ts, link_id, ip, event, detail, bytes, actor) VALUES (?,?,?,?,?,?,?)`,
		e.Time.Unix(), e.LinkID, e.IP, e.Event, e.Detail, e.Bytes, strings.ToValidUTF8(e.Actor, ""))
	return err
}

// ListAudit returns events newest first. before=0 starts at the newest; otherwise only ids below it.
func (s *Store) ListAudit(before int64, limit int) ([]AuditEvent, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	q := `SELECT id, ts, link_id, ip, event, detail, bytes, actor FROM audit `
	args := []any{}
	if before > 0 {
		q += `WHERE id < ? `
		args = append(args, before)
	}
	rows, err := s.db.Query(q+`ORDER BY id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditEvent{}
	for rows.Next() {
		var e AuditEvent
		var ts int64
		if err := rows.Scan(&e.ID, &ts, &e.LinkID, &e.IP, &e.Event, &e.Detail, &e.Bytes, &e.Actor); err != nil {
			return nil, err
		}
		e.Time = time.Unix(ts, 0).UTC()
		out = append(out, e)
	}
	return out, rows.Err()
}

// TrimAudit keeps only the newest keep events.
func (s *Store) TrimAudit(keep int) error {
	_, err := s.db.Exec(`DELETE FROM audit WHERE id <= (SELECT COALESCE(MAX(id),0) FROM audit) - ?`, keep)
	return err
}

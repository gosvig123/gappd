package db

import (
	"database/sql"
	"fmt"
)

// PersonActionItem is one action item from Meeting notes that a Person owns.
type PersonActionItem struct {
	MeetingID    string
	MeetingTitle string
	StartedAt    string
	Task         string
	Deadline     string
}

// PersonActionItems lists the action items a Person owns, newest Meeting first. Notes models get
// speaker keys instead of People names, so an owner key ("Speaker 2") counts in a Meeting where
// that key is labeled as this Person. Older notes name the owner, so the Person's full name counts
// in any Meeting.
func (d *DB) PersonActionItems(personID string) ([]PersonActionItem, error) {
	var name string
	err := d.Conn.QueryRow(`SELECT name FROM people WHERE id=?`, personID).Scan(&name)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("list action items: person %s not found; reload People", personID)
	}
	if err != nil {
		return nil, fmt.Errorf("list action items of person %s: %w", personID, err)
	}
	rows, err := d.Conn.Query(`SELECT m.id, COALESCE(m.title,''), m.started_at,
 json_extract(a.value,'$.task'), COALESCE(json_extract(a.value,'$.deadline'),'')
FROM meetings m, json_each(CASE WHEN json_valid(m.extraction_json) THEN m.extraction_json ELSE '{}' END, '$.action_items') a
WHERE COALESCE(json_extract(a.value,'$.task'),'') <> ''
 AND (lower(trim(json_extract(a.value,'$.owner'))) = lower(?)
  OR EXISTS (SELECT 1 FROM meeting_speakers s WHERE s.meeting_id=m.id AND s.person_id=?
   AND lower(s.speaker_key) = lower(trim(json_extract(a.value,'$.owner')))))
ORDER BY m.started_at DESC, CAST(a.key AS INTEGER)`, name, personID)
	if err != nil {
		return nil, fmt.Errorf("list action items of person %s: %w", personID, err)
	}
	defer rows.Close()
	items := make([]PersonActionItem, 0)
	for rows.Next() {
		var item PersonActionItem
		if err := rows.Scan(&item.MeetingID, &item.MeetingTitle, &item.StartedAt, &item.Task, &item.Deadline); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// MeetingActionItem is one action item from the notes of a Meeting.
type MeetingActionItem struct {
	Task       string
	Owner      string
	Mine       bool
	OwnerEmail string
	Deadline   string
	Quote      string
}

// MeetingActionItems lists the action items of one Meeting in note order. It is empty while the
// notes are written again. As in PersonActionItems, the owner is a speaker key or a full name; a
// name that two People share gives no email.
func (d *DB) MeetingActionItems(meetingID string) ([]MeetingActionItem, error) {
	rows, err := d.Conn.Query(`SELECT json_extract(a.value,'$.task'),
 COALESCE(p.name, trim(json_extract(a.value,'$.owner')), ''),
 COALESCE(lower(trim(json_extract(a.value,'$.owner'))) = lower(?), 0),
 COALESCE(p.email, (SELECT CASE WHEN COUNT(*)=1 THEN MAX(n.email) END FROM people n
  WHERE lower(n.name) = lower(trim(json_extract(a.value,'$.owner')))), ''),
 COALESCE(json_extract(a.value,'$.deadline'),''), COALESCE(json_extract(a.value,'$.evidence[0].text'),'')
FROM meetings m, json_each(CASE WHEN json_valid(m.extraction_json) THEN m.extraction_json ELSE '{}' END, '$.action_items') a
LEFT JOIN meeting_speakers s ON s.meeting_id=m.id AND lower(s.speaker_key) = lower(trim(json_extract(a.value,'$.owner')))
LEFT JOIN people p ON p.id=s.person_id
WHERE m.id=? AND COALESCE(json_extract(a.value,'$.task'),'') <> ''
ORDER BY CAST(a.key AS INTEGER)`, SpeakerYou, meetingID)
	if err != nil {
		return nil, fmt.Errorf("list action items of meeting %s: %w", meetingID, err)
	}
	defer rows.Close()
	items := make([]MeetingActionItem, 0)
	for rows.Next() {
		var item MeetingActionItem
		if err := rows.Scan(&item.Task, &item.Owner, &item.Mine, &item.OwnerEmail, &item.Deadline, &item.Quote); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

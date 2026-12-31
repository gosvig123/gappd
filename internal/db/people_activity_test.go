package db

import (
	"reflect"
	"testing"
)

func TestMeetingActionItemsResolveOwners(t *testing.T) {
	store := openTestDB(t)
	defer store.Close()
	for _, statement := range []string{
		`INSERT INTO meetings(id,title,started_at,extraction_json) VALUES('m1','Sync','2026-01-05T10:00:00Z','{"action_items":[
 {"task":"Fix login","owner":"speaker 2","deadline":"Friday","evidence":[{"speaker":"Speaker 2","text":"I will fix login"}]},
 {"task":"Write docs","owner":"Sam Rivera","deadline":"","evidence":[]},
 {"task":"Ask legal","owner":"Alex Kim"},
 {"task":"Book room","owner":"You"},
 {"task":"","owner":"You"},
 {"task":"No owner"}]}')`,
		`INSERT INTO meetings(id,title,started_at) VALUES('m2','No notes','2026-01-06T10:00:00Z')`,
		`INSERT INTO people(id,name,email) VALUES('p1','Jordan Patel','jordan@example.test'),('p2','Sam Rivera','sam@example.test'),
 ('p3','Alex Kim','alex1@example.test'),('p4','Alex Kim','alex2@example.test')`,
		`INSERT INTO people(id,name) VALUES('p5','Robin Lee')`,
		`INSERT INTO meeting_speakers(meeting_id,speaker_key,person_id) VALUES('m1','Speaker 2','p1'),('m1','You','p5')`,
	} {
		if _, err := store.Conn.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	got, err := store.MeetingActionItems("m1")
	if err != nil {
		t.Fatal(err)
	}
	want := []MeetingActionItem{
		{Task: "Fix login", Owner: "Jordan Patel", OwnerEmail: "jordan@example.test", Deadline: "Friday", Quote: "I will fix login"},
		{Task: "Write docs", Owner: "Sam Rivera", OwnerEmail: "sam@example.test"},
		{Task: "Ask legal", Owner: "Alex Kim"},
		{Task: "Book room", Owner: "Robin Lee", Mine: true},
		{Task: "No owner"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("MeetingActionItems() = %+v, want %+v", got, want)
	}
	if got, err := store.MeetingActionItems("m2"); err != nil || len(got) != 0 {
		t.Fatalf("without notes = %+v, %v", got, err)
	}
}

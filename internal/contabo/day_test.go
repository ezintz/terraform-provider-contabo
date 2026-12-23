package contabo

import (
	"encoding/json"
	"testing"
)

func TestDayReadsWhatContaboMaySendForNoDate(t *testing.T) {
	for sent, want := range map[string]string{
		`null`:                        "0001-01-01",
		`""`:                          "0001-01-01",
		`"2027-01-31"`:                "2027-01-31",
		`"2027-01-31T23:30:00.000Z"`:  "2027-01-31",
		`"2027-01-31T23:30:00+02:00"`: "2027-01-31",
	} {
		// A day already set must not survive an empty answer.
		got := struct{ CancelDate Day }{}
		_ = json.Unmarshal([]byte(`{"CancelDate":"1999-09-09"}`), &got)
		if err := json.Unmarshal([]byte(`{"CancelDate":`+sent+`}`), &got); err != nil {
			t.Errorf("%s: %v", sent, err)
			continue
		}
		if got.CancelDate.String() != want {
			t.Errorf("%s was read as %s, not %s", sent, got.CancelDate, want)
		}
		if (want == "0001-01-01") != got.CancelDate.IsZero() {
			t.Errorf("%s: IsZero is %v", sent, got.CancelDate.IsZero())
		}
	}
}

func TestDayRejectsWhatIsNoDate(t *testing.T) {
	for _, sent := range []string{`"soon"`, `"31.01.2027"`, `7`, `true`} {
		var day Day
		if err := json.Unmarshal([]byte(sent), &day); err == nil {
			t.Errorf("%s was read as %s", sent, day)
		}
	}
}

func TestDayIsWrittenAsADay(t *testing.T) {
	var day Day
	if err := day.UnmarshalText([]byte("2026-12-01")); err != nil {
		t.Fatal(err)
	}
	if text, _ := json.Marshal(day); string(text) != `"2026-12-01"` {
		t.Errorf("in a body: %s", text)
	}
	if text, _ := day.MarshalText(); string(text) != "2026-12-01" {
		t.Errorf("in a query: %s", text)
	}
	if text, _ := json.Marshal(Day{}); string(text) != "null" {
		t.Errorf("no day in a body: %s", text)
	}
}

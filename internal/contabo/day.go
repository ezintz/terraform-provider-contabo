package contabo

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"
)

// Day is a calendar day in an answer or a request. The generated client uses
// it for every field the API description marks as a date.
//
// It reads more than the description promises. Contabo demands a cancel date
// for every server and object storage, also for one that nobody has cancelled,
// and does not say what stands there then. A strict type would fail the whole
// answer on an empty value, and after an order that would lose the id of
// something that is already being billed. So null and "" are read as no day
// (the zero time), and a full timestamp is read as its day.
type Day struct {
	time.Time
}

const dayFormat = "2006-01-02"

func (d Day) String() string { return d.Format(dayFormat) }

func (d Day) MarshalJSON() ([]byte, error) { return json.Marshal(d.String()) }

func (d *Day) UnmarshalJSON(data []byte) error {
	if bytes.Equal(data, []byte("null")) {
		d.Time = time.Time{}
		return nil
	}
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		return err
	}
	return d.UnmarshalText([]byte(text))
}

// MarshalText is how a day is written into a query parameter.
func (d Day) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

func (d *Day) UnmarshalText(text []byte) error {
	if len(text) == 0 {
		d.Time = time.Time{}
		return nil
	}
	if day, err := time.Parse(dayFormat, string(text)); err == nil {
		d.Time = day
		return nil
	}
	moment, err := time.Parse(time.RFC3339, string(text))
	if err != nil {
		return fmt.Errorf("%q is neither a day such as 2026-12-31 nor a timestamp", text)
	}
	year, month, day := moment.Date()
	d.Time = time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	return nil
}

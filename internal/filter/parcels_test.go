package filter

import (
	"testing"
	"time"

	"mighty-mail-filter/internal/store"
)

// Of each parcel only its newest mail stays: ordered goes once sent comes, sent once out for
// delivery — a proof of posting never, nor does it count as the newest; without a number,
// nothing tied.
func TestSuperseded(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 11, d, 9, 0, 0, 0, time.UTC) }
	mails := []store.Mail{
		// Amazon: one order on its way, delivered.
		{ID: "ordered", Shipment: "transit", ShipmentRef: "302-1111111-2222222", Date: day(27)},
		{ID: "sent", Shipment: "transit", ShipmentRef: "302-1111111-2222222", Date: day(29)},
		{ID: "out", Shipment: "out_for_delivery", ShipmentRef: "302-1111111-2222222 ", Date: day(30)},
		{ID: "delivered", Shipment: "delivered", ShipmentRef: "302-1111111-2222222", Date: day(30).Add(time.Hour)},
		// DHL: a problem, delivered told twice — the later stays; the proof of posting kept.
		{ID: "problem", Shipment: "problem", ShipmentRef: "JJD000390007", Date: day(1)},
		{ID: "delivered-1", Shipment: "delivered", ShipmentRef: "jjd000390007", Date: day(2)},
		{ID: "delivered-2", Shipment: "delivered", ShipmentRef: "JJD000390007", Date: day(3)},
		{ID: "posted", Shipment: "receipt", ShipmentRef: "JJD000390007", Date: day(4)},
		// On its way still: the announcement goes, the newest stays.
		{ID: "announced", Shipment: "announced", ShipmentRef: "00340434", Date: day(28)},
		{ID: "on-its-way", Shipment: "transit", ShipmentRef: "00340434", Date: day(29)},
		// A return: its proof of posting alone.
		{ID: "return-posted", Shipment: "receipt", ShipmentRef: "RT-9", Date: day(5)},
		// No number: never tied to another.
		{ID: "loose", Shipment: "transit", Date: day(1)},
		{ID: "loose-delivered", Shipment: "delivered", Date: day(2)},
	}
	got := Superseded(mails)
	want := map[string]bool{"ordered": true, "sent": true, "out": true, "problem": true, "delivered-1": true, "announced": true}
	for _, m := range mails {
		if got[m.ID] != want[m.ID] {
			t.Errorf("%s: done with %v, want %v", m.ID, got[m.ID], want[m.ID])
		}
	}
}

package filter

import (
	"testing"
	"time"

	"mighty-mail-filter/internal/store"
)

// Of a parcel delivered only the last mail saying so stays: ordered, sent, out for delivery go —
// a proof of posting never; a parcel not delivered yet, nothing.
func TestSuperseded(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 11, d, 9, 0, 0, 0, time.UTC) }
	mails := []store.Mail{
		// Amazon: one order, its way.
		{ID: "ordered", Shipment: "transit", ShipmentRef: "302-1111111-2222222", Date: day(27)},
		{ID: "sent", Shipment: "transit", ShipmentRef: "302-1111111-2222222", Date: day(29)},
		{ID: "out", Shipment: "out_for_delivery", ShipmentRef: "302-1111111-2222222 ", Date: day(30)},
		{ID: "delivered", Shipment: "delivered", ShipmentRef: "302-1111111-2222222", Date: day(30).Add(time.Hour)},
		// DHL: a problem, delivered twice told — the later stays; the return's proof of posting kept.
		{ID: "problem", Shipment: "problem", ShipmentRef: "JJD000390007", Date: day(1)},
		{ID: "delivered-1", Shipment: "delivered", ShipmentRef: "jjd000390007", Date: day(2)},
		{ID: "delivered-2", Shipment: "delivered", ShipmentRef: "JJD000390007", Date: day(3)},
		{ID: "posted", Shipment: "receipt", ShipmentRef: "JJD000390007", Date: day(1)},
		// On its way still: nothing done with.
		{ID: "coming", Shipment: "announced", ShipmentRef: "00340434", Date: day(28)},
		{ID: "coming-2", Shipment: "transit", ShipmentRef: "00340434", Date: day(29)},
		// No number: never tied to another.
		{ID: "loose", Shipment: "transit", Date: day(1)},
		{ID: "loose-delivered", Shipment: "delivered", Date: day(2)},
	}
	got := Superseded(mails)
	want := map[string]bool{"ordered": true, "sent": true, "out": true, "problem": true, "delivered-1": true}
	for _, m := range mails {
		if got[m.ID] != want[m.ID] {
			t.Errorf("%s: done with %v, want %v", m.ID, got[m.ID], want[m.ID])
		}
	}
}

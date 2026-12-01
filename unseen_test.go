package main

import "testing"

// A mail read in the mail program after it was known counts as read; one marked unread again, as unread.
func TestSetUnseen(t *testing.T) {
	st, _ := openStore(t.TempDir())
	st.Add([]*Mail{
		{ID: "a", Account: "x", Folder: "INBOX", UID: 1},
		{ID: "b", Account: "x", Folder: "INBOX", UID: 2, Seen: true},
		{ID: "c", Account: "x", Folder: "Other", UID: 1},
	})
	st.SetUnseen("x", "INBOX", []uint32{2})
	seen := map[string]bool{}
	for _, m := range st.All(func(*Mail) bool { return true }) {
		seen[m.ID] = m.Seen
	}
	if !seen["a"] || seen["b"] || seen["c"] {
		t.Errorf("seen = %v, want a read, b unread, c untouched (unread)", seen)
	}
}

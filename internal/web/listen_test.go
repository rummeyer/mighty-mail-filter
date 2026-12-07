package web

import "testing"

// The page's address as typed: the port alone, host and port, empty for the default; nothing
// else.
func TestListenAddress(t *testing.T) {
	for in, want := range map[string]string{"": ":8596", " 8597 ": ":8597", ":8596": ":8596", "localhost:8600": "localhost:8600", "127.0.0.1:9000": "127.0.0.1:9000"} {
		if got, err := listenAddress(in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, bad := range []string{"localhost", "abc:def", ":0", ":70000", "a:b:c"} {
		if got, err := listenAddress(bad); err == nil {
			t.Errorf("%q passed as %q", bad, got)
		}
	}
}

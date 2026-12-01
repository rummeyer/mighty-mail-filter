// mighty-mail-filter: an intelligent mail filter with a web page. It reads IMAP mailboxes,
// lets Claude tell spam, coupons and kinds of mail apart, learns from what is marked as spam,
// and answers questions about the mail — "delete all newsletters from shops older than a
// month" — with a list to check before anything happens.
package web

import (
	"os"
	"strings"
	"sync"

	"mighty-mail-filter/internal/store"
)

// ringLog keeps the last lines logged, for the page's log — on disk too (path, if set), so a
// restart does not empty it: read back at the start, the file cut back to them now and then.
type ringLog struct {
	mu    sync.Mutex
	max   int
	lines []string
	path  string
	kept  int // lines in the file
}

// openLog is the log kept in path, its last max lines read back.
func OpenLog(path string, max int) *ringLog {
	l := &ringLog{max: max, path: path}
	if data, err := os.ReadFile(path); err == nil {
		if text := strings.TrimRight(string(data), "\n"); text != "" {
			l.lines = strings.Split(text, "\n")
		}
		l.kept = len(l.lines)
		if len(l.lines) > max {
			l.lines = l.lines[len(l.lines)-max:]
		}
	}
	return l
}

func (l *ringLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	add := strings.Split(strings.TrimRight(string(p), "\n"), "\n")
	l.lines = append(l.lines, add...)
	if len(l.lines) > l.max {
		l.lines = l.lines[len(l.lines)-l.max:]
	}
	if l.path != "" {
		l.kept += len(add)
		if l.kept > 2*l.max {
			// Cut back to what is shown: written whole, for its owner only.
			_ = store.WriteFile(l.path, []byte(strings.Join(l.lines, "\n")+"\n"))
			l.kept = len(l.lines)
		} else if f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			f.WriteString(strings.Join(add, "\n") + "\n")
			f.Close()
		}
	}
	return len(p), nil
}

// Clear empties the log, on disk too.
func (l *ringLog) Clear() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines, l.kept = nil, 0
	if l.path == "" {
		return nil
	}
	if err := os.Remove(l.path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (l *ringLog) Lines() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string{}, l.lines...)
}
